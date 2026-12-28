package server

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// landed 像 Lumibox 下完一个任务那样，把文件放进作品的文件夹。
func (l *loads) landed(full string, list ...string) {
	l.d.mu.Lock()
	defer l.d.mu.Unlock()
	add := func(dir, name string, isDir bool) {
		if !slices.ContainsFunc(l.d.dirs[dir], func(e lumibox.Entry) bool { return e.Name == name }) {
			l.d.dirs[dir] = append(l.d.dirs[dir], lumibox.Entry{Name: name, IsDir: isDir, Size: 9})
		}
	}
	add(path.Dir(full), path.Base(full), true)
	for _, f := range list {
		dir := full
		for _, p := range strings.Split(path.Dir(f), "/") {
			if p != "." {
				add(dir, p, true)
				dir += "/" + p
			}
		}
		add(dir, path.Base(f), false)
	}
	if l.d.dirs[full] == nil {
		l.d.dirs[full] = []lumibox.Entry{}
	}
}

// end 让一个任务结束。
func (l *loads) end(id int64, state string, done, total int64) {
	l.with(func() {
		t := &l.tasks[l.find(id)]
		t.State, t.DoneItems, t.TotalItems, t.FinishedAt = state, done, total, l.at+60
	})
}

func (v *saving) plan(id int64) store.Plan {
	return v.a.news.Plans()[strconv.FormatInt(id, 10)]
}

// order 从核对到提交，返回任务编号。
func (v *saving) order(title, dst string) int64 {
	v.t.Helper()
	rec := v.get(v.found(title, testMagnet), map[string]any{"dst": dst, "save": v.ask(title, dst, nil).Save})
	var out struct{ Tasks []int64 }
	if json.Unmarshal(rec.Body.Bytes(), &out); len(out.Tasks) != 1 {
		v.t.Fatalf("%s 没有交出去：%s", title, rec.Body)
	}
	return out.Tasks[0]
}

func quickTidy(t *testing.T) {
	was := tidyRest
	tidyRest = 0
	t.Cleanup(func() { tidyRest = was })
}

const (
	fogTitle = "雾港来信.2021.1080p.WEB-DL.mkv"
	fogDir   = "/影视/雾港来信 (2021)"
)

func fogSaving(t *testing.T) (*saving, *site) {
	quickTidy(t)
	v, s := newSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 900001, year: 2021, zh: "雾港来信", own: "Fog Harbor Letters"}}})
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w500/fog.png")
	return v, s
}

func TestTidyMovie(t *testing.T) {
	v, s := fogSaving(t)
	id := v.order(fogTitle, "/影视")
	v.l.with(func() { v.l.tasks[0].State = "running" })
	if soon := v.a.tidyAll(t.Context()); !soon || len(v.d.wrote()) != 0 {
		t.Fatalf("还在下的时候不动：%v %v", soon, v.d.wrote())
	}
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.l.end(id, "succeeded", 1, 1)
	if soon := v.a.tidyAll(t.Context()); soon {
		t.Fatal("都做完了")
	}
	same(t, "写进去的", v.d.wrote(), []string{fogDir + "/movie.nfo", fogDir + "/poster.png"})
	it, ok := v.a.o.Infos.Get("video", "/影视", "雾港来信 (2021)")
	if p := v.plan(id); !p.Done || !p.Ready || !ok || it.SourceID != "movie:900001" {
		t.Fatalf("计划 %+v，资料 %+v", p, it)
	}
	var list struct{ Tasks []taskRow }
	json.Unmarshal(call(v.a.downloads, "GET", "/x", nil).Body.Bytes(), &list)
	if w := list.Tasks[0].Saved.Work; w == nil || *w != (workRef{"video", "/影视", "雾港来信 (2021)"}) {
		t.Fatalf("任务行要能点开作品：%+v", list.Tasks[0].Saved)
	}

	// 删掉的海报不再冒出来；另一个版本下完了也不重写
	v.l.with(func() { v.d.drop(fogDir + "/poster.png") })
	hits := s.count("/3/movie/900001")
	id = v.order("雾港来信.2021.2160p.WEB-DL.mkv", "/影视")
	v.l.landed(fogDir, "雾港来信 (2021) - 2160p.mkv")
	v.l.end(id, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	same(t, "第二次", v.d.wrote(), []string{fogDir + "/movie.nfo"})
	if s.count("/3/movie/900001") != hits || !v.plan(id).Done {
		t.Fatal("已经有资料了，不该再取一遍")
	}
}

// 选好影片后，网盘里已经有了海报和简介。用下载计划的编号补图，不信任 NFO 的编号。
func TestTidyMovieFanartOnly(t *testing.T) {
	quickTidy(t)
	v, s := newSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 900001, year: 2021, zh: "雾港来信", own: "Fog Harbor Letters"}}})
	s.body("/3/movie/900001", `{"id":900001,"backdrop_path":"/wide.png","poster_path":"/other.png"}`)
	s.png("/t/p/w1280/wide.png")
	id := v.order(fogTitle, "/影视")
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	const nfo = `<movie><title>雾港来信</title><plot>自己写的。</plot><uniqueid type="tmdb">99</uniqueid></movie>`
	v.d.put(fogDir, "movie.nfo", nfo)
	v.d.put(fogDir, "poster.jpg", "旧海报")
	v.l.end(id, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	if !v.plan(id).Done || len(v.d.over) > 0 || v.d.files[fogDir+"/movie.nfo"] != nfo || v.d.files[fogDir+"/poster.jpg"] != "旧海报" ||
		v.d.files[fogDir+"/fanart.png"] != pngHead+"/t/p/w1280/wide.png" || s.count("/3/movie/99") != 0 || s.count("/t/p/w500") != 0 {
		t.Fatalf("已有资料时只应按下载计划补横图：%v %v", v.d.wrote(), s.hits)
	}
	if _, ok := v.a.o.Infos.Get("video", "/影视", "雾港来信 (2021)"); ok {
		t.Fatal("不应给已有网盘资料另建本机资料")
	}
}

// 同剧跨季追更：只写一份整剧海报、横图和简介。新的季补集名，刚查过的空集名不触发重复查询。
func TestTidyEpisodes(t *testing.T) {
	quickTidy(t)
	v, s := newSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 900002, year: 2023, tv: true, zh: "群星渡口", own: "Ferry of Stars"}}})
	s.body("/3/tv/900002", strings.Replace(portShow, `"poster_path":""`, `"poster_path":"/star.png","backdrop_path":"/wide.png"`, 1))
	s.body("/3/tv/900002/season/1", `{"episodes":[{"episode_number":1,"name":"启航","air_date":"2023-03-01"},{"episode_number":2,"name":"迷雾","air_date":"2023-03-08"},{"episode_number":3,"name":"Episode 3"}]}`)
	s.body("/3/tv/900002/season/2", `{"episodes":[{"episode_number":1,"name":"重逢"}]}`)
	s.png("/t/p/w500/star.png", "/t/p/w1280/wide.png")
	const dir = "/影视/群星渡口 (2023)"
	for _, ep := range []struct {
		s, n  int
		title string
	}{{1, 1, "启航"}, {1, 2, "迷雾"}, {1, 3, ""}, {2, 1, "重逢"}} {
		id := v.order(fmt.Sprintf("Ferry.of.Stars.S%02dE%02d.1080p.WEB-DL.mkv", ep.s, ep.n), "/影视")
		if p := v.plan(id); p.Path() != dir {
			t.Fatalf("第 %d 季第 %d 集存到了 %s", ep.s, ep.n, p.Path())
		}
		file := fmt.Sprintf("Season %02d/群星渡口 S%02dE%02d.mkv", ep.s, ep.s, ep.n)
		v.l.landed(dir, file)
		v.l.end(id, "succeeded", 1, 1)
		v.a.tidyAll(t.Context())
		<-v.a.fill(target{kind: "video", dir: "/影视", full: dir, e: lumibox.Entry{Name: "群星渡口 (2023)", IsDir: true}}, nil, "zh", false)
		if ch := v.a.fills.now("video\x00/影视\x00群星渡口 (2023)"); ch != nil {
			<-ch
		}
		it, _ := v.a.o.Infos.Get("video", "/影视", "群星渡口 (2023)")
		if e, ok := findEpisode(it.Episodes, epKey{ep.s, ep.n}); !ok || e.Title != ep.title {
			t.Fatalf("第 %d 季第 %d 集的标题：%+v", ep.s, ep.n, it.Episodes)
		}
	}
	same(t, "写进去的", v.d.wrote(), []string{dir + "/fanart.png", dir + "/poster.png", dir + "/tvshow.nfo"})
	if len(v.d.over) != 0 || s.count("/3/tv/900002/season/") != 2 || s.count("/t/p/w500/star.png") != 1 || s.count("/t/p/w1280/wide.png") != 1 {
		t.Fatalf("已有海报和横图不重复下载或覆盖，集名每季查一次：%v %v", v.d.over, s.hits)
	}
	if n := s.count("/3/tv/900002?"); n != 1 {
		t.Fatalf("资料取了 %d 遍", n)
	}
}

// Aleph 关着的时候下完了：再打开时补上。Lumibox 的钟差得再多也认得出是哪个任务。
func TestTidyAfterRestart(t *testing.T) {
	v, _ := fogSaving(t)
	dir := t.TempDir()
	news, _ := store.OpenNews(dir)
	v.a.news = news
	v.l.with(func() { v.l.at = time.Now().Add(time.Hour).Unix() })
	id := v.order(fogTitle, "/影视")
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.l.end(id, "succeeded", 1, 1)

	again, err := store.OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := newLB(Options{Store: v.a.o.Store, Infos: v.a.o.Infos})
	b.news = again
	b.tidyAll(t.Context())
	same(t, "重启以后", v.d.wrote(), []string{fogDir + "/movie.nfo", fogDir + "/poster.png"})
	if !again.Plans()["1"].Done {
		t.Fatal("计划没有结束")
	}

	// 任务清掉了：照文件夹里有的来
	v.l.with(func() { v.l.tasks = nil })
	again.SetPlan(5, store.Plan{URL: v.a.o.Store.Lumibox().URL, Connection: v.a.o.Store.Lumibox().Connection, Created: 3, Dst: "/影视", Folder: "群星", Kind: "movie", Title: "群星"})
	v.l.landed("/影视/群星", "a.mkv")
	b.tidyAll(t.Context())
	if p := again.Plans()["5"]; !p.Done || !p.Ready {
		t.Fatalf("任务清掉了：%+v", p)
	}
}

func TestTidySwitchedServer(t *testing.T) {
	v, _ := fogSaving(t)
	id := v.order(fogTitle, "/影视")
	v.l.landed(fogDir, "同名电影.mkv")
	v.l.end(id, "succeeded", 1, 1)
	cfg := v.a.o.Store.Lumibox()
	// 用同一套夹具另开一个地址，连任务时间、编号和目录都一样。
	other := httptest.NewServer(v.d.mux)
	defer other.Close()
	cfg.URL = other.URL
	if err := v.a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	v.a.tidyAll(t.Context())
	if len(v.d.wrote()) != 0 || v.plan(id).Done || len(v.a.plansFor(other.URL)) != 0 {
		t.Fatal("换地址后不能沿用原来的计划")
	}
}

func TestTidySwitchedToken(t *testing.T) {
	v, _ := fogSaving(t)
	id := v.order(fogTitle, "/影视")
	v.l.landed(fogDir, "同名电影.mkv")
	v.l.end(id, "succeeded", 1, 1)
	first := v.a.o.Store.Lumibox()
	next := first
	next.Token = rand.Text()
	for _, cfg := range []store.Lumibox{next, first} {
		if err := v.a.o.Store.SetLumibox(cfg); err != nil {
			t.Fatal(err)
		}
		v.a.tidyAll(t.Context())
		now := v.a.o.Store.Lumibox()
		if len(v.d.wrote()) != 0 || v.plan(id).Done || len(v.a.plansFor(now.URL)) != 0 || v.a.news.TaskName(now.Connection, id) != "" {
			t.Fatal("换令牌或换回原令牌后不能再按旧计划入库")
		}
	}
}

func TestTidyLumiboxRetry(t *testing.T) {
	v, _ := fogSaving(t)
	id := v.order(fogTitle, "/影视")
	v.l.end(id, "canceled", 0, 0)
	v.a.tidyAll(t.Context())
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.a.tidyAll(t.Context())
	if len(v.d.wrote()) != 0 {
		t.Fatal("取消后不写资料")
	}
	v.l.with(func() { v.l.tasks[0].Retries++ })
	v.l.end(id, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	if p := v.plan(id); !p.Done || p.Watch || !p.Ready || p.Retries != 1 || len(v.d.wrote()) != 2 {
		t.Fatalf("从 Lumibox 重试后需要整理：%+v", p)
	}
}

func TestTidyStates(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(v *saving, id int64)
		wrote int
		done  bool
	}{
		{"部分没存进去，存进去的照样配", func(v *saving, id int64) {
			v.l.landed(fogDir, "雾港来信 (2021).mkv")
			v.l.end(id, "failed", 1, 2)
		}, 2, true},
		{"一个都没存进去，等重试", func(v *saving, id int64) { v.l.end(id, "failed", 0, 0) }, 0, false},
		{"取消了", func(v *saving, id int64) {
			v.l.landed(fogDir, "雾港来信 (2021).mkv")
			v.l.end(id, "canceled", 0, 0)
		}, 0, true},
		{"已经有封面", func(v *saving, id int64) {
			v.l.landed(fogDir, "雾港来信 (2021).mkv", "cover.jpg")
			v.l.end(id, "succeeded", 1, 1)
		}, 1, true},
		{"文件夹改了名", func(v *saving, id int64) {
			v.l.landed("/影视/改了名", "雾港来信 (2021).mkv")
			v.l.end(id, "succeeded", 1, 1)
		}, 0, true},
		{"空目录不写资料", func(v *saving, id int64) {
			v.l.landed(fogDir)
			v.l.end(id, "succeeded", 1, 1)
		}, 0, true},
		{"编号已经是别的任务", func(v *saving, id int64) {
			v.l.landed(fogDir, "同名电影.mkv")
			v.l.with(func() { v.l.tasks[0].CreatedAt++; v.l.tasks[0].State = "running" })
		}, 0, true},
		{"不能写", func(v *saving, id int64) {
			v.l.landed(fogDir, "雾港来信 (2021).mkv")
			v.l.with(func() { v.d.noWrite = true })
			v.l.end(id, "succeeded", 1, 1)
		}, 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, _ := fogSaving(t)
			id := v.order(fogTitle, "/影视")
			c.setup(v, id)
			for range tidyTries + 1 {
				v.a.tidyAll(t.Context())
			}
			if got := v.d.wrote(); len(got) != c.wrote {
				t.Errorf("写了 %v", got)
			}
			if p := v.plan(id); p.Done != c.done {
				t.Errorf("计划：%+v", p)
			}
		})
	}
}

// 资料取不到时隔一会儿再试，三次以后就算了；Lumibox 连不上不算次数。
func TestTidyRetries(t *testing.T) {
	quickTidy(t)
	v, s := newSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 900001, year: 2021, zh: "雾港来信", own: "Fog"}}})
	bad := true
	s.HandleFunc("GET /3/movie/900001", func(w http.ResponseWriter, r *http.Request) {
		if bad {
			w.WriteHeader(500)
			return
		}
		w.Write([]byte(fogMovie))
	})
	s.png("/t/p/w500/fog.png")
	id := v.order(fogTitle, "/影视")
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.l.end(id, "succeeded", 1, 1)
	for n := 1; n <= tidyTries; n++ {
		if soon := v.a.tidyAll(t.Context()); soon != (n < tidyTries) || v.plan(id).Tries != n || v.plan(id).Done != (n == tidyTries) {
			t.Fatalf("第 %d 次：%v %+v", n, soon, v.plan(id))
		}
	}
	if len(v.d.wrote()) != 0 || !v.plan(id).Ready {
		t.Fatalf("没取到资料：%v %+v", v.d.wrote(), v.plan(id))
	}

	bad = false
	id = v.order("雾港来信.2021.2160p.mkv", "/影视")
	v.l.end(id, "succeeded", 1, 1)
	tidyRest = time.Hour
	v.l.with(func() { delete(v.d.dirs, "/影视"); v.d.dirs["/影视"] = nil })
	v.a.tidyAll(t.Context())
	if v.plan(id).Tries != 1 {
		t.Fatalf("文件夹不在算一次：%+v", v.plan(id))
	}
	v.a.tidyAll(t.Context())
	if v.plan(id).Tries != 1 {
		t.Fatalf("没到时候不该再试：%+v", v.plan(id))
	}
	v.d.Close()
	if soon := v.a.tidyAll(t.Context()); !soon || v.plan(id).Tries != 1 {
		t.Fatalf("Lumibox 连不上不算：%+v", v.plan(id))
	}
}

// 下的时候资料库连不上：下完了再查一次，对得上就配上，名字不动。
func TestTidyLate(t *testing.T) {
	works := &shelfOfWorks{tmdb: []tmdbWork{{id: 900001, year: 2021, zh: "雾港来信", own: "Fog"}}, fail: map[string]int{"tmdb": 500, "bangumi": 500}}
	quickTidy(t)
	v, s := newSaving(t, works)
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w500/fog.png")
	id := v.order(fogTitle, "/影视")
	if v.plan(id).ID != "" {
		t.Fatal("这时候还不知道是哪一部")
	}
	works.fail = nil
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.l.end(id, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	same(t, "写进去的", v.d.wrote(), []string{fogDir + "/movie.nfo", fogDir + "/poster.png"})
}

// 存到媒体库以外的目录：海报和资料文件照样放，不进 Aleph 的资料库，任务行也不给点开。
func TestTidyElsewhere(t *testing.T) {
	v, _ := fogSaving(t)
	id := v.order(fogTitle, "/软件")
	v.l.landed("/软件/雾港来信 (2021)", "雾港来信 (2021).mkv")
	v.l.end(id, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	same(t, "写进去的", v.d.wrote(), []string{"/软件/雾港来信 (2021)/movie.nfo", "/软件/雾港来信 (2021)/poster.png"})
	if _, ok := v.a.o.Infos.Get("video", "/软件", "雾港来信 (2021)"); ok {
		t.Fatal("不是媒体库的不该进资料库")
	}
	if w := v.a.savedOf(v.l.tasks[0], v.a.news.Plans()); w == nil || w.Work != nil {
		t.Fatalf("不是媒体库的点不开：%+v", w)
	}
}

// 资料库里没有的书：用书自己的封面。
func TestTidyBookCover(t *testing.T) {
	quickTidy(t)
	for _, c := range []struct {
		name, title, dst string
		files            []string
		inside           map[string][]string // 压缩包 → 里面的图
		beside           []string
		want             string // 从哪张图来的，空的是不该写
	}{
		{"漫画用第一张", "[Comic][林某][星港漫游][第01-02卷]", "/漫画", []string{"星港漫游 Vol.02.cbz", "星港漫游 Vol.01.cbz"},
			map[string][]string{"星港漫游 Vol.01.cbz": {"b/002.png", "b/001.png"}, "星港漫游 Vol.02.cbz": {"x.png"}}, nil, "b/001.png"},
		{"小说只认叫封面的", "《长夜行》作者：某某.epub", "/小说", []string{"长夜行 (某某).epub"},
			map[string][]string{"长夜行 (某某).epub": {"OEBPS/a.png", "OEBPS/my_Cover.png"}}, nil, "OEBPS/my_Cover.png"},
		{"插图不当封面", "《长夜行》作者：某某.epub", "/小说", []string{"长夜行 (某某).epub"}, map[string][]string{"长夜行 (某某).epub": {"OEBPS/a.png"}}, nil, ""},
		{"txt 和 mobi 取不出来", "《长夜行》作者：某某.txt", "/小说", []string{"长夜行 (某某).txt", "长夜行 (某某).mobi"}, nil, nil, ""},
		{"几种格式里挑 epub", "《长夜行》作者：某某.txt", "/小说", []string{"长夜行 (某某).txt", "长夜行 (某某).epub"},
			map[string][]string{"长夜行 (某某).epub": {"cover.png"}}, nil, "cover.png"},
		{"已经有封面", "[Comic][林某][星港漫游][第01卷]", "/漫画", []string{"星港漫游 Vol.01.cbz", "cover.jpg"}, map[string][]string{"星港漫游 Vol.01.cbz": {"1.png"}}, nil, ""},
		{"旁边有以前写的封面", "[Comic][林某][星港漫游][第01卷]", "/漫画", []string{"星港漫游 Vol.01.cbz"}, map[string][]string{"星港漫游 Vol.01.cbz": {"1.png"}}, []string{"星港漫游 (林某)-poster.jpg"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, _ := newSaving(t, &shelfOfWorks{})
			v.d.mux.HandleFunc("GET /api/v1/fs/archive", func(w http.ResponseWriter, r *http.Request) {
				out := []map[string]any{}
				for _, p := range c.inside[path.Base(r.URL.Query().Get("path"))] {
					out = append(out, map[string]any{"path": p, "size": 9})
				}
				json.NewEncoder(w).Encode(map[string]any{"entries": out})
			})
			v.d.mux.HandleFunc("GET /ad/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(pngHead + r.URL.Query().Get("inner"))) })
			id := v.order(c.title, c.dst)
			full := v.plan(id).Path()
			v.l.landed(full, c.files...)
			for _, n := range c.beside {
				v.l.with(func() { v.d.dirs[c.dst] = append(v.d.dirs[c.dst], lumibox.Entry{Name: n}) })
			}
			v.l.end(id, "succeeded", 1, 1)
			v.a.tidyAll(t.Context())
			got := v.d.wrote()
			if c.want == "" && len(got) != 0 || c.want != "" && (!slices.Equal(got, []string{full + "/poster.png"}) || v.d.files[got[0]] != pngHead+c.want) {
				t.Errorf("写了 %v", got)
			}
			if !v.plan(id).Done {
				t.Errorf("取不出封面不算没做成：%+v", v.plan(id))
			}
		})
	}
}
