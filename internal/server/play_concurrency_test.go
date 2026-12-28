package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 模拟上个页面的缩略图迟迟没传完，前台切到文件页仍能列出目录。
func TestSlowThumbnailsLeaveRoomForFiles(t *testing.T) {
	started := make(chan struct{}, upstreamN)
	token := store.NewID()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer "+token:
			w.WriteHeader(http.StatusUnauthorized)
		case strings.HasPrefix(r.URL.Path, "/t/"):
			w.Header().Set("Content-Type", "image/jpeg")
			w.(http.Flusher).Flush()
			started <- struct{}{}
			<-r.Context().Done()
		case r.URL.Path == "/api/v1/fs/list":
			w.Write([]byte(`{"items":[{"name":"片子.mkv"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	st, err := store.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLumibox(store.Lumibox{URL: up.URL, Token: token, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	a := newLB(Options{Store: st})
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	for i := range upstreamN {
		wg.Go(func() {
			req := httptest.NewRequestWithContext(ctx, "GET", "/api/v1/files/thumb?path=/"+strconv.Itoa(i)+".jpg", nil)
			a.fileThumb(httptest.NewRecorder(), req)
		})
	}
	for range upstreamN - 2 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("缩略图请求没有到达")
		}
	}
	listCtx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	rec := httptest.NewRecorder()
	a.files(rec, httptest.NewRequestWithContext(listCtx, "GET", "/api/v1/files?path=/", nil))
	if !strings.Contains(rec.Body.String(), "片子.mkv") {
		t.Fatalf("前台列目录被阻塞：%d %s", rec.Code, rec.Body)
	}
	if len(started) != 0 {
		t.Fatal("缩略图没有为前台留出两个名额")
	}
	cancel()
	wg.Wait()
	if len(a.slots) != 0 || len(a.previews) != 0 {
		t.Fatal("取消缩略图后仍然占用名额")
	}
}

func TestCancelledFrameDoesNotQueue(t *testing.T) {
	r := newRemuxer(RemuxOptions{})
	r.o.Dir = t.TempDir()
	for range cap(r.frameSlot) {
		r.frameSlot <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.frame(ctx, nil, "/clip.mkv", jobID("frame")); err != context.Canceled {
		t.Fatalf("应该取消等待，得到 %v", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.frameJobs) != 0 {
		t.Fatal("离开页面后仍然排队等截帧")
	}
}

// 转换完成或取消时，连同还在等待源文件响应的本地代理一起结束。
func TestRemuxTicketStopsOpenReads(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer up.Close()
	r := newRemuxer(RemuxOptions{})
	r.inURL = "/in/"
	src, done := r.ticket(remuxSource{c: lumibox.New(up.URL, store.NewID()), file: "/clip.mkv"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go r.serveSource(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", src, nil))
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("没有发起源文件请求")
	}
	done()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("票据已关闭，源文件请求仍在等待")
	}
}
