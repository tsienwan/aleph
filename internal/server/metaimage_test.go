package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// png 让一个路径回一张图片，内容各不相同。
func (s *site) png(paths ...string) {
	for _, p := range paths {
		s.HandleFunc("GET "+p, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(pngHead + p)) })
	}
}

// infoLB 返回能直接调处理函数的 lb，资料库是空的。
func infoLB(t *testing.T) (*lb, *harness) {
	t.Helper()
	h := newHarness(t)
	infos, err := store.OpenInfos(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	wait := imageWait
	t.Cleanup(func() { imageWait = wait })
	return newLB(Options{Store: h.st, Infos: infos}), h
}

func (a *lb) getImage(ctx context.Context, file string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	a.metaImage(rec, httptest.NewRequest("GET", "/api/v1/meta/image?"+url.Values{"f": {file}}.Encode(), nil).WithContext(ctx))
	return rec
}

// cast 存一部作品，里面每个人的照片是一个路径。
func putCast(t *testing.T, a *lb, name string, photos ...string) (files []string) {
	t.Helper()
	it := store.Info{Kind: "video", Dir: "/影视", Name: name, Title: name}
	people := []store.Person{}
	for _, p := range photos {
		ref := "tmdb:" + p
		it.People = append(it.People, store.Credit{Ref: ref})
		people = append(people, store.Person{Ref: ref, Name: p, Photo: p})
		files = append(files, store.ImageFile(p))
	}
	if err := a.o.Infos.Put(it, people...); err != nil {
		t.Fatal(err)
	}
	return files
}

// 同一张照片用在两部作品里、几个页面同时要，只下一次；第一个走了也照样下完。
func TestImageOnce(t *testing.T) {
	s := newSite(t)
	a, _ := infoLB(t)
	hold := make(chan struct{})
	s.HandleFunc("GET /a.jpg", func(w http.ResponseWriter, r *http.Request) { <-hold; w.Write([]byte(pngHead)) })
	file := putCast(t, a, "甲", s.URL+"/a.jpg")[0]
	putCast(t, a, "乙", s.URL+"/a.jpg")
	for _, name := range []string{"甲", "乙"} {
		it, _ := a.o.Infos.Get("video", "/影视", name)
		a.pics.prefetch(it)
	}
	gone, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { a.getImage(gone, file) })
	codes := make([]int, 5)
	for i := range codes {
		wg.Go(func() { codes[i] = a.getImage(context.Background(), file).Code })
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	close(hold)
	wg.Wait()
	for _, c := range codes {
		if c != 200 {
			t.Fatalf("应该都拿到：%v", codes)
		}
	}
	rec := a.getImage(context.Background(), file)
	if s.count("/a.jpg") != 1 || rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("应该只下一次：%d 次，%v", s.count("/a.jpg"), rec.Header())
	}
}

// 网站半天不回：接口等一小会儿就回 404，不缓存；后台下完以后再问就有。
func TestImageSlow(t *testing.T) {
	s := newSite(t)
	a, _ := infoLB(t)
	imageWait = 30 * time.Millisecond
	hold := make(chan struct{})
	s.HandleFunc("GET /slow.jpg", func(w http.ResponseWriter, r *http.Request) { <-hold; w.Write([]byte(pngHead)) })
	file := putCast(t, a, "甲", s.URL+"/slow.jpg")[0]
	at := time.Now()
	rec := a.getImage(context.Background(), file)
	if rec.Code != 404 || rec.Header().Get("Cache-Control") != "no-store" || time.Since(at) > 2*time.Second {
		t.Fatalf("应该很快回 404：%d %v %v", rec.Code, rec.Header(), time.Since(at))
	}
	done := a.pics.want(s.URL+"/slow.jpg", maxPhoto, false)
	close(hold)
	<-done
	if rec := a.getImage(context.Background(), file); rec.Code != 200 || s.count("/slow.jpg") != 1 {
		t.Fatalf("下完以后应该有了：%d", rec.Code)
	}
}

// 图片网站连不上：16 张图只引发几次请求，过一阵才再试；网站说没有的那一张，别的照样能取。
func TestImageDown(t *testing.T) {
	s := newSite(t)
	a, _ := infoLB(t)
	var ok atomic.Bool
	s.HandleFunc("GET /x/", func(w http.ResponseWriter, r *http.Request) {
		if !ok.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(pngHead))
	})
	photos := []string{}
	for i := range 16 {
		photos = append(photos, fmt.Sprintf("%s/x/%d.jpg", s.URL, i))
	}
	files := putCast(t, a, "甲", photos...)
	all := func() (n int) {
		var wg sync.WaitGroup
		var got atomic.Int32
		for _, f := range files {
			wg.Go(func() {
				if a.getImage(context.Background(), f).Code == 200 {
					got.Add(1)
				}
			})
		}
		wg.Wait()
		return int(got.Load())
	}
	if n := all(); n != 0 || s.count("/x/") > imageSlots {
		t.Fatalf("连不上时不该每张都去试：%d 次", s.count("/x/"))
	}
	ok.Store(true)
	before := s.count("/x/")
	if all(); s.count("/x/") != before {
		t.Fatal("刚失败过，不该马上再试")
	}
	a.pics.rest = rests{} // 过了十分钟
	if n := all(); n != 16 {
		t.Fatalf("恢复以后应该都有，得到 %d", n)
	}
	// 网站上没有的只试一次，不影响同一个网站上别的
	s.png("/have.jpg")
	files = putCast(t, a, "乙", s.URL+"/none.jpg", s.URL+"/have.jpg")
	for range 2 {
		if n := all(); n != 1 || s.count("/none.jpg") != 1 {
			t.Fatalf("没有的那张不该反复试：%d %d", n, s.count("/none.jpg"))
		}
	}
}

// 只发资料里用着的图；说是图片、内容不是的不收；不认识的主机不去。
func TestImageRefused(t *testing.T) {
	s := newSite(t)
	a, _ := infoLB(t)
	s.HandleFunc("GET /bad/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte(map[string]string{
			"/bad/html": "<!doctype html><script>alert(1)</script>", "/bad/svg": `<svg xmlns="http://www.w3.org/2000/svg" onload="x()"/>`,
			"/bad/big": pngHead + strings.Repeat("x", maxPhoto),
		}[r.URL.Path]))
	})
	files := putCast(t, a, "甲", s.URL+"/bad/html", s.URL+"/bad/svg", s.URL+"/bad/big", "http://example.com/a.jpg", "file:///etc/passwd")
	s.png("/lonely.jpg")
	a.o.Infos.PutImage(store.ImageFile(s.URL+"/lonely.jpg"), []byte(pngHead))
	files = append(files, store.ImageFile(s.URL+"/lonely.jpg"), "../index.json", "index.json", "", files[0]+"/../people.json")
	for _, f := range files {
		if rec := a.getImage(context.Background(), f); rec.Code != 404 {
			t.Errorf("%s 不该发出去：%d %q", f, rec.Code, rec.Body)
		}
	}
	if n := s.count("/bad/"); n != 3 {
		t.Fatalf("应该只要过三次：%d", n)
	}
}

// 封面还没取到时先用 Lumibox 里的顶着，但不让浏览器存下来；取到以后换成选的那张。
func TestCoverLater(t *testing.T) {
	s := newSite(t)
	lbx := fakeLumibox(t)
	defer lbx.Close()
	a, h := infoLB(t)
	h.connect(lbx.URL)
	hold := make(chan struct{})
	s.HandleFunc("GET /c.jpg", func(w http.ResponseWriter, r *http.Request) { <-hold; w.Write([]byte(pngHead + "选的")) })
	a.o.Infos.Put(store.Info{Kind: "comic", Dir: "/漫画", Name: "星港漫游", Cover: s.URL + "/c.jpg", Updated: 5})
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		a.cover(rec, httptest.NewRequest("GET", "/api/v1/cover?"+url.Values{"kind": {"comic"}, "dir": {"/漫画"}, "name": {"星港漫游"}, "v": {"m5"}}.Encode(), nil))
		return rec
	}
	imageWait = 10 * time.Millisecond
	if rec := get(); rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "选的") {
		t.Fatalf("应该先用 Lumibox 里的顶着：%d %v", rec.Code, rec.Header())
	}
	done := a.pics.want(s.URL+"/c.jpg", maxMetaImage, false)
	close(hold)
	<-done
	if rec := get(); !strings.Contains(rec.Body.String(), "选的") || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("取到以后应该换成选的那张：%v", rec.Header())
	}
}
