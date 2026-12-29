package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// loads 是假 Lumibox 的离线下载：记下收到了什么，任务的样子由测试改。字段都用 drive 的锁。
type loads struct {
	d      *drive
	got    []string // 每次提交的样子：“links <请求体>”或“torrent <参数里的 dst、name、place>”
	tasks  []lumibox.Task
	next   int64
	at     int64 // 下一个任务什么时候建的
	silent bool  // 收下了，不回话
	noTask bool  // 问不到任务
	calls  []string
	warn   string
}

func newLoads(d *drive) *loads {
	l := &loads{d: d, next: 1, at: 1_700_000_000}
	add := func(title string) int64 {
		l.tasks = append(l.tasks, lumibox.Task{ID: l.next, Kind: "offline", State: "waiting", Title: "离线下载 " + title, CreatedAt: l.at})
		l.next++
		return l.next - 1
	}
	quiet := func(w http.ResponseWriter) bool {
		if l.silent {
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
		}
		return l.silent
	}
	d.mux.HandleFunc("POST /api/v1/fs/offline", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		l.got = append(l.got, "links "+string(b))
		if id := add("x"); !quiet(w) {
			fmt.Fprintf(w, `{"tasks":[%d]}`, id)
		}
	})
	d.mux.HandleFunc("PUT /api/v1/fs/offline/torrent", func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		q := r.URL.Query()
		l.got = append(l.got, strings.TrimSpace("torrent "+q.Get("dst")+" "+q.Get("name")+" "+q.Get("place")))
		if id := add("x"); !quiet(w) {
			fmt.Fprintf(w, `{"task":%d}`, id)
		}
	})
	d.mux.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(l.tasks) })
	d.mux.HandleFunc("GET /api/v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if i := l.find(id); i >= 0 && !l.noTask {
			json.NewEncoder(w).Encode(l.tasks[i])
			return
		}
		w.WriteHeader(404)
		w.Write([]byte(`{"error":{"code":"not_found","message":"没有这个任务"}}`))
	})
	reply := func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		i := l.find(id)
		if i < 0 {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"code":"not_found","message":"没有这个任务"}}`))
			return
		}
		l.calls = append(l.calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == "DELETE":
			l.tasks = slices.Delete(l.tasks, i, i+1)
		case strings.HasSuffix(r.URL.Path, "/pause"):
			l.tasks[i].State = "paused"
		case strings.HasSuffix(r.URL.Path, "/retry"), strings.HasSuffix(r.URL.Path, "/resume"):
			l.tasks[i].State = "waiting"
		default:
			l.tasks[i].State = "canceled"
		}
		if l.warn != "" {
			fmt.Fprintf(w, `{"ok":true,"warning":%q}`, l.warn)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}
	d.mux.HandleFunc("POST /api/v1/tasks/{id}/retry", reply)
	d.mux.HandleFunc("POST /api/v1/tasks/{id}/pause", reply)
	d.mux.HandleFunc("POST /api/v1/tasks/{id}/resume", reply)
	d.mux.HandleFunc("POST /api/v1/tasks/{id}/cancel", reply)
	d.mux.HandleFunc("DELETE /api/v1/tasks/{id}", reply)
	return l
}

func (l *loads) find(id int64) int {
	return slices.IndexFunc(l.tasks, func(t lumibox.Task) bool { return t.ID == id })
}

// with 拿着锁改或者看。
func (l *loads) with(fn func()) {
	l.d.mu.Lock()
	defer l.d.mu.Unlock()
	fn()
}

func (l *loads) sent() []string {
	l.d.mu.Lock()
	defer l.d.mu.Unlock()
	return slices.Clone(l.got)
}

// newSaving 是接好了假资料库、假 Lumibox 和假索引的一套；res 里放搜到的资源。
type saving struct {
	*matching
	l   *loads
	mux *http.ServeMux // 假索引
	idx store.Indexer
	n   atomic.Int32
}

func newSaving(t *testing.T, w *shelfOfWorks) (*saving, *site) {
	m, s := newMatching(t, w)
	v := &saving{matching: m, l: newLoads(m.d), mux: http.NewServeMux()}
	srv := httptest.NewServer(v.mux)
	t.Cleanup(srv.Close)
	v.idx = store.Indexer{URL: srv.URL, Key: testIndexerKey, Kind: "prowlarr"}
	if err := m.a.o.Store.Update(func(st *store.State) { st.Indexer = v.idx }); err != nil {
		t.Fatal(err)
	}
	v.mux.HandleFunc("GET /t/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("d4:infod4:name1:xee")) })
	return v, s
}

// found 放一条搜到的资源进去，返回编号。磁力链的 link 写成 magnet:…，空着是种子文件。
func (v *saving) found(title, link string) string {
	id := fmt.Sprint("r", v.n.Add(1))
	if link == "" {
		link = v.idx.URL + "/t/" + id
	}
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	if v.s.m == nil {
		v.s.m = map[string]found{}
	}
	v.s.m[id] = found{Item: indexer.Item{Title: title, Link: link}, from: v.idx, exp: time.Now().Add(time.Hour)}
	return id
}

func (v *saving) get(id string, body map[string]any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/api/v1/resources/"+id+"/download", strings.NewReader(string(b)))
	r.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	v.s.download(rec, r)
	return rec
}

const testMagnet = "magnet:?xt=urn:btih:aa"

// 发布组、画质排在译名之前。索引保留原题，资料核对和实际落盘都用片名。
func TestSaveTranslatedMovie(t *testing.T) {
	const title = "纸鸢物语剧场版 海之彼岸"
	const raw = "[Abota][1080p] Paper Kite Story Movie - Beyond the Sea / " + title + " / Zhi Yuan Wu Yu Movie: Hai Zhi Bi An"
	v, site := newSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 1, year: 2021, zh: title}}})
	v.mux.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{"title": raw, "protocol": "torrent", "magnetUrl": testMagnet}})
	})
	items, err := v.s.look(t.Context(), "纸鸢物语", false)
	if err != nil || len(items) != 1 || items[0].Title != raw || items[0].Guess.Target().Title != title {
		t.Fatalf("搜索结果：%+v，%v", items, err)
	}
	id := items[0].ID
	quick := v.ask("", "/影视", map[string]any{"id": id, "quick": true})
	if quick.State != matchRules || quick.Save.Title != title || quick.Save.Folder != title || site.count("") != 0 {
		t.Fatalf("本地预览：%+v", quick)
	}
	// 原题没写年份，即使查到同名电影也要让人选，不能擅自把资料库的年份写进目录。
	view := v.ask("", "/影视", map[string]any{"id": id})
	if view.State != matchMaybe || len(view.Results) != 1 || view.Results[0].ID != "movie:1" ||
		view.Save.ID != "" || view.Save.Title != title || view.Save.Folder != title || len(v.l.sent()) != 0 {
		t.Fatalf("核对后的预览：%+v", view)
	}
	rec := v.get(id, map[string]any{"dst": "/影视", "save": view.Save})
	want := `links {"dst":"/影视/` + title + `","place":{"kind":"movie","name":"` + title + `","label":"1080p"},"urls":["` + testMagnet + `"]}`
	if got := v.l.sent(); rec.Code != http.StatusOK || len(got) != 1 || got[0] != want {
		t.Fatalf("提交：%d %s，收到 %s", rec.Code, rec.Body, got)
	}
	if p := v.plan(1); p.Title != title || p.Path() != "/影视/"+title || v.a.news.TaskName(v.a.o.Store.Lumibox().Connection, 1) != title {
		t.Fatalf("下载任务：%+v", p)
	}
}

// 从核对到提交走一遍：每种资源交给 Lumibox 的样子和记下的计划。
func TestSaveAs(t *testing.T) {
	works := &shelfOfWorks{
		tmdb: []tmdbWork{{id: 1, year: 2021, zh: "雾港来信", own: "Fog Harbor Letters"}, {id: 5, year: 2023, tv: true, zh: "群星渡口", own: "Ferry of Stars"}},
		bgm: []bgmWork{{id: 101, name: "星港漫游", platform: "漫画", series: true, books: true, infobox: author("林某")},
			{id: 103, name: "长夜行", platform: "小说", series: true, books: true, infobox: author("某某")}},
	}
	v, _ := newSaving(t, works)
	for _, c := range []struct{ title, dst, want, name string }{
		{"雾港来信.2021.1080p.WEB-DL.mkv", "/影视", `{"dst":"/影视/雾港来信 (2021)","place":{"kind":"movie","name":"雾港来信 (2021)","label":"1080p"},"urls":["` + testMagnet + `"]}`, "雾港来信 (2021)"},
		{"群星渡口.S01E07.2160p.WEB-DL.mkv", "/影视", `{"dst":"/影视/群星渡口 (2023)","place":{"kind":"series","name":"群星渡口","season":1,"episode":7,"label":"2160p"},"urls":["` + testMagnet + `"]}`, "群星渡口 (2023) S01E07"},
		{"[群星渡口][第二季][全12集][1080P]", "/影视", `{"dst":"/影视/群星渡口 (2023)","place":{"kind":"series","name":"群星渡口","season":2,"label":"1080p"},"urls":["` + testMagnet + `"]}`, "群星渡口 (2023) S02"},
		{"[Comic][林某][星港漫游][第01-12卷][完结]", "/漫画", `{"dst":"/漫画/星港漫游 (林某)","place":{"kind":"comic","name":"星港漫游","author":"林某","season":1,"season_to":12},"urls":["` + testMagnet + `"]}`, "星港漫游 (林某) Vol.01-12"},
		{"《长夜行》（精校版全本）作者：某某.txt", "/小说", `{"dst":"/小说/长夜行 (某某)","place":{"kind":"novel","name":"长夜行","author":"某某"},"urls":["` + testMagnet + `"]}`, "长夜行 (某某)"},
		{"群星夜话 第5期 1080p", "/影视", `{"dst":"/影视/群星夜话","place":{"kind":"series","name":"群星夜话","keep":true,"label":"1080p"},"urls":["` + testMagnet + `"]}`, "群星夜话 第5期 1080p"},
	} {
		view := v.ask(c.title, c.dst, nil)
		rec := v.get(v.found(c.title, testMagnet), map[string]any{"dst": c.dst, "save": view.Save})
		got := v.l.sent()
		if rec.Code != 200 || len(got) == 0 || got[len(got)-1] != "links "+c.want {
			t.Errorf("%s：%d %s\n收到 %s\n应该 links %s", c.title, rec.Code, rec.Body, got, c.want)
			continue
		}
		id := int64(len(got))
		p := v.a.news.Plans()[strconv.FormatInt(id, 10)]
		if p.Created != v.l.at || p.Path() != c.dst+"/"+view.Save.Folder || p.Kind != string(view.Save.Kind) || p.ID != view.Save.ID || p.Done {
			t.Errorf("%s 的计划：%+v", c.title, p)
		}
		if n := v.a.news.TaskName(v.a.o.Store.Lumibox().Connection, id); n != c.name {
			t.Errorf("%s 的任务名：%q", c.title, n)
		}
	}

	// 种子文件：规则写在参数里
	id := v.found("雾港来信.2021.1080p.mkv", "")
	if rec := v.get(id, map[string]any{"dst": "/影视", "save": v.ask("雾港来信.2021.1080p.mkv", "/影视", nil).Save}); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if got := v.l.sent(); got[len(got)-1] != `torrent /影视/雾港来信 (2021) 雾港来信.2021.1080p.mkv.torrent {"kind":"movie","name":"雾港来信 (2021)","label":"1080p"}` {
		t.Fatalf("种子：%s", got[len(got)-1])
	}
	// 第 7.5 话 Lumibox 收不了小数：不告诉它数字，由它看文件自己的名字
	view := v.ask("[Comic][林某][星港漫游][第7.5话]", "/漫画", nil)
	v.get(v.found("x", testMagnet), map[string]any{"dst": "/漫画", "save": view.Save})
	if got := v.l.sent(); view.Save.Point != 5 || strings.Contains(got[len(got)-1], "episode") {
		t.Fatalf("带小数的话：%+v %s", view.Save, got[len(got)-1])
	}
	// “其他”：没写名字原样存，写了名字就叫这个
	n := len(v.l.sent())
	v.get(v.found("离线地图.zip", testMagnet), map[string]any{"dst": "/软件", "save": map[string]any{"kind": "other"}})
	v.get(v.found("离线地图.zip", testMagnet), map[string]any{"dst": "/软件", "save": map[string]any{"kind": "other", "title": "地图"}})
	if got := v.l.sent()[n:]; len(got) != 2 || got[0] != `links {"dst":"/软件","urls":["`+testMagnet+`"]}` || got[1] != `links {"dst":"/软件","place":{"kind":"item","name":"地图"},"urls":["`+testMagnet+`"]}` {
		t.Fatalf("其他：%s", got)
	}
	// 粘贴的链接也一样，一次只能一个
	rec := call(v.a.offline, "POST", "/x", map[string]any{"urls": []string{testMagnet + "&dn=Fog.Harbor.Letters.2021.720p"}, "dst": "/影视", "save": v.ask("雾港来信.2021.720p.mkv", "/影视", nil).Save})
	if got := v.l.sent(); rec.Code != 200 || !strings.Contains(got[len(got)-1], `"label":"720p"`) || !strings.Contains(got[len(got)-1], `"dst":"/影视/雾港来信 (2021)"`) {
		t.Fatalf("粘贴的链接：%s %s", rec.Body, got[len(got)-1])
	}
	if rec := call(v.a.offline, "POST", "/x", map[string]any{"urls": []string{testMagnet, "https://example.com/a"}, "dst": "/影视", "save": map[string]any{"kind": "other"}}); !strings.Contains(rec.Body.String(), "bad_link_count") {
		t.Fatalf("几个链接不能一起定名字：%s", rec.Body)
	}

	// 任务行说得出存到了哪里
	var list struct{ Tasks []taskRow }
	json.Unmarshal(call(v.a.downloads, "GET", "/x", nil).Body.Bytes(), &list)
	last := list.Tasks[len(list.Tasks)-1] // 新的在前
	if last.Title != "雾港来信 (2021)" || last.Saved == nil || last.Saved.Folder != "雾港来信 (2021)" || last.Saved.Kind != "movie" || last.Saved.Work != nil {
		t.Fatalf("任务行：%+v %+v", last, last.Saved)
	}
}

// 没有说存成什么的：交给 Lumibox 的和以前一个字都不差，不用探测功能，只核对各个目的地的访问权限。
func TestSavePlain(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	v.d.token = "" // 旧版也一样
	asked := v.d.asked
	v.a.news.SetPlan(1, store.Plan{Created: 5, Dst: "/影视", Folder: "以前的"})
	if rec := v.get(v.found("片子 甲", testMagnet), map[string]any{"dst": "/影视"}); rec.Body.String() != "{\"tasks\":[1]}\n" {
		t.Fatal(rec.Body)
	}
	v.get(v.found("片子 乙", ""), map[string]any{"dst": "/影视"})
	call(v.a.offline, "POST", "/x", map[string]any{"urls": []string{"https://example.com/a.zip", testMagnet}, "dst": "/软件"})
	want := []string{`links {"dst":"/影视","urls":["` + testMagnet + `"]}`, "torrent /影视 片子 乙.torrent", `links {"dst":"/软件","urls":["https://example.com/a.zip","` + testMagnet + `"]}`}
	if got := v.l.sent(); !slices.Equal(got, want) {
		t.Fatalf("收到 %q", got)
	}
	if v.d.asked != asked || len(v.d.lists) != 2 || v.d.lists["/影视"] != 1 || v.d.lists["/软件"] != 1 {
		t.Fatalf("每个目的地应只核对一次权限，查令牌 %d 次，列目录 %v", v.d.asked-asked, v.d.lists)
	}
	if len(v.a.news.Plans()) != 0 {
		t.Fatal("编号重用时，以前那个任务的计划要去掉")
	}
}

// 不能提交的几种：一个任务都不能建。
func TestSaveRefused(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 1, year: 2021, zh: "雾港来信", own: "Fog"}}})
	const title = "雾港来信.2021.1080p.mkv"
	view := v.ask(title, "/影视", nil)
	try := func(what, code string, save any, dst string) string {
		t.Helper()
		rec := v.get(v.found(title, testMagnet), map[string]any{"dst": dst, "save": save})
		if rec.Code == 200 || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("%s：%d %s", what, rec.Code, rec.Body)
		}
		if got := v.l.sent(); len(got) != 0 {
			t.Fatalf("%s：不该交给 Lumibox：%s", what, got)
		}
		return rec.Body.String()
	}
	v.d.token = `,"rename_inside":1`
	try("旧版的 Lumibox", "lumibox_old", view.Save, "/影视")
	v.d.token = `,"offline_place":1`
	try("目录不在了", "dst_gone", view.Save, "/没有")
	bad := view.Save
	bad.Year = 12
	try("年份不对", "bad_year", bad, "/影视")
	wrong := view.Save
	wrong.Folder = "别的文件夹"
	if s := try("文件夹是编的", "folder_changed", wrong, "/影视"); !strings.Contains(s, `"folder":"雾港来信 (2021)"`) || !strings.Contains(s, `"state":"ok"`) {
		t.Fatalf("要带上新的样子：%s", s)
	}
	// 弹窗开着的时候，同一部的文件夹被改了名
	v.d.put("/影视", "占位", "")
	v.l.with(func() { v.d.dirs["/影视"] = files("我的雾港/") })
	v.a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "我的雾港", Source: "tmdb", SourceID: "movie:1", Title: "雾港来信"})
	if s := try("文件夹变了", "folder_changed", view.Save, "/影视"); !strings.Contains(s, `"folder":"我的雾港"`) || !strings.Contains(s, `"joined":true`) {
		t.Fatalf("要带上新的样子：%s", s)
	}
	v.l.with(func() { v.d.dirs["/影视"] = files("雾港来信 (2021)/") })
	v.a.o.Infos.Renamed("/影视", "我的雾港", "删掉了")
	v.a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "雾港来信 (2021)", Source: "tmdb", SourceID: "movie:88", Title: "另一部"})
	try("名字被占着", "title_taken", view.Save, "/影视")

	v.l.with(func() { v.d.dirs["/影视"] = nil; v.d.dirs["/影视"] = []lumibox.Entry{} })
	v.a.news.PutRename(store.Rename{ID: "r", URL: v.a.o.Store.Lumibox().URL, Connection: v.a.o.Store.Lumibox().Connection, Dir: "/影视", Old: "雾港来信 (2021)", New: "雾港", Started: time.Now().Unix()})
	try("正在改名", "rename_busy", view.Save, "/影视")
}

// Lumibox 收下了却没有回话：说清楚，不当成没交过。
func TestSaveSilent(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	v.l.silent = true
	rec := v.get(v.found("片子", testMagnet), map[string]any{"dst": "/影视"})
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "lumibox_silent") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	v.d.Close()
	rec = v.get(v.found("片子", testMagnet), map[string]any{"dst": "/影视"})
	if !strings.Contains(rec.Body.String(), "lumibox_unreachable") {
		t.Fatalf("根本没连上的是另一回事：%s", rec.Body)
	}
}

// 演示时提交：成功、文件夹变了、没有回话各有一条；任务列表什么样子都有。
func TestDemoSave(t *testing.T) {
	st, _ := store.Open(t.TempDir(), "")
	a := newLB(Options{Store: st, Demo: true})
	v := &saving{matching: &matching{t: t, a: a, s: &resources{a: a}}}
	v.s.search(httptest.NewRecorder(), httptest.NewRequest("GET", "/x?q=x", nil))
	for i, it := range demoResources {
		want := ""
		switch {
		case strings.HasPrefix(it.Title, "换新渡口"):
			want = "folder_changed"
		case strings.HasPrefix(it.Title, "沉默信使"):
			want = "lumibox_silent"
		case strings.HasPrefix(it.Title, "灯塔回声"):
			want = "title_taken"
		case strings.HasPrefix(it.Title, "慢船"):
			continue
		}
		g := names.Parse(it.Title, it.Cats)
		dst := map[names.Kind]string{names.Comic: "/漫画", names.Novel: "/小说", names.Other: "/软件"}[g.Kind]
		view := v.ask(it.Title, orElse(dst, "/影视"), map[string]any{"kind": g.Kind})
		rec := v.get(fmt.Sprint("demo-", i+1), map[string]any{"dst": orElse(dst, "/影视"), "save": view.Save})
		if want == "" && rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s：%d %s", it.Title, rec.Code, rec.Body)
		}
		if want == "folder_changed" { // 换上新的样子再点一次就行了
			var again struct{ Match matchView }
			json.Unmarshal(rec.Body.Bytes(), &again)
			if rec := v.get(fmt.Sprint("demo-", i+1), map[string]any{"dst": "/影视", "save": again.Match.Save}); rec.Code != 200 {
				t.Errorf("再点一次：%s", rec.Body)
			}
		}
	}
	var list struct{ Tasks []taskRow }
	json.Unmarshal(call(a.downloads, "GET", "/x", nil).Body.Bytes(), &list)
	seen := map[string]bool{}
	for _, r := range list.Tasks {
		seen[r.State] = true
		seen["kept"] = seen["kept"] || r.Kept > 0
	}
	for _, s := range []string{"waiting", "running", "succeeded", "failed", "canceled", "kept"} {
		if !seen[s] {
			t.Errorf("演示的任务里没有 %s", s)
		}
	}
}

// act 点一个任务的取消、重试或不要了。
func act(h http.HandlerFunc, method string, id int64, what string) (int, string) {
	r := httptest.NewRequest(method, fmt.Sprintf("/api/v1/offline/%d%s", id, what), nil)
	r.SetPathValue("id", strconv.FormatInt(id, 10))
	rec := httptest.NewRecorder()
	h(rec, r)
	return rec.Code, rec.Body.String()
}

func (v *saving) ref(id int64) string {
	var view struct{ Tasks []taskRow }
	json.Unmarshal(call(v.a.downloads, "GET", "/x", nil).Body.Bytes(), &view)
	for _, row := range view.Tasks {
		if row.ID == id {
			return "?ref=" + row.Ref
		}
	}
	return ""
}

func TestDownloadPauseResume(t *testing.T) {
	v, _ := fogSaving(t)
	id := v.order(fogTitle, "/影视")
	pause := func(ref string) int {
		code, _ := act(v.a.pauseDownload(), "POST", id, "/pause"+ref)
		return code
	}
	old := v.ref(id)
	if pause(old) != 409 {
		t.Fatal("旧版下载器不支持暂停")
	}
	v.l.with(func() {
		x := &v.l.tasks[0]
		x.State, x.CanPause, x.DoneBytes, x.TotalBytes = "running", true, 12, 30
	})
	current := v.ref(id)
	if pause("") != 409 || pause(old) != 409 || pause("?ref="+taskRef(store.NewID(), v.l.tasks[0])) != 409 || len(v.l.calls) != 0 {
		t.Fatal("旧状态或另一实例的同号任务不能操作")
	}
	if pause(current) != 200 {
		t.Fatal("不能暂停")
	}
	v.a.tidyAll(t.Context())
	if v.plan(id).Done || v.l.tasks[0].DoneBytes != 12 || !taskAlive(v.l.tasks[0]) {
		t.Fatal("暂停时不应整理或清空进度")
	}
	paused := v.ref(id)
	if code, _ := act(v.a.dropDownload(), "DELETE", id, paused); code != 409 {
		t.Fatal("暂停时不能删除记录")
	}
	if code, _ := act(v.a.resumeDownload(), "POST", id, "/resume"+paused); code != 200 || v.l.tasks[0].State != "waiting" || len(v.l.got) != 1 {
		t.Fatal("应继续原任务，不应再次提交")
	}
	v.l.end(id, "succeeded", 1, 1)
	if code, _ := act(v.a.dropDownload(), "DELETE", id, v.ref(id)); code != 200 || v.ref(id) != "" {
		t.Fatal("已完成的任务应能从列表删除")
	}
}

// 部分没存进去：先配上资料，重试以后把后来存进去的再配一遍；不要了就清掉。
func TestTaskActs(t *testing.T) {
	v, _ := fogSaving(t)
	retry := func(id int64) (int, string) { return act(v.a.retryDownload(), "POST", id, "/retry"+v.ref(id)) }
	drop := func(id int64) (int, string) { return act(v.a.dropDownload(), "DELETE", id, v.ref(id)) }
	cancel := func(id int64) (int, string) { return act(v.a.cancelDownload(), "POST", id, "/cancel"+v.ref(id)) }

	id := v.order(fogTitle, "/影视")
	if c, s := retry(id); c != 409 || !strings.Contains(s, "task_changed") {
		t.Fatalf("还在下的不能重试：%d %s", c, s)
	}
	if c, s := drop(id); c != 409 || len(v.l.calls) != 0 {
		t.Fatalf("还在下的不能删：%d %s", c, s)
	}
	v.l.end(id, "failed", 0, 0)
	v.a.tidyAll(t.Context())
	if v.plan(id).Done {
		t.Fatal("一个都没存进去的留着等重试")
	}
	if c, s := retry(id); c != 200 || s != "{\"ok\":true}\n" {
		t.Fatalf("重试：%d %s", c, s)
	}
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.l.end(id, "failed", 1, 2)
	v.a.tidyAll(t.Context())
	if len(v.d.wrote()) != 2 || !v.plan(id).Done {
		t.Fatalf("存进去一部分：%v %+v", v.d.wrote(), v.plan(id))
	}
	retry(id)
	if p := v.plan(id); p.Done || p.Tries != 0 || !p.Ready {
		t.Fatalf("重试以后要再整理一遍：%+v", p)
	}
	v.l.end(id, "succeeded", 2, 2)
	v.a.tidyAll(t.Context())
	if len(v.d.wrote()) != 2 || !v.plan(id).Done {
		t.Fatalf("再整理也不重写：%v %+v", v.d.wrote(), v.plan(id))
	}
	if c, s := cancel(id); c != 409 {
		t.Fatalf("下完的不能取消：%d %s", c, s)
	}

	// 取消了的也能重试
	id = v.order(fogTitle, "/影视")
	v.l.with(func() { v.l.warn = "没清干净" })
	if c, s := cancel(id); c != 200 || !strings.Contains(s, `"warning":"没清干净`) {
		t.Fatalf("取消时的说明要带回来：%d %s", c, s)
	}
	v.l.with(func() { v.l.warn = "" })
	v.a.tidyAll(t.Context())
	if !v.plan(id).Done {
		t.Fatal("取消了就不用整理")
	}
	if retry(id); v.plan(id).Done {
		t.Fatal("取消以后重试，下完还要整理")
	}
	v.l.end(id, "failed", 0, 0)
	v.l.with(func() { v.l.warn = "下载工具里的没删成" })
	if c, s := drop(id); c != 200 || !strings.Contains(s, "下载工具里的没删成") {
		t.Fatalf("不要了：%d %s", c, s)
	}
	if _, ok := v.a.news.Plans()[strconv.FormatInt(id, 10)]; ok {
		t.Fatal("计划也一起去掉")
	}
	if c, s := drop(id); c != 404 || !strings.Contains(s, "task_gone") {
		t.Fatalf("已经不在了：%d %s", c, s)
	}
	// 别的后台任务不让从这里动
	v.l.with(func() { v.l.tasks = append(v.l.tasks, lumibox.Task{ID: 50, Kind: "copy", State: "failed"}) })
	n := len(v.l.calls)
	if c, _ := drop(50); c != 404 || len(v.l.calls) != n {
		t.Fatalf("不是离线下载的：%d %v", c, v.l.calls)
	}

	// 任务行带着占了多少磁盘、存进去几个
	v.l.with(func() {
		v.l.tasks[0].Kept, v.l.tasks[0].DoneItems, v.l.tasks[0].TotalItems = 8<<30, 10, 12
	})
	if s := call(v.a.downloads, "GET", "/x", nil).Body.String(); !strings.Contains(s, `"kept":8589934592`) || !strings.Contains(s, `"done_items":10,"total_items":12`) {
		t.Fatalf("任务行：%s", s)
	}
}

func TestDemoActs(t *testing.T) {
	st, _ := store.Open(t.TempDir(), "")
	a := newLB(Options{Store: st, Demo: true})
	states := func() map[int64]string {
		m := map[int64]string{}
		for _, r := range a.demoTasks(time.Now()) {
			m[r.ID] = r.State
		}
		return m
	}
	act(a.cancelDownload(), "POST", 111, "/cancel")
	act(a.retryDownload(), "POST", 108, "/retry")
	_, s := act(a.dropDownload(), "DELETE", 109, "")
	if m := states(); m[111] != "canceled" || m[108] != "running" || m[109] != "" || !strings.Contains(s, "warning") {
		t.Fatalf("%v %s", m, s)
	}
}
