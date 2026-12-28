package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 浏览器放不了的视频（mkv 里的 AC3/DTS 音轨、avi、wmv 这类）由 ffmpeg 转成 mp4 再放。
// 视频编码是 H.264、HEVC、VP9、AV1 的只换封装（很快，不重新编码），音轨不是 AAC/MP3 的转成 AAC；
// 别的视频编码要重新编码成 H.264，比较费 CPU。转好的文件存在数据目录的 remux 文件夹里，
// 总大小超过上限时先删最久没用过的。同一时间只转一个。
//
// ffmpeg 读源文件时访问的是 Aleph 在 127.0.0.1 上临时开的一个地址（每次转换一个随机票据，转完就作废），
// 由 Aleph 带着令牌去 Lumibox 取，所以令牌不会出现在 ffmpeg 的命令行里，ffmpeg 也能按需跳着读。

// RemuxOptions 是视频转换的设置。
type RemuxOptions struct {
	Dir      string // 转好的文件放在哪
	MaxBytes int64  // 转好的文件最多占多少空间
}

type remuxJob struct {
	ID       string  `json:"id"`
	State    string  `json:"state"` // waiting、running、done、failed
	Progress float64 `json:"progress"`
	Mode     string  `json:"mode,omitempty"` // copy：只换封装；encode：重新编码视频
	Error    string  `json:"error,omitempty"`
	c        *lumibox.Client
	file     string
	cancel   context.CancelFunc
	failedAt time.Time // 失败的任务留一阵给页面看原因，过了 failedKeep 就从表里去掉
}

// failedKeep 是失败的转换任务在内存里留多久。
const failedKeep = time.Hour

type remuxer struct {
	o       RemuxOptions
	ffmpeg  string
	ffprobe string

	mu      sync.Mutex
	jobs    map[string]*remuxJob
	tickets map[string]remuxSource
	slot    chan struct{}
	inURL   string // 给 ffmpeg 读源文件用的本机地址

	subJobs map[string]*subExtract // 正在取（或取失败了）的内嵌字幕，按转换编号
	subSlot chan struct{}

	frameJobs map[string]chan struct{} // 正在截的封面，按编号；截完关上
	frameSlot chan struct{}
}

type remuxSource struct {
	life context.Context // 撤销票据时一并取消正在读取的请求
	c    *lumibox.Client
	file string
	read *atomic.Int64 // 不为空时记下 ffmpeg 一共读了多少字节，按它算“读完整个文件”的进度
}

func newRemuxer(o RemuxOptions) *remuxer {
	r := &remuxer{o: o, jobs: map[string]*remuxJob{}, tickets: map[string]remuxSource{}, slot: make(chan struct{}, 1),
		subJobs: map[string]*subExtract{}, subSlot: make(chan struct{}, 1),
		frameJobs: map[string]chan struct{}{}, frameSlot: make(chan struct{}, 2)}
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
	// 上次没转完留下的临时文件
	if names, err := filepath.Glob(filepath.Join(o.Dir, "*.part")); err == nil {
		for _, n := range names {
			os.Remove(n)
		}
	}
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
	res, err := src.c.Download(ctx, src.file, req.Header.Get("Range"), "")
	if err != nil {
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusRequestedRangeNotSatisfiable {
			http.Error(w, "超出范围", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		http.Error(w, "取不到源文件", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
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
		io.Copy(out, res.Body)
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

func (r *remuxer) path(id string) string { return filepath.Join(r.o.Dir, id+".mp4") }

// validRemuxID 判断编号是不是 start 生成的样子（32 位小写十六进制）。编号来自地址，碰磁盘之前先核对。
func validRemuxID(id string) bool {
	return len(id) == 32 && strings.Trim(id, "0123456789abcdef") == ""
}

// 给 ffmpeg 和 ffprobe 的输入限定：只能经 Aleph 在本机开的 http 地址读（不能读本机文件，也不能被播放列表带去别处），
// 也只用认识的视频封装格式来解析，免得一个伪装成视频的播放列表（hls、concat 这类）让 ffmpeg 去访问别的地址。
// 格式名是 ffmpeg 的解复用器名：mov 管 mp4、m4v、mov；matroska 管 mkv、webm；asf 管 wmv。
// 探测、截帧、读字幕和转码可能同时进行，避免每个解码器都按宿主机核数开线程。
var ffInputLimits = []string{"-protocol_whitelist", "http,tcp", "-format_whitelist", "mov,matroska,avi,mpegts,flv,asf", "-threads", "1"}

// start 开始转换一个文件，或者返回已经在转、已经转好的那一个。key 决定转好的文件能不能复用：源文件变了 key 也会变。
func (r *remuxer) start(c *lumibox.Client, file, key string) *remuxJob {
	id := jobID(key)
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, j := range r.jobs { // 顺手清掉早就失败的任务，免得表一直变大
		if j.State == "failed" && time.Since(j.failedAt) > failedKeep {
			delete(r.jobs, k)
		}
	}
	if j, ok := r.jobs[id]; ok && j.State != "failed" {
		return j
	}
	j := &remuxJob{ID: id, State: "waiting", c: c, file: file}
	if _, err := os.Stat(r.path(id)); err == nil {
		j.State, j.Progress = "done", 1
		now := time.Now()
		os.Chtimes(r.path(id), now, now) // 记下最近用过，清理时最后删
		r.jobs[id] = j
		return j
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	r.jobs[id] = j
	go r.run(ctx, j)
	return j
}

func (r *remuxer) get(id string) (remuxJob, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok {
		if !validRemuxID(id) {
			return remuxJob{}, false
		}
		if _, err := os.Stat(r.path(id)); err == nil {
			return remuxJob{ID: id, State: "done", Progress: 1}, true
		}
		return remuxJob{}, false
	}
	return *j, true
}

func (r *remuxer) update(j *remuxJob, fn func(*remuxJob)) {
	r.mu.Lock()
	fn(j)
	r.mu.Unlock()
}

type probeInfo struct {
	Streams []struct {
		Type    string `json:"codec_type"`
		Codec   string `json:"codec_name"`
		PixFmt  string `json:"pix_fmt"`
		Profile string `json:"profile"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func (r *remuxer) probe(ctx context.Context, in string) (probeInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	args := append([]string{"-v", "error"}, ffInputLimits...)
	args = append(args, "-show_entries", "stream=codec_type,codec_name,pix_fmt,profile:format=duration", "-of", "json", in)
	out, err := exec.CommandContext(ctx, r.ffprobe, args...).Output()
	var p probeInfo
	if err != nil {
		return p, errors.New("ffprobe 读不出这个文件")
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return p, errors.New("ffprobe 的输出看不懂")
	}
	return p, nil
}

// remuxArgs 按源文件的编码决定 ffmpeg 的参数。
func remuxArgs(p probeInfo, in, out string) (args []string, mode string, err error) {
	var vcodec, vpix, acodec string
	for _, s := range p.Streams {
		if s.Type == "video" && vcodec == "" && s.Codec != "mjpeg" && s.Codec != "png" {
			vcodec, vpix = s.Codec, s.PixFmt
		}
		if s.Type == "audio" && acodec == "" {
			acodec = s.Codec
		}
	}
	if vcodec == "" {
		return nil, "", errors.New("这个文件里没有视频")
	}
	args = append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-filter_threads", "1"}, ffInputLimits...)
	args = append(args, "-i", in, "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn")
	mode = "copy"
	switch {
	case vcodec == "h264" && (vpix == "yuv420p" || vpix == "yuvj420p" || vpix == ""):
		args = append(args, "-c:v", "copy")
	case vcodec == "hevc":
		args = append(args, "-c:v", "copy", "-tag:v", "hvc1")
	case vcodec == "vp9" || vcodec == "av1":
		args = append(args, "-c:v", "copy")
	default:
		// 10 位的 H.264 和老格式浏览器都放不了，重新编码
		mode = "encode"
		threads := min(4, max(1, runtime.GOMAXPROCS(0)/2))
		args = append(args, "-c:v", "libx264", "-threads:v", strconv.Itoa(threads), "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p")
	}
	switch acodec {
	case "", "aac", "mp3":
		args = append(args, "-c:a", "copy")
	default:
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k")
	}
	args = append(args, "-movflags", "+faststart", "-progress", "pipe:1", "-nostats", "-f", "mp4", out)
	return args, mode, nil
}

func (r *remuxer) run(ctx context.Context, j *remuxJob) {
	fail := func(msg string) {
		r.update(j, func(j *remuxJob) { j.State, j.Error, j.failedAt = "failed", msg, time.Now() })
	}
	select {
	case r.slot <- struct{}{}:
	case <-ctx.Done():
		fail("取消了")
		return
	}
	defer func() { <-r.slot }()
	r.update(j, func(j *remuxJob) { j.State = "running" })

	in, done := r.ticket(remuxSource{c: j.c, file: j.file})
	defer done()
	p, err := r.probe(ctx, in)
	if err != nil {
		fail(err.Error())
		return
	}
	dur, _ := strconv.ParseFloat(p.Format.Duration, 64)
	tmp := r.path(j.ID) + ".part"
	args, mode, err := remuxArgs(p, in, tmp)
	if err != nil {
		fail(err.Error())
		return
	}
	r.update(j, func(j *remuxJob) { j.Mode = mode })
	// 整个文件反正要读一遍，视频里的文字字幕顺手取出来（见 embedsubs.go）
	var subs []int
	n := 0
	for _, s := range p.Streams {
		if s.Type == "subtitle" {
			if textSubCodec[s.Codec] {
				subs = append(subs, n)
			}
			n++
		}
	}
	args = append(args, r.subArgs(j.ID, subs, ".r.part")...)
	limit := remuxDeadline(mode, dur)
	runCtx, stop := context.WithTimeout(ctx, limit)
	err = runFFmpeg(runCtx, r.ffmpeg, args, dur, func(f float64) { r.update(j, func(j *remuxJob) { j.Progress = f }) })
	timedOut := runCtx.Err() == context.DeadlineExceeded
	stop()
	if timedOut {
		err = fmt.Errorf("超过了 %d 小时还没转完，已经停掉", int(limit.Hours()))
	}
	r.finishSubs(j.ID, subs, ".r.part", err == nil) // 字幕没取成不影响视频
	if err != nil {
		os.Remove(tmp)
		fail("转换失败：" + err.Error())
		return
	}
	if err := os.Rename(tmp, r.path(j.ID)); err != nil {
		os.Remove(tmp)
		fail(err.Error())
		return
	}
	r.update(j, func(j *remuxJob) { j.State, j.Progress = "done", 1 })
	r.evict(j.ID)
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

// evict 在转好的文件总大小超过上限时，从最久没用过的开始删，刚转好的那个不删。
func (r *remuxer) evict(keep string) {
	names, _ := filepath.Glob(filepath.Join(r.o.Dir, "*.mp4"))
	type f struct {
		path string
		size int64
		at   time.Time
	}
	var files []f
	var total int64
	for _, n := range names {
		if st, err := os.Stat(n); err == nil {
			files = append(files, f{n, st.Size(), st.ModTime()})
			total += st.Size()
		}
	}
	sort.Slice(files, func(i, k int) bool { return files[i].at.Before(files[k].at) })
	for _, x := range files {
		if total <= r.o.MaxBytes {
			break
		}
		if filepath.Base(x.path) == keep+".mp4" {
			continue
		}
		if os.Remove(x.path) == nil {
			total -= x.size
			id := strings.TrimSuffix(filepath.Base(x.path), ".mp4")
			r.mu.Lock()
			delete(r.jobs, id)
			r.mu.Unlock()
		}
	}
}

// ---------- 接口 ----------

// remuxStart 开始转换一集视频，返回进度。
func (a *lb) remuxStart(w http.ResponseWriter, r *http.Request) {
	if !a.rx.available() {
		writeErr(w, http.StatusNotImplemented, "no_ffmpeg", "服务器上没有 ffmpeg，没法转换视频。")
		return
	}
	var in struct {
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
		Name string `json:"name"`
		Part string `json:"part"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	q := r.URL.Query()
	q.Set("kind", in.Kind)
	q.Set("dir", in.Dir)
	q.Set("name", in.Name)
	r.URL.RawQuery = q.Encode()
	t, ok := a.locate(w, r, r.Context())
	if !ok {
		return
	}
	full, key, err := a.sourceKey(r.Context(), t, in.Part)
	if err != nil || t.kind != "video" {
		writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
		return
	}
	j := a.rx.start(t.c, full, key)
	view, _ := a.rx.get(j.ID)
	writeJSON(w, http.StatusOK, view)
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
	return full, fmt.Sprintf("%s\x00%s\x00%d\x00%d", t.c.URL(), full, size, mtime), nil
}

// jobID 是一个 key 对应的转换编号（32 位小写十六进制），也是转换目录里的文件名。
func jobID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

func (a *lb) remuxStatus(w http.ResponseWriter, r *http.Request) {
	j, ok := a.rx.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个转换。")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// remuxFile 发转好的 mp4，支持拖动。
func (a *lb) remuxFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validRemuxID(id) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(a.rx.path(id))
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
