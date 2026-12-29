package server

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func TestVideoSeekPolicy(t *testing.T) {
	for _, in := range []videoRequest{
		{Start: 20}, {Play: "p", Start: -1}, {Play: "p", Start: math.NaN()},
		{Play: "p", Force: true, Start: 604801}, {Exact: true}, {Force: true, Exact: true},
	} {
		if _, ok := in.policy(); ok {
			t.Fatalf("不应接受：%+v", in)
		}
	}
	if policy, ok := (videoRequest{Play: "p", Start: 73.25, Exact: true, Codecs: []string{"hevc10", "hevc", "av1", "h264", "vp9"}}).policy(); !ok || policy != "allow:av1,h264,hevc,hevc10,vp9" {
		t.Fatalf("协商编码失败：%s", policy)
	}
	if policy, ok := (videoRequest{Play: "p", Start: 73.25, Exact: true, Force: true}).policy(); !ok || policy != "force" {
		t.Fatal("应允许交互播放回退到指定位置的强制转码")
	}
}

func TestVideoSeekReuseAndStop(t *testing.T) {
	r := newRemuxer(RemuxOptions{})
	r.o.Dir = t.TempDir()
	for range cap(r.probeSlot) { // 不实际执行，让任务留在排队阶段
		r.probeSlot <- struct{}{}
	}
	src := videoSource{key: "file", library: "/library"}
	valid := func() bool { return true }
	attach := func(id string, start float64, exact bool) remuxJob {
		ctx, release, status := r.viewers.begin(context.Background(), streamKey{"a", id})
		if status != 0 {
			t.Fatal(status)
		}
		j, ok := r.start(src, "force", start, exact, valid, ctx, release)
		if !ok {
			t.Fatal("启动失败")
		}
		return j
	}
	defer r.viewers.stopSession("a")
	first := attach("first", 100, false)
	r.mu.Lock()
	r.jobs[first.ID].Ready = 10
	r.mu.Unlock()
	if j := attach("overlap", 105, false); j.ID != first.ID {
		t.Fatal("未复用已开始转换的片段")
	}
	exact := attach("exact", 105, true)
	if exact.ID == first.ID || attach("same", 105, true).ID != exact.ID {
		t.Fatal("精确回退时只能复用同起点的未完成任务")
	}
	if attach("earlier", 95, false).ID == first.ID || attach("later", 120, false).ID == first.ID {
		t.Fatal("不应复用未覆盖目标位置的片段")
	}
	if first.covers(videoSource{key: "file", library: "/elsewhere"}, "force", 100, false) ||
		first.covers(videoSource{key: "new", library: "/library"}, "force", 100, false) ||
		first.covers(src, "auto", 100, false) {
		t.Fatal("文件版本、授权范围或策略不一致时禁止复用")
	}
	// 停止先于排队到达，不能重新激活旧任务。
	key := streamKey{"a", "stopped"}
	ctx, release, _ := r.viewers.begin(t.Context(), key)
	defer release()
	r.viewers.stop(key)
	if _, ok := r.start(src, "force", 100, false, valid, ctx, release); ok {
		t.Fatal("不应接受已停止的观看者")
	}
	r.viewers.stop(streamKey{"a", "first"})
	r.viewers.stop(streamKey{"a", "overlap"})
	select {
	case <-first.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("最后一名观看者离开后未释放转换")
	}
	if next := attach("again", 100, false); next.ID == first.ID || next.ctx.Err() != nil {
		t.Fatal("新请求接到了刚取消的片段")
	}
}

func TestVideoSeekStamp(t *testing.T) {
	var stamp frameStamp
	stamp.origin("#tb 0: 1/1000", 73)
	if s, ok := stamp.origin("0, -2083, -2000, 41, 2358, 0x00", 73); !ok || math.Abs(s-70.917) > 0.001 {
		t.Fatalf("关键帧偏移错误：%f", s)
	}
	for _, bad := range []string{"0, xx", "0, -1000000, 0, 0", "0, 8000, 0, 0"} {
		if _, ok := stamp.origin(bad, 73); ok {
			t.Fatal("接受了无效时间戳")
		}
	}
}

func TestVideoExactSeekDoesNotReplaceSubtitles(t *testing.T) {
	dir := t.TempDir()
	h := videoHarness(t, dir, testVideo(t, dir))
	const root = "/api/v1/remux"
	args := `{"kind":"video","dir":"/视频","name":"片子.mkv","force":true,"exact":true,"start":1.2,"play":"` + jobID(store.NewID()) + `"}`
	var j remuxJob
	rec := h.do("POST", root, args)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &j) != nil {
		t.Fatalf("启动失败：%d %s", rec.Code, rec.Body)
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline) && j.State != "done" && j.State != "failed"; {
		time.Sleep(40 * time.Millisecond)
		if err := json.Unmarshal(h.do("GET", root+"/"+j.ID, "").Body.Bytes(), &j); err != nil {
			t.Fatal(err)
		}
	}
	if j.State != "done" || j.Mode != "encode" || j.Start != 1.2 || math.Abs(j.Ready-1.8) > 0.3 {
		t.Fatalf("未从指定位置转码：%+v", j)
	}
	if names, err := filepath.Glob(filepath.Join(dir, "remux", "*.vtt")); err != nil || len(names) > 0 {
		t.Fatal("不应把部分字幕写入全片缓存")
	}
}

// 用稀疏关键帧验证：请求第十秒时实际读到第八秒附近，播放器必须拿到修正后的
// 时间轴。直接在一份有 AC3 音轨的 Main 10 片源上走完整 HTTP 播放流程。
func TestVideoMain10Seek(t *testing.T) {
	dir := t.TempDir()
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("没有 ffprobe")
	}
	src := filepath.Join(dir, "clip.mkv")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=duration=20:size=192x108:rate=24",
		"-f", "lavfi", "-i", "sine=duration=20", "-map", "0:v", "-map", "1:a", "-c:v", "libx265", "-pix_fmt", "yuv420p10le",
		"-x265-params", "log-level=error:frame-threads=1:pools=1:keyint=96:min-keyint=96:scenecut=0:open-gop=0", "-c:a", "ac3", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("无法生成 HEVC Main 10 样片：%v %s", err, b)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	h := videoHarness(t, dir, data)
	const root = "/api/v1/remux"
	const source = `{"kind":"file","dir":"/其他","name":"片子.mkv","codecs":["hevc","hevc10"]`
	start := func(at int) remuxJob {
		args := source
		if at > 0 {
			args += `,"exact":true,"start":` + strconv.Itoa(at) + `,"play":"` + jobID(store.NewID()) + `"`
		}
		rec := h.do("POST", root, args+"}")
		var j remuxJob
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &j) != nil {
			t.Fatalf("启动失败：%d %s", rec.Code, rec.Body)
		}
		return j
	}
	wait := func(j remuxJob, verifyLive bool) remuxJob {
		seen := false
		for j.State != "done" && j.State != "failed" && ctx.Err() == nil {
			time.Sleep(40 * time.Millisecond)
			if err := json.Unmarshal(h.do("GET", root+"/"+j.ID, "").Body.Bytes(), &j); err != nil {
				t.Fatal(err)
			}
			if verifyLive && !seen && j.Ready > 0 && j.State == "running" {
				seen = true
				if math.Abs(j.Start-8) > 0.25 || j.Progress <= 0 || j.Progress > 1 {
					t.Fatalf("未修正起点即发布了分片：%+v", j)
				}
				if rec := h.do("GET", root+"/"+j.ID+"/live.m3u8", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "chunks.mp4") {
					t.Fatalf("缺少播放清单：%s", rec.Body)
				}
				if rec := h.do("GET", "/api/v1/boot", ""); rec.Code != http.StatusOK {
					t.Fatalf("转码期间普通页面不可用：%d", rec.Code)
				}
			}
		}
		if j.State != "done" || verifyLive && !seen {
			t.Fatalf("没有正常边转边播：%+v", j)
		}
		return j
	}
	j := wait(start(10), true)
	if j.Mode != "copy" || math.Abs(j.Duration-20) > 0.25 || math.Abs(j.Ready-12) > 0.25 {
		t.Fatalf("片段参数错误：%+v", j)
	}
	rec := h.do("GET", root+"/"+j.ID+"/file", "")
	out := filepath.Join(dir, "clip.mp4")
	if rec.Code != 200 || os.WriteFile(out, rec.Body.Bytes(), 0600) != nil {
		t.Fatal("未取得转换后的片段")
	}
	info, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "stream=codec_name,codec_tag_string,pix_fmt", "-of", "csv=p=0", out).Output()
	if err != nil || !strings.Contains(string(info), "hevc,hvc1,yuv420p10le") || !strings.Contains(string(info), "aac") {
		t.Fatalf("未保留 Main 10 画面或未转换音轨：%s %v", info, err)
	}
	if again := start(14); again.ID != j.ID || again.State != "done" {
		t.Fatal("未复用已完成的片段")
	}
	full := wait(start(0), false)
	if full.ID == j.ID || full.Start != 0 || full.Ready < 19 {
		t.Fatal("离线请求误用了部分视频")
	}
	if again := start(10); again.ID != full.ID || again.State != "done" {
		t.Fatal("没有优先复用已完成的整片")
	}
	// 运行中磁盘上的文件被清理，旧任务仍在内存里。整片丢失时可以用片段，
	// 两者都丢失时必须重新转换，不能把已失效的 /file 交给播放器。
	if err := os.Remove(filepath.Join(dir, "remux", full.ID+".mp4")); err != nil {
		t.Fatal(err)
	}
	if again := start(14); again.ID != j.ID || again.State != "done" {
		t.Fatal("整片丢失后未改用可用片段")
	}
	if err := os.Remove(filepath.Join(dir, "remux", j.ID+".clip.mp4")); err != nil {
		t.Fatal(err)
	}
	rebuilt := wait(start(14), false)
	if rebuilt.ID == j.ID || rebuilt.ID == full.ID || h.do("GET", root+"/"+rebuilt.ID+"/file", "").Code != http.StatusOK {
		t.Fatal("丢失的缓存没有重新生成")
	}
}
