package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 视频文件里自带的字幕轨（mkv、mp4 里的文字字幕）。
// 列出来只要 ffprobe 读一下文件头。播放时优先用完整缓存，否则带 at 的请求只读当前位置附近。
// 旧客户端没有给播放位置时，才按整片处理：
//   - 一个视频里所有的文字字幕一次全取出来转成 WebVTT，存在转换目录里，以后直接用；
//   - 取的时候报进度，界面显示百分比；
//   - 转换视频（remux.go）本来就要把整个文件读一遍，顺手把字幕也取出来。
//
// 图片字幕（蓝光的 PGS、DVD 的 VobSub、DVB）转不成文字，不列出来。
// 和视频转换一样，ffmpeg 经 Aleph 在本机临时开的地址读源文件，令牌不进命令行。

var (
	textSubCodec   = set("subrip", "srt", "ass", "ssa", "webvtt", "mov_text", "text")
	embedSubFormat = set("mkv", "mp4", "m4v", "mov", "webm") // 会带文字字幕的封装
)

// embedSub 是视频里的一条文字字幕。N 是它在所有字幕轨里排第几（从 0 起，ffmpeg 的 0:s:N）。
type embedSub struct {
	N       int
	Lang    string // 语言代码，比如 chi、eng；没写时为空
	Title   string // 字幕轨的名字，比如“简体中文”
	Default bool
}

// embedInfo 是 ffprobe 读出来的：文字字幕有哪些，视频多长（算进度用）。
type embedInfo struct {
	Subs     []embedSub
	Duration float64
	Size     int64 // 文件大小，算进度用
}

// 字幕、设备兼容性和转码共享同一次探测。
func embeddedSubs(p probeInfo) embedInfo {
	info := embedInfo{Subs: []embedSub{}}
	info.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	info.Size, _ = strconv.ParseInt(p.Format.Size, 10, 64)
	n := 0
	for _, s := range p.Streams {
		if s.Type != "subtitle" {
			continue
		}
		if textSubCodec[s.Codec] {
			lang := strings.ToLower(strings.TrimSpace(s.Tags.Language))
			if lang == "und" {
				lang = ""
			}
			info.Subs = append(info.Subs, embedSub{N: n, Lang: lang, Title: strings.TrimSpace(s.Tags.Title), Default: s.Disposition.Default == 1})
		}
		n++
	}
	return info
}

func (r *remuxer) subPath(id string, n int) string {
	return filepath.Join(r.o.Dir, fmt.Sprintf("%s.s%d.vtt", id, n))
}

// subArgs 是把 subs 里的字幕写成 WebVTT 的 ffmpeg 输出参数，接在输入后面；文件先写成 suffix 结尾的临时文件。
func (r *remuxer) subArgs(id string, subs []int, suffix string) []string {
	var args []string
	for _, n := range subs {
		args = append(args, "-map", fmt.Sprintf("0:s:%d", n), "-c:s", "webvtt", "-f", "webvtt", r.subPath(id, n)+suffix)
	}
	return args
}

// finishSubs 在 ffmpeg 结束后把临时文件改成正式的名字；失败时删掉临时文件。
func (r *remuxer) finishSubs(id string, subs []int, suffix string, ok bool) error {
	var err error
	for _, n := range subs {
		p := r.subPath(id, n)
		if !ok {
			os.Remove(p + suffix)
		} else if e := os.Rename(p+suffix, p); e != nil && err == nil {
			err = e
		}
	}
	return err
}

// subExtract 是一次取字幕。
type subExtract struct {
	State            string  `json:"state"` // running、done、failed
	Progress         float64 `json:"progress"`
	Error            string  `json:"error,omitempty"`
	connection, file string
	cancel           context.CancelFunc
	told             bool // 失败已经告诉过界面了，再来要就重取
}

// extractSubs 开始把一个视频里的文字字幕全部取成 WebVTT，或者返回已经在取的那一次。同一个视频同时只取一次；
// 失败了下次请求时重来。取的过程不跟着请求结束：看的人等不及关掉了，取好的字幕下次照样能用。
func (r *remuxer) extractSubs(src videoSource, id string, info embedInfo) subExtract {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.subJobs[id]; ok && (j.State != "failed" || !j.told) {
		j.told = j.State == "failed"
		return *j
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &subExtract{State: "running", file: src.file, connection: src.connection, cancel: cancel}
	r.subJobs[id] = j
	go func() {
		defer cancel()
		err := r.runSubs(ctx, src.c, src.file, id, info, func(f float64) { r.mu.Lock(); j.Progress = f; r.mu.Unlock() })
		r.mu.Lock()
		defer r.mu.Unlock()
		if ctx.Err() != nil {
			for _, s := range info.Subs {
				os.Remove(r.subPath(id, s.N))
			}
			delete(r.subJobs, id)
			return
		}
		if err != nil {
			// 工具错误可能包含本机票据和缓存路径，不传给播放器。
			j.State, j.Error = "failed", "取不出视频里的字幕。"
			return
		}
		r.recordOwner(id, src.connection, src.file)
		delete(r.subJobs, id) // 文件已经在了，以后看文件
	}()
	return *j
}

func (r *remuxer) runSubs(parent context.Context, c *lumibox.Client, file, id string, info embedInfo, progress func(float64)) error {
	select {
	case r.subSlot <- struct{}{}:
	case <-parent.Done():
		return parent.Err()
	}
	defer func() { <-r.subSlot }()
	ctx, cancel := context.WithTimeout(parent, 2*time.Hour)
	defer cancel()
	// 字幕是零零星星的，ffmpeg 按输出时间报的进度跳得很慢；整个文件要从头读到尾，按读了多少字节算更准
	var read atomic.Int64
	in, done := r.ticket(remuxSource{c: c, file: file, read: &read})
	defer done()
	var ns []int
	for _, s := range info.Subs {
		ns = append(ns, s.N)
	}
	args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, ffInputLimits...)
	args = append(args, "-i", in, "-progress", "pipe:1", "-nostats")
	args = append(args, r.subArgs(id, ns, ".part")...)
	var best atomic.Uint64 // 两种算法取大的，进度只往前走
	report := func(f float64) {
		for {
			old := best.Load()
			if f <= math.Float64frombits(old) || best.CompareAndSwap(old, math.Float64bits(f)) {
				break
			}
		}
		progress(math.Float64frombits(best.Load()))
	}
	stop := make(chan struct{})
	defer close(stop)
	if info.Size > 0 {
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					report(min(0.99, float64(read.Load())/float64(info.Size)))
				}
			}
		}()
	}
	err := runFFmpeg(ctx, r.ffmpeg, args, info.Duration, report)
	if e := r.finishSubs(id, ns, ".part", err == nil); err == nil {
		err = e
	}
	return err
}

// runFFmpeg 运行 ffmpeg（参数里要有 -progress pipe:1），按 out_time_us 和总时长报进度；失败时返回 ffmpeg 说的最后一行。
func runFFmpeg(ctx context.Context, bin string, args []string, dur float64, progress func(float64)) error {
	return runFFmpegOutput(ctx, bin, args, func(line string) { reportFFmpegProgress(line, dur, progress) })
}

func reportFFmpegProgress(line string, dur float64, progress func(float64)) {
	k, v, _ := strings.Cut(line, "=")
	if k == "out_time_us" && dur > 0 {
		if us, err := strconv.ParseFloat(v, 64); err == nil && us >= 0 {
			progress(min(0.99, us/1e6/dur))
		}
	}
}

func runFFmpegOutput(ctx context.Context, bin string, args []string, consume func(string)) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	stdout, _ := cmd.StdoutPipe()
	var stderr strings.Builder
	cmd.Stderr = &limitWriter{w: &stderr, n: 4096}
	if err := cmd.Start(); err != nil {
		return errors.New("启动 ffmpeg 失败：" + err.Error())
	}
	backgroundVideo(cmd.Process.Pid)
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		consume(sc.Text())
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return errors.New("取消了")
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return errors.New(lastLine(msg))
		}
		return err
	}
	return nil
}

// ---------- 接口 ----------

// embedPrefix 开头的是内嵌字幕在接口里的编号：“embed:3”。
const embedPrefix = "embed:"

// embedList 列出一集视频里的文字字幕（ffprobe 的结果按源文件缓存）。没有 ffmpeg 或格式不会带字幕时是空的。
func (a *lb) embedList(r *http.Request) (videoSource, embedInfo, error) {
	q := r.URL.Query()
	src, err := a.videoSource(r.Context(), videoRequest{Kind: q.Get("kind"), Dir: q.Get("dir"), Name: q.Get("name"), Part: q.Get("part"), PlaybackKey: q.Get("playback_key")})
	if err != nil {
		return videoSource{}, embedInfo{}, err
	}
	if _, ext := splitExt(src.file); !a.rx.available() || !embedSubFormat[ext] {
		return src, embedInfo{}, nil
	}
	ck := "embedsubs\x00" + src.key
	if v, ok := a.cache.get(ck); ok {
		return src, v.(embedInfo), nil
	}
	p, err := a.rx.inspect(r.Context(), src.c, src.file, src.key)
	if err != nil {
		return videoSource{}, embedInfo{}, err
	}
	if !src.allowed(a.o.Store.Lumibox()) {
		return videoSource{}, embedInfo{}, errNotFound
	}
	info := embeddedSubs(p)
	a.cache.put(ck, info, time.Hour)
	return src, info, nil
}

// embeddedSubtitles 是 /subtitles?embedded=1：列出视频里自带的文字字幕。
func (a *lb) embeddedSubtitles(w http.ResponseWriter, r *http.Request) {
	_, info, err := a.embedList(r)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	out := []subtitle{}
	for _, s := range info.Subs {
		out = append(out, subtitle{ID: embedPrefix + strconv.Itoa(s.N), Label: s.Lang, Name: s.Title, Format: "vtt", Embedded: true, Default: s.Default})
	}
	writeJSON(w, http.StatusOK, map[string]any{"subtitles": out})
}

// embeddedSubtitleFile 优先发完整的 WebVTT。还没有时，带播放位置只取片段，
// 不带位置才开始整片提取或等转码一起提取，返回 202 和进度。
func (a *lb) embeddedSubtitleFile(w http.ResponseWriter, r *http.Request, id string) {
	n, err := strconv.Atoi(strings.TrimPrefix(id, embedPrefix))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个字幕。")
		return
	}
	at, window, valid := subtitleAt(r.URL.RawQuery)
	if !valid {
		writeErr(w, http.StatusBadRequest, "extract_failed", "字幕位置无效。")
		return
	}
	src, info, err := a.embedList(r)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	found := false
	for _, s := range info.Subs {
		found = found || s.N == n
	}
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个字幕。")
		return
	}
	jid := jobID(src.key)
	p := a.rx.subPath(jid, n)
	if _, err := os.Stat(p); err != nil {
		if window {
			a.sendSubWindow(w, r, src, info, n, at)
			return
		}
		// 这个视频正在转换的话，字幕会一起取出来，不另读一遍
		if j, ok := a.rx.converting(src.key); ok {
			writeJSON(w, http.StatusAccepted, subExtract{State: "running", Progress: j.Progress})
			return
		}
		j := a.rx.extractSubs(src, jid, info)
		if j.State == "failed" {
			writeErr(w, http.StatusBadGateway, "extract_failed", j.Error)
			return
		}
		if _, err := os.Stat(p); err != nil {
			writeJSON(w, http.StatusAccepted, j)
			return
		}
	}
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个字幕。")
		return
	}
	defer f.Close()
	if !src.allowed(a.o.Store.Lumibox()) {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个字幕。")
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	out, done := gzipBody(w, r)
	defer done()
	io.Copy(out, io.LimitReader(f, maxSubtitle))
}
