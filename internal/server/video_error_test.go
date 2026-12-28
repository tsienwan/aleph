package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func TestVideoFailures(t *testing.T) {
	for status, want := range map[int]*videoError{401: videoAccess, 403: videoAccess, 404: videoMissing, 410: videoMissing, 416: videoRange, 429: videoBusy, 502: videoRead, 504: videoSlow} {
		got := sourceIssue(&lumibox.Error{Status: status, Message: "upstream-private"})
		if got != want || strings.Contains(got.Error(), "upstream-private") {
			t.Errorf("上游状态码 %d 报错不正确", status)
		}
	}
	if videoIssue(context.Canceled) != videoStopped || videoIssue(context.DeadlineExceeded) != videoSlow {
		t.Fatal("取消与超时不能报成格式错误")
	}
	args, mode, err := videoArgs(probeInfo{}, "in", "out", "index", "force")
	flags := strings.Join(args, " ")
	if err != nil || mode != "encode" || !strings.Contains(flags, "-map 0:a:0?") || !strings.Contains(flags, "-c:a aac") || !strings.Contains(flags, "-protocol_whitelist http,tcp") || !strings.Contains(flags, "-format_whitelist mov,matroska,avi,mpegts,flv,asf") {
		t.Fatal("无法探测时必须保留输入限制，使用可选音轨和兼容编码")
	}
}

func TestVideoProbeRecovery(t *testing.T) {
	dir := t.TempDir()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("没有 ffmpeg")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("没有 ffprobe")
	}
	data := testVideo(t, dir)
	for _, tc := range []struct {
		name, policy string
		status       int
		want         string
	}{
		{"读取片头失败后仍能边转边播", "auto", 0, ""},
		{"强制转码不依赖探测成功", "force", 0, ""},
		{"未获权限不尝试解码", "force", 403, "video_access"},
		{"原片丢失", "auto", 404, "video_missing"},
		{"内容无法解码", "force", 200, "video_probe"},
		{"网盘需要代理读取", "auto", 302, ""},
		{"探测超时后直接解码", "auto", 504, ""},
		{"瞬时读取失败后恢复", "auto", 502, ""},
		{"转换时原片被截断", "auto", 206, "video_read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, proxied atomic.Int32
			token := store.NewID()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer "+token {
					t.Error("缺少网盘鉴权")
					w.WriteHeader(401)
					return
				}
				attempt := reads.Add(1)
				switch tc.status {
				case 302:
					if req.URL.Path == "/d/clip.mkv" {
						w.Header().Set("Location", "/untrusted")
						w.WriteHeader(302)
						return
					}
					if req.URL.Path != "/p/clip.mkv" {
						t.Error("不应访问跳转目标")
						w.WriteHeader(400)
						return
					}
					proxied.Add(1)
				case 502, 504:
					if attempt == 1 {
						w.WriteHeader(tc.status)
						return
					}
				case 206:
					if attempt > 1 {
						w.Header().Set("Content-Length", strconv.Itoa(len(data)))
						w.Write(data[:len(data)*2/3])
						return
					}
				case 403, 404:
					http.Error(w, "private-text", tc.status)
					return
				case 0, 200:
					if tc.status == 200 || attempt == 1 {
						http.ServeContent(w, req, "clip.mkv", time.Time{}, strings.NewReader("bad header"))
						return
					}
				}
				http.ServeContent(w, req, "clip.mkv", time.Time{}, bytes.NewReader(data))
			}))
			defer upstream.Close()
			r := newRemuxer(RemuxOptions{})
			r.o = RemuxOptions{Dir: t.TempDir(), MaxBytes: 1 << 28}
			r.ffmpeg, r.ffprobe = ffmpeg, ffprobe
			input := httptest.NewServer(http.HandlerFunc(r.serveSource))
			defer input.Close()
			r.inURL = input.URL + "/in/"
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			j := &remuxJob{ID: jobID("clip"), live: &liveIndex{}, valid: func() bool { return true }, videoSource: videoSource{key: "test", file: "/clip.mkv", c: lumibox.New(upstream.URL, token)}, ctx: ctx, cancel: cancel, policy: tc.policy}
			r.run(ctx, j)
			b, _ := json.Marshal(j)
			if bytes.Contains(b, []byte(token)) || bytes.Contains(b, []byte("private-text")) || bytes.Contains(b, []byte("http:")) {
				t.Fatal("任务泄露了内部信息")
			}
			if j.ErrorCode != tc.want || (tc.want != "" && j.State != "failed") {
				t.Fatalf("失败原因与预期不符：%s", b)
			}
			if tc.want == "" && (j.State != "done" || j.Ready <= 0) {
				t.Fatalf("转换没有可播放片段：%s", b)
			}
			if (tc.status == 0 || tc.status == 504 || tc.status == 502) && (j.Mode != "encode" || reads.Load() < 2) {
				t.Fatal("未进入直接解码")
			}
			if tc.status == 302 && (j.Mode != "copy" || proxied.Load() < 2) {
				t.Fatal("应通过代理探测并转换")
			}
			if (tc.status == 403 || tc.status == 404) && (j.Mode != "" || reads.Load() != 1) {
				t.Fatal("拒绝访问或丢失的文件不应重复请求")
			}
		})
	}
}
