package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func TestHomeBackdrop(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", `{"id":900001,"title":"雾港","poster_path":"/poster.png","backdrop_path":"/wide.png"}`)
	s.png("/t/p/w500/poster.png", "/t/p/w1280/wide.png")
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": files("雾港.mp4")}))
	a.choose(t, "video", "/影视", "雾港.mp4", "tmdb", "movie:900001")
	if err := a.o.Store.Update(func(st *store.State) {
		st.Progress = []store.Progress{{Kind: "video", Dir: "/影视", Name: "雾港.mp4", Pos: 130, Total: 2400}}
	}); err != nil {
		t.Fatal(err)
	}
	added, watching := a.added(context.Background()), a.recents(context.Background(), maxContinue)
	a.homeBackdrops(added, watching)
	if len(added) != 1 || len(watching) != 1 || added[0].Backdrop != watching[0].Backdrop || !strings.HasPrefix(added[0].Backdrop, "/api/v1/cover?") {
		t.Fatalf("首页横图不一致：%+v / %+v", added, watching)
	}
	if s.count("/3/") != 1 || s.count("/t/p/w1280") != 0 || strings.Contains(added[0].Backdrop, s.URL) {
		t.Fatal("列首页不应重新查询或下载横图，也不能透出资料站地址")
	}
	for _, tc := range []struct{ url, suffix string }{
		{added[0].Backdrop, "/t/p/w1280/wide.png"},
		{watching[0].Backdrop, "/t/p/w1280/wide.png"},
		{added[0].Cover, "/t/p/w500/poster.png"},
	} {
		if rec := call(a.cover, "GET", tc.url, nil); rec.Code != 200 || !strings.HasSuffix(rec.Body.String(), tc.suffix) {
			t.Fatalf("图片不对：%d %q", rec.Code, rec.Body.String())
		}
	}
	if s.count("/t/p/w1280") != 1 || s.count("/3/") != 1 {
		t.Fatal("横图没有使用缓存")
	}
	infos, err := store.OpenInfos(a.o.Store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	it, _ := infos.Get("video", "/影视", "雾港.mp4")
	if im, ok := infos.Image(store.ImageFile(it.Backdrop)); !ok || !im.Cover || !strings.HasSuffix(im.URL, "/w1280/wide.png") {
		t.Fatal("重开资料库后横图丢失")
	}
}

func TestBackdropLookup(t *testing.T) {
	s := newSite(t)
	s.body("/3/tv/1", `{"id":1,"backdrop_path":"/series.png","name":"不应改名"}`)
	s.body("/3/movie/2", `{"id":2,"backdrop_path":null}`)
	s.body("/3/movie/3", `{"id":3,"backdrop_path":"//example.com/foo.png"}`)
	s.png("/t/p/w1280/series.png")
	a := infoHarness(t, newDrive(t, nil))
	cfg := a.o.Store.Lumibox()
	var items []Item
	for _, id := range []string{"tv:1", "movie:2", "movie:3"} {
		it := store.Info{Kind: "video", Connection: cfg.Connection, Source: "tmdb", SourceID: id, Dir: "/影视", Name: "影片" + id, Title: "原片名"}
		if err := a.o.Infos.Put(it); err != nil {
			t.Fatal(err)
		}
		items = append(items, Item{Kind: it.Kind, Dir: it.Dir, ID: it.Name})
	}
	a.homeBackdrops(items)
	if s.count("/") != 0 {
		t.Fatal("老作品只能在用到横图时补查")
	}
	u, _ := url.Parse(items[0].Backdrop)
	q := u.Query()
	q.Del("scope")
	if rec := call(a.cover, "GET", u.Path+"?"+q.Encode(), nil); rec.Code != 404 || s.count("/") != 0 {
		t.Fatal("缺少连接范围时不得查询")
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := call(a.cover, "GET", items[0].Backdrop, nil); rec.Code != http.StatusOK {
				t.Errorf("补查老剧集横图失败：%d", rec.Code)
			}
		}()
	}
	wg.Wait()
	for _, item := range items[1:] {
		for range 2 {
			if rec := call(a.cover, "GET", item.Backdrop, nil); rec.Code != 404 {
				t.Fatalf("不应返回横图：%d", rec.Code)
			}
		}
	}
	if s.count("/3/") != 3 || s.count("/t/p/") != 1 {
		t.Fatal("同一条资料不应重复联网")
	}
	it, _ := a.o.Infos.Get("video", "/影视", items[0].ID)
	if it.Title != "原片名" || it.Backdrop == "" {
		t.Fatal("只允许补上横图")
	}
	cfg.User = "other"
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if rec := call(a.cover, "GET", items[0].Backdrop, nil); rec.Code != 404 {
		t.Fatal("切换网盘后旧地址不应仍然可用")
	}
}

func TestBackdropLookupRematch(t *testing.T) {
	s := newSite(t)
	started, release := make(chan struct{}), make(chan struct{})
	s.HandleFunc("GET /3/movie/8", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Write([]byte(`{"id":8,"backdrop_path":"/old.png"}`))
	})
	a := infoHarness(t, newDrive(t, nil))
	var unblock sync.Once
	resume := func() { unblock.Do(func() { close(release) }) }
	defer resume()
	it := store.Info{Kind: "video", Connection: a.o.Store.Lumibox().Connection, Source: "tmdb", SourceID: "movie:8", Dir: "/影视", Name: "新片"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	items := []Item{{Kind: it.Kind, Dir: it.Dir, ID: it.Name}}
	a.homeBackdrops(items)
	got := make(chan int, 1)
	go func() { got <- call(a.cover, "GET", items[0].Backdrop, nil).Code }()
	select {
	case <-started:
	case code := <-got:
		t.Fatalf("没有启动补查，状态码 %d", code)
	}
	it.SourceID = "movie:9"
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	resume()
	if code := <-got; code != 404 {
		t.Fatalf("不应返回旧作品的横图：%d", code)
	}
	a.waitInfo()
	now, _ := a.o.Infos.Get(it.Kind, it.Dir, it.Name)
	if now.SourceID != it.SourceID || now.Backdrop != "" || now.BackdropAt != 0 || s.count("/t/p/") != 0 {
		t.Fatal("补查不能覆盖后来选择的作品或下载旧图")
	}
}
