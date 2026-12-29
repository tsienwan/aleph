package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVideoPolicy(t *testing.T) {
	if policy, ok := (videoRequest{Codecs: []string{"vp9", "h264", "vp9"}}).policy(); !ok || policy != "allow:h264,vp9" {
		t.Fatalf("设备能力归一化失败：%s", policy)
	}
	if _, ok := (videoRequest{Codecs: []string{"unknown"}}).policy(); ok {
		t.Fatal("接受了未知编码")
	}
	if policy, ok := (videoRequest{Codecs: []string{}}).policy(); !ok || policy != "allow:" {
		t.Fatal("没有可用解码器时不应自动复制轨道")
	}
	var poster probeStream
	poster.Type, poster.Codec, poster.Disposition.Attached = "video", "mjpeg", 1
	for _, tc := range []struct {
		codec, pixel, audio  string
		channels             int
		policy, mode, option string
	}{
		{"h264", "yuv420p", "aac", 2, "allow:h264", "copy", "-c:a copy -bsf:a aac_adtstoasc"},
		{"hevc", "yuv420p", "ac3", 6, "allow:hevc", "copy", "-tag:v hvc1 -c:a aac"},
		{"hevc", "yuv420p10le", "ac3", 6, "allow:hevc10", "copy", "-tag:v hvc1 -c:a aac"},
		{"hevc", "yuv420p10le", "ac3", 6, "allow:hevc", "encode", "-c:v libx264"},
		{"hevc", "yuv420p10le", "ac3", 6, "auto", "encode", "-c:v libx264"},
		{"hevc", "yuv420p12le", "ac3", 6, "allow:hevc,hevc10", "encode", "-c:v libx264"},
		{"hevc", "yuv420p10le", "ac3", 6, "force", "encode", "-c:v libx264"},
		{"hevc", "yuv420p", "aac", 6, "allow:h264", "encode", "-c:a aac -ac 2"},
		{"h264", "yuv420p10le", "aac", 2, "allow:h264", "encode", "-c:v libx264"},
		{"av1", "yuv420p", "aac", 2, "force", "encode", "-c:a aac"},
		{"vp9", "yuv420p", "opus", 2, "allow:", "encode", "-c:v libx264"},
	} {
		p := probeInfo{Streams: []probeStream{poster, {Type: "video", Codec: tc.codec, PixFmt: tc.pixel}, {Type: "audio", Codec: tc.audio, Channels: tc.channels}}}
		args, mode, err := videoArgs(p, "source", "video", "index", tc.policy)
		got := strings.Join(args, " ")
		if err != nil || mode != tc.mode || !strings.Contains(got, tc.option) || !strings.Contains(got, "-hls_segment_type fmp4") {
			t.Errorf("转换策略 %v：%v %s %s", tc, err, mode, got)
		}
	}
}

func TestLiveManifest(t *testing.T) {
	const source = "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MAP:URI=\"untrusted\",BYTERANGE=\"4@0\"\n#EXTINF:2.0,\n#EXT-X-BYTERANGE:5@4\nuntrusted\n"
	for _, done := range []bool{false, true} {
		text, n, sec, _ := liveManifest([]byte(source), 10, done)
		if n != 9 || sec != 2 || strings.Contains(text, "untrusted") || strings.Count(text, "chunks.mp4") != 2 || strings.Contains(text, "#EXT-X-ENDLIST") != done {
			t.Fatalf("异常播放列表 %s %d %.2f", text, n, sec)
		}
	}
	for _, bad := range []string{strings.Replace(source, "5@4", "5@3", 1), strings.Replace(source, "5@4", "6@4", 1), strings.Replace(source, "2.0", "NaN", 1), strings.Replace(source, "4@0", "4@1", 1)} {
		if text, n, _, _ := liveManifest([]byte(bad), 9, false); text != "" || n != 0 {
			t.Errorf("误发不完整或不连续的分片 %s", text)
		}
	}
}

type stopAfterFlush struct {
	*httptest.ResponseRecorder
	stop context.CancelFunc
}

func TestLivePlaylistStart(t *testing.T) {
	const source = "#EXT-X-TARGETDURATION:2\n#EXT-X-MAP:URI=\"x\",BYTERANGE=\"4@0\"\n" +
		"#EXTINF:2,\n#EXT-X-BYTERANGE:3@4\n#EXTINF:2,\n#EXT-X-BYTERANGE:3@7\n" +
		"#EXTINF:2,\n#EXT-X-BYTERANGE:3@10\n#EXTINF:2,\n#EXT-X-BYTERANGE:3@13\n"
	r := newRemuxer(RemuxOptions{})
	a := &lb{rx: r}
	id := jobID("playlist")
	for _, done := range []bool{false, true} {
		text, _, duration, _ := liveManifest([]byte(source), 16, done)
		j := &remuxJob{ID: id, State: "running", Start: 398, Ready: duration, live: &liveIndex{manifest: text}, valid: func() bool { return true }}
		r.jobs[id] = j
		for _, tc := range []struct{ query, start string }{
			{"?at=1.25", "1.250000,PRECISE=YES"}, {"", "0"}, {"?at=0", "0"},
			{"?at=2", "2.000000,PRECISE=YES"}, {"?at=7", "7.000000,PRECISE=YES"},
			{"?at=399", ""}, {"?at=8", ""}, {"?at=-1", ""}, {"?at=NaN", ""}, {"?at=Inf", ""},
			{"?at=1&at=2", ""}, {"?at=1%0A", ""}, {"?at=", ""},
		} {
			q := httptest.NewRequest("GET", "/"+tc.query, nil)
			q.SetPathValue("id", id)
			rec := httptest.NewRecorder()
			a.livePlaylist(rec, q)
			want := tc.start
			if tc.query == "?at=7" && !done {
				want = "0"
			}
			if want == "" {
				if rec.Code != 416 || rec.Body.Len() != 0 {
					t.Errorf("错误起点 %s 返回 %d", tc.query, rec.Code)
				}
				continue
			}
			expected := strings.Replace(text, "TIME-OFFSET=0\n", "TIME-OFFSET="+want+"\n", 1)
			if rec.Code != 200 || rec.Body.String() != expected || j.live.manifest != text {
				t.Errorf("起点 %s 未按请求隔离或误改了清单：%s", tc.query, rec.Body.String())
			}
		}
	}
}

func (w stopAfterFlush) Flush() {
	w.ResponseRecorder.Flush()
	w.stop()
}

// 续播任务从第 72 秒开始。跳到第 77 秒，只需初始化段和相对第 4 秒的关键帧之后的数据。
func TestLiveVideoSeek(t *testing.T) {
	const source = "#EXT-X-MAP:URI=\"x\",BYTERANGE=\"4@0\"\n" +
		"#EXTINF:2,\n#EXT-X-BYTERANGE:3@4\n#EXTINF:2,\n#EXT-X-BYTERANGE:3@7\n#EXTINF:2,\n#EXT-X-BYTERANGE:3@10\n"
	_, size, duration, points := liveManifest([]byte(source), 14, false)
	r := newRemuxer(RemuxOptions{})
	r.o.Dir = t.TempDir()
	a := &lb{rx: r}
	id := jobID("seek")
	j := &remuxJob{ID: id, State: "running", Start: 72, Ready: duration, live: &liveIndex{size: size, points: points}, valid: func() bool { return true }}
	r.jobs[id] = j
	if err := os.WriteFile(r.path(j)+".part", []byte("initAAABBBCCCx"), 0600); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string]string{"0": "initAAABBBCCC", "1.999": "initAAABBBCCC", "2": "initBBBCCC", "5": "initCCC", "6": "", "-1": "", "NaN": "", "Inf": "", "bad": ""} {
		ctx, cancel := context.WithCancel(t.Context())
		q := httptest.NewRequestWithContext(ctx, "GET", "/?at="+at, nil)
		q.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		// 首批数据写完即断开，不影响后台任务及其他读者。
		a.liveVideo(stopAfterFlush{rec, cancel}, q)
		cancel()
		if rec.Body.String() != want || (rec.Code == 416) != (want == "") || j.State != "running" || j.Ready != 6 {
			t.Errorf("定位 %s：%d %q，任务状态 %s 进度 %.2f", at, rec.Code, rec.Body, j.State, j.Ready)
		}
	}
}

func TestLiveVideoRanges(t *testing.T) {
	r := newRemuxer(RemuxOptions{})
	r.o.Dir = t.TempDir()
	a := &lb{rx: r}
	id := jobID("test")
	j := &remuxJob{ID: id, State: "running", Ready: 1, live: &liveIndex{size: 4}, valid: func() bool { return true }}
	r.jobs[id] = j
	if err := os.WriteFile(r.path(j)+".part", []byte("abcdefgh"), 0600); err != nil {
		t.Fatal(err)
	}
	q := httptest.NewRequest("GET", "/", nil)
	q.SetPathValue("id", id)
	q.Header.Set("Range", "bytes=1-7")
	rec := httptest.NewRecorder()
	a.liveChunks(rec, q)
	if rec.Code != 206 || rec.Body.String() != "bcd" || rec.Header().Get("Content-Range") != "bytes 1-3/4" {
		t.Fatalf("分片越界 %d %s", rec.Code, rec.Body)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.SetPathValue("id", id)
		a.liveVideo(w, req)
	}))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 4)
	if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != "abcd" || res.ContentLength >= 0 {
		t.Fatalf("首片没有及时到达：%q %v", b, err)
	}
	j.live.mu.Lock()
	j.live.size = 8
	j.live.mu.Unlock()
	r.update(j, func(j *remuxJob) { j.State = "done" })
	rest, err := io.ReadAll(res.Body)
	if err != nil || string(rest) != "efgh" {
		t.Fatalf("尾片错误：%q %v", rest, err)
	}
}

func TestVideoSharedStop(t *testing.T) {
	r := newRemuxer(RemuxOptions{})
	r.o.Dir = t.TempDir()
	for range cap(r.probeSlot) {
		r.probeSlot <- struct{}{}
	}
	src := videoSource{key: "same"}
	valid := func() bool { return true }
	attach := func(session string) remuxJob {
		ctx, release, status := r.viewers.begin(context.Background(), streamKey{session, "play"})
		if status != 0 {
			t.Fatal(status)
		}
		j, ok := r.start(src, "force", 0, false, valid, ctx, release)
		if !ok {
			t.Fatal("没有创建任务")
		}
		return j
	}
	j, k := attach("first"), attach("second")
	if j.ctx != k.ctx {
		t.Fatal("相同任务未共享")
	}
	r.viewers.stopSession("first")
	waitFor := func(want int) {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if st, _ := r.get(j.ID); st.viewers == want {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("等待观看者释放超时")
	}
	waitFor(1)
	if j.ctx.Err() != nil {
		t.Fatal("其他设备的播放被取消")
	}
	r.viewers.stop(streamKey{"second", "play"})
	waitFor(0)
	if j.ctx.Err() == nil {
		t.Fatal("最后一个观看者离开后仍在转换")
	}
	next := attach("third")
	if next.ctx == j.ctx || next.ctx.Err() != nil {
		t.Fatal("重新打开时误用了已取消的任务")
	}
	r.viewers.stopSession("third")
	waitFor(0)
}

func TestVideoFileProbeAndForce(t *testing.T) {
	dir := t.TempDir()
	h := videoHarness(t, dir, testVideo(t, dir))
	const root = "/api/v1/remux"
	const args = `{"kind":"file","dir":"/其他","name":"片子.mkv","force":true,"play":"1234567890abcdef1234567890abcdef"}`
	for _, bad := range []string{
		strings.Replace(args, `"force"`, `"playback_key":"old","force"`, 1),
		strings.Replace(args, "/其他", "/其他/../视频", 1),
		strings.Replace(args, "片子.mkv", "../片子.mkv", 1),
		strings.Replace(args, "file", "video", 1),
		strings.Replace(args, `"force"`, `"part":"越界.mkv","force"`, 1),
	} {
		if rec := h.do("POST", root+"/probe", bad); rec.Code == 200 {
			t.Fatalf("错误放行：%s", bad)
		}
	}
	if rec := h.do("GET", "/api/v1/stream?kind=file&dir=/其他&name=片子.mkv&playback_key=wrong&play=1234567890abcdef1234567890abcdef", ""); rec.Code != 404 {
		t.Fatalf("旧文件标识不应播放新文件：%d", rec.Code)
	}
	probe := h.do("POST", root+"/probe", args)
	if probe.Code != 200 || !strings.Contains(probe.Body.String(), `"video":"h264"`) || !strings.Contains(probe.Body.String(), `"audio":"ac3"`) {
		t.Fatalf("探测失败 %d %s", probe.Code, probe.Body)
	}
	var j remuxJob
	rec := h.do("POST", root, args)
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &j) != nil || !validRemuxID(j.ID) {
		t.Fatalf("启动失败 %d %s", rec.Code, rec.Body)
	}
	base := root + "/" + j.ID
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline) && j.State != "done" && j.State != "failed"; {
		time.Sleep(40 * time.Millisecond)
		if err := json.Unmarshal(h.do("GET", base, "").Body.Bytes(), &j); err != nil {
			t.Fatal(err)
		}
	}
	if j.State != "done" || j.Mode != "encode" || j.Ready < 2 || j.Duration < 2 {
		t.Fatalf("强制转换失败：%+v", j)
	}
	playlist := h.do("GET", base+"/live.m3u8", "")
	if !strings.Contains(playlist.Body.String(), "#EXT-X-ENDLIST") || !strings.Contains(playlist.Body.String(), "chunks.mp4") || strings.Contains(playlist.Body.String(), ".part") {
		t.Fatal(playlist.Body)
	}
	cfg := h.st.Lumibox()
	cfg.Scopes = []string{"/视频"}
	if err := h.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "/file", "/live.mp4", "/live.m3u8", "/chunks.mp4"} {
		if rec := h.do("GET", base+suffix, ""); rec.Code != 404 {
			t.Errorf("收回访问权限后 %s 仍可用：%d", suffix, rec.Code)
		}
	}
	cfg.Scopes = []string{"/"}
	cfg.Token += "2"
	if err := h.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if rec := h.do("GET", base+"/file", ""); rec.Code != 404 {
		t.Fatalf("新连接能访问旧转换：%d", rec.Code)
	}
}

func TestVideoDefaultAudio(t *testing.T) {
	second := probeStream{Type: "audio", Codec: "ac3", Channels: 6}
	second.Disposition.Default = 1
	p := probeInfo{Streams: []probeStream{{Type: "video", Codec: "h264"}, {Type: "audio", Codec: "aac"}, second}}
	_, audio := p.tracks()
	args, _, err := videoArgs(p, "source", "video", "index", "allow:h264")
	if err != nil || audio.Codec != "ac3" || !strings.Contains(strings.Join(args, " "), "-map 0:a:1?") || !strings.Contains(strings.Join(args, " "), "-c:a aac") {
		t.Fatalf("默认音轨没有与实际转换一致：%+v %v %v", audio, args, err)
	}
}

func TestVideoProbeQueue(t *testing.T) {
	r := newRemuxer(RemuxOptions{})
	r.probeSlot <- struct{}{}
	r.probeSlot <- struct{}{}
	first, stop := context.WithCancel(t.Context())
	defer stop()
	result := make(chan error, 2)
	probe := func(ctx context.Context) { _, err := r.inspect(ctx, nil, "test", "same"); result <- err }
	go probe(first)
	other, leave := context.WithCancel(t.Context())
	defer leave()
	go probe(other)
	wait := func(n int) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			r.mu.Lock()
			q := r.probing["same"]
			matched := n == 0 && q == nil || q != nil && q.users == n
			r.mu.Unlock()
			if matched {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("等待中的探测数与预期不符：%d", n)
	}
	wait(2)
	stop()
	if err := <-result; err != context.Canceled {
		t.Fatal(err)
	}
	wait(1)
	leave()
	if err := <-result; err != context.Canceled {
		t.Fatal(err)
	}
	wait(0)
}
