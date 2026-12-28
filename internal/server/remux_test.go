package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 用老编码走一次真正的视频重编码，防止限线程的选项被用到错误的输入或输出上。
func TestRemuxReencode(t *testing.T) {
	dir := t.TempDir()
	r := newRemuxer(RemuxOptions{})
	r.ffmpeg, _ = exec.LookPath("ffmpeg")
	r.ffprobe, _ = exec.LookPath("ffprobe")
	if r.ffmpeg == "" || r.ffprobe == "" {
		t.Skip("没有 ffmpeg 或 ffprobe")
	}
	proxy := httptest.NewServer(http.HandlerFunc(r.serveSource))
	defer proxy.Close()
	r.inURL = proxy.URL + "/in/"
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, r.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=duration=1:size=160x90:rate=10",
		"-c:v", "mpeg4", "-f", "matroska", "pipe:1").Output()
	if err != nil {
		t.Skipf("无法生成测试视频：%v", err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.ServeContent(w, req, "", time.Unix(1, 0), bytes.NewReader(b))
	}))
	defer up.Close()
	in, done := r.ticket(remuxSource{c: lumibox.New(up.URL, store.NewID()), file: "/clip.mkv"})
	defer done()
	p, err := r.probe(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	args, mode, err := remuxArgs(p, in, out)
	if err != nil || mode != "encode" {
		t.Fatalf("没有重编码：%s %v", mode, err)
	}
	dec, enc, input := slices.Index(args, "-threads"), slices.Index(args, "-threads:v"), slices.Index(args, "-i")
	if dec < 0 || dec >= input || enc <= input || !slices.Contains(args, "-filter_threads") {
		t.Fatal("应分别限制解码、滤镜和编码线程数")
	}
	if err := runFFmpeg(ctx, r.ffmpeg, args, 1, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	probe, err := exec.CommandContext(ctx, r.ffprobe, "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", out).Output()
	if err != nil || !strings.Contains(string(probe), "h264") {
		t.Fatalf("没有输出 H.264 视频：%s %v", probe, err)
	}
}

// testVideo 用 ffmpeg 生成一个 3 秒的 mkv：H.264 画面、AC3 音轨、一条英文的文字字幕。机器上没有 ffmpeg 时跳过。
func testVideo(t *testing.T, dir string) []byte {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg")
	}
	srt := filepath.Join(dir, "in.srt")
	os.WriteFile(srt, []byte("1\n00:00:00,500 --> 00:00:02,000\nHello there\n"), 0o600)
	src := filepath.Join(dir, "src.mkv")
	// 音视频源都已限定三秒。不要按最短的字幕流截断，部分版本生成样片时会一直等待。
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	gen := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=3:size=160x90:rate=10",
		"-f", "lavfi", "-i", "sine=duration=3", "-i", srt, "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "ac3", "-c:s", "srt", "-metadata:s:s:0", "language=eng", "-metadata:s:s:0", "title=English", src)
	if out, err := gen.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			t.Fatalf("生成 MKV 样片超时：%v", ctx.Err())
		}
		t.Skipf("ffmpeg 生成测试视频失败：%v %s", err, out)
	}
	body, _ := os.ReadFile(src)
	return body
}

// videoHarness 接上一个只有“/视频/片子.mkv”的假 Lumibox，打开视频转换。
func videoHarness(t *testing.T, dir string, body []byte) *harness {
	lb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/token":
			w.Write([]byte(`{"user":{"id":1,"name":"tester"},"paths":["/"],"read_only":true}`))
		case r.URL.Path == "/api/v1/fs/list":
			w.Write([]byte(`{"items":[{"name":"片子.mkv","size":` + strconv.Itoa(len(body)) + `,"mtime":"1970-01-01T00:00:01Z"}]}`))
		case strings.HasPrefix(r.URL.Path, "/d/"):
			http.ServeContent(w, r, "", time.Unix(1, 0), bytes.NewReader(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(lb.Close)
	st, _ := store.Open(dir, "")
	chats, _ := store.OpenChats(dir)
	au, _, hh := build(Options{Version: "test", Store: st, Chats: chats, Remux: RemuxOptions{Dir: filepath.Join(dir, "remux"), MaxBytes: 1 << 30}})
	h := &harness{t: t, h: hh, au: au, st: st, dir: dir}
	login(h)
	if rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lb.URL+`","token":"`+testToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%s", rec.Body)
	}
	h.do("PUT", "/api/v1/settings/libraries", `{"video":["/视频"],"comic":[],"novel":[]}`)
	return h
}

// TestEmbeddedSubtitles 用真的 ffmpeg 列出、取出视频里自带的字幕，并从片子里截一帧当封面。
func TestEmbeddedSubtitles(t *testing.T) {
	dir := t.TempDir()
	h := videoHarness(t, dir, testVideo(t, dir))
	q := "kind=video&dir=" + url.QueryEscape("/视频") + "&name=" + url.QueryEscape("片子.mkv")

	var list struct{ Subtitles []subtitle }
	json.Unmarshal(h.do("GET", "/api/v1/subtitles?"+q+"&embedded=1", "").Body.Bytes(), &list)
	want := subtitle{ID: "embed:0", Label: "eng", Name: "English", Format: "vtt", Embedded: true}
	if len(list.Subtitles) != 1 || list.Subtitles[0] != want {
		t.Fatalf("内嵌字幕列表不对：%+v", list.Subtitles)
	}
	// 第一次要先取出来：202 带进度，取好之后是 WebVTT
	var rec *httptest.ResponseRecorder
	deadline := time.Now().Add(60 * time.Second)
	for {
		rec = h.do("GET", "/api/v1/subtitle?"+q+"&sub=embed:0", "")
		if rec.Code != http.StatusAccepted || time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "WEBVTT") || !strings.Contains(rec.Body.String(), "Hello there") {
		t.Fatalf("取出的字幕不对：%d %q", rec.Code, rec.Body)
	}
	for _, bad := range []string{"embed:1", "embed:-1", "embed:x", "embed:"} {
		if rec := h.do("GET", "/api/v1/subtitle?"+q+"&sub="+bad, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s 应该是 404，得到 %d", bad, rec.Code)
		}
	}

	// 视频旁边没有图片：截一帧
	rec = h.do("GET", "/api/v1/cover?"+q+"&v=1", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || !bytes.HasPrefix(rec.Body.Bytes(), []byte{0xff, 0xd8}) {
		t.Fatalf("截的封面不对：%d %s", rec.Code, rec.Header())
	}
	var media struct{ Items []Item }
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=video", "").Body.Bytes(), &media)
	if len(media.Items) != 1 || media.Items[0].Cover == "" {
		t.Fatalf("能截封面时片库里应该带封面地址：%+v", media.Items)
	}
}

// TestRemux 用真的 ffmpeg 把一个 AC3 音轨的 mkv 转成 mp4，顺手取出里面的字幕。机器上没有 ffmpeg 时跳过。
func TestRemux(t *testing.T) {
	dir := t.TempDir()
	h := videoHarness(t, dir, testVideo(t, dir))
	if got := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(got, `"remux":true`) {
		t.Fatalf("启动信息里应该说能转换：%s", got)
	}

	var j remuxJob
	json.Unmarshal(h.do("POST", "/api/v1/remux", `{"kind":"video","dir":"/视频","name":"片子.mkv","part":""}`).Body.Bytes(), &j)
	if j.ID == "" {
		t.Fatal("没有开始转换")
	}
	deadline := time.Now().Add(60 * time.Second)
	for j.State != "done" && j.State != "failed" && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		json.Unmarshal(h.do("GET", "/api/v1/remux/"+j.ID, "").Body.Bytes(), &j)
	}
	if j.State != "done" || j.Mode != "copy" {
		t.Fatalf("转换没成功：%+v", j)
	}
	rec := h.do("GET", "/api/v1/remux/"+j.ID+"/file", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" || !bytes.Contains(rec.Body.Bytes()[:64], []byte("ftyp")) {
		t.Fatalf("转好的文件不对：%d %s", rec.Code, rec.Header())
	}
	out := filepath.Join(dir, "out.mp4")
	os.WriteFile(out, rec.Body.Bytes(), 0o600)
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", out).Output()
	if err != nil || !strings.Contains(string(probe), "h264") || !strings.Contains(string(probe), "aac") {
		t.Fatalf("应该是 H.264 加 AAC：%s %v", probe, err)
	}
	// 再要一次，直接用转好的
	var again remuxJob
	json.Unmarshal(h.do("POST", "/api/v1/remux", `{"kind":"video","dir":"/视频","name":"片子.mkv","part":""}`).Body.Bytes(), &again)
	if again.ID != j.ID || again.State != "done" {
		t.Fatalf("应该复用转好的文件：%+v", again)
	}
	if rec := h.do("GET", "/api/v1/remux/../../config/file", ""); rec.Code == http.StatusOK {
		t.Fatal("编号不对时不该发文件")
	}
	// 转换时字幕一起取出来了，不用再读一遍
	q := "kind=video&dir=" + url.QueryEscape("/视频") + "&name=" + url.QueryEscape("片子.mkv")
	if rec := h.do("GET", "/api/v1/subtitle?"+q+"&sub=embed:0", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello there") {
		t.Fatalf("转换后字幕应该已经在了：%d %q", rec.Code, rec.Body)
	}
}
