package server

import (
	"maps"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 首页用进度和收藏记录生成的卡片，不一定在最近添加的片库列表里。
func TestHomeFanartFromDrive(t *testing.T) {
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":    files("旧片/", "散片.mkv"),
		"/影视/旧片": files("旧片.mp4"),
	})
	d.put("/影视/旧片", "fanart.png", pngHead+"旧片")
	d.put("/影视", "散片-fanart.png", pngHead+"散片")
	a := infoHarness(t, d)
	if err := a.o.Store.Update(func(st *store.State) {
		st.Meta.TMDBKey = ""
		st.Lumibox.ReadOnly = true
		st.Progress = []store.Progress{
			{Kind: "video", Dir: "/影视", Name: "旧片", Part: "旧片.mp4", Pos: 120, Total: 1200},
			{Kind: "video", Dir: "/影视", Name: "散片.mkv", Pos: 120, Total: 1200},
		}
	}); err != nil {
		t.Fatal(err)
	}
	cont := a.recents(t.Context(), maxContinue)
	if err := a.o.Store.Update(func(st *store.State) {
		for _, p := range st.Progress {
			st.Favorites = append(st.Favorites, store.Favorite{Connection: st.Lumibox.Connection, Kind: p.Kind, Dir: p.Dir, Name: p.Name})
		}
	}); err != nil {
		t.Fatal(err)
	}
	favs := a.favorites(maxContinue)
	n := len(d.lists)
	a.addBackdrops(a.o.Store.Lumibox(), cont, favs)
	if len(cont) != 2 || len(favs) != 2 || len(d.lists) != n {
		t.Fatalf("首页不应漏项或为横图额外列目录：%+v %+v %v", cont, favs, d.lists)
	}
	for _, group := range [][]Item{cont, favs} {
		for i, title := range []string{"旧片", "散片"} {
			item := group[i]
			if item.Backdrop == "" || i == 1 && item.Folder {
				t.Fatalf("首页缺少横图或把散片当成了文件夹：%+v", item)
			}
			if r := call(a.cover, "GET", item.Backdrop, nil); r.Code != 200 || r.Body.String() != pngHead+title {
				t.Fatalf("没有读到对应作品的横图：%d %s", r.Code, r.Body)
			}
		}
	}
}

// 换设备后，即使只读、没有资料站密钥或没有本机资料，也能复用网盘横图。
// 列表和读图都不能写网盘，缓存的图也要核对当前连接和目录权限。
func TestFanartFromDrive(t *testing.T) {
	s := newSite(t)
	s.png("/t/p/w1280/wide.png")
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":    files("旧片/", "散片.mkv", "别的.mp4", "错误/"),
		"/影视/旧片": files("旧片.mkv"),
		"/影视/错误": files("错误.mkv"),
	})
	d.put("/影视/旧片", "fanart.png", pngHead+"旧片")
	d.put("/影视", "散片-backdrop.PNG", pngHead+"散片")
	d.put("/影视", "fanart.png", pngHead+"无关")
	d.put("/影视/错误", "fanart.jpg", "不是图")
	before := maps.Clone(d.files)
	a := infoHarness(t, d)
	if err := a.o.Store.Update(func(st *store.State) {
		st.Meta.TMDBKey = ""
		st.Lumibox.ReadOnly = true
	}); err != nil {
		t.Fatal(err)
	}
	cfg := a.o.Store.Lumibox()
	it := store.Info{Kind: "video", Connection: cfg.Connection, Dir: "/影视", Name: "旧片",
		Source: "tmdb", SourceID: "movie:37", Backdrop: s.URL + "/t/p/w1280/wide.png"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	items := []Item{
		{Kind: "video", Dir: it.Dir, ID: it.Name, Folder: true},
		{Kind: "video", Dir: it.Dir, ID: "散片.mkv"},
		{Kind: "video", Dir: it.Dir, ID: "别的.mp4"},
		{Kind: "video", Dir: it.Dir, ID: "错误", Folder: true},
	}
	a.addBackdrops(cfg, items)
	if len(d.lists) != 0 {
		t.Fatal("给片库加横图地址不应预先列目录")
	}
	for i, title := range []string{"旧片", "散片", "", ""} {
		if items[i].Backdrop == "" {
			t.Fatalf("没有为 %s 生成地址", items[i].ID)
		}
		r := call(a.cover, "GET", items[i].Backdrop, nil)
		if title == "" {
			if r.Code != 404 {
				t.Fatalf("不应展示其他影片或错误格式的图片：%s", r.Body)
			}
		} else if r.Code != 200 || r.Body.String() != pngHead+title || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("没有读取网盘里的%s：%d %s", title, r.Code, r.Body)
		}
	}
	if err := a.o.Infos.PutImage(store.ImageFile(it.Backdrop), []byte(pngHead+"本机")); err != nil {
		t.Fatal(err)
	}
	a.cache.reset()
	n := len(d.lists)
	if r := call(a.cover, "GET", items[0].Backdrop, nil); r.Body.String() != pngHead+"本机" || len(d.lists) != n {
		t.Fatalf("已存在的资料图片应从本机读取：%d %s", r.Code, r.Body)
	}
	if err := a.o.Store.Update(func(st *store.State) { st.Lumibox.Scopes = []string{"/影视二"} }); err != nil {
		t.Fatal(err)
	}
	for _, item := range items[:2] {
		if r := call(a.cover, "GET", item.Backdrop, nil); r.Code != 404 {
			t.Fatal("令牌缩小范围后不应还能读取缓存的横图")
		}
	}
	if s.count("") != 0 || !maps.Equal(before, d.files) || len(d.over) > 0 {
		t.Fatal("不应取远端图片或写网盘")
	}
}
