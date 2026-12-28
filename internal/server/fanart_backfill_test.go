package server

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 老资料可能已经写过海报和简介。没有资料站密钥也要能用缓存独立补横图。
func TestBackfillFanartCached(t *testing.T) {
	s := newSite(t)
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":              files("风灯/", "潮声/", "海港.mkv", "潮声 S01E03.mkv", "潮声 S01E04/", "空目录/", "合辑/"),
		"/影视/风灯":           files("风灯.mkv", "风灯.mp4", "风灯 - 2160p.mkv"),
		"/影视/潮声":           files("Season 01/", "Season 02/"),
		"/影视/潮声/Season 01": files("潮声 S01E01.mkv", "潮声 S01E02.mkv"),
		"/影视/潮声/Season 02": files("潮声 S02E01.mkv"),
		"/影视/潮声 S01E04":    files("潮声 S01E04.mkv"),
		"/影视/空目录":          files("字幕.srt"),
		"/影视/合辑":           files("南岛.mkv", "北川.mkv"),
	})
	a := infoHarness(t, d)
	if err := a.o.Store.Update(func(st *store.State) { st.Meta.TMDBKey = "" }); err != nil {
		t.Fatal(err)
	}
	d.put("/影视/风灯", "poster.jpg", "自己换过的海报")
	d.put("/影视/风灯", "movie.nfo", "自己补过的简介")
	old := []store.Wrote{{Name: "风灯/poster.jpg", Sum: sum([]byte("原海报"))}, {Name: "风灯/movie.nfo", Sum: sum([]byte("原简介"))}}
	want := maps.Clone(d.files)
	for _, tc := range []struct{ name, id, file string }{
		{"风灯", "movie:1", "/影视/风灯/fanart.png"},
		{"潮声", "tv:2", "/影视/潮声/fanart.png"},
		{"海港.mkv", "movie:3", "/影视/海港-fanart.png"},
		{"潮声 S01E03.mkv", "tv:2", ""},
		{"潮声 S01E04", "tv:2", ""},
		{"空目录", "movie:4", ""},
		{"合辑", "movie:5", ""},
	} {
		it := store.Info{Kind: "video", Dir: "/影视", Connection: a.o.Store.Lumibox().Connection,
			Name: tc.name, Source: "tmdb", SourceID: tc.id, Backdrop: s.URL + "/t/p/w1280/" + strings.ReplaceAll(tc.id, ":", "-") + ".png"}
		if tc.name == "风灯" {
			it.Wrote = old
		}
		body := pngHead + tc.id
		if err := a.o.Infos.Put(it); err != nil {
			t.Fatal(err)
		}
		if err := a.o.Infos.PutImage(store.ImageFile(it.Backdrop), []byte(body)); err != nil {
			t.Fatal(err)
		}
		if tc.file != "" {
			want[tc.file] = body
		}
	}
	a.backfillFanart(t.Context(), 0)
	if !maps.Equal(d.files, want) || len(d.over) != 0 || s.count("") != 0 {
		t.Fatalf("只能新建作品级横图，不能联网或改动已有文件：%v", d.wrote())
	}
	it, _ := a.o.Infos.Get("video", "/影视", "风灯")
	if !wroteKind(it, "fanart") || len(it.Wrote) != 3 || !slices.Contains(it.Wrote, old[0]) || !slices.Contains(it.Wrote, old[1]) {
		t.Fatalf("横图不应挤掉海报和资料的写入记录：%+v", it.Wrote)
	}
	// 清掉目录缓存再走一轮。已写过的横图被用户主动删除时，不要再次创建。
	d.drop("/影视/风灯/fanart.png")
	delete(want, "/影视/风灯/fanart.png")
	a.cache.reset()
	d.lists = map[string]int{}
	a.backfillFanart(t.Context(), 0)
	if d.lists["/影视/空目录"] != 0 || d.lists["/影视/合辑"] != 0 {
		t.Fatalf("近期已核对的目录不应重复扫描：%v", d.lists)
	}
	if !maps.Equal(d.files, want) || len(d.over) != 0 {
		t.Fatalf("反复扫描不应重复写入：%v", d.wrote())
	}
}

func TestBackfillFanartSeasonScope(t *testing.T) {
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":        files("潮声 第二季/"),
		"/影视/潮声 第二季": files("潮声 S02E01.mkv"),
	})
	a := infoHarness(t, d)
	if err := a.o.Store.Update(func(st *store.State) {
		st.Meta.TMDBKey = ""
		st.Lumibox.Scopes = []string{"/影视"}
	}); err != nil {
		t.Fatal(err)
	}
	cfg := a.o.Store.Lumibox()
	it := store.Info{Kind: "video", Dir: "/影视", Name: "潮声 第二季", Connection: cfg.Connection, Source: "tmdb", SourceID: "tv:1"}
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	it.Dir, it.Name, it.Backdrop = "/影视二", "潮声 第一季", "https://example.com/wide.png"
	if err := a.o.Infos.Put(it); err != nil {
		t.Fatal(err)
	}
	if err := a.o.Infos.PutImage(store.ImageFile(it.Backdrop), []byte(pngHead+"潮声")); err != nil {
		t.Fatal(err)
	}
	a.backfillFanart(t.Context(), 0)
	if len(d.files) != 0 || len(d.lists) != 0 {
		t.Fatalf("没有第一季的目录权限时，不能借用缓存横图补第二季：%v", d.wrote())
	}
	cfg.Scopes = []string{"/影视", "/影视二"}
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	a.backfillFanart(t.Context(), 0)
	if d.files["/影视/潮声 第二季/fanart.png"] != pngHead+"潮声" {
		t.Fatal("两季都在授权范围内时应能复用横图")
	}
}

func TestBackfillFanartLookup(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/7", `{"id":7,"backdrop_path":"/old.png"}`)
	s.png("/t/p/w1280/old.png")
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":     files("旧片/", "有图/", "无归属/", "原网盘/"),
		"/影视/旧片":  files("旧片.mp4"),
		"/影视/有图":  files("有图.mp4"),
		"/影视/无归属": files("无归属.mp4"),
		"/影视/原网盘": files("原网盘.mp4"),
		"/移出":     files("移出/"),
		"/移出/移出":  files("移出.mp4"),
	})
	d.put("/影视/有图", "BackDrop.JPG", "用户的图")
	a := infoHarness(t, d)
	conn := a.o.Store.Lumibox().Connection
	for _, tc := range []struct{ name, dir, connection, id string }{
		{"旧片", "/影视", conn, "movie:7"},
		{"有图", "/影视", conn, "movie:8"},
		{"无归属", "/影视", "", "movie:9"},
		{"原网盘", "/影视", store.NewID(), "movie:10"},
		{"移出", "/移出", conn, "movie:11"},
	} {
		it := store.Info{Kind: "video", Dir: tc.dir, Name: tc.name, Connection: tc.connection, Source: "tmdb", SourceID: tc.id}
		if err := a.o.Infos.Put(it); err != nil {
			t.Fatal(err)
		}
	}
	cfg := a.o.Store.Lumibox()
	cfg.ReadOnly = true
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	a.backfillFanart(t.Context(), 0)
	if s.count("") != 0 || len(d.lists) != 0 {
		t.Fatal("只读连接不应在后台扫描目录或联网补图")
	}
	cfg.ReadOnly = false
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	a.backfillFanart(t.Context(), 0)
	a.backfillFanart(t.Context(), 0)
	if s.count("") != 2 || s.count("/3/movie/7") != 1 || s.count("/t/p/w1280/old.png") != 1 {
		t.Fatalf("只能按当前网盘已绑定且确实缺图的编号补查一次，实际发起 %d 次请求", s.count(""))
	}
	if len(d.files) != 2 || d.files["/影视/旧片/fanart.png"] != pngHead+"/t/p/w1280/old.png" ||
		d.files["/影视/有图/BackDrop.JPG"] != "用户的图" || len(d.over) != 0 {
		t.Fatalf("已有横图、无归属或未授权的作品均不应写入：%v", d.wrote())
	}
}

// 取图和写入之间可能更换网盘、撤销权限、重新匹配作品，或有人刚传了另一种格式的图。
func TestBackfillFanartRecheck(t *testing.T) {
	for _, change := range []string{"换连接", "移出库", "缩小范围", "只读令牌", "只读目录", "更换作品", "已有新图"} {
		t.Run(change, func(t *testing.T) {
			s := newSite(t)
			d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("雾港/"), "/影视/雾港": files("雾港.mkv")})
			a := infoHarness(t, d)
			cfg := a.o.Store.Lumibox()
			it := store.Info{Kind: "video", Dir: "/影视", Name: "雾港", Connection: cfg.Connection,
				Source: "tmdb", SourceID: "movie:7", Backdrop: s.URL + "/t/p/w1280/old.png"}
			if err := a.o.Infos.Put(it); err != nil {
				t.Fatal(err)
			}
			s.HandleFunc("GET /t/p/w1280/old.png", func(w http.ResponseWriter, r *http.Request) {
				switch change {
				case "换连接":
					cfg.Token = store.NewID()
				case "移出库":
					cfg.Libraries.Video = nil
				case "缩小范围":
					cfg.Scopes = []string{"/影视二"}
				case "只读令牌":
					cfg.ReadOnly = true
				case "只读目录":
					d.mu.Lock()
					d.noWrite = true
					d.mu.Unlock()
				case "更换作品":
					it.SourceID = "movie:8"
					if err := a.o.Infos.Put(it); err != nil {
						t.Error(err)
					}
				case "已有新图":
					d.put("/影视/雾港", "fanart.jpg", "用户刚放的图")
				}
				if err := a.o.Store.SetLumibox(cfg); err != nil {
					t.Error(err)
				}
				w.Write([]byte(pngHead))
			})
			a.backfillFanart(t.Context(), 0)
			want := map[string]string{}
			if change == "已有新图" {
				want["/影视/雾港/fanart.jpg"] = "用户刚放的图"
			}
			got, _ := a.o.Infos.Get("video", "/影视", "雾港")
			if s.count("/t/p/w1280/old.png") != 1 || !maps.Equal(d.files, want) || len(d.over) != 0 || wroteKind(got, "fanart") {
				t.Fatalf("取图期间目标发生变化，不能写入或标为已写：%v", d.wrote())
			}
		})
	}
}
