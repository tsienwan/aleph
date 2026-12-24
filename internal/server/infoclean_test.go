package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 每天的清理：网盘里没有的记下来；目录读不到、是空的、已经不在库设置里的，一部都不记；不访问资料网站。
func TestCleanInfos(t *testing.T) {
	s := newSite(t)
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("在/"), "/影视二": {}, "/漫画": files("x/")})
	a := infoHarness(t, d)
	for _, w := range [][3]string{{"video", "/影视", "在"}, {"video", "/影视", "不在"}, {"video", "/影视二", "空目录里的"}, {"novel", "/小说", "读不到的"}, {"comic", "/旧库", "不在库里的"}} {
		a.o.Infos.Put(store.Info{Kind: w[0], Dir: w[1], Name: w[2]})
	}
	a.cleanInfos(t.Context(), time.Now())
	for name, gone := range map[[3]string]bool{{"video", "/影视", "在"}: false, {"video", "/影视", "不在"}: true, {"video", "/影视二", "空目录里的"}: false, {"novel", "/小说", "读不到的"}: false, {"comic", "/旧库", "不在库里的"}: false} {
		if it, ok := a.o.Infos.Get(name[0], name[1], name[2]); !ok || (it.Gone != 0) != gone {
			t.Errorf("%v：%v %+v", name, ok, it)
		}
	}
	if s.count("/") != 0 {
		t.Fatalf("清理不该访问资料网站：%v", s.hits)
	}
}

// 正在选资料的时候清理：不会把刚取到的人和图清掉。
func TestCleanWhileFetching(t *testing.T) {
	s := newSite(t)
	hold, asked := make(chan struct{}), make(chan struct{})
	s.HandleFunc("GET /3/movie/900001", func(w http.ResponseWriter, r *http.Request) { close(asked); <-hold; w.Write([]byte(fogMovie)) })
	s.png("/t/p/w500/fog.png", "/t/p/w185/lin.png", "/t/p/w185/zhou.png")
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("甲/"), "/影视/甲": files("甲.mkv")})
	a := infoHarness(t, d)
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "别的", People: []store.Credit{{Ref: "tmdb:1"}}}, store.Person{Ref: "tmdb:1"})
	a.o.Infos.Delete("video", "/影视", "别的")
	got := make(chan error, 1)
	go func() {
		tg, _ := a.lookup(t.Context(), "video", "/影视", "甲")
		_, _, err := a.applyInfo(t.Context(), tg, pick{kind: "video", dir: "/影视", name: "甲", source: "tmdb", id: "movie:900001", manual: true})
		got <- err
	}()
	<-asked
	later := time.Now().Add(72 * time.Hour)
	a.cleanInfos(t.Context(), later)
	if _, ok := a.o.Infos.Person("tmdb:1"); !ok {
		t.Fatal("正在取资料时不该清理")
	}
	close(hold)
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	a.cleanInfos(t.Context(), later)
	it, _ := a.o.Infos.Get("video", "/影视", "甲")
	if _, lost := a.o.Infos.Cast(it); lost || !a.o.Infos.HasImage(it.CoverFile()) {
		t.Fatal("用着的人和封面不该清掉")
	}
	if _, ok := a.o.Infos.Person("tmdb:1"); ok {
		t.Fatal("没人用的人该清掉了")
	}
}
