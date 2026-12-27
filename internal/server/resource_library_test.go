package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

func TestResourceLibraryBySeason(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	v.l.with(func() {
		v.d.dirs["/影视"] = files("群星渡口 (2023)/", "空目录 (2022)/", "雾港来信 (2023)/")
		v.d.dirs["/影视/群星渡口 (2023)"] = files("Season 01/", "Season 02/", "群星渡口 S01E04.mkv", "群星渡口 S01E06.srt")
		v.d.dirs["/影视/群星渡口 (2023)/Season 01"] = files("群星渡口 S01E01 - 1080p.mkv", "群星渡口 S01E02-E03.mkv", "群星渡口 S02E07.mkv", "花絮 08.mp4")
		v.d.dirs["/影视/群星渡口 (2023)/Season 02"] = files("01.mp4", "群星渡口 S02E05.mp4")
		v.d.dirs["/影视/空目录 (2022)"] = files("poster.jpg", "movie.nfo")
		v.d.dirs["/影视/雾港来信 (2023)"] = files("雾港来信 (2023) - 2160p.mkv")
		v.l.tasks = []lumibox.Task{
			{ID: 1, CreatedAt: 100, Kind: "offline", State: "running"},
			{ID: 2, CreatedAt: 101, Kind: "offline", State: "waiting"},
			{ID: 3, CreatedAt: 100, Kind: "offline", State: "failed"},
			{ID: 4, CreatedAt: 100, Kind: "offline", State: "waiting"},
			{ID: 5, CreatedAt: 100, Kind: "offline", State: "waiting"},
		}
	})
	cfg := v.a.o.Store.Lumibox()
	for i := 1; i <= 5; i++ {
		p := store.Plan{URL: cfg.URL, Connection: cfg.Connection, Created: 100, Kind: "series", Dst: "/影视", Title: "群星渡口", Year: 2023, Season: new(1), Episode: new(4 + i)}
		if i == 4 {
			p.Connection = store.NewID()
		}
		if i == 5 {
			p.Season = new(2)
		}
		if err := v.a.news.SetPlan(int64(i), p); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.a.o.Store.Update(func(st *store.State) {
		st.Favorites = []store.Favorite{
			{Kind: "video", Connection: cfg.Connection, Dir: "/影视", Name: "群星渡口 (2023)"},
			{Kind: "video", Connection: store.NewID(), Dir: "/影视", Name: "雾港来信 (2023)"},
		}
	}); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, title := range []string{
		"群星渡口.S01E01.2023.2160p.mkv", "群星渡口.S01E05.2023.1080p.mkv", "群星渡口.S01E06.2023.1080p.mkv",
		"群星渡口.S02E05.1080p.mkv", "群星渡口.2023.1080p.mkv", "群星渡口.S01E01.2022.1080p.mkv",
		"雾港来信.2023.1080p.mkv", "雾港来信.S01E01.2023.1080p.mkv", "空目录.2022.1080p.mkv",
	} {
		ids = append(ids, v.found(title, ""))
	}
	r := call(v.s.library, "POST", "/api/v1/resources/library", map[string]any{"ids": ids})
	var status map[string]libraryStatus
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &status) != nil {
		t.Fatalf("%d：%s", r.Code, r.Body)
	}
	if strings.Contains(r.Body.String(), "/影视") || strings.Contains(r.Body.String(), cfg.Connection) {
		t.Fatalf("查重不应给出路径和连接编号：%s", r.Body)
	}
	first := status[ids[0]]
	if !first.Downloaded || !first.Favorite || !first.OtherVersion || first.Quality != "1080p" || !slices.Equal(first.Episodes, []int{1, 2, 3, 4}) || !slices.Equal(first.Pending, []int{5}) {
		t.Fatalf("第一季实际有第 1–4 集，只有第 5 集在下载：%s", r.Body)
	}
	if !status[ids[1]].Downloading || status[ids[1]].Downloaded || status[ids[2]].Exact() ||
		!slices.Equal(status[ids[3]].Episodes, []int{1, 5}) || !slices.Equal(status[ids[3]].Pending, []int{9}) || !status[ids[3]].Downloaded {
		t.Fatalf("任务与集数不能串季：%s", r.Body)
	}
	if x := status[ids[6]]; !x.Downloaded || x.Favorite || !x.OtherVersion || x.Quality != "2160p" {
		t.Fatalf("电影的画质和收藏错误：%+v", x)
	}
	for _, i := range []int{4, 5, 7, 8} {
		if _, ok := status[ids[i]]; ok {
			t.Fatalf("同名不同年、不同类或没有媒体文件不该报已有：%d %s", i, r.Body)
		}
	}
	v.l.with(func() {
		for dir, n := range v.d.lists {
			if n > 1 {
				t.Errorf("同一批重复列了 %s %d 次", dir, n)
			}
		}
	})
	c := lumibox.New(cfg.URL, cfg.Token)
	target := names.Target{Kind: names.Series, Title: "群星渡口", Year: 2023, Season: new(1)}
	if _, err := v.a.checkLibrary(t.Context(), c, store.NewID(), "/影视", target, "", ""); err == nil {
		t.Fatal("放过了旧连接")
	}
	if _, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, "/缺失", target, "", ""); err == nil {
		t.Fatal("读取失败不能当作没有")
	}
	if x, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, "/影视二", target, "", ""); err != nil || len(x.Episodes)+len(x.Pending) != 0 {
		t.Fatalf("不能把其他目录当作本目录：%v %+v", err, x)
	}
}

func TestResourceLibraryMovieTitleOnlyDirectory(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	v.l.landed("/影视/雾港来信", "雾港来信 (2023) - 2160p.mkv", "雾港来信.1080p.mkv", "雾港来信.S01E01.2022.mkv", "雾港来信 (2022).srt", "poster.jpg")
	v.l.landed("/影视二/雾港来信 (2021)", "雾港来信.1080p.mkv")
	cfg := v.a.o.Store.Lumibox()
	c := lumibox.New(cfg.URL, cfg.Token)
	check := func(dst string, year int) libraryStatus {
		t.Helper()
		target := names.Target{Kind: names.Movie, Title: "雾港来信", Year: year}
		status, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, dst, target, "1080p", "")
		if err != nil {
			t.Fatal(err)
		}
		return status
	}
	if status := check("/影视", 2023); !status.Downloaded || !status.OtherVersion || status.Quality != "2160p" {
		t.Fatalf("只写片名的目录内，文件名仍能核实年份和画质：%+v", status)
	}
	if status := check("/影视", 2022); status.Exact() || status.OtherVersion {
		t.Fatalf("年份不明或不同、剧集、字幕不能当作已有电影：%+v", status)
	}
	if status := check("/影视二", 2021); !status.Downloaded {
		t.Fatalf("已有带年份的目录仍可搭配没有年份的文件名：%+v", status)
	}
}

func TestResourceLibraryIgnoresAgentAndStaleIDs(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	id := v.found("电影.2022.1080p", "")
	v.s.mu.Lock()
	f := v.s.m[id]
	f.agent = true
	v.s.m[id] = f
	v.s.mu.Unlock()
	r := call(v.s.library, "POST", "/api/v1/resources/library", map[string]any{"ids": []string{id, "expired"}})
	if r.Code != 200 || strings.TrimSpace(r.Body.String()) != "{}" || len(v.d.lists) != 0 {
		t.Fatalf("助手编号不能用来查询媒体库：%s", r.Body)
	}
	st := v.a.o.Store.Get()
	f.agent, f.webScope = false, webResourceScope(st)
	v.s.mu.Lock()
	v.s.m[id] = f
	v.s.mu.Unlock()
	st.Lumibox.User = "another"
	if err := v.a.o.Store.SetLumibox(st.Lumibox); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.s.pickUp(id); ok {
		t.Fatal("不能用前一连接下的资源编号")
	}
}

func TestLibraryUncertainDelivery(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	cfg := v.a.o.Store.Lumibox()
	target := names.Target{Kind: names.Series, Title: "群星渡口", Season: new(1), Episode: new(2)}
	p := store.Plan{Connection: cfg.Connection, URL: cfg.URL, Kind: string(target.Kind), Dst: "/影视", Title: target.Title, Season: target.Season, Episode: target.Episode}
	c := lumibox.New(cfg.URL, cfg.Token)
	v.l.with(func() {
		v.d.dirs["/影视"] = files("群星渡口 (2019)/", "群星渡口 (2023)/")
		v.d.dirs["/影视/群星渡口 (2019)"] = files("群星渡口 S01E01.mp4")
		v.d.dirs["/影视/群星渡口 (2023)"] = files("群星渡口 S01E02.mp4")
	})
	if status, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, p.Dst, target, "", ""); err == nil || status.Exact() {
		t.Fatalf("两部同名剧不能合并：%+v", status)
	}
	target.Year = 2023
	if status, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, p.Dst, target, "", ""); err != nil || !slices.Equal(status.Episodes, []int{2}) {
		t.Fatalf("指定年份后只认那部：%+v", status)
	}
	v.l.with(func() { v.l.tasks = []lumibox.Task{{ID: 3, CreatedAt: 100, Kind: "offline", State: "waiting"}} })
	if err := v.a.news.SetPlan(3, p); err != nil {
		t.Fatal(err)
	}
	if status, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, p.Dst, target, "", ""); err == nil || status.Downloading {
		t.Fatalf("缺少任务创建时间，不能报在下载，也不能自动重试：%+v", status)
	}
	if err := v.a.news.DropPlan(3); err != nil {
		t.Fatal(err)
	}
	if err := v.a.news.BeginDelivery(store.Delivery{Key: store.NewID(), Connection: cfg.Connection, Plan: &p}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, p.Dst, target, "", ""); err == nil {
		t.Fatal("回执未知，不该自动重试")
	}
}

func TestLibraryEditionPlans(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	cfg := v.a.o.Store.Lumibox()
	c := lumibox.New(cfg.URL, cfg.Token)
	target := names.Target{Title: "星海记", Year: 2021, Kind: names.Series, Season: new(1), Episode: new(7)}
	p := store.Plan{Created: 100, Connection: cfg.Connection, URL: cfg.URL, Kind: "series", Dst: "/影视", Title: target.Title, Season: target.Season, Episode: target.Episode, Folder: target.Title}
	v.l.with(func() { v.l.tasks = []lumibox.Task{{ID: 3, CreatedAt: 100, Kind: "offline", State: "waiting"}} })
	if err := v.a.news.SetPlan(3, p); err != nil {
		t.Fatal(err)
	}
	for _, style := range []string{"year", "title", ""} {
		status, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, p.Dst, target, "", style)
		if err != nil || status.Downloading != (style != "year") {
			t.Fatal("在途单集应按所选目录查重", style, status, err)
		}
	}
	if err := v.a.news.DropPlan(3); err != nil {
		t.Fatal(err)
	}
	if err := v.a.news.BeginDelivery(store.Delivery{Key: store.NewID(), Connection: cfg.Connection, Plan: &p}); err != nil {
		t.Fatal(err)
	}
	for _, style := range []string{"year", "title", ""} {
		_, err := v.a.checkLibrary(t.Context(), c, cfg.Connection, p.Dst, target, "", style)
		if (err != nil) != (style != "year") {
			t.Fatal("回执不明的任务只拦截有可能相同的目录", style, err)
		}
	}
}

func TestLibraryFavoritesConnection(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	in := map[string]any{"kind": "video", "dir": "/影视", "name": "群星渡口", "on": true}
	r := call(v.a.setFavorite, "POST", "/api/v1/favorites", in)
	st := v.a.o.Store.Get()
	if r.Code != 200 || len(st.Favorites) != 1 || !isFavorite(st, "video", "/影视", "群星渡口") || st.Favorites[0].Connection != st.Lumibox.Connection {
		t.Fatal("收藏未关联当前连接")
	}
	cfg := st.Lumibox
	cfg.User = "another"
	if err := v.a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if isFavorite(v.a.o.Store.Get(), "video", "/影视", "群星渡口") || len(v.a.favorites(10)) != 0 {
		t.Fatal("不能沿用原账号的收藏")
	}
	if err := v.a.o.Store.Renamed(store.Move{Dir: "/影视", Old: "群星渡口", New: "星港"}); err != nil {
		t.Fatal(err)
	}
	in["on"] = false
	call(v.a.setFavorite, "POST", "/api/v1/favorites", in)
	if !slices.Equal(v.a.o.Store.Get().Favorites, st.Favorites) {
		t.Fatal("不能改名或删除原账号的收藏")
	}
}
