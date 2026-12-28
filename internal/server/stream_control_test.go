package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func TestStreamStopRanges(t *testing.T) {
	started, canceled := make(chan string, 8), make(chan string, 8)
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/fs/list":
			w.Write([]byte(`{"items":[{"name":"clip.mp4","size":32}]}`))
		case "/d/video/clip.mp4":
			span := r.Header.Get("Range")
			if span == "bytes=0-" { // 一条已开始传输，其他请求仍在等响应头。
				w.WriteHeader(http.StatusPartialContent)
				w.Write([]byte("a"))
				w.(http.Flusher).Flush()
			}
			started <- span
			select {
			case <-r.Context().Done():
				canceled <- span
			case <-release:
				w.Write([]byte("b"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(release)
	h := newHarness(t)
	if err := h.st.SetLumibox(store.Lumibox{URL: up.URL, Token: store.NewID(), Libraries: store.Libraries{Video: []string{"/video"}}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := h.au.startSession(rec, httptest.NewRequest("GET", "/", nil), "password", nil); err != nil {
		t.Fatal(err)
	}
	other := rec.Result().Cookies()[0]
	play := jobID("play")
	const base = "http://127.0.0.1:8660/api/v1/stream?kind=video&dir=/video&name=clip.mp4"
	for i, id := range []string{play, play, play, jobID("other"), ""} {
		req := httptest.NewRequest("GET", base, nil)
		if id != "" {
			req.URL.RawQuery += "&play=" + id
		}
		if i == 2 {
			req.AddCookie(other)
		} else {
			req.AddCookie(h.cookie)
		}
		req.Header.Set("Range", "bytes="+strconv.Itoa(i)+"-")
		wg.Go(func() {
			w := httptest.NewRecorder()
			h.h.ServeHTTP(w, req)
			if (i == 2 || i == 4) && w.Body.String() != "b" {
				t.Errorf("误停了其他会话或旧版请求 %d：%d", i, w.Code)
			}
		})
	}
	for range 5 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("并发请求没有全部抵达上游")
		}
	}
	for range 2 {
		if w := h.do("POST", "/api/v1/stream/stop?play="+play, ""); w.Code != http.StatusNoContent {
			t.Fatalf("停止应幂等：%d", w.Code)
		}
	}
	for range 2 {
		select {
		case span := <-canceled:
			if span != "bytes=0-" && span != "bytes=1-" {
				t.Fatalf("误停 %s", span)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("上游请求没有被取消")
		}
	}
	if w := h.do("POST", "/api/v1/auth/logout", "{}"); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	select {
	case span := <-canceled:
		if span != "bytes=3-" {
			t.Fatalf("退出登录误停了 %s", span)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("退出登录后仍在读取原片")
	}
}

func TestStreamStopGuardAndLateRequest(t *testing.T) {
	h := newHarness(t)
	const stop = "/api/v1/stream/stop"
	id := jobID("late")
	target := stop + "?play=" + id
	for _, suffix := range []string{"", "?play=", "?play=" + id[:31], "?play=" + strings.Repeat("F", 32), "?play=" + id + "&play=" + id} {
		if w := h.do("POST", stop+suffix, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("应拒绝错误编号：%d", w.Code)
		}
	}
	for _, auth := range []bool{false, true} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+target, nil)
		want := http.StatusUnauthorized
		req.Header.Set("Origin", "http://127.0.0.1:8660")
		if auth {
			req.AddCookie(h.cookie)
			req.Header.Set("Origin", "https://example.com")
			want = http.StatusForbidden
		}
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("登录和来源校验应返回 %d，得到 %d", want, rec.Code)
		}
	}
	if w := h.do("POST", target, ""); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	if w := h.do("GET", "/api/v1/stream?play="+id, ""); w.Code != http.StatusGone {
		t.Fatalf("停止信号先到，后续请求不应再查目录：%d", w.Code)
	}
	if w := h.do("GET", "/api/v1/stream?play=invalid", ""); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code)
	}
}

func TestStreamStopBounds(t *testing.T) {
	var s streamControl
	var ends []func()
	key := streamKey{session: store.NewID(), play: jobID("bounded")}
	for range maxStreamReads {
		_, end, code := s.begin(t.Context(), key)
		if code != 0 {
			t.Fatal(code)
		}
		ends = append(ends, end)
	}
	if _, _, code := s.begin(t.Context(), key); code != http.StatusTooManyRequests {
		t.Fatal("没有限制并发登记数")
	}
	for _, end := range ends {
		end()
	}
	if len(s.active) != 0 {
		t.Fatal("请求结束后没有清掉登记")
	}
	for i := range maxStreamStops + 1 {
		key.play = jobID(strconv.Itoa(i))
		s.stop(key)
	}
	if len(s.stopped) > maxStreamStops {
		t.Fatal("已停止记录数超过限制")
	}
	s.stopped[key] = time.Now().Add(-time.Second)
	_, end, code := s.begin(t.Context(), key)
	if code != 0 {
		t.Fatal("过期的停止记录不应再拦截请求")
	}
	end()
}

func TestStreamStopWhileStarting(t *testing.T) {
	var s streamControl
	key := streamKey{session: store.NewID(), play: jobID("racing")}
	gate, stopped := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			<-gate
			ctx, end, code := s.begin(t.Context(), key)
			if code == http.StatusGone {
				return
			}
			if code != 0 {
				t.Errorf("登记播放返回 %d", code)
				return
			}
			defer end()
			<-stopped
			if ctx.Err() == nil {
				t.Error("并发发起的请求漏掉了停止信号")
			}
		})
	}
	close(gate)
	s.stop(key)
	close(stopped)
	wg.Wait()
	if len(s.active) != 0 {
		t.Error("仍有活动请求")
	}
}
