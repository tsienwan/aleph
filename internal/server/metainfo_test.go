package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// drive 是能读能写的假 Lumibox：目录里有什么由测试放，写进来的文件记在 files 里。
type drive struct {
	*httptest.Server
	mu      sync.Mutex
	dirs    map[string][]lumibox.Entry
	files   map[string]string
	lists   map[string]int
	over    []string // 带着 overwrite 写的
	noWrite bool     // 目录不能写
	noDel   bool     // 令牌的主人不能删改
	failPut bool     // 上传时网盘暂不可用
	token   string   // 查令牌的回话里另外带的几项，以逗号开头
	asked   int      // 查过几次令牌
	mux     *http.ServeMux
}

func newDrive(t *testing.T, dirs map[string][]lumibox.Entry) *drive {
	t.Helper()
	d := &drive{dirs: dirs, files: map[string]string{}, lists: map[string]int{}}
	mux := http.NewServeMux()
	d.mux = mux
	deny := func(w http.ResponseWriter, code int, name string) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"error":{"code":%q,"message":"不行"}}`, name)
	}
	mux.HandleFunc("/api/v1/token", func(w http.ResponseWriter, r *http.Request) {
		d.asked++
		w.Write([]byte(`{"user":{"id":1,"name":"tester","role":"user"},"paths":["/"],"read_only":false` + d.token + `}`))
	})
	mux.HandleFunc("/api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		items, ok := d.dirs[p]
		d.lists[p]++
		if !ok {
			deny(w, 404, "not_found")
			return
		}
		b, _ := json.Marshal(items)
		perms := `["write","delete","offline"]`
		if d.noDel {
			perms = `["write","offline"]`
		}
		fmt.Fprintf(w, `{"path":"","write":%v,"perms":%s,"items":%s}`, !d.noWrite, perms, b)
	})
	mux.HandleFunc("PUT /api/v1/fs/upload", func(w http.ResponseWriter, r *http.Request) {
		if d.failPut {
			deny(w, 503, "down")
			return
		}
		q := r.URL.Query()
		dir, name := q.Get("dir"), q.Get("name")
		b := new(strings.Builder)
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		at := slices.IndexFunc(d.dirs[dir], func(e lumibox.Entry) bool { return e.Name == name })
		if q.Get("overwrite") == "1" {
			if d.noDel {
				deny(w, 403, "forbidden")
				return
			}
			d.over = append(d.over, dir+"/"+name)
		} else if at >= 0 {
			deny(w, 409, "exists")
			return
		}
		if at < 0 {
			d.dirs[dir] = append(d.dirs[dir], lumibox.Entry{Name: name, Size: int64(b.Len())})
		}
		d.files[dir+"/"+name] = b.String()
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("POST /api/v1/fs/remove", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Paths []string }
		json.NewDecoder(r.Body).Decode(&in)
		if d.noDel {
			deny(w, 403, "forbidden")
			return
		}
		for _, p := range in.Paths {
			d.drop(p)
		}
		w.Write([]byte(`{"failed":[]}`))
	})
	mux.HandleFunc("/d/", func(w http.ResponseWriter, r *http.Request) {
		s, ok := d.files[strings.TrimPrefix(r.URL.Path, "/d")]
		if !ok {
			deny(w, 404, "not_found")
			return
		}
		w.Write([]byte(s))
	})
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(d.Close)
	return d
}

// drop 删掉一个文件；调用时要拿着锁，或者没有别人在用。
func (d *drive) drop(p string) {
	i := strings.LastIndex(p, "/")
	d.dirs[p[:i]] = slices.DeleteFunc(d.dirs[p[:i]], func(e lumibox.Entry) bool { return e.Name == p[i+1:] })
	delete(d.files, p)
}

// put 放一个文件进去，像是用户自己放的。
func (d *drive) put(dir, name, body string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dirs[dir] = append(d.dirs[dir], lumibox.Entry{Name: name, Size: int64(len(body))})
	d.files[dir+"/"+name] = body
}

func (d *drive) wrote() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Sorted(maps.Keys(d.files))
}

func files(names ...string) (out []lumibox.Entry) {
	for _, n := range names {
		dir, isDir := strings.CutSuffix(n, "/")
		out = append(out, lumibox.Entry{Name: dir, IsDir: isDir, Size: 9})
	}
	return out
}

// infoHarness 是接好了假网盘、填好了 TMDB 密钥的 lb，直接调处理函数。
func infoHarness(t *testing.T, d *drive) *lb {
	t.Helper()
	a, h := infoLB(t)
	t.Cleanup(a.waitInfo)
	h.connect(d.URL)
	if err := h.st.Update(func(s *store.State) {
		s.Meta.TMDBKey = "good-key"
		s.Lumibox.Libraries = store.Libraries{Video: []string{"/影视", "/影视二"}, Comic: []string{"/漫画"}, Novel: []string{"/小说"}}
	}); err != nil {
		t.Fatal(err)
	}
	return a
}

// 补资料可能继续预取人物照片。先等补全任务，再等图片写盘，避免读取请求记录或清理临时目录时还在写。
func (a *lb) waitInfo() {
	for _, f := range []*flights{&a.fills, &a.pics.fly} {
		f.mu.Lock()
		pending := slices.Collect(maps.Values(f.m))
		f.mu.Unlock()
		for _, done := range pending {
			<-done
		}
	}
}

func call(h http.HandlerFunc, method, target string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(method, target, strings.NewReader(string(b))))
	return rec
}

type infoJSON struct {
	Title, Original, Author, Tagline string
	Source                           string
	SourceID                         string `json:"source_id"`
	OverviewLang                     string `json:"overview_lang"`
	Minutes                          int
	Rating                           float64
	Countries, Genres                []string
	Fill                             bool
	People                           []struct {
		Ref, Name, Role, Job, Photo, About string
		Works                              []Item
	}
	Episodes map[string]struct {
		Title, About, Date string
		Minutes            int
	}
}

type itemJSON struct {
	Title, Description string
	Info               infoJSON
}

func (a *lb) openItem(t *testing.T, kind, dir, name string) itemJSON {
	t.Helper()
	rec := httptest.NewRecorder()
	a.item(rec, httptest.NewRequest("GET", "/api/v1/item?"+url.Values{"kind": {kind}, "dir": {dir}, "name": {name}}.Encode(), nil))
	var out itemJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("打不开：%d %s", rec.Code, rec.Body)
	}
	return out
}

func (a *lb) choose(t *testing.T, kind, dir, name, source, id string) map[string]any {
	t.Helper()
	rec := call(a.metaApply, "POST", "/api/v1/meta", map[string]string{"kind": kind, "dir": dir, "name": name, "source": source, "id": id, "lang": "zh"})
	out := map[string]any{}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 {
		t.Fatalf("选定失败：%d %s", rec.Code, rec.Body)
	}
	return out
}

// 手动选择的目标必须始终是当前片库里的作品，不能沿用下载整理可写入库外目录的例外。
func TestManualInfoAuthorization(t *testing.T) {
	for _, change := range []string{"列目录时移出片库", "取资料时缩小范围", "写前移出片库", "写前令牌只读"} {
		t.Run(change, func(t *testing.T) {
			s := newSite(t)
			d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("旧片/"), "/影视/旧片": files("旧片.mkv")})
			a := infoHarness(t, d)
			revoke := func() {
				if err := a.o.Store.Update(func(st *store.State) {
					switch change {
					case "取资料时缩小范围":
						st.Lumibox.Scopes = []string{"/影视二"}
					case "写前令牌只读":
						st.Lumibox.ReadOnly = true
					default:
						st.Lumibox.Libraries.Video = nil
					}
				}); err != nil {
					t.Error(err)
				}
			}
			d.mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
				dir := r.URL.Query().Get("path")
				d.lists[dir]++
				if change == "列目录时移出片库" && dir == "/影视" ||
					strings.HasPrefix(change, "写前") && dir == "/影视/旧片" && d.lists[dir] == 2 {
					revoke()
				}
				json.NewEncoder(w).Encode(lumibox.Listing{Items: d.dirs[dir], Write: true})
			})
			s.HandleFunc("GET /3/movie/7", func(w http.ResponseWriter, r *http.Request) {
				if change == "取资料时缩小范围" {
					revoke()
				}
				w.Write([]byte(`{"id":7,"title":"旧片","poster_path":"/p.png","backdrop_path":"/w.png"}`))
			})
			s.png("/t/p/w500/p.png", "/t/p/w1280/w.png")
			rec := call(a.metaApply, "POST", "/api/v1/meta", map[string]string{"kind": "video", "dir": "/影视", "name": "旧片", "source": "tmdb", "id": "movie:7", "lang": "zh"})
			if len(d.wrote()) != 0 {
				t.Fatalf("授权变化后仍写入了 %v", d.wrote())
			}
			if !strings.HasPrefix(change, "写前") {
				if _, ok := a.o.Infos.Get("video", "/影视", "旧片"); ok || rec.Code != http.StatusConflict || s.count("/t/p/") != 0 {
					t.Fatalf("失效请求不应保存资料或继续取图：%d %s", rec.Code, rec.Body)
				}
			}
		})
	}
}

// fillNow 等后台补完。
func (a *lb) fillNow(t *testing.T, kind, dir, name string, force bool) {
	t.Helper()
	ctx := t.Context()
	tg, err := a.lookup(ctx, kind, dir, name)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.parts(ctx, tg)
	<-a.fill(tg, list, "zh", force)
}

const fogMovie = `{"id":900001,"title":"雾港来信","original_title":"Fog Harbor Letters","release_date":"2021-05-01","overview":"","poster_path":"/fog.png","runtime":112,
	"tagline":"等一封信","vote_average":8.14,"genres":[{"name":"剧情"},{"name":"悬疑"}],"origin_country":["JP"],"production_countries":[{"iso_3166_1":"US"}],
	"credits":{"cast":[{"id":900103,"name":"陆青禾","character":"沈母","order":1},{"id":900101,"name":"林见川","character":"沈渡","order":0,"profile_path":"/lin.png"},{"id":900101,"name":"林见川","character":"沈渡的哥哥","order":2,"profile_path":"/lin.png"}],
		"crew":[{"id":900102,"name":"同名导演","job":"Director","profile_path":"/zhou.png"},{"id":900104,"name":"同名导演","job":"Director"},{"id":900105,"name":"灯光","job":"Gaffer"}]},
	"translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"overview":"A letter."}},{"iso_639_1":"zh","iso_3166_1":"TW","data":{"overview":"一封信。"}},{"iso_639_1":"zh","iso_3166_1":"CN","data":{"overview":" "}}]}}`

// 电影：片长、国家、原名、每种语言的简介；同名的两位导演都在，演两个角色的只有一位。
func TestMovieInfo(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w500/fog.png", "/t/p/w185/lin.png", "/t/p/w185/zhou.png")
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("雾港来信 (2021)/"), "/影视/雾港来信 (2021)": files("雾港来信 (2021).mkv")})
	a := infoHarness(t, d)
	a.choose(t, "video", "/影视", "雾港来信 (2021)", "tmdb", "movie:900001")
	it := a.openItem(t, "video", "/影视", "雾港来信 (2021)")
	a.waitInfo()
	in := it.Info
	if it.Title != "雾港来信" || it.Description != "一封信。" || in.OverviewLang != "zh-TW" || in.Original != "Fog Harbor Letters" || in.Minutes != 112 || !slices.Equal(in.Countries, []string{"JP"}) ||
		in.Rating != 8.1 || in.SourceID != "movie:900001" || in.Fill || len(in.Episodes) != 0 {
		t.Fatalf("资料不对：%+v", it)
	}
	if p := in.People; len(p) != 4 || p[0].Ref != "tmdb:900102" || p[1].Ref != "tmdb:900104" || p[1].Name != "同名导演" || p[2].Role != "沈渡 / 沈渡的哥哥" || p[2].Photo == "" || p[3].Photo != "" {
		t.Fatalf("演职人员不对：%+v", p)
	}
	if !strings.Contains(s.hits[0], "credits%2Ctranslations") || s.count("/3/") != 1 {
		t.Fatalf("应该一次取全：%v", s.hits)
	}
}

func seasonJSON(from, to int, title func(int) string) string {
	var eps []string
	for n := from; n <= to; n++ {
		eps = append(eps, fmt.Sprintf(`{"episode_number":%d,"name":%q,"overview":"第 %d 集的简介","air_date":"2023-01-%02d","runtime":45}`, n, title(n), n, min(n, 28)))
	}
	return `{"episodes":[` + strings.Join(eps, ",") + `]}`
}

const portShow = `{"id":900002,"name":"群星渡口","original_name":"群星渡口","first_air_date":"2023-01-01","overview":"x","poster_path":"","vote_average":7,"origin_country":["CN"],
	"created_by":[],"aggregate_credits":{"cast":[
		{"id":900101,"name":"林见川","order":0,"profile_path":"/lin.png","roles":[{"character":"路人","episode_count":1},{"character":"船长","episode_count":20}]}],
	"crew":[{"id":1,"name":"只导一集的","jobs":[{"job":"Director","episode_count":1}]},{"id":2,"name":"导得最多的","jobs":[{"job":"Producer","episode_count":9},{"job":"Director","episode_count":12}]}]}}`

// 剧集：整部的演职人员、每集标题；双集、特别篇、认不出的不配，“第 7 集”不显示；只取文件夹里有的季，一季一次。
func TestShowInfo(t *testing.T) {
	s := newSite(t)
	s.body("/3/tv/900002", portShow)
	s.body("/3/tv/900002/season/1", seasonJSON(1, 60, func(n int) string { return map[int]string{1: "灯塔", 7: "第 7 集"}[n] }))
	s.body("/3/tv/900002/season/3", seasonJSON(1, 2, func(n int) string { return "Episode 1" }))
	s.png("/t/p/w185/lin.png")
	eps := []string{"群星渡口 S01E58-E59.mkv", "花絮.mkv"}
	for n := 1; n <= 57; n++ {
		eps = append(eps, fmt.Sprintf("群星渡口 S01E%02d.mkv", n))
	}
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("群星渡口 (2023)/"), "/影视/群星渡口 (2023)": files("Season 01/", "Season 03/", "Specials/"),
		"/影视/群星渡口 (2023)/Season 01": files(eps...), "/影视/群星渡口 (2023)/Season 03": files("群星渡口 S03E01.mkv"), "/影视/群星渡口 (2023)/Specials": files("群星渡口 S00E01.mkv")})
	a := infoHarness(t, d)
	a.choose(t, "video", "/影视", "群星渡口 (2023)", "tmdb", "tv:900002")
	in := a.openItem(t, "video", "/影视", "群星渡口 (2023)").Info
	a.waitInfo()
	if e := in.Episodes["Season 01/群星渡口 S01E01.mkv"]; e.Title != "灯塔" || e.About != "" || e.Date != "2023-01-01" || e.Minutes != 45 {
		t.Fatalf("第一集不对：%+v", e)
	}
	if e := in.Episodes["Season 01/群星渡口 S01E07.mkv"]; e.Title != "" || e.About != "" || e.Minutes != 45 {
		t.Fatalf("“第 7 集”不该当标题：%+v", e)
	}
	if len(in.Episodes) != 58 || s.count("/3/tv/900002/season/") != 2 || in.Fill {
		t.Fatalf("应该 57 集加第三季 1 集：%d，请求 %d 次，fill %v", len(in.Episodes), s.count("/3/tv/900002/season/"), in.Fill)
	}
	if p := in.People; len(p) != 3 || p[0].Name != "导得最多的" || p[2].Role != "船长" || !strings.Contains(s.hits[0], "aggregate_credits") {
		t.Fatalf("演职人员不对：%+v", p)
	}
	it, _ := a.o.Infos.Get("video", "/影视", "群星渡口 (2023)")
	if it.Overview != "x" || slices.ContainsFunc(it.Episodes, func(e store.Episode) bool { return e.About != "" }) {
		t.Fatal("只应保存整部剧的简介")
	}
	// 已经缓存的旧简介也不再随分集返回。
	_, err := a.o.Infos.Change(it.Kind, it.Dir, it.Name, func(now *store.Info, _ bool) ([]store.Person, bool) {
		now.Episodes[0].About = "旧的分集简介"
		return nil, true
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := a.openItem(t, "video", "/影视", it.Name).Info.Episodes["Season 01/群星渡口 S01E01.mkv"]; e.Title != "灯塔" || e.About != "" {
		t.Fatalf("旧资料只显示集名：%+v", e)
	}
	if it.Original != "" || it.Minutes != 0 {
		t.Fatalf("原名和标题一样时不该记：%+v", it)
	}
}

// 全剧的演职人员太大：退回 credits，不让整次失败；还是太大就没有演职人员。
func TestInfoTooBig(t *testing.T) {
	s := newSite(t)
	huge := strings.Repeat(" ", maxMetaJSON+1)
	both := false
	s.HandleFunc("GET /3/tv/900002", func(w http.ResponseWriter, r *http.Request) {
		switch x := r.URL.Query().Get("append_to_response"); {
		case strings.HasPrefix(x, "aggregate"), both && strings.HasPrefix(x, "credits"):
			w.Write([]byte(huge))
		case strings.HasPrefix(x, "credits"):
			w.Write([]byte(`{"id":900002,"name":"群星渡口","credits":{"cast":[{"id":5,"name":"最新一季的","character":"船长"}],"crew":[]}}`))
		default:
			w.Write([]byte(`{"id":900002,"name":"群星渡口"}`))
		}
	})
	got, err := tmdbDetail(t.Context(), "good-key", "tv:900002", "zh")
	if err != nil || len(got.people) != 1 || got.people[0].role != "船长" {
		t.Fatalf("应该退回 credits：%v %+v", err, got)
	}
	both = true
	if got, err = tmdbDetail(t.Context(), "good-key", "tv:900002", "zh"); err != nil || got.Title != "群星渡口" || len(got.people) != 0 {
		t.Fatalf("应该没有演职人员但有别的：%v %+v", err, got)
	}
}

const starPort = `{"id":4200,"type":1,"name":"Star Port","name_cn":"星港漫游","summary":"坐船看星星。","date":"2010-01-01","platform":"漫画","series":true,"images":{},"rating":{"score":7.5},"meta_tags":["漫画"],
	"infobox":[{"key":"中文名","value":"星港漫游"},{"key":"作画","value":[{"v":"乙画师"}]},{"key":"原作","value":"甲作者 / 丙作者"},{"key":"怪的","value":{"x":1}}]}`

// Bangumi 的书：分类、是不是系列、作者；角色带介绍、没有编号；搜索结果里也有。
func TestBookInfo(t *testing.T) {
	s := newSite(t)
	s.HandleFunc("POST /v0/search/subjects", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"data":[` + starPort + `]}`)) })
	s.body("/v0/subjects/4200", starPort)
	s.body("/v0/subjects/4200/persons", `[{"id":31,"name":"甲作者","relation":"原作"},{"id":32,"name":"乙画师","relation":"作画"}]`)
	s.body("/v0/subjects/4200/characters", `[{"id":9,"name":"乙画师","relation":"主角","summary":"会开船。\u0007\u202E"}]`)
	d := newDrive(t, map[string][]lumibox.Entry{"/漫画": files("星港漫游/"), "/漫画/星港漫游": files("Vol.01.cbz")})
	a := infoHarness(t, d)
	rec := call(a.metaSearch, "GET", "/api/v1/meta/search?kind=comic&source=bangumi&lang=zh&q=x", nil)
	if b := rec.Body.String(); !strings.Contains(b, `"author":"乙画师"`) || !strings.Contains(b, `"platform":"漫画"`) || !strings.Contains(b, `"series":true`) {
		t.Fatalf("搜索结果里应该有作者和分类：%s", b)
	}
	a.choose(t, "comic", "/漫画", "星港漫游", "bangumi", "4200")
	in := a.openItem(t, "comic", "/漫画", "星港漫游").Info
	if in.Author != "乙画师" || in.Original != "Star Port" || len(in.People) != 3 || in.People[1].Job != "art" || in.People[1].Ref != "bangumi:32" ||
		in.People[2].Ref != "" || in.People[2].Job != "character" || in.People[2].About != "会开船。" {
		t.Fatalf("书的资料不对：%+v", in)
	}
}

func bgmEps(from, to, first int) string {
	var eps []string
	for n := from; n <= to; n++ {
		eps = append(eps, fmt.Sprintf(`{"ep":%d,"sort":%d,"name":"JP%d","name_cn":"中%d","desc":"分集简介","airdate":"2023-1-1","duration_seconds":1430}`, n, n+first, n, n))
	}
	return strings.Join(eps, ",")
}

// Bangumi 一季一个条目：第一季的编号不配第二季的文件；跨季连着数的集号也对得上；一页放不下的再取有的那一页。
func TestBangumiEpisodes(t *testing.T) {
	s := newSite(t)
	for id, name := range map[string]string{"4301": "纸鸢物语", "4302": "纸鸢物语 第二季", "4303": "长篇"} {
		s.body("/v0/subjects/"+id, `{"id":1,"type":2,"name":"`+name+`"}`)
		s.body("/v0/subjects/"+id+"/persons", `[]`)
		s.body("/v0/subjects/"+id+"/characters", `[]`)
	}
	s.HandleFunc("GET /v0/episodes", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("subject_id") + "+" + q.Get("offset") {
		case "4301+0":
			w.Write([]byte(`{"total":12,"data":[` + bgmEps(1, 12, 0) + `]}`))
		case "4302+0":
			w.Write([]byte(`{"total":12,"data":[` + bgmEps(1, 12, 12) + `]}`))
		case "4303+0":
			w.Write([]byte(`{"total":900,"data":[` + bgmEps(1, 200, 0) + `]}`))
		case "4303+800":
			w.Write([]byte(`{"total":900,"data":[` + bgmEps(801, 900, 0) + `]}`))
		default:
			t.Errorf("不该取这一页：%s", r.URL)
		}
	})
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("纸鸢物语/", "纸鸢物语 第二季/", "只有第二季/", "长篇/"),
		"/影视/纸鸢物语": files("Season 01/", "Season 02/"), "/影视/纸鸢物语/Season 01": files("纸鸢物语 S01E02.mkv"), "/影视/纸鸢物语/Season 02": files("纸鸢物语 S02E02.mkv"),
		"/影视/纸鸢物语 第二季": files("[某组] 纸鸢物语 第二季 [14].mkv"), "/影视/只有第二季": files("Season 02/"), "/影视/只有第二季/Season 02": files("只有第二季 S02E01.mkv"),
		"/影视/长篇": files("长篇 第850集.mkv", "长篇 第851集.mkv", "长篇 第3集.mkv")})
	a := infoHarness(t, d)
	titles := func(name, id string) (out []string) {
		a.choose(t, "video", "/影视", name, "bangumi", id)
		eps := a.openItem(t, "video", "/影视", name).Info.Episodes
		for _, k := range slices.Sorted(maps.Keys(eps)) {
			out = append(out, k+"="+eps[k].Title)
		}
		return out
	}
	for _, c := range []struct {
		name, id string
		want     []string
	}{
		{"纸鸢物语", "4301", []string{"Season 01/纸鸢物语 S01E02.mkv=中2"}},
		{"纸鸢物语 第二季", "4302", []string{"[某组] 纸鸢物语 第二季 [14].mkv=中2"}},
		{"只有第二季", "4301", nil},
		{"长篇", "4303", []string{"长篇 第3集.mkv=中3", "长篇 第850集.mkv=中850", "长篇 第851集.mkv=中851"}},
	} {
		if got := titles(c.name, c.id); !slices.Equal(got, c.want) {
			t.Errorf("%s 用 %s：得到 %q，应该是 %q", c.name, c.id, got, c.want)
		}
	}
	if it, _ := a.o.Infos.Get("video", "/影视", "纸鸢物语"); len(it.Episodes) == 0 || it.Episodes[0].About != "" {
		t.Fatal("Bangumi 不应另存分集简介")
	}
	if e := a.openItem(t, "video", "/影视", "纸鸢物语").Info.Episodes["Season 01/纸鸢物语 S01E02.mkv"]; e.Minutes != 24 || e.Date != "" || e.About != "" {
		t.Errorf("片长和日期不对：%+v", e)
	}
}

// 老资料：打开时要补，补完演职人员有编号、照片接着用；标题、封面、简介不动；一小时内不再试。
func TestFillInfo(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w185/lin.png", "/t/p/w185/zhou.png")
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("雾港来信 (2021)/", "没密钥/"), "/影视/雾港来信 (2021)": files("雾港来信 (2021).mkv"), "/影视/没密钥": files("a.mkv")})
	a := infoHarness(t, d)
	const name = "雾港来信 (2021)"
	old := "00000000000000000000000000000001-p1.img"
	a.o.Infos.PutImage(old, []byte(pngHead+"旧照片"))
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: name, Source: "tmdb", SourceID: "movie:900001", Title: "我选的标题", Year: "2020", Overview: "我选的简介", CoverOld: "x.img", Updated: 9,
		People: []store.Credit{{Name: "林见川", Role: "沈渡", PhotoOld: old}}})
	if in := a.openItem(t, "video", "/影视", name).Info; !in.Fill || in.People[0].Photo == "" {
		t.Fatalf("老资料应该要补，照片照样有：%+v", in)
	}
	rec := call(a.metaFill, "POST", "/api/v1/meta/fill", map[string]string{"kind": "video", "dir": "/影视", "name": name, "lang": "zh"})
	if rec.Code != 200 {
		t.Fatalf("补全失败：%d %s", rec.Code, rec.Body)
	}
	a.fillNow(t, "video", "/影视", name, false)
	it := a.openItem(t, "video", "/影视", name)
	in, now := it.Info, store.Info{}
	now, _ = a.o.Infos.Get("video", "/影视", name)
	if it.Title != "我选的标题" || it.Description != "我选的简介" || now.CoverOld != "x.img" || now.Year != "2020" || now.Updated != 9 || in.Minutes != 112 || in.Fill || len(in.People) != 4 {
		t.Fatalf("补得不对：%+v", it)
	}
	if rec := a.getImage(t.Context(), strings.TrimPrefix(in.People[2].Photo, "/api/v1/meta/image?f=")); rec.Body.String() != pngHead+"旧照片" || s.count("/t/p/w185/lin.png") != 0 {
		t.Fatalf("旧照片应该接着用，不重下：%q", rec.Body)
	}
	n := s.count("/3/")
	a.fillNow(t, "video", "/影视", name, false)
	if s.count("/3/") != n {
		t.Fatal("补好的不该再补")
	}
	if len(d.wrote()) != 0 {
		t.Fatalf("自动补不该往网盘里写：%v", d.wrote())
	}

	// 网站出错：资料不变，一小时内只试一次；没有密钥时不去试
	a.o.Infos.Change("video", "/影视", name, func(it *store.Info, _ bool) ([]store.Person, bool) {
		it.Filled = time.Now().Add(-infoOld - time.Hour).UnixMilli()
		return nil, true
	})
	a.filled = rests{}
	s = newSite(t)
	s.HandleFunc("GET /3/", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	if in := a.openItem(t, "video", "/影视", name).Info; !in.Fill {
		t.Fatal("满 150 天应该重新取")
	}
	for range 3 {
		a.fillNow(t, "video", "/影视", name, false)
	}
	if after, _ := a.o.Infos.Get("video", "/影视", name); s.count("/3/") != 1 || len(after.People) != 4 || a.openItem(t, "video", "/影视", name).Info.Fill {
		t.Fatalf("失败以后不该反复试，也不该丢资料：%d 次", s.count("/3/"))
	}
	a.filled = rests{}
	a.o.Store.Update(func(s *store.State) { s.Meta.TMDBKey = "" })
	if a.openItem(t, "video", "/影视", name).Info.Fill {
		t.Fatal("没有密钥补不了，不该说要补")
	}
}

// 补到一半所有者选了另一条：留下的是刚选的那条。自动存的也不盖掉已有的。
func TestFillLoses(t *testing.T) {
	s := newSite(t)
	hold, asked := make(chan struct{}), make(chan struct{}, 9)
	s.HandleFunc("GET /3/movie/900001", func(w http.ResponseWriter, r *http.Request) { asked <- struct{}{}; <-hold; w.Write([]byte(fogMovie)) })
	s.body("/3/movie/900009", `{"id":900009,"title":"刚选的","credits":{"cast":[{"id":77,"name":"另一位"}]}}`)
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("甲/", "乙/"), "/影视/甲": files("甲.mkv"), "/影视/乙": files("乙.mkv")})
	a := infoHarness(t, d)
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "甲", Source: "tmdb", SourceID: "movie:900001", Title: "旧的"})
	var wg sync.WaitGroup
	wg.Go(func() { a.fillNow(t, "video", "/影视", "甲", false) })
	tg, _ := a.lookup(t.Context(), "video", "/影视", "乙")
	wg.Go(func() {
		got, err := a.takeInfo(t.Context(), tg, pick{kind: "video", dir: "/影视", name: "乙", source: "tmdb", id: "movie:900001"})
		if err != nil || got.info.Title != "刚选的" {
			t.Errorf("自动存的应该让着刚选的：%v %+v", err, got.info)
		}
	})
	<-asked
	<-asked
	a.choose(t, "video", "/影视", "甲", "tmdb", "movie:900009")
	a.choose(t, "video", "/影视", "乙", "tmdb", "movie:900009")
	close(hold)
	wg.Wait()
	for _, name := range []string{"甲", "乙"} {
		in := a.openItem(t, "video", "/影视", name).Info
		if in.Title != "刚选的" || len(in.People) != 1 || in.People[0].Ref != "tmdb:77" {
			t.Fatalf("%s 应该还是刚选的：%+v", name, in)
		}
	}
}

// 下完新的一集：只取这一季，演职人员不重取。
func TestFillEpisode(t *testing.T) {
	s := newSite(t)
	s.body("/3/tv/900002", portShow)
	s.body("/3/tv/900002/season/1", seasonJSON(1, 1, func(int) string { return "灯塔" }))
	s.body("/3/tv/900002/season/2", seasonJSON(1, 9, func(n int) string { return fmt.Sprint("二季", n) }))
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("群星渡口 (2023)/"), "/影视/群星渡口 (2023)": files("Season 01/"), "/影视/群星渡口 (2023)/Season 01": files("群星渡口 S01E01.mkv"), "/影视/群星渡口 (2023)/Season 02": files("群星渡口 S02E01.mkv")})
	a := infoHarness(t, d)
	const name = "群星渡口 (2023)"
	a.choose(t, "video", "/影视", name, "tmdb", "tv:900002")
	d.put("/影视/群星渡口 (2023)", "x", "")
	d.dirs["/影视/群星渡口 (2023)"] = files("Season 01/", "Season 02/")
	a.cache.reset()
	if a.openItem(t, "video", "/影视", name).Info.Fill {
		t.Fatal("刚问过，打开页面不该又去问")
	}
	a.fillNow(t, "video", "/影视", name, true)
	in := a.openItem(t, "video", "/影视", name).Info
	if in.Episodes["Season 02/群星渡口 S02E01.mkv"].Title != "二季1" || in.Episodes["Season 01/群星渡口 S01E01.mkv"].Title != "灯塔" || s.count("/3/tv/900002?") != 1 || s.count("/3/tv/900002/season/1") != 1 {
		t.Fatalf("只该多取第二季：%+v %v", in.Episodes, s.hits)
	}
	a.fillNow(t, "video", "/影视", name, true)
	if s.count("/3/") != 3 {
		t.Fatalf("都有标题了，不该再问：%v", s.hits)
	}
}

func TestPickText(t *testing.T) {
	for _, c := range []struct {
		have, lang, want string
	}{
		{"zh-CN zh-TW en ja", "zh", "zh-CN"}, {"zh-TW en", "zh", "zh-TW"}, {"zh-CN en", "zh-TW", "zh-CN"}, {"en ja", "zh", "en"}, {"es ja", "fr", "es"}, {"ja en", "ja", "ja"}, {"", "zh", ""},
	} {
		texts := map[string]string{}
		for _, l := range strings.Fields(c.have) {
			texts[l] = "字"
		}
		if _, got := pickText(texts, c.lang); got != c.want {
			t.Errorf("有 %q、界面是 %s：得到 %q，应该是 %q", c.have, c.lang, got, c.want)
		}
	}
	for title, blank := range map[string]bool{"第 7 集": true, "第7話": true, "Episode 12": true, "Folge 3": true, "エピソード4": true, "7화": true, "第 7 集：灯塔": false, "Episode of Bones": false, "1984": false, "12": true} {
		if (episodeInfo(1, 1, 1, title, "", 0).Title == "") != blank {
			t.Errorf("%q 当不当标题判断错了", title)
		}
	}
}
