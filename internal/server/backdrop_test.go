package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func TestMediaVideoBackdrops(t *testing.T) {
	s := newSite(t)
	s.png("/t/p/w1280/wide.png")
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("雾港/"), "/影视二": {}})
	a := infoHarness(t, d)
	cfg := a.o.Store.Lumibox()
	it := store.Info{Kind: "video", Connection: cfg.Connection, Dir: "/影视", Name: "雾港", Title: "雾中的港湾",
		Source: "tmdb", SourceID: "tv:27", Cover: s.URL + "/poster.png", Backdrop: s.URL + "/t/p/w1280/wide.png"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	if err := a.o.Store.Update(func(st *store.State) {
		st.Meta.TMDBKey = "" // 已知剧照不需要再查资料
		st.Progress = []store.Progress{{Kind: "video", Dir: it.Dir, Name: it.Name, Part: "Season 02/雾港 S02E03.mp4", Pos: 300, Total: 1200}}
	}); err != nil {
		t.Fatal(err)
	}
	var library struct{ Continue, Items []Item }
	var random struct{ Item Item }
	for _, tc := range []struct {
		h    http.HandlerFunc
		path string
		out  any
	}{
		{a.media, "/api/v1/media?kind=video", &library},
		{a.random, "/api/v1/random?kind=video", &random},
	} {
		rec := call(tc.h, "GET", tc.path, nil)
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), tc.out) != nil || strings.Contains(rec.Body.String(), s.URL) {
			t.Fatalf("列表错误：%s", rec.Body)
		}
	}
	if len(library.Items) != 1 || len(library.Continue) != 1 || s.count("/") != 0 || len(d.lists) != 2 {
		t.Fatalf("列表不应补查资料、取图或列季目录：%+v，%v", library, d.lists)
	}
	scene := library.Items[0].Backdrop
	if scene == "" || scene != library.Continue[0].Backdrop || scene != random.Item.Backdrop ||
		library.Items[0].Cover == "" || scene == library.Items[0].Cover || library.Continue[0].Progress != 0.25 {
		t.Fatalf("横图、海报或续看进度不对：%+v，%+v", library, random)
	}
	if rec := call(a.cover, "GET", scene, nil); rec.Code != 200 || !strings.HasSuffix(rec.Body.String(), "/wide.png") {
		t.Fatalf("横图不可用：%d %q", rec.Code, rec.Body)
	}
	cfg.User = "other"
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	rec := call(a.media, "GET", "/api/v1/media?kind=video", nil)
	var other struct{ Items []Item }
	if json.Unmarshal(rec.Body.Bytes(), &other) != nil || len(other.Items) != 1 || other.Items[0].Backdrop != "" ||
		other.Items[0].Title != it.Name || other.Items[0].Cover == library.Items[0].Cover {
		t.Fatalf("换连接后不应沿用原来的片名、海报和横图：%s", rec.Body)
	}
}

// 多季共享已核对的剧照；未核验、其他连接和不再授权的目录不参与。
func TestBackdropSeasonScope(t *testing.T) {
	s := newSite(t)
	s.png("/t/p/w1280/known.png")
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": {}}))
	cfg := a.o.Store.Lumibox()
	it := store.Info{Kind: "video", Dir: "/影视", Name: "雾港 第二季", Connection: cfg.Connection, Source: "tmdb", SourceID: "tv:11"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	if err := a.o.Store.Update(func(st *store.State) { st.Meta.TMDBKey = "" }); err != nil {
		t.Fatal(err)
	}
	get := func() string {
		items := []Item{{Kind: it.Kind, Dir: it.Dir, ID: it.Name}}
		a.addBackdrops(a.o.Store.Lumibox(), items)
		return items[0].Backdrop
	}
	first := it
	first.Dir, first.Name, first.Backdrop = "/影视二", "雾港 第一季", s.URL+"/t/p/w1280/known.png"
	for _, connection := range []string{"", store.NewID(), cfg.Connection} {
		first.Connection = connection
		if err := a.o.Infos.Put(first); err != nil {
			t.Fatal(err)
		}
		if connection != cfg.Connection && get() != "" {
			t.Fatal("借用了未授权连接的剧照")
		}
	}
	scene := get()
	if rec := call(a.cover, "GET", scene, nil); scene == "" || rec.Code != 200 || s.count("/3/") != 0 {
		t.Fatal("同剧分季已有横图时不应重新查资料")
	}
	cfg.Scopes = []string{it.Dir}
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if rec := call(a.cover, "GET", scene, nil); get() != "" || rec.Code != 404 {
		t.Fatal("令牌缩小范围后不应从其他目录借用已缓存的剧照")
	}
	cfg.Scopes = nil
	cfg.Libraries.Video = []string{it.Dir}
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if rec := call(a.cover, "GET", scene, nil); get() != "" || rec.Code != 404 {
		t.Fatal("移出库的条目仍可提供横图")
	}
}

func TestBackdropColdQueue(t *testing.T) {
	s := newSite(t)
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": {}}))
	cfg := a.o.Store.Lumibox()
	const count = 7
	gate := make(chan struct{})
	var release sync.Once
	unblock := func() { release.Do(func() { close(gate) }) }
	defer unblock()
	s.HandleFunc("GET /3/tv/{id}", func(w http.ResponseWriter, r *http.Request) {
		<-gate
		fmt.Fprintf(w, `{"id":%s,"backdrop_path":"/%s.png"}`, r.PathValue("id"), r.PathValue("id"))
	})
	s.HandleFunc("GET /t/p/w1280/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(pngHead + r.URL.Path)) })
	var items []Item
	for i := range count * 2 {
		it := store.Info{Kind: "video", Dir: "/影视", Name: fmt.Sprintf("剧%d 第%d季", i%count+1, i/count+1),
			Connection: cfg.Connection, Source: "tmdb", SourceID: fmt.Sprintf("tv:%d", i%count+1)}
		if err := a.o.Infos.Put(it); err != nil {
			t.Fatal(err)
		}
		items = append(items, Item{Kind: it.Kind, Dir: it.Dir, ID: it.Name})
	}
	a.addBackdrops(cfg, items)
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Go(func() {
			rec := call(a.cover, "GET", it.Backdrop, nil)
			if rec.Code != 200 || !strings.HasSuffix(rec.Body.String(), fmt.Sprintf("/%d.png", i%count+1)) {
				t.Errorf("同一屏并发请求不应丢图：%s %d", it.ID, rec.Code)
			}
		})
	}
	until := time.Now().Add(time.Second)
	for (len(a.wideQueue) != count || s.count("/3/") < 2) && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if len(a.wideQueue) != count || s.count("/3/") != 2 {
		t.Errorf("补查应合并分季、最多并发两部：%d，%d", len(a.wideQueue), s.count("/3/"))
	}
	unblock()
	wg.Wait()
	if s.count("/3/") != count || s.count("/t/p/") != count {
		t.Fatalf("同剧只应补查一次、取图一次：%d，%d", s.count("/3/"), s.count("/t/p/"))
	}
}

func TestBackdropSlow(t *testing.T) {
	s := newSite(t)
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": {}}))
	cfg := a.o.Store.Lumibox()
	it := store.Info{Kind: "video", Dir: "/影视", Name: "海港", Connection: cfg.Connection, Source: "tmdb", SourceID: "movie:9"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	s.HandleFunc("GET /3/movie/9", func(w http.ResponseWriter, r *http.Request) {
		<-gate
		w.Write([]byte(`{"id":9,"backdrop_path":"/wide.png"}`))
	})
	s.png("/t/p/w1280/wide.png")
	get := func() string {
		items := []Item{{Kind: it.Kind, Dir: it.Dir, ID: it.Name}}
		a.addBackdrops(cfg, items)
		return items[0].Backdrop
	}
	scene := get()
	imageWait = 35 * time.Millisecond
	rec := call(a.cover, "GET", scene, nil)
	again := get()
	close(gate)
	a.waitInfo()
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" || rec.Header().Get("Cache-Control") != "no-store" ||
		again != scene || s.count("/t/p/") != 1 {
		t.Fatalf("超时后列表仍应有地址，后台须继续缓存：%d %v %q", rec.Code, rec.Header(), again)
	}
	if rec := call(a.cover, "GET", again, nil); rec.Code != 200 || s.count("/3/") != 1 || s.count("/t/p/") != 1 {
		t.Fatal("重试未命中已补好的缓存")
	}
}

func TestBackdropUnavailable(t *testing.T) {
	s := newSite(t)
	s.HandleFunc("GET /3/tv/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": {}}))
	cfg := a.o.Store.Lumibox()
	for _, id := range []string{"tv:6", "tv:7", "tv:8"} {
		it := store.Info{Kind: "video", Dir: "/影视", Name: "剧" + id, Connection: cfg.Connection, Source: "tmdb", SourceID: id}
		if err := a.o.Infos.Put(it); err != nil {
			t.Fatal(err)
		}
		items := []Item{{Kind: it.Kind, Dir: it.Dir, ID: it.Name}}
		a.addBackdrops(cfg, items)
		if rec := call(a.cover, "GET", items[0].Backdrop, nil); rec.Code != 503 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("限流时不得缓存失败")
		}
		if now, _ := a.o.Infos.Get(it.Kind, it.Dir, it.Name); now.BackdropAt != 0 {
			t.Fatal("限流不表示缺图")
		}
	}
	if s.count("/3/") != 1 {
		t.Fatal("限流后同一连接的其他作品不应逐个重试")
	}
}

func TestHomeBackdrop(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", `{"id":900001,"title":"雾港","poster_path":"/poster.png","backdrop_path":"/wide.png"}`)
	s.png("/t/p/w500/poster.png", "/t/p/w1280/wide.png")
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("雾港.mp4")})
	a := infoHarness(t, d)
	a.choose(t, "video", "/影视", "雾港.mp4", "tmdb", "movie:900001")
	if d.files["/影视/雾港-fanart.png"] != pngHead+"/t/p/w1280/wide.png" || s.count("/t/p/w1280") != 1 {
		t.Fatal("为散放电影选择资料时应保存独立的横图")
	}
	if err := a.o.Store.Update(func(st *store.State) {
		st.Progress = []store.Progress{{Kind: "video", Dir: "/影视", Name: "雾港.mp4", Pos: 130, Total: 2400}}
	}); err != nil {
		t.Fatal(err)
	}
	added, watching := a.added(context.Background()), a.recents(context.Background(), maxContinue)
	a.addBackdrops(a.o.Store.Lumibox(), added, watching)
	if len(added) != 1 || len(watching) != 1 || added[0].Backdrop != watching[0].Backdrop || !strings.HasPrefix(added[0].Backdrop, "/api/v1/cover?") {
		t.Fatalf("首页横图不一致：%+v / %+v", added, watching)
	}
	if s.count("/3/") != 1 || s.count("/t/p/w1280") != 1 || strings.Contains(added[0].Backdrop, s.URL) {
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
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": {}}))
	cfg := a.o.Store.Lumibox()
	var items []Item
	for _, id := range []string{"tv:1", "movie:2", "movie:3"} {
		it := store.Info{Kind: "video", Connection: cfg.Connection, Source: "tmdb", SourceID: id, Dir: "/影视", Name: "影片" + id, Title: "原片名"}
		if err := a.o.Infos.Put(it); err != nil {
			t.Fatal(err)
		}
		items = append(items, Item{Kind: it.Kind, Dir: it.Dir, ID: it.Name})
	}
	a.addBackdrops(cfg, items)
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
	a := infoHarness(t, newDrive(t, map[string][]lumibox.Entry{"/影视": {}}))
	var unblock sync.Once
	resume := func() { unblock.Do(func() { close(release) }) }
	defer resume()
	it := store.Info{Kind: "video", Connection: a.o.Store.Lumibox().Connection, Source: "tmdb", SourceID: "movie:8", Dir: "/影视", Name: "新片"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	items := []Item{{Kind: it.Kind, Dir: it.Dir, ID: it.Name}}
	a.addBackdrops(a.o.Store.Lumibox(), items)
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
