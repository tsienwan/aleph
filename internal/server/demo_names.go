package server

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 演示模式下的找资源和整理名字：没有接 Lumibox 时用来检查界面，每种状态都有一条。作品全是虚构的。
// 只有资源、资料库和目录是假的，认名字、核对、定文件夹走的是真的那一套。
// 搜索词里写“旧版”时，当作接的是还不能整理名字的 Lumibox。

var demoLibraries = store.Libraries{Video: []string{"/影视"}, Comic: []string{"/漫画"}, Novel: []string{"/小说"}}

var demoDirs = map[string][]lumibox.Entry{
	"/":                         demoFolders("影视", "漫画", "小说", "软件"),
	"/影视":                       demoFolders("群星渡口 (2023)", "灯塔回声 (2019)", "极地回声 (2020)"),
	"/漫画":                       demoFolders("星港漫游 (林某)"),
	"/小说":                       demoFolders("渡口 (周某)"),
	"/软件":                       nil,
	"/影视/群星渡口 (2023)":           demoFolders("Season 01", "Season 02"),
	"/影视/群星渡口 (2023)/Season 01": {{Name: "群星渡口 S01E01.mkv"}, {Name: "群星渡口 S01E02.mkv"}, {Name: "群星渡口 S01E03.mkv"}},
	"/影视/群星渡口 (2023)/Season 02": {{Name: "群星渡口 S02E01.mkv"}, {Name: "群星渡口 S02E02.mkv"}},
	"/影视/极地回声 (2020)":           {{Name: "极地回声 (2020) - 2160p.mkv"}},
	"/漫画/星港漫游 (林某)":             {{Name: "星港漫游 Vol.03.cbz"}},
}

func demoFolders(list ...string) (out []lumibox.Entry) {
	for _, n := range list {
		out = append(out, lumibox.Entry{Name: n, IsDir: true})
	}
	return out
}

var demoOwners = map[string][]owner{
	"群星渡口 (2023)": {{media: "video", source: "tmdb", id: "tv:900001"}},
	"灯塔回声 (2019)": {{media: "video", source: "tmdb", id: "movie:900099"}},
	"星港漫游 (林某)":   {{media: "comic", source: "bangumi", id: "900101"}},
}

// demoResources 是搜出来的资源，后面写着打开弹窗时该看到什么。
var demoResources = []indexer.Item{
	{Title: "群星渡口.Ferry.of.Stars.S01E07.2023.1080p.WEB-DL", Size: 2 << 30, Seeders: 812, Cats: []int{5000}},                // 认准，放进已有的文件夹
	{Title: "[群星渡口][第二季][全12集][2160P]", Size: 48 << 30, Seeders: 420, Cats: []int{5000}},                                   // 认准，整季
	{Title: "雾港来信.Fog.Harbor.Letters.2021.2160p.HDR.HEVC", Size: 21 << 30, Seeders: 388, Cats: []int{2000}},                // 认准，新建
	{Title: "极地回声.1080p.WEB-DL", Size: 4 << 30, Seeders: 240, Cats: []int{2000}},                                           // 没写年份：只有一个候选
	{Title: "夏夜.1080p.BluRay", Size: 9 << 30, Seeders: 176, Cats: []int{2000}},                                             // 三部同名
	{Title: "无名海岸.Nameless.Shore.2022.1080p.WEB-DL", Size: 5 << 30, Seeders: 150, Cats: []int{2000}},                       // 没对上
	{Title: "风暴渡轮.2020.1080p.WEB-DL", Size: 5 << 30, Seeders: 141, Cats: []int{2000}},                                      // 资料库连不上
	{Title: "灯塔回声.2019.1080p.BluRay", Size: 8 << 30, Seeders: 133, Cats: []int{2000}},                                      // 同名的文件夹是另一部
	{Title: "慢船.Slow.Boat.2024.1080p.WEB-DL", Size: 6 << 30, Seeders: 120, Cats: []int{2000}},                              // 核对要五秒
	{Title: "换新渡口.2022.1080p.WEB-DL", Size: 6 << 30, Seeders: 111, Cats: []int{2000}},                                      // 提交时文件夹变了
	{Title: "沉默信使.2022.1080p.WEB-DL", Size: 6 << 30, Seeders: 108, Cats: []int{2000}},                                      // 提交以后 Lumibox 没有回话
	{Title: "群星夜话 第5期 1080p", Size: 1 << 30, Seeders: 95, Cats: []int{5000}},                                               // 只归到一个文件夹
	{Title: "[Comic][林某][星港漫游][第03卷].cbz", Size: 180 << 20, Seeders: 77, Cats: []int{7030}},                                // 漫画单卷，放进已有的
	{Title: "[Comic][林某][星港漫游][第01-12卷][完结]", Size: 3 << 30, Seeders: 70, Cats: []int{7030}},                               // 漫画整套
	{Title: "[Comic][纸上灯火][01-12]", Size: 900 << 20, Seeders: 52, Cats: []int{7030}},                                       // 不知道是卷还是话
	{Title: "《长夜行》（精校版全本）作者：某某.txt", Size: 3 << 20, Seeders: 44, Cats: []int{7020}},                                        // 小说整本，认准
	{Title: "渡口.epub", Size: 2 << 20, Seeders: 31, Cats: []int{7020}},                                                      // 小说没写作者：只有一个候选
	{Title: "山中杂记.epub", Size: 2 << 20, Seeders: 28, Cats: []int{7020}},                                                    // 几本同名
	{Title: "离线地图工具 v2.3 x64", Size: 300 << 20, Seeders: 25, Cats: []int{4000}},                                            // 其他
	{Title: "特别收藏 归潮记首次公开 蓝光重制 1080p", Size: 7 << 30, Seeders: 21, Cats: []int{2000}},                                      // 没对上，问了模型以后有一个候选
	{Title: "在很远很远的海的那一边有一座从来没有人去过的灯塔和它的看守人留下的最后一封没有寄出的信.2018.1080p.WEB-DL", Size: 4 << 30, Seeders: 9, Cats: []int{2000}}, // 很长的片名
	{Title: "[新番] 纸鸢来信 - 05 [1080p]", Size: 1 << 30, Seeders: 7, Cats: []int{5070}},                                        // 动漫，命名仍按剧集
}

type demoWork struct {
	source, id, title, original, author, platform string
	year                                          int
}

var demoWorks = []demoWork{
	{source: "tmdb", id: "tv:900001", title: "群星渡口", original: "Ferry of Stars", year: 2023},
	{source: "tmdb", id: "movie:900002", title: "雾港来信", original: "Fog Harbor Letters", year: 2021},
	{source: "tmdb", id: "movie:900003", title: "极地回声", original: "Polar Echo", year: 2020},
	{source: "tmdb", id: "movie:900004", title: "夏夜", original: "Summer Night", year: 1998},
	{source: "tmdb", id: "movie:900005", title: "夏夜", original: "Une nuit d'été", year: 2011},
	{source: "tmdb", id: "movie:900006", title: "夏夜", original: "夏の夜", year: 2020},
	{source: "tmdb", id: "movie:900007", title: "灯塔回声", original: "Lighthouse Echo", year: 2019},
	{source: "tmdb", id: "movie:900008", title: "慢船", original: "Slow Boat", year: 2024},
	{source: "tmdb", id: "movie:900009", title: "换新渡口", original: "New Ferry", year: 2022},
	{source: "tmdb", id: "movie:900010", title: "沉默信使", original: "Silent Courier", year: 2022},
	{source: "tmdb", id: "movie:900011", title: "归潮记", original: "Returning Tide", year: 2016},
	{source: "bangumi", id: "900101", title: "星港漫游", author: "林某", platform: "漫画", year: 2019},
	{source: "bangumi", id: "900102", title: "纸上灯火", author: "陈某某", platform: "漫画", year: 2017},
	{source: "bangumi", id: "900103", title: "长夜行", author: "某某", platform: "小说", year: 2015},
	{source: "bangumi", id: "900104", title: "渡口", author: "周某", platform: "小说", year: 2008},
	{source: "bangumi", id: "900105", title: "山中杂记", author: "赵某", platform: "小说", year: 1996},
	{source: "bangumi", id: "900106", title: "山中杂记", author: "孙某某", platform: "小说", year: 2013},
}

func (d demoWork) result() metaResult {
	r := metaResult{Source: d.source, ID: d.id, Title: d.title, Original: d.original, Author: d.author, Year: strconv.Itoa(d.year), Platform: d.platform,
		Overview: "这是演示用的虚构作品。", Series: d.source == "bangumi", names: filled(d.title, d.original)}
	if d.author != "" {
		r.authors = []string{d.author}
	}
	return r
}

// demoFind 是假的资料库。
func demoFind(ctx context.Context, source, media, q string) ([]metaResult, error) {
	switch {
	case names.Same(q, "风暴渡轮"):
		return nil, &metaError{"连不上资料网站", 0}
	case names.Same(q, "慢船"):
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	list := []metaResult{}
	for _, d := range demoWorks {
		r := d.result()
		if fits := d.author == "" && media == "video" || d.author != "" && bgmKind(d.platform, media) == names.Kind(media); d.source == source && fits &&
			slices.ContainsFunc(r.names, func(n string) bool { return strings.Contains(names.Key(n), names.Key(q)) }) {
			list = append(list, r)
		}
	}
	return list, nil
}

// demoAsk 假装问了模型：“归潮记”那条问得出来，别的都说不知道。
func demoAsk(ctx context.Context, title string, kind names.Kind) (names.Guess, bool) {
	select {
	case <-ctx.Done():
	case <-time.After(1500 * time.Millisecond):
	}
	g, err := answered(`{"title":"归潮记","type":"movie"}`, title, kind)
	return g, err == nil
}

// demo 报告找资源这里给不给演示数据：在演示，又没有接资源搜索。
func (s *resources) demo() bool { return s.a.demo() && s.a.o.Store.Get().Indexer.URL == "" }

func (s *resources) demoSearch(w http.ResponseWriter, q string) {
	tidy := "ok"
	if strings.Contains(q, "旧版") {
		tidy = "old"
	}
	out := []resourceView{}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]found{}
	}
	recommendations := libraryRecommendations(demoLibraries)
	for i, it := range demoResources {
		id := "demo-" + strconv.Itoa(i+1)
		it.Source, it.At = "演示站", now.Add(-time.Duration(i*i)*time.Hour).Unix()
		s.m[id] = found{Item: it, exp: now.Add(resourceTTL)}
		out = append(out, resourceResult(id, it, recommendations))
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "tidy": tidy, "items": out})
}

// demoHome 是演示里提交时的文件夹；“换新渡口”那条故意变了，用来看“文件夹刚刚变了”。
func demoHome(t names.Target, save saveAs, sh shelfView) home {
	if t.Title == "换新渡口" {
		return home{folder: "换新渡口", joined: true}
	}
	return save.home(t, sh)
}

// demoHand 假装交给了 Lumibox；“沉默信使”那条是没有等到回话。
func demoHand(w http.ResponseWriter, p parcel) {
	if strings.Contains(p.title, "沉默信使") {
		handFail(w, errSilent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": []int64{101}})
}

// demoTasks 是演示的下载任务，每种样子都有。
func (a *lb) demoTasks(now time.Time) []taskRow {
	at := func(minutes int) int64 { return now.Add(-time.Duration(minutes) * time.Minute).Unix() }
	const gb = int64(1) << 30
	at0 := func(kind names.Kind, dst, folder string, open bool) *savedAt {
		s := &savedAt{Kind: string(kind), Dst: dst, Folder: folder}
		if open {
			s.Work = &workRef{mediaOf(kind), dst, folder}
		}
		return s
	}
	list := []taskRow{
		{Task: lumibox.Task{ID: 112, State: "waiting", Title: "雾港来信 (2021)", CreatedAt: at(1)}, Saved: at0(names.Movie, "/影视", "雾港来信 (2021)", false)},
		{Task: lumibox.Task{ID: 111, State: "running", Title: "群星渡口 (2023) S01E07", DoneBytes: gb, TotalBytes: 2 * gb, Speed: 8 << 20, CreatedAt: at(6)}, Saved: at0(names.Series, "/影视", "群星渡口 (2023)", false)},
		{Task: lumibox.Task{ID: 110, State: "running", Title: "离线地图工具 v2.3 x64", DoneBytes: 90 << 20, TotalBytes: 300 << 20, Speed: 2 << 20, CreatedAt: at(9)}, Agent: true, Saved: at0(names.Other, "/软件", "", false)},
		// 下完了，有几个没存进网盘：先占着磁盘，等着重试或者不要了
		{Task: lumibox.Task{ID: 109, State: "failed", Title: "群星渡口 (2023) S02", DoneItems: 10, TotalItems: 12, DoneBytes: 48 * gb, TotalBytes: 48 * gb, Kept: 8 * gb, Error: "2 个文件没有存进去：目标存储空间不足", CreatedAt: at(180), FinishedAt: at(60)}, Saved: at0(names.Series, "/影视", "群星渡口 (2023)", true)},
		{Task: lumibox.Task{ID: 108, State: "failed", Title: "极地回声 (2020)", TotalBytes: 4 * gb, Error: "很久没有进度，已停止", CreatedAt: at(600), FinishedAt: at(300)}, Saved: at0(names.Movie, "/影视", "极地回声 (2020)", false)},
		{Task: lumibox.Task{ID: 107, State: "succeeded", Title: "星港漫游 (林某) Vol.03", DoneItems: 1, TotalItems: 1, DoneBytes: 180 << 20, TotalBytes: 180 << 20, CreatedAt: at(1500), FinishedAt: at(1490)}, Saved: at0(names.Comic, "/漫画", "星港漫游 (林某)", true)},
		{Task: lumibox.Task{ID: 106, State: "succeeded", Title: "长夜行 (某某)", DoneItems: 1, TotalItems: 1, DoneBytes: 3 << 20, TotalBytes: 3 << 20, CreatedAt: at(1600), FinishedAt: at(1599)}, Agent: true, Saved: at0(names.Novel, "/小说", "长夜行 (某某)", true)},
		{Task: lumibox.Task{ID: 105, State: "canceled", Title: "夏夜 (1998)", DoneBytes: gb, TotalBytes: 9 * gb, CreatedAt: at(3000), FinishedAt: at(2900)}, Saved: at0(names.Movie, "/影视", "夏夜 (1998)", false)},
		{Task: lumibox.Task{ID: 104, State: "succeeded", Title: "sample-archive.zip", DoneItems: 1, TotalItems: 1, DoneBytes: 40 << 20, TotalBytes: 40 << 20, CreatedAt: at(4000), FinishedAt: at(3990)}}, // 以前加的，不知道存到了哪里
	}
	out := list[:0]
	for _, t := range list {
		t.Kind = "offline"
		if v, ok := a.acted.Load(t.ID); ok {
			if t.State = v.(string); t.State == "" {
				continue
			}
			t.Error = ""
			if t.State != "canceled" {
				t.Kept, t.Speed = 0, 5<<20
			}
		}
		t.CanPause = t.State == "waiting" || t.State == "running"
		if t.State != "running" {
			t.Speed = 0
		}
		t.Ref = taskRef("demo", lumibox.Task{ID: t.ID, State: t.State})
		out = append(out, t)
	}
	return out
}

// demoAct 假装做了，刷新以后看得到变化；重启就恢复。
func (a *lb) demoAct(w http.ResponseWriter, id int64, what string) {
	out := map[string]any{"ok": true}
	switch {
	case strings.HasSuffix(what, "cancel"):
		a.acted.Store(id, "canceled")
	case strings.HasSuffix(what, "pause"):
		a.acted.Store(id, "paused")
	case strings.HasSuffix(what, "retry"), strings.HasSuffix(what, "resume"):
		a.acted.Store(id, "running")
	default:
		a.acted.Store(id, "")
		if id == 109 { // 有一条看得到没清干净时的说明
			out["warning"] = "任务删掉了，下载工具里的那个没有删成，去下载工具里看看。"
		}
	}
	writeJSON(w, http.StatusOK, out)
}
