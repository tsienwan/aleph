package server

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 同一份分片 MP4 同时供原生 HLS、渐进播放和完成后的拖动使用。只发布 FFmpeg
// 已写完的片段，不能把还在增长的文件当作一个完整的、固定长度的响应。
type livePoint struct {
	at     float64
	offset int64
}

type liveIndex struct {
	points   []livePoint // 每个完整片段的起点，首个偏移也是初始化段长度
	mu       sync.RWMutex
	manifest string
	size     int64
	updated  int64
	expired  bool
}

func (r *remuxer) converting(key string) (remuxJob, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.key == key && j.requested == 0 && (j.State == "running" || j.State == "waiting") {
			return *j, true
		}
	}
	return remuxJob{}, false
}

// 缓存也只能在当前连接、允许访问的目录内使用。重启后先按原片重新验证，再复用磁盘缓存。
func (a *lb) activeRemux(req *http.Request) (remuxJob, bool) {
	id := req.PathValue("id")
	if !validRemuxID(id) {
		return remuxJob{}, false
	}
	j, ok := a.rx.get(id)
	return j, ok && j.valid != nil && j.valid()
}

func (r *remuxer) watchLive(ctx context.Context, j *remuxJob, manifest, tmp string) {
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !j.valid() {
				j.cancel()
				return
			}
			r.refreshLive(j, manifest, tmp, false)
		}
	}
}

// 重新生成清单。只取时长和连续的字节区间，不把磁盘路径、标签或外来网址发给播放器。
func liveManifest(b []byte, limit int64, done bool) (string, int64, float64, []livePoint) {
	var points []livePoint
	var body strings.Builder
	var total, seconds float64
	var pos int64
	target := 1
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-TARGETDURATION:"):
			n, _ := strconv.Atoi(strings.TrimPrefix(line, "#EXT-X-TARGETDURATION:"))
			target = max(1, n)
		case strings.HasPrefix(line, "#EXTINF:"):
			v, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			seconds, _ = strconv.ParseFloat(v, 64)
		case strings.HasPrefix(line, "#EXT-X-MAP:") || strings.HasPrefix(line, "#EXT-X-BYTERANGE:"):
			isMap := strings.HasPrefix(line, "#EXT-X-MAP:")
			spec := strings.TrimPrefix(line, "#EXT-X-BYTERANGE:")
			if isMap {
				_, spec, _ = strings.Cut(line, "BYTERANGE=\"")
				spec, _, _ = strings.Cut(spec, "\"")
			}
			size, off, _ := strings.Cut(spec, "@")
			n, e := strconv.ParseInt(size, 10, 64)
			start, f := strconv.ParseInt(off, 10, 64)
			if e != nil || f != nil || start != pos || n <= 0 || n > limit-pos || isMap != (pos == 0) {
				return "", 0, 0, nil
			}
			if isMap {
				fmt.Fprintf(&body, "#EXT-X-MAP:URI=\"chunks.mp4\",BYTERANGE=\"%d@0\"\n", n)
			} else {
				if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
					return "", 0, 0, nil
				}
				fmt.Fprintf(&body, "#EXTINF:%.6f,\n#EXT-X-BYTERANGE:%d@%d\nchunks.mp4\n", seconds, n, pos)
				points = append(points, livePoint{total, pos})
				total += seconds
				seconds = 0
			}
			pos += n
		}
	}
	if total == 0 {
		return "", 0, 0, nil
	}
	if done {
		body.WriteString("#EXT-X-ENDLIST\n")
	}
	return fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-START:TIME-OFFSET=0\n%s", target, body.String()), pos, total, points
}

func (r *remuxer) refreshLive(j *remuxJob, manifest, tmp string, done bool) {
	r.mu.Lock()
	locating := j.locating
	r.mu.Unlock()
	if locating {
		return
	}
	st, err := os.Stat(manifest)
	j.live.mu.RLock()
	updated := j.live.updated
	j.live.mu.RUnlock()
	if err != nil || st.Size() > 8<<20 || !done && st.Size() == updated {
		return
	}
	b, err := os.ReadFile(manifest)
	if err != nil {
		return
	}
	file, err := os.Stat(tmp)
	if err != nil {
		return
	}
	text, size, duration, points := liveManifest(b, file.Size(), done)
	if size == 0 {
		return
	}
	j.live.mu.Lock()
	j.live.points = points
	j.live.manifest, j.live.size, j.live.updated = text, size, st.Size()
	j.live.mu.Unlock()
	r.update(j, func(j *remuxJob) {
		j.Ready = duration
		if j.Duration > j.Start {
			j.Progress = max(j.Progress, min(0.99, duration/(j.Duration-j.Start)))
		}
	})
}

func (a *lb) liveJob(w http.ResponseWriter, req *http.Request) (remuxJob, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	j, ok := a.activeRemux(req)
	if !ok || j.Ready <= 0 || j.State == "failed" {
		http.NotFound(w, req)
		return remuxJob{}, false
	}
	return j, true
}

func (a *lb) livePlaylist(w http.ResponseWriter, req *http.Request) {
	j, ok := a.liveJob(w, req)
	if !ok {
		return
	}
	j.live.mu.RLock()
	text := j.live.manifest
	j.live.mu.RUnlock()
	if text == "" {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	io.WriteString(w, text)
}

// 分块读取后立即关闭文件，慢网客户端不能阻挡 Windows 下的临时文件改名。
type liveReader struct {
	job  remuxJob
	path string
}

func (l liveReader) ReadAt(b []byte, off int64) (int, error) {
	if !l.job.valid() {
		return 0, io.EOF
	}
	l.job.live.mu.RLock()
	defer l.job.live.mu.RUnlock()
	if l.job.live.expired {
		return 0, io.EOF
	}
	f, err := os.Open(l.path + ".part")
	if err != nil {
		f, err = os.Open(l.path)
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return f.ReadAt(b, off)
}

func (a *lb) liveChunks(w http.ResponseWriter, req *http.Request) {
	j, ok := a.liveJob(w, req)
	if !ok {
		return
	}
	j.live.mu.RLock()
	n, expired := j.live.size, j.live.expired
	j.live.mu.RUnlock()
	if expired {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, req, "", time.Time{}, io.NewSectionReader(liveReader{j, a.rx.path(&j)}, 0, n))
}

// 按本次转换内的相对时间定位。客户端不能指定文件或字节范围。
// 先发初始化段，再从已落盘的关键帧继续，片段内的时间戳不变，字幕和续播仍共用原时间轴。
func (l *liveIndex) seek(at float64) (header, offset int64) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	i := sort.Search(len(l.points), func(i int) bool { return l.points[i].at > at })
	if i <= 1 {
		return 0, 0
	}
	return l.points[0].offset, l.points[i-1].offset
}

// 没有原生 HLS 的设备用此入口。转换中不给暂时的文件长度，避免浏览器在第一个分片结束时停止。
func (a *lb) liveVideo(w http.ResponseWriter, req *http.Request) {
	j, ok := a.liveJob(w, req)
	if !ok {
		return
	}
	at := 0.0
	if q := req.URL.Query(); q.Has("at") {
		var err error
		at, err = strconv.ParseFloat(q.Get("at"), 64)
		if err != nil || !(at >= 0 && at < j.Ready) {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
	}
	if j.State == "done" {
		a.remuxFile(w, req)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("X-Accel-Buffering", "no")
	if req.Method == "HEAD" {
		return
	}
	out := http.NewResponseController(w)
	reader := liveReader{j, a.rx.path(&j)}
	header, sent := j.live.seek(at)
	buf := make([]byte, 128<<10)
	if header > 0 {
		if n, err := io.CopyBuffer(w, io.NewSectionReader(reader, 0, header), buf); err != nil || n != header {
			return
		}
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		now, ok := a.activeRemux(req)
		if !ok || now.live != j.live || now.State == "failed" {
			return
		}
		j.live.mu.RLock()
		n := j.live.size
		j.live.mu.RUnlock()
		if n > sent {
			count, err := io.CopyBuffer(w, io.NewSectionReader(reader, sent, n-sent), buf)
			if err != nil || count != n-sent {
				return
			}
			sent = n
			if err := out.Flush(); err != nil && err != http.ErrNotSupported {
				return
			}
		}
		if now.State == "done" {
			return
		}
		select {
		case <-req.Context().Done():
			return
		case <-ticker.C:
		}
	}
}
