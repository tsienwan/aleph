package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 播放、探测和转换使用同一套定位规则。文件入口只能选当前令牌目录中的单个视频，
// 不允许给它附加片段名，更不允许给 ffmpeg 一个任意的路径或网址。
type videoRequest struct {
	Kind        string   `json:"kind"`
	Dir         string   `json:"dir"`
	Name        string   `json:"name"`
	Part        string   `json:"part"`
	Force       bool     `json:"force"`
	Codecs      []string `json:"codecs"`
	Play        string   `json:"play"`
	Start       float64  `json:"start"`
	Exact       bool     `json:"exact"`
	PlaybackKey string   `json:"playback_key"`
}

type videoSource struct {
	c                   *lumibox.Client
	file, key           string
	connection, library string
}

func (s videoSource) allowed(cfg store.Lumibox) bool {
	return cfg.Connection != "" && cfg.Connection == s.connection && inDriveScope(cfg, s.file) &&
		(s.library == "" || cfg.Libraries.Has("video", s.library))
}

func (a *lb) videoSource(ctx context.Context, in videoRequest) (videoSource, error) {
	cfg := a.o.Store.Lumibox()
	var src videoSource
	if cfg.URL == "" || cfg.Connection == "" || !validName(in.Name) {
		return src, errNotFound
	}
	src.connection = cfg.Connection
	switch in.Kind {
	case "file":
		ctx = context.WithValue(ctx, privateFilesKey{}, true)
		if in.Part != "" || in.Dir == "" || cleanDir(in.Dir) != in.Dir || !inDriveScope(cfg, path.Join(in.Dir, in.Name)) {
			return src, errNotFound
		}
		src.c = lumibox.New(cfg.URL, cfg.Token)
		e, err := a.find(ctx, src.c, in.Dir, in.Name)
		if err != nil {
			return src, err
		}
		_, ext := splitExt(e.Name)
		if e.IsDir || !videoExt[ext] {
			return src, errNotFound
		}
		src.file = path.Join(in.Dir, e.Name)
		src.key = videoKey(cfg.Connection, src.file, e.Size, e.Mtime)
		if in.PlaybackKey != "" && in.PlaybackKey != jobID(src.key) {
			return videoSource{}, errNotFound
		}
	case "video":
		t, err := a.lookupIn(ctx, cfg, in.Kind, in.Dir, in.Name)
		if err != nil {
			return src, err
		}
		src.c, src.library = t.c, t.dir
		src.file, src.key, err = a.sourceKey(ctx, t, in.Part)
		if err != nil {
			return src, err
		}
	default:
		return src, errNotFound
	}
	if !src.allowed(a.o.Store.Lumibox()) {
		return src, errNotFound
	}
	return src, nil
}

func videoKey(connection, file string, size, mtime int64) string {
	return fmt.Sprintf("video2\x00%s\x00%s\x00%d\x00%d", connection, file, size, mtime)
}

// 只允许设备报告预设的编码种类，参数绝不直接拼入命令行。空数组和未传区别对待。
func (in videoRequest) policy() (string, bool) {
	// 只有带播放编号的交互请求能截取片段，离线保存始终需要完整文件。
	if in.Start < 0 || in.Start > 7*24*60*60 || math.IsNaN(in.Start) ||
		(in.Start != 0 || in.Exact) && in.Play == "" {
		return "", false
	}
	if in.Force {
		return "force", true
	}
	if in.Codecs == nil {
		return "auto", true
	}
	if len(in.Codecs) > 5 {
		return "", false
	}
	for _, codec := range in.Codecs {
		switch codec {
		case "h264", "hevc", "hevc10", "vp9", "av1":
		default:
			return "", false
		}
	}
	slices.Sort(in.Codecs)
	return "allow:" + strings.Join(slices.Compact(in.Codecs), ","), true
}

func (a *lb) readVideo(w http.ResponseWriter, r *http.Request) (videoRequest, videoSource, bool) {
	var in videoRequest
	if !a.rx.available() {
		writeErr(w, http.StatusNotImplemented, "no_ffmpeg", "服务器上没有 ffmpeg，没法转换视频。")
		return in, videoSource{}, false
	}
	if !readJSON(w, r, &in) {
		return in, videoSource{}, false
	}
	src, err := a.videoSource(r.Context(), in)
	if err != nil {
		a.notFoundOrFail(w, err)
		return in, videoSource{}, false
	}
	return in, src, true
}

type probeStream struct {
	Type     string `json:"codec_type"`
	Codec    string `json:"codec_name"`
	PixFmt   string `json:"pix_fmt"`
	Profile  string `json:"profile"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Channels int    `json:"channels"`
	Tags     struct {
		Language string `json:"language"`
		Title    string `json:"title"`
	} `json:"tags"`
	Disposition struct {
		Default  int `json:"default"`
		Attached int `json:"attached_pic"`
	} `json:"disposition"`
}
type probeInfo struct {
	Streams []probeStream `json:"streams"`
	Format  struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
	} `json:"format"`
}

func (p probeInfo) duration() float64 {
	d, err := strconv.ParseFloat(p.Format.Duration, 64)
	if err != nil || d <= 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return 0
	}
	return d
}

func (p probeInfo) audioTrack() (probeStream, int) {
	var chosen probeStream
	index, n := 0, 0
	for _, s := range p.Streams {
		if s.Type != "audio" {
			continue
		}
		if n == 0 || s.Disposition.Default != 0 {
			chosen, index = s, n
			if s.Disposition.Default != 0 {
				break
			}
		}
		n++
	}
	return chosen, index
}

func (p probeInfo) tracks() (probeStream, probeStream) {
	var video probeStream
	audio, _ := p.audioTrack()
	for _, s := range p.Streams {
		if s.Type == "video" && s.Disposition.Attached == 0 && video.Codec == "" {
			video = s
		}
	}
	return video, audio
}

func (r *remuxer) probe(ctx context.Context, in string) (probeInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := append([]string{"-v", "error", "-analyzeduration", "5000000", "-probesize", "5242880"}, ffInputLimits...)
	args = append(args, "-show_entries", "stream=codec_type,codec_name,pix_fmt,profile,width,height,channels:stream_tags=language,title:stream_disposition=default,attached_pic:format=duration,size", "-of", "json", in)
	cmd := exec.CommandContext(ctx, r.ffprobe, args...)
	var data strings.Builder
	cmd.Stdout = &limitWriter{w: &data, n: 2 << 20}
	var p probeInfo
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return p, videoIssue(ctx.Err())
		}
		return p, videoProbeFailed
	}
	if err := json.Unmarshal([]byte(data.String()), &p); err != nil {
		return p, videoProbeFailed
	}
	return p, nil
}

// 相同片源的字幕、播放和转换共用探测。全部请求取消后释放名额，切换片源不用等旧探测超时。
type pendingProbe struct {
	done   chan struct{}
	cancel context.CancelFunc
	users  int
	result probeInfo
	err    error
}

func (r *remuxer) inspect(ctx context.Context, c *lumibox.Client, file, key string) (probeInfo, error) {
	r.mu.Lock()
	if v, ok := r.probes.get(key); ok {
		r.mu.Unlock()
		return v.(probeInfo), nil
	}
	q := r.probing[key]
	if q == nil {
		if len(r.probing) >= 16 {
			r.mu.Unlock()
			return probeInfo{}, videoBusy
		}
		work, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		q = &pendingProbe{done: make(chan struct{}), cancel: cancel}
		r.probing[key] = q
		go func() {
			defer cancel()
			defer close(q.done)
			select {
			case r.probeSlot <- struct{}{}:
				defer func() { <-r.probeSlot }()
			case <-work.Done():
				q.err = videoBusy
				return
			}
			var issue atomic.Pointer[videoError]
			in, release := r.ticket(remuxSource{c: c, file: file, issue: &issue})
			defer release()
			q.result, q.err = r.probe(work, in)
			if q.err != nil {
				if reason := issue.Load(); reason != nil {
					q.err = reason
				}
				return
			}
			r.probes.put(key, q.result, 10*time.Minute)
		}()
	}
	q.users++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		q.users--
		if q.users == 0 {
			delete(r.probing, key)
			q.cancel()
		}
	}()
	select {
	case <-ctx.Done():
		return probeInfo{}, ctx.Err()
	case <-q.done:
		// 以本次结果为准，即使此时缓存已经淘汰也不误报读取失败。
		return q.result, q.err
	}
}

func (a *lb) videoProbe(w http.ResponseWriter, r *http.Request) {
	_, src, ok := a.readVideo(w, r)
	if !ok {
		return
	}
	p, err := a.rx.inspect(r.Context(), src.c, src.file, src.key)
	if !src.allowed(a.o.Store.Lumibox()) {
		http.NotFound(w, r)
		return
	}
	v, s := p.tracks()
	if err != nil || v.Codec == "" {
		issue := videoNoTrack
		if err != nil {
			issue = videoIssue(err)
		}
		writeErr(w, http.StatusBadGateway, issue.code, issue.message)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"video": v.Codec, "pixel": v.PixFmt, "profile": v.Profile, "audio": s.Codec, "channels": s.Channels, "duration": p.duration(), "width": v.Width, "height": v.Height})
}
