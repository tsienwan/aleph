package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/kindle"
	"github.com/tsienwan/aleph/internal/lumibox"
)

// 用同一份已解析的页表模拟阅读器和预读同时打开一页。
func kindlePageSource(t *testing.T, pic []byte, serve http.HandlerFunc) (*lb, target, *kindleIndex) {
	t.Helper()
	const offset = 1 << 20
	size := int64(len(pic))
	a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-%d", offset, offset+size-1) || r.Header.Get("If-Range") != `"v1"` {
			t.Error("未按页表和版本获取单页")
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+size-1, offset+size))
		serve(w, r)
	})))
	cfg := a.o.Store.Lumibox()
	tg := target{c: lumibox.New(cfg.URL, cfg.Token), kind: "comic", dir: "/漫画", full: "/漫画/书.azw3",
		e: lumibox.Entry{Name: "书.azw3", Size: offset + size, Mtime: 1}}
	f, err := a.kindleFile(t.Context(), tg, tg.full)
	if err != nil {
		t.Fatal(err)
	}
	f.etag = `"v1"`
	return a, tg, &kindleIndex{kindleFile: f, pages: []kindle.Page{{Offset: offset, Size: size}}}
}

func TestKindleSharedPageCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{}, 2)
	unblock := make(chan struct{}, 1)
	var reads atomic.Int32
	_, pic, _ := kindleFixture(t, 8)
	a, tg, idx := kindlePageSource(t, pic, func(w http.ResponseWriter, r *http.Request) {
		switch reads.Add(1) {
		case 1, 2:
			started <- struct{}{}
			select {
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			case <-unblock:
			}
		}
		w.WriteHeader(http.StatusPartialContent)
		w.Write(pic)
	})
	open := func(c context.Context) <-chan error {
		done := make(chan error, 1)
		go func() {
			got, mime, err := a.kindlePage(c, tg, idx, 0)
			if err == nil && (mime != "image/jpeg" || !bytes.Equal(got, pic)) {
				t.Error("读出的页面与原图不一致")
			}
			done <- err
		}()
		return done
	}
	wait := func() {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("未开始读取页面")
		}
	}
	prefetch, stop := context.WithCancel(ctx)
	defer stop()
	first := open(prefetch)
	wait()
	second := open(ctx)
	for {
		a.bookBuilds.mu.Lock()
		joined := false
		for _, b := range a.bookBuilds.m {
			joined = b.waiters == 2
		}
		a.bookBuilds.mu.Unlock()
		if joined {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("同一页未共用读取任务")
		}
		time.Sleep(time.Millisecond)
	}
	stop()
	if err := <-first; err != context.Canceled {
		t.Fatalf("预读取消返回 %v", err)
	}
	unblock <- struct{}{}
	if err := <-second; err != nil || reads.Load() != 1 {
		t.Fatalf("预读取消影响了同页阅读 %v，读取 %d 次", err, reads.Load())
	}
	only, leave := context.WithCancel(ctx)
	defer leave()
	third := open(only)
	wait()
	leave()
	if err := <-third; err != context.Canceled || len(a.bookReads) != 0 || len(a.slots) != 0 {
		t.Fatalf("取消同页最后一个请求后未释放名额 %v", err)
	}
	if err := <-open(ctx); err != nil || reads.Load() != 3 {
		t.Fatalf("新请求复用了已取消的读取 %v", err)
	}
}

func TestKindlePageRetry(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int32
		ok   bool
	}{
		{"部分中断", 2, true},
		{"网关错误", 2, true},
		{"持续失败", 2, false},
		{"权限不足", 1, false},
		{"范围错位", 1, false},
		{"版本变化", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			_, pic, _ := kindleFixture(t, 8)
			a, tg, idx := kindlePageSource(t, pic, func(w http.ResponseWriter, r *http.Request) {
				if reads.Add(1) == 1 || tc.name == "持续失败" {
					switch tc.name {
					case "部分中断":
						w.Header().Set("Content-Length", fmt.Sprint(len(pic)))
						w.WriteHeader(http.StatusPartialContent)
						w.Write(pic[:8])
						return
					case "网关错误", "持续失败":
						w.WriteHeader(http.StatusBadGateway)
						return
					case "权限不足":
						w.WriteHeader(http.StatusForbidden)
						return
					case "范围错位":
						w.Header().Set("Content-Range", "bytes 0-9/10")
					case "版本变化":
						w.Header().Set("ETag", `"v2"`)
					}
				}
				w.WriteHeader(http.StatusPartialContent)
				w.Write(pic)
			})
			got, _, err := a.kindlePage(t.Context(), tg, idx, 0)
			if (err == nil) != tc.ok || tc.ok && !bytes.Equal(got, pic) || reads.Load() != tc.want {
				t.Fatalf("读取 %d 次，错误 %v", reads.Load(), err)
			}
		})
	}
}
