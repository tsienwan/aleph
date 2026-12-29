package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 浏览器放不了的视频（mkv 里的 AC3/DTS 音轨、avi、wmv 这类）由 ffmpeg 转成 mp4 再放。
// 设备支持的编码优先只换封装，不兼容或手动强制转换时输出 H.264 和 AAC。
// 先发布能播放的完整片段，转好的文件存在数据目录的 remux 文件夹里，
// 总大小超过上限时先删最久没用过的。换封装和重编码共用总并发上限，重编码另受 CPU 限制。
//
// ffmpeg 读源文件时访问的是 Aleph 在 127.0.0.1 上临时开的一个地址（每次转换一个随机票据，转完就作废），
// 由 Aleph 带着令牌去 Lumibox 取，所以令牌不会出现在 ffmpeg 的命令行里，ffmpeg 也能按需跳着读。

// RemuxOptions 是视频转换的设置。
type RemuxOptions struct {
	Dir      string // 转好的文件放在哪
	MaxBytes int64  // 闲置时保留的转换缓存总量，不限制原片大小
}

type remuxJob struct {
	ID        string  `json:"id"`
	State     string  `json:"state"`           // waiting、running、done、failed
	Start     float64 `json:"start"`           // 第一帧对应的原片时间，复制画面时可能早于请求位置
	Ready     float64 `json:"ready,omitempty"` // 已完成的连续分片时长（秒）
	Duration  float64 `json:"duration,omitempty"`
	Progress  float64 `json:"progress"`
	Mode      string  `json:"mode,omitempty"` // copy：只换封装；encode：重新编码视频
	Error     string  `json:"error,omitempty"`
	ErrorCode string  `json:"error_code,omitempty"`
	videoSource
	requested   float64 // 请求起点不随关键帧修正改变，也决定是否为整片缓存
	interactive bool
	locating    bool // 首个关键帧时间确定后才发布分片
	policy      string
	live        *liveIndex
	valid       func() bool
	ctx         context.Context
	finished    chan struct{} // 同一输出路径的新任务要等旧进程清完临时文件
	viewers     int
	lastSeen    time.Time
	readers     int         // 正在读取成片的请求，包括离线保存
	handoff     *time.Timer // 离线客户端从轮询完成到读取文件之间的保护期
	trim        bool        // 清理时仍在使用，最后一次释放后复查
	removed     bool        // 片源已删除，等已启动的进程退出后收尾。
	keep        bool
	cancel      context.CancelFunc
	failedAt    time.Time // 失败的任务留一阵给页面看原因，过了 failedKeep 就从表里去掉
}

// failedKeep 是失败的转换任务在内存里留多久。
const failedKeep = time.Hour

type remuxer struct {
	o       RemuxOptions
	ffmpeg  string
	ffprobe string

	probes         ttlCache
	probing        map[string]*pendingProbe
	probeSlot      chan struct{}
	viewers        streamControl
	cacheGiB       atomic.Int64 // 当前实例手动设置的缓存额度，零表示使用启动参数
	cacheMu        sync.RWMutex // 清理期间不重新认领即将删除的文件，不影响正在运行的任务
	mu             sync.Mutex
	jobs           map[string]*remuxJob
	tickets        map[string]remuxSource
	slot           chan struct{}
	encodeSlot     chan struct{}
	indexSlot      chan struct{}
	availableBytes func(string) (int64, bool)
	inURL          string // 给 ffmpeg 读源文件用的本机地址

	subJobs    map[string]*subExtract // 正在取（或取失败了）的内嵌字幕，按转换编号
	subSlot    chan struct{}
	subWindows chan struct{} // 交互式字幕片段和整片提取分别限流

	frameJobs map[string]chan struct{} // 正在截的封面，按编号；截完关上
	frameSlot chan struct{}
}

type remuxSource struct {
	issue  *atomic.Pointer[videoError] // 仅记录源端失败类型，绝不传递上游正文
	life   context.Context             // 撤销票据时一并取消正在读取的请求
	c      *lumibox.Client
	file   string
	read   *atomic.Int64  // 不为空时记下 ffmpeg 一共读了多少字节，按它算“读完整个文件”的进度
	window *subReadBudget // 仅短字幕请求使用，所有跳读共用一个上限
}

func newRemuxer(o RemuxOptions) *remuxer {
	return newRemuxerWithCache(o, 0)
}

func newRemuxerWithCache(o RemuxOptions, gib int) *remuxer {
	r := &remuxer{o: o, probing: make(map[string]*pendingProbe), probeSlot: make(chan struct{}, 2), jobs: map[string]*remuxJob{}, tickets: map[string]remuxSource{},
		slot: make(chan struct{}, maxConversions), encodeSlot: make(chan struct{}, encoderCount(runtime.GOMAXPROCS(0))),
		indexSlot: make(chan struct{}, 1), availableBytes: freeSpace,
		subJobs: map[string]*subExtract{}, subSlot: make(chan struct{}, 1), subWindows: make(chan struct{}, 2),
		frameJobs: map[string]chan struct{}{}, frameSlot: make(chan struct{}, 2)}
	// 第一次回收也按用户保留额度，避免重启时先按较小的默认值误删缓存。
	if gib > 0 && gib <= maxCacheGiB && o.MaxBytes > 0 {
		r.cacheGiB.Store(int64(gib))
	}
	if o.Dir == "" {
		return r
	}
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		return r
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		log.Printf("视频转换不可用：%v", err)
		return r
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Printf("视频转换不可用：%v", err)
		return r
	}
	r.ffmpeg, r.ffprobe = ff, fp
	r.inURL = "http://" + ln.Addr().String() + "/in/"
	go (&http.Server{Handler: http.HandlerFunc(r.serveSource), ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
	// 片段起点和授权随内存里的任务一起失效。重启时只保留能按原片重新验证的完整缓存。
	for _, pattern := range []string{"*.part", "*.m3u8.part.tmp", "*.clip.mp4"} {
		names, _ := filepath.Glob(filepath.Join(o.Dir, pattern))
		for _, n := range names {
			os.Remove(n)
		}
	}
	// 调低额度后不用等用户播放下一部才清理旧缓存。
	r.evict(0)
	return r
}

func (r *remuxer) available() bool { return r.ffmpeg != "" }

// serveSource 把 Lumibox 里的源文件交给 ffmpeg，只认当前有效的票据。
func (r *remuxer) serveSource(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	src, ok := r.tickets[strings.TrimPrefix(req.URL.Path, "/in/")]
	r.mu.Unlock()
	if !ok || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
		http.NotFound(w, req)
		return
	}
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	stop := context.AfterFunc(src.life, cancel)
	defer stop()
	if src.window != nil && !src.window.allow() {
		http.Error(w, "读取超限", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	rng := req.Header.Get("Range")
	res, err := src.c.Download(ctx, src.file, rng, "")
	if err != nil {
		if src.issue != nil && ctx.Err() == nil {
			src.issue.Store(sourceIssue(err))
		}
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusRequestedRangeNotSatisfiable {
			http.Error(w, "超出范围", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		http.Error(w, "取不到源文件", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if src.window != nil && !subRangeMatches(rng, res) {
		src.window.stop()
		http.Error(w, "无法分段", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Accept-Ranges", "bytes")
	for _, k := range []string{"Content-Length", "Content-Range"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	if req.Method == http.MethodGet {
		var out io.Writer = w
		if src.read != nil {
			out = countWriter{w, src.read}
		}
		var body io.Reader = res.Body
		if src.window != nil {
			body = subBudgetReader{res.Body, src.window}
		}
		if _, err := io.Copy(out, body); src.issue != nil && errors.Is(err, io.ErrUnexpectedEOF) && ctx.Err() == nil {
			src.issue.Store(videoRead)
		}
	}
}

// countWriter 边写边记字节数（ffmpeg 一个请求就读整个文件，要在读的过程中看到进度）。
type countWriter struct {
	w io.Writer
	n *atomic.Int64
}

func (c countWriter) Write(p []byte) (int, error) {
	k, err := c.w.Write(p)
	c.n.Add(int64(k))
	return k, err
}

func (r *remuxer) ticket(src remuxSource) (string, func()) {
	b := make([]byte, 24)
	rand.Read(b)
	id := hex.EncodeToString(b)
	life, cancel := context.WithCancel(context.Background())
	src.life = life
	r.mu.Lock()
	r.tickets[id] = src
	r.mu.Unlock()
	return r.inURL + id, func() {
		r.mu.Lock()
		delete(r.tickets, id)
		r.mu.Unlock()
		cancel()
	}
}

func (r *remuxer) path(j *remuxJob) string {
	if j.requested > 0 {
		return filepath.Join(r.o.Dir, j.ID+".clip.mp4")
	}
	return filepath.Join(r.o.Dir, j.ID+".mp4")
}

// validRemuxID 判断编号是不是 start 生成的样子（32 位小写十六进制）。编号来自地址，碰磁盘之前先核对。
func validRemuxID(id string) bool {
	return len(id) == 32 && strings.Trim(id, "0123456789abcdef") == ""
}

// 给 ffmpeg 和 ffprobe 的输入限定：只能经 Aleph 在本机开的 http 地址读（不能读本机文件，也不能被播放列表带去别处），
// 也只用认识的视频封装格式来解析，免得一个伪装成视频的播放列表（hls、concat 这类）让 ffmpeg 去访问别的地址。
// 格式名是 ffmpeg 的解复用器名：mov 管 mp4、m4v、mov；matroska 管 mkv、webm；asf 管 wmv。
// 探测、截帧、读字幕和转码可能同时进行，避免每个解码器都按宿主机核数开线程。
var ffInputLimits = []string{"-protocol_whitelist", "http,tcp", "-format_whitelist", "mov,matroska,avi,mpegts,flv,asf", "-threads", "1"}

// 起点必须在已转换的范围内，或恰好等同于本次请求。离线及从头播放不会命中片段缓存。
func (j *remuxJob) covers(src videoSource, policy string, start float64, exact bool) bool {
	if j.removed || j.key != src.key || j.library != src.library || j.policy != policy ||
		j.Start > start || start == 0 && j.requested != 0 {
		return false
	}
	if j.State == "done" {
		return true
	}
	// 渐进式播放器无法在未完成的响应内定位，回退时只接同起点的任务。
	return j.State != "failed" && j.ctx.Err() == nil && (j.requested == start || !exact && j.Start+j.Ready >= start)
}

// 缓存可能在服务运行期间被清理。完整文件和片段都要复查，不能仅凭内存中的
// done 让播放页访问已经失效的 /file。调用方持有 r.mu。
func (r *remuxer) reusableLocked(j *remuxJob) bool {
	if j.State != "done" {
		return true
	}
	if st, err := os.Lstat(r.path(j)); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		return true
	}
	if r.jobs[j.ID] == j {
		r.forgetLocked(j)
	}
	return false
}

func (r *remuxer) forgetLocked(j *remuxJob) {
	if j.handoff != nil {
		j.handoff.Stop()
		j.handoff = nil
	}
	if j.live != nil {
		j.live.mu.Lock()
		j.live.expireLocked()
		os.Remove(r.path(j) + ".part")
		j.live.mu.Unlock()
	}
	delete(r.jobs, j.ID)
}

// 自动转换与强制重编码使用不同缓存。连接、片源版本和授权入口都进编号。
func (r *remuxer) start(src videoSource, policy string, start float64, exact bool, valid func() bool, viewer context.Context, release func()) (remuxJob, bool) {
	id := jobID(src.key + "\x00" + src.library + "\x00" + policy)
	r.cacheMu.RLock()
	defer r.cacheMu.RUnlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if viewer != nil && viewer.Err() != nil {
		return remuxJob{}, false
	}
	// 完整文件优先，再找能从当前位置播放的片段。重启后的完整缓存先按当前授权恢复。
	j := r.jobs[id]
	if j == nil {
		j = &remuxJob{ID: id, State: "done", Progress: 1, videoSource: src, policy: policy, valid: valid, live: &liveIndex{}}
	}
	if j.covers(src, policy, start, exact) && r.reusableLocked(j) {
		r.jobs[id] = j
	} else {
		j = nil
	}
	pending := 0
	for k, other := range r.jobs {
		if other.State == "failed" && time.Since(other.failedAt) > failedKeep {
			delete(r.jobs, k)
		}
		if other.State == "waiting" || other.State == "running" {
			pending++
		}
		if (j == nil || j.State != "done" && other.State == "done") && other.covers(src, policy, start, exact) && r.reusableLocked(other) {
			j = other
		}
	}
	// 上个观看者刚离开时，旧进程可能还在退出。不能接到已取消的任务上。
	if j == nil {
		if pending >= 16 {
			return remuxJob{}, false
		}
		if start > 0 {
			// 片段独立编号。取消后到达的旧请求读不到新任务。
			id = jobID(id + "\x00" + rand.Text())
		}
		j = &remuxJob{ID: id, State: "waiting", videoSource: src, policy: policy, requested: start, Start: start, interactive: viewer != nil, valid: valid, live: &liveIndex{}}
		j.ctx, j.cancel = context.WithCancel(context.Background())
		j.finished = make(chan struct{})
		previous := r.jobs[id]
		go func() {
			defer close(j.finished)
			if previous != nil && previous.finished != nil {
				<-previous.finished
			}
			r.run(j.ctx, j)
			r.finishRemoved(j)
		}()
		r.jobs[id] = j
	}
	if j.State == "done" {
		now := time.Now()
		os.Chtimes(r.path(j), now, now)
	}
	if viewer != nil {
		r.watchViewerLocked(j, viewer, release)
	} else if j.State == "done" {
		r.handoffLocked(j)
	} else {
		j.keep = true // 离线保存要等到整部转好。
	}
	return *j, true
}

func (r *remuxer) get(id string) (remuxJob, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok || j.removed {
		return remuxJob{}, false
	}
	return *j, true
}

func (r *remuxer) update(j *remuxJob, fn func(*remuxJob)) {
	r.mu.Lock()
	fn(j)
	r.mu.Unlock()
}

// remuxArgs 供完整文件转换使用。在线播放则让同一次编码按关键帧写分片。
func remuxArgs(p probeInfo, in, out string) ([]string, string, error) {
	return videoArgs(p, in, out, "", "auto")
}

func videoArgs(p probeInfo, in, out, manifest, policy string) (args []string, mode string, err error) {
	v, _ := p.tracks()
	a, audioIndex := p.audioTrack()
	if v.Codec == "" && policy != "force" {
		return nil, "", videoNoTrack
	}
	args = append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-filter_threads", "1"}, ffInputLimits...)
	args = append(args, "-rw_timeout", "60000000", "-i", in, "-map", "0:V:0", "-map", fmt.Sprintf("0:a:%d?", audioIndex), "-sn", "-dn", "-map_metadata", "-1")
	codecs := strings.Split(strings.TrimPrefix(policy, "allow:"), ",")
	allowed := policy == "auto" || slices.Contains(codecs, v.Codec)
	compatible := v.PixFmt == "yuv420p" || v.PixFmt == "yuvj420p" || v.PixFmt == ""
	// 能解 HEVC Main 并不表示也支持 10 位。离线保存和未上报新能力的设备仍走兼容编码。
	if v.Codec == "hevc" && (v.PixFmt == "yuv420p10le" || v.Profile == "Main 10") {
		allowed = slices.Contains(codecs, "hevc10")
		compatible = v.PixFmt == "yuv420p10le" && (v.Profile == "Main 10" || v.Profile == "")
	}
	mode = "copy"
	switch {
	case allowed && compatible && (v.Codec == "h264" || v.Codec == "vp9" || v.Codec == "av1"):
		args = append(args, "-c:v", "copy")
	case allowed && compatible && v.Codec == "hevc":
		args = append(args, "-c:v", "copy", "-tag:v", "hvc1")
	default:
		mode = "encode"
		threads := min(2, max(1, runtime.GOMAXPROCS(0)/2))
		args = append(args, "-c:v", "libx264", "-threads:v", strconv.Itoa(threads), "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p", "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2", "-force_key_frames", "expr:gte(t,n_forced*2)")
	}
	if policy != "force" && (a.Codec == "" || a.Codec == "aac" && a.Channels <= 2) {
		args = append(args, "-c:a", "copy")
		if a.Codec == "aac" {
			// TS 的 AAC 帧带 ADTS 头，分片 MP4 需要单独的解码配置。
			args = append(args, "-bsf:a", "aac_adtstoasc")
		}
	} else {
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k", "-threads:a", "1")
	}
	args = append(args, "-progress", "pipe:1", "-nostats")
	if manifest == "" {
		args = append(args, "-movflags", "+faststart", "-f", "mp4", out)
	} else {
		args = append(args, "-f", "hls", "-hls_segment_type", "fmp4", "-hls_time", "2", "-hls_playlist_type", "event", "-hls_flags", "single_file", "-hls_segment_filename", out, manifest)
	}
	return args, mode, nil
}

func (r *remuxer) run(ctx context.Context, j *remuxJob) {
	defer j.cancel()
	fail := func(issue *videoError) {
		r.update(j, func(j *remuxJob) {
			j.State, j.Error, j.ErrorCode, j.failedAt = "failed", issue.message, issue.code, time.Now()
			j.live.mu.Lock()
			j.live.expireLocked()
			j.live.mu.Unlock()
			// 频繁拖动时无需在内存里保留所有已经主动取消的片段和播放清单。
			if !j.removed && issue == videoStopped && j.viewers == 0 && !j.keep && r.jobs[j.ID] == j {
				delete(r.jobs, j.ID)
			}
		})
	}
	if ctx.Err() != nil || !j.valid() {
		fail(videoStopped)
		return
	}
	p, err := r.inspect(ctx, j.c, j.file, j.key)
	policy := j.policy
	var fallback *videoError
	if err != nil {
		// 探测器读不到片头、读取中断或超时时，让 FFmpeg 在原有输入限制下直接解码一次。
		// 不猜编码、不复制未知轨道，也不绕过拒绝访问、文件不存在或排队失败。
		if err != videoProbeFailed && err != videoSlow && err != videoRead {
			fail(videoIssue(err))
			return
		}
		fallback = videoIssue(err)
		p, policy = probeInfo{}, "force"
	} else if v, _ := p.tracks(); v.Codec == "" {
		fail(videoNoTrack)
		return
	}
	if ctx.Err() != nil || !j.valid() {
		fail(videoStopped)
		return
	}
	var issue atomic.Pointer[videoError]
	in, done := r.ticket(remuxSource{c: j.c, file: j.file, issue: &issue})
	defer done()
	dur := p.duration()
	if j.requested > 0 && dur > 0 && j.requested >= dur {
		fail(videoRange)
		return
	}
	tmp := r.path(j) + ".part"
	manifest := r.path(j) + ".m3u8.part"
	defer os.Remove(manifest)
	defer os.Remove(manifest + ".tmp")
	args, mode, err := videoArgs(p, in, tmp, manifest, policy)
	if err != nil {
		fail(videoIssue(err))
		return
	}
	release, ok := r.acquireConversion(ctx, mode)
	if !ok {
		fail(videoStopped)
		return
	}
	defer release()
	if ctx.Err() != nil || !j.valid() {
		fail(videoStopped)
		return
	}
	if !r.hasWorkingSpace() {
		fail(videoSpace)
		return
	}
	locating := j.requested > 0 && mode == "copy"
	args = playbackArgs(args, j.requested, mode)
	if j.interactive {
		// 尤其是只转声音时，避免过快地预读网盘挤占其他页面的请求。
		args = slices.Insert(args, slices.Index(args, "-i"), "-readrate", "3")
	}
	r.update(j, func(j *remuxJob) {
		j.State = "running"
		j.Mode, j.Duration, j.locating = mode, dur, locating
	})
	// 仅转换整片时才顺手取字幕，避免把片段里的局部时间轴写进全片字幕缓存。
	var subs []int
	n := 0
	for _, s := range p.Streams {
		if j.requested == 0 && s.Type == "subtitle" {
			if textSubCodec[s.Codec] {
				subs = append(subs, n)
			}
			n++
		}
	}
	subID := jobID(j.key)
	// 同一片源按不同设备策略同时转换时，字幕也要有各自的临时文件。
	subTemp := "." + j.ID + ".r.part"
	args = append(args, r.subArgs(subID, subs, subTemp)...)
	remaining := max(0, dur-j.requested)
	limit := remuxDeadline(mode, remaining)
	runCtx, stop := context.WithTimeout(ctx, limit)
	watch := make(chan bool, 1)
	go func() {
		space := r.watchLive(runCtx, j, manifest, tmp)
		if !space {
			stop()
		}
		watch <- space
	}()
	var stamp frameStamp
	err = runFFmpegOutput(runCtx, r.ffmpeg, args, func(line string) {
		if locating {
			if start, ok := stamp.origin(line, j.requested); ok {
				r.update(j, func(j *remuxJob) { j.Start, j.locating = start, false })
				locating = false
			} else if strings.HasPrefix(line, "0,") {
				stop() // 第一个且唯一的时间戳无效，尽快走兼容回退
			}
			return
		}
		if j.requested == 0 || mode != "copy" {
			reportFFmpegProgress(line, remaining, func(f float64) { r.update(j, func(j *remuxJob) { j.Progress = f }) })
		}
	})
	timedOut := runCtx.Err() == context.DeadlineExceeded
	stop()
	space := <-watch
	if locating && err == nil {
		err = videoConvert // 无法确定时间轴时交给播放器重试兼容编码
	}
	reason := videoConvert
	if ctx.Err() != nil || !j.valid() {
		reason, err = videoStopped, context.Canceled
	} else if !space {
		reason, err = videoSpace, videoSpace
	} else if timedOut {
		reason, err = videoLimit, context.DeadlineExceeded
	} else if cause := issue.Load(); cause != nil {
		reason = cause
		// 远端内容提前结束时 FFmpeg 仍可能正常退出，不能把半部视频写入完成缓存。
		// 探索文件末端的范围请求可能正常返回 416，让 FFmpeg 自己判断。
		if cause != videoRange {
			err = cause
		}
	} else if fallback != nil {
		reason = fallback
	}
	if r.finishSubs(subID, subs, subTemp, err == nil) == nil && len(subs) != 0 && err == nil {
		r.recordOwner(subID, j.connection, j.file)
	} // 字幕没取成不影响视频
	if err != nil {
		os.Remove(tmp)
		fail(reason)
		return
	}
	r.refreshLive(j, manifest, tmp, true)
	if err := r.finalize(ctx, j, tmp); err != nil {
		os.Remove(tmp)
		fail(videoSave)
		return
	}
	r.update(j, func(j *remuxJob) {
		if j.removed {
			return
		}
		if j.requested == 0 {
			r.recordOwner(j.ID, j.connection, j.file)
		}
		j.State, j.Progress, j.lastSeen = "done", 1, time.Now()
		if j.keep {
			r.handoffLocked(j)
		}
	})
	r.evict(0)
}

// 分片 MP4 没有全片索引，拖到片尾会让浏览器逐段发 Range。长片在本地流复制一次
// 写出普通 MP4，保留快速定位所需的索引。失败时仍可使用原分片，不再读取网盘或重编码。
func (r *remuxer) finalize(ctx context.Context, j *remuxJob, tmp string) error {
	dst := r.path(j)
	j.live.mu.RLock()
	// 原生 HLS 仍会按原清单分段取片，直接保留分片文件，避免同时占两份空间。
	long := !j.live.playlist && strings.Count(j.live.manifest, "#EXTINF:") > 12
	j.live.mu.RUnlock()
	if long && r.canIndex(tmp) {
		defer func() { <-r.indexSlot }()
		indexed := dst + ".seek.part"
		defer os.Remove(indexed)
		work, stop := context.WithTimeout(ctx, 30*time.Minute)
		defer stop()
		cmd := exec.CommandContext(work, r.ffmpeg, "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file",
			"-f", "mov", "-i", tmp, "-map", "0:v:0", "-map", "0:a:0?", "-c", "copy", "-f", "mp4", indexed)
		if cmd.Run() == nil && ctx.Err() == nil && j.valid() && os.Rename(indexed, dst) == nil {
			r.releaseFragmentsLater(j, tmp)
			return nil
		}
	}
	if ctx.Err() != nil || !j.valid() {
		return context.Canceled
	}
	j.live.mu.Lock()
	defer j.live.mu.Unlock()
	return os.Rename(tmp, dst)
}

// 成片使用了新的字节偏移，旧连接必须读完原分片。换源、退出后也要回收临时副本。
func (r *remuxer) releaseFragmentsLater(j *remuxJob, tmp string) {
	time.AfterFunc(30*time.Second, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.jobs[j.ID] != j {
			return
		}
		j.live.mu.Lock()
		defer j.live.mu.Unlock()
		if j.live.streams > 0 || j.live.playlist && j.viewers > 0 {
			r.releaseFragmentsLater(j, tmp)
			return
		}
		j.live.expireLocked()
		os.Remove(tmp)
	})
}

// remuxDeadline 是一次转换最多能跑多久，免得卡住的 ffmpeg 一直占着 CPU 和转换的位置。
// 只换封装时时间主要花在从网盘读文件上，给 6 小时；重新编码按片长的 3 倍算，至少 2 小时、最多 12 小时。
func remuxDeadline(mode string, dur float64) time.Duration {
	if mode != "encode" {
		return 6 * time.Hour
	}
	d := time.Duration(dur*3) * time.Second
	return min(max(d, 2*time.Hour), 12*time.Hour).Round(time.Hour)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// ---------- 接口 ----------

// 交互播放按登录会话和播放编号独立释放，最后一个观看者离开后让出转换位置。
func (a *lb) remuxStart(w http.ResponseWriter, r *http.Request) {
	in, src, ok := a.readVideo(w, r)
	if !ok {
		return
	}
	policy, ok := in.policy()
	if !ok {
		writeErr(w, 400, "bad_request", "视频编码参数不正确。")
		return
	}
	var viewer context.Context
	var release func()
	if in.Play != "" {
		key, ok := streamIdentity(w, r, []string{in.Play})
		if !ok {
			return
		}
		var status int
		viewer, release, status = a.rx.viewers.begin(context.Background(), key)
		if status != 0 {
			writeErr(w, status, "not_found", "播放已停止或繁忙。")
			return
		}
		if _, ok := a.o.Store.CheckSession(key.session, time.Now().Unix()); !ok {
			release()
			writeErr(w, 401, "unauthorized", "请先登录。")
			return
		}
	}
	valid := func() bool { return src.allowed(a.o.Store.Lumibox()) }
	view, ok := a.rx.start(src, policy, in.Start, in.Exact, valid, viewer, release)
	if !ok {
		if release != nil {
			defer release()
		}
		if viewer != nil && viewer.Err() != nil {
			writeErr(w, http.StatusGone, "not_found", "播放已停止。")
			return
		}
		writeErr(w, 429, "lumibox_busy", "转换排队中，请稍后再试。")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *lb) remuxStop(w http.ResponseWriter, r *http.Request) {
	key, ok := streamIdentity(w, r, r.URL.Query()["play"])
	if !ok {
		return
	}
	a.rx.viewers.stop(key)
	w.WriteHeader(http.StatusNoContent)
}

// sourceKey 找出一集视频在 Lumibox 里的路径，以及转换结果（转好的 mp4、取出的字幕）认哪个 key。
// 源文件的大小和修改时间进 key：Lumibox 里的文件换了，就重新转。
func (a *lb) sourceKey(ctx context.Context, t target, part string) (full, key string, err error) {
	full, _, err = a.resolve(ctx, t, part)
	if err != nil {
		return "", "", err
	}
	var size, mtime int64
	if part == "" {
		size, mtime = t.e.Size, t.e.Mtime
	} else if around, err := a.list(ctx, t.c, path.Dir(full)); err == nil {
		// 一集可能在文件夹里面，也可能是并进系列、和文件夹并排放着的（见 series.go）
		for _, e := range around {
			if e.Name == path.Base(full) {
				size, mtime = e.Size, e.Mtime
			}
		}
	}
	cfg := a.o.Store.Lumibox()
	if !t.c.Matches(cfg.URL, cfg.Token) || !inDriveScope(cfg, full) {
		return "", "", errNotFound
	}
	return full, videoKey(cfg.Connection, full, size, mtime), nil
}

// jobID 是一个 key 对应的转换编号（32 位小写十六进制），也是转换目录里的文件名。
func jobID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

func (a *lb) remuxStatus(w http.ResponseWriter, r *http.Request) {
	j, ok := a.activeRemux(r)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个转换。")
		return
	}
	a.rx.touch(j)
	writeJSON(w, http.StatusOK, j)
}

// remuxFile 发转好的 mp4，支持拖动。
func (a *lb) remuxFile(w http.ResponseWriter, r *http.Request) {
	j, ok := a.activeRemux(r)
	if !ok || j.State != "done" {
		http.NotFound(w, r)
		return
	}
	done, ok := a.rx.beginRead(j)
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer done()
	f, err := os.Open(a.rx.path(&j))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
