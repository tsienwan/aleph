package server

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tsienwan/aleph/internal/store"
)

// 缓存目录只记连接与各级路径的摘要。重启后即使任务表已丢失，仍能按文件或整个目录清除。
// 路径和网盘令牌都不落在索引里，不接受索引内容提供的文件名。
const ownerSuffix = ".owner-v1"

func (r *remuxer) ownerPath(id string) string {
	return filepath.Join(r.o.Dir, id+ownerSuffix)
}

func ownerKey(connection, file string) string {
	return jobID(connection + "\x00" + file)
}

func (r *remuxer) recordOwner(id, connection, file string) {
	if r.o.Dir == "" || !validRemuxID(id) || connection == "" || !path.IsAbs(file) {
		return
	}
	var keys strings.Builder
	for file = path.Clean(file); file != "/"; file = path.Dir(file) {
		keys.WriteString(ownerKey(connection, file))
		keys.WriteByte('\n')
	}
	f, err := os.CreateTemp(r.o.Dir, "owner-*.part")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(keys.String())
	if f.Close() == nil && err == nil {
		os.Rename(f.Name(), r.ownerPath(id))
	}
}

func generatedVideoFile(suffix string) bool {
	switch suffix {
	case ".mp4", ".clip.mp4", ".cover.jpg", ownerSuffix:
		return true
	}
	if strings.HasPrefix(suffix, ".s") && strings.HasSuffix(suffix, ".vtt") {
		_, err := strconv.ParseUint(suffix[2:len(suffix)-4], 10, 32)
		return err == nil
	}
	return false
}

// 调用方持有 cacheMu。仅清理由本实例生成的文件，绝不从索引反查网盘文件。
func (r *remuxer) deleteOwned(ids map[string]bool, connection string, gone store.MediaPaths) {
	if r.o.Dir == "" {
		return
	}
	entries, _ := os.ReadDir(r.o.Dir)
	if len(gone) > 0 {
		keys := map[string]bool{}
		for file := range gone {
			keys[ownerKey(connection, file)] = true
		}
		for _, item := range entries {
			id, ok := strings.CutSuffix(item.Name(), ownerSuffix)
			if !ok || !validRemuxID(id) || ids[id] {
				continue
			}
			if st, err := item.Info(); err != nil || !st.Mode().IsRegular() || st.Size() > 256<<10 {
				continue
			}
			b, err := os.ReadFile(r.ownerPath(id))
			if err != nil {
				continue
			}
			for key := range strings.Lines(string(b)) {
				if keys[strings.TrimSpace(key)] {
					ids[id] = true
					break
				}
			}
		}
	}
	for _, item := range entries {
		id, suffix, ok := strings.Cut(item.Name(), ".")
		if ok && ids[id] && validRemuxID(id) && generatedVideoFile("."+suffix) && item.Type().IsRegular() {
			os.Remove(filepath.Join(r.o.Dir, item.Name()))
		}
	}
}

func (r *remuxer) removeMedia(connection string, gone store.MediaPaths) {
	if r == nil || connection == "" || len(gone) == 0 {
		return
	}
	r.probes.reset()
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	ids := map[string]bool{}
	r.mu.Lock()
	for id, j := range r.jobs {
		if j.connection != connection || !gone.Covers(j.file) {
			continue
		}
		ids[id] = true
		ids[jobID(j.key)] = true
		j.removed = true
		if j.cancel != nil {
			j.cancel()
		}
		if j.State == "running" || j.State == "waiting" {
			// 保留退出信号供同路径新任务等待，不能在持锁时等待进程。
			continue
		}
		r.forgetLocked(j)
	}
	for id, j := range r.subJobs {
		if j.connection == connection && gone.Covers(j.file) {
			ids[id] = true
			j.cancel()
			if j.State == "failed" {
				delete(r.subJobs, id)
			}
		}
	}
	r.mu.Unlock()
	r.deleteOwned(ids, connection, gone)
}

// 退出时再清一次，处理正好处在临时文件提交和任务完成之间的删除。
// 同编号的新任务在 finished 关闭之前不会写文件。
func (r *remuxer) finishRemoved(j *remuxJob) {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	r.mu.Lock()
	if !j.removed {
		r.mu.Unlock()
		return
	}
	if r.jobs[j.ID] == j {
		r.forgetLocked(j)
	}
	r.mu.Unlock()
	r.deleteOwned(map[string]bool{j.ID: true, jobID(j.key): true}, "", nil)
}
