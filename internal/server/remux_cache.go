package server

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// 交互播放每秒查询一次进度。即使手机临时挂起，也留出恢复连接的时间。
	viewerIdle = 3 * time.Minute
	// 成片不再轮询，播放器可能长时间只用本地缓冲。保护长时间暂停及拖动。
	completedIdle = 2 * time.Hour
)

// 先回收本实例闲置的缓存，再决定是否停止转换。空间信息不可用时维持原来的行为。
func (r *remuxer) reserveBytes() int64 {
	return min(2<<30, max(128<<20, r.o.MaxBytes/2))
}

func (r *remuxer) hasWorkingSpace() bool {
	free, ok := r.availableBytes(r.o.Dir)
	reserve := r.reserveBytes()
	if !ok || free > reserve {
		return true
	}
	r.evict(reserve + (256 << 20) - free)
	free, ok = r.availableBytes(r.o.Dir)
	return !ok || free > reserve
}

// 整理索引要临时再写一份成片。超额、剩余空间不足或另一部正在整理时，
// 直接使用已完成的分片 MP4，不占着转换位置等第二次复制。
func (r *remuxer) canIndex(tmp string) bool {
	st, err := os.Stat(tmp)
	if err != nil || st.Size() > r.o.MaxBytes && r.o.MaxBytes > 0 {
		return false
	}
	if free, ok := r.availableBytes(r.o.Dir); ok && free-r.reserveBytes() < st.Size()+(64<<20) {
		return false
	}
	select {
	case r.indexSlot <- struct{}{}:
		return true
	default:
		return false
	}
}

// 播放编号的生命周期延续到关闭播放器，不能因 FFmpeg 已结束就释放成片。
// 浏览器异常退出时没有停止请求，用进度查询或实际读取的最后时间兜底。
func (r *remuxer) watchViewerLocked(j *remuxJob, viewer context.Context, release func()) {
	j.viewers++
	j.lastSeen = time.Now()
	var idle *time.Timer
	idle = time.AfterFunc(viewerIdle, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if viewer.Err() != nil {
			return
		}
		if left := j.viewerTimeLeft(time.Now()); r.jobs[j.ID] == j && left > 0 {
			idle.Reset(left)
			return
		}
		release()
	})
	context.AfterFunc(viewer, func() {
		release()
		r.mu.Lock()
		defer r.mu.Unlock()
		idle.Stop()
		j.viewers--
		if j.viewers == 0 && !j.keep && j.State != "done" && j.cancel != nil {
			j.cancel()
		}
		r.checkIdleLocked(j)
	})
}

func (j *remuxJob) viewerTimeLeft(now time.Time) time.Duration {
	if j.State == "failed" {
		return 0
	}
	limit := viewerIdle
	if j.State == "done" {
		limit = completedIdle
	}
	return limit - now.Sub(j.lastSeen)
}

func (r *remuxer) touch(j remuxJob) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if current := r.jobs[j.ID]; current != nil && current.live == j.live && current.viewers > 0 {
		current.lastSeen = time.Now()
	}
}

// 离线客户端轮询完成后才来取文件。等它开始读取后由 readers 保护，超时也不无限保留。
func (r *remuxer) handoffLocked(j *remuxJob) {
	if j.handoff != nil {
		j.handoff.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(2*time.Minute, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if j.handoff == timer {
			j.handoff = nil
			r.checkIdleLocked(j)
		}
	})
	j.handoff = timer
}

func (r *remuxer) beginRead(view remuxJob) (func(), bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := r.jobs[view.ID]
	if j == nil || j.removed || j.live != view.live || j.State != "done" {
		return nil, false
	}
	j.readers++
	j.lastSeen = time.Now()
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		j.readers--
		j.lastSeen = time.Now()
		r.checkIdleLocked(j)
	}, true
}

func (j *remuxJob) busy() bool {
	return j.viewers > 0 || j.readers > 0 || j.handoff != nil || j.State == "waiting" || j.State == "running"
}

func (r *remuxer) checkIdleLocked(j *remuxJob) {
	if j.trim && !j.busy() && r.jobs[j.ID] == j {
		j.trim = false
		go r.evict(0)
	}
}

// 只认本实例生成的成片。单个文件超过保留额度时作为临时文件，用完即删，
// 不让一部大片挤掉其他缓存。磁盘告急时额外回收 need 字节的闲置文件。
func (r *remuxer) evict(need int64) {
	if r.o.Dir == "" || r.o.MaxBytes <= 0 {
		return
	}
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	type file struct {
		path, id string
		size     int64
		at       time.Time
	}
	var files []file
	var total int64
	entries, _ := os.ReadDir(r.o.Dir)
	for _, e := range entries {
		id, suffix, _ := strings.Cut(e.Name(), ".")
		if !validRemuxID(id) || suffix != "mp4" && suffix != "clip.mp4" {
			continue
		}
		if st, err := e.Info(); err == nil && st.Mode().IsRegular() {
			files = append(files, file{filepath.Join(r.o.Dir, e.Name()), id, st.Size(), st.ModTime()})
			if st.Size() <= r.o.MaxBytes {
				total += st.Size()
			}
		}
	}
	sort.Slice(files, func(i, k int) bool {
		a, b := files[i], files[k]
		if (a.size > r.o.MaxBytes) != (b.size > r.o.MaxBytes) {
			return a.size > r.o.MaxBytes
		}
		return a.at.Before(b.at)
	})
	for _, x := range files {
		if x.size <= r.o.MaxBytes && total <= r.o.MaxBytes && need <= 0 {
			break
		}
		r.mu.Lock()
		j := r.jobs[x.id]
		if j != nil && j.busy() {
			j.trim = true
		} else if st, err := os.Lstat(x.path); err == nil && st.Mode().IsRegular() && st.ModTime().Equal(x.at) && st.Size() == x.size && os.Remove(x.path) == nil {
			os.Remove(r.ownerPath(x.id))
			need -= x.size
			if x.size <= r.o.MaxBytes {
				total -= x.size
			}
			if j != nil && j.State == "done" {
				r.forgetLocked(j)
			}
		}
		r.mu.Unlock()
	}
}
