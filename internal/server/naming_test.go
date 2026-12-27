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
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 测试里用的作品，全是虚构的。TMDB 每种语言给一个名字，搜哪种语言的名字都搜得到，和真的一样。
type tmdbWork struct {
	id, year        int
	tv              bool
	zh, tw, en, own string // 简体、繁体、英文和原名；繁体、英文没写时用简体的
}

type bgmWork struct {
	id                 int
	name, cn, platform string
	date               string
	series             bool
	infobox            string // JSON
	books              bool
}

type olWork struct {
	key, title string
	authors    []string
}

type shelfOfWorks struct {
	tmdb  []tmdbWork
	bgm   []bgmWork
	ol    []olWork
	fail  map[string]int // 哪个来源回哪个错误代码
	delay time.Duration  // TMDB 拖多久才回
}

// library 是装着这些作品的假资料库。
func library(t *testing.T, w *shelfOfWorks) *site {
	t.Helper()
	s := newSite(t)
	broken := func(rw http.ResponseWriter, source string) bool {
		if code := w.fail[source]; code > 0 {
			rw.WriteHeader(code)
			return true
		}
		return false
	}
	hit := func(q string, list ...string) bool {
		return slices.ContainsFunc(list, func(n string) bool { return n != "" && strings.Contains(names.Key(n), names.Key(q)) })
	}
	s.HandleFunc("GET /3/search/multi", func(rw http.ResponseWriter, r *http.Request) {
		if w.delay > 0 {
			select {
			case <-r.Context().Done():
			case <-time.After(w.delay):
			}
		}
		if broken(rw, "tmdb") {
			return
		}
		out := []map[string]any{}
		for _, x := range w.tmdb {
			if !hit(r.URL.Query().Get("query"), x.zh, x.tw, x.en, x.own) {
				continue
			}
			title := x.zh
			switch r.URL.Query().Get("language") {
			case "zh-TW":
				title = x.tw
			case "en-US":
				title = x.en
			}
			if title == "" {
				title = x.own
			}
			if date := fmt.Sprintf("%d-01-02", x.year); x.tv {
				out = append(out, map[string]any{"id": x.id, "media_type": "tv", "name": title, "original_name": x.own, "first_air_date": date, "poster_path": "/p.jpg"})
			} else {
				out = append(out, map[string]any{"id": x.id, "media_type": "movie", "title": title, "original_title": x.own, "release_date": date, "poster_path": "/p.jpg"})
			}
		}
		json.NewEncoder(rw).Encode(map[string]any{"results": out})
	})
	s.HandleFunc("POST /v0/search/subjects", func(rw http.ResponseWriter, r *http.Request) {
		if broken(rw, "bangumi") {
			return
		}
		var in struct {
			Keyword string
			Filter  struct{ Type []int }
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &in)
		out := []json.RawMessage{}
		for _, x := range w.bgm {
			if x.books != slices.Contains(in.Filter.Type, 1) || !hit(in.Keyword, x.name, x.cn, x.infobox) {
				continue
			}
			box := x.infobox
			if box == "" {
				box = "[]"
			}
			out = append(out, json.RawMessage(fmt.Sprintf(`{"id":%d,"type":%d,"name":%q,"name_cn":%q,"platform":%q,"date":%q,"series":%v,"infobox":%s}`,
				x.id, map[bool]int{true: 1, false: 2}[x.books], x.name, x.cn, x.platform, x.date, x.series, box)))
		}
		json.NewEncoder(rw).Encode(map[string]any{"data": out})
	})
	s.HandleFunc("GET /search.json", func(rw http.ResponseWriter, r *http.Request) {
		if broken(rw, "openlibrary") {
			return
		}
		out := []map[string]any{}
		for _, x := range w.ol {
			if hit(r.URL.Query().Get("q"), x.title) {
				out = append(out, map[string]any{"key": x.key, "title": x.title, "author_name": x.authors, "first_publish_year": 1990})
			}
		}
		json.NewEncoder(rw).Encode(map[string]any{"docs": out})
	})
	return s
}

func author(name string) string { return `[{"key":"作者","value":` + strconv.Quote(name) + `}]` }

// tidyDrive 是能整理名字的假 Lumibox，几个库都是空的。
func tidyDrive(t *testing.T) *drive {
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": {}, "/影视二": {}, "/漫画": {}, "/小说": {}, "/软件": {}})
	d.token = `,"rename_inside":1,"offline_place":1`
	return d
}

type matching struct {
	t *testing.T
	a *lb
	s *resources
	d *drive
}

func newMatching(t *testing.T, w *shelfOfWorks) (*matching, *site) {
	t.Helper()
	s := library(t, w)
	d := tidyDrive(t)
	a := infoHarness(t, d)
	news, err := store.OpenNews(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.news = news
	return &matching{t, a, &resources{a: a}, d}, s
}

// ask 问一条资源会存成什么；more 是另外带的几项。
func (m *matching) ask(name, dst string, more map[string]any) matchView {
	m.t.Helper()
	in := map[string]any{"name": name, "dst": dst, "lang": "zh"}
	for k, v := range more {
		in[k] = v
	}
	rec := call(m.s.match, "POST", "/api/v1/names/match", in)
	if rec.Code != http.StatusOK {
		m.t.Fatalf("%s：%d %s", name, rec.Code, rec.Body)
	}
	var v matchView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		m.t.Fatal(err)
	}
	return v
}

func TestMatchVideo(t *testing.T) {
	works := &shelfOfWorks{
		tmdb: []tmdbWork{
			{id: 1, year: 2021, zh: "雾港来信", tw: "霧港來信", en: "Fog Harbor Letters", own: "Fog Harbor Letters"},
			{id: 2, year: 1998, zh: "夏夜", own: "Summer Night"},
			{id: 3, year: 2011, zh: "夏夜", own: "Nuit d'été"},
			{id: 4, year: 2020, zh: "极地回声", own: "Polar Echo"},
			{id: 5, year: 2023, tv: true, zh: "群星渡口", tw: "群星渡口", en: "Ferry of Stars", own: "Ferry of Stars"},
			{id: 6, year: 2018, zh: "漫长的海岸线", tw: "漫長的海岸線", en: "The Long Shore", own: "Uzun Kıyı"},
			{id: 7, year: 2005, zh: "雾港 1999", own: "Fog Harbor 1999"},
			{id: 8, year: 2016, zh: "两个月亮", own: "Two Moons"},
			{id: 9, year: 2016, zh: "两个月亮", own: "Two Moons Rising"},
		},
		bgm: []bgmWork{
			{id: 31, name: "Kite Story", cn: "纸鸢物语", platform: "TV", date: "2015-04-01"},
			{id: 32, name: "Kite Story 第二季", cn: "纸鸢物语 第二季", platform: "TV", date: "2017-04-01"},
			{id: 33, name: "Moon Garden 第二季", cn: "月下庭园 第二季", platform: "TV", date: "2019-04-01"},
			{id: 34, name: "Snow Line", cn: "雪线", platform: "剧场版", date: "2020-04-01"},
		},
	}
	m, _ := newMatching(t, works)
	for _, c := range []struct {
		name, lang         string
		state, id, folder  string
		first              string // 最里面那行
		results            []string
		title              string
		season, episode, y int
	}{
		{name: "雾港来信.Fog.Harbor.Letters.2021.1080p.WEB-DL.mkv", state: matchOK, id: "movie:1", folder: "雾港来信 (2021)", first: "雾港来信 (2021).mkv", y: 2021},
		{name: "Fog.Harbor.Letters.2022.1080p.BluRay", state: matchOK, id: "movie:1", folder: "雾港来信 (2021)", first: "雾港来信 (2021)", y: 2021}, // 年份差一年
		{name: "Fog.Harbor.Letters.2015.1080p.BluRay", state: matchNone, folder: "Fog Harbor Letters (2015)", y: 2015},                      // 差太多
		{name: "夏夜.1080p.BluRay", state: matchPick, folder: "夏夜", results: []string{"movie:2", "movie:3"}},                                  // 同名两部，不自动选
		{name: "夏夜.1998.1080p.BluRay", state: matchOK, id: "movie:2", folder: "夏夜 (1998)", y: 1998},
		{name: "极地回声.1080p.WEB-DL", state: matchMaybe, folder: "极地回声", results: []string{"movie:4"}},                         // 电影没写年份，只有一部也只是候选
		{name: "两个月亮.2016.1080p", state: matchPick, folder: "两个月亮 (2016)", results: []string{"movie:8", "movie:9"}, y: 2016}, // 同名同年
		{name: "Ferry.of.Stars.S01E07.1080p.WEB-DL.mkv", state: matchOK, id: "tv:5", folder: "群星渡口 (2023)", first: "群星渡口 S01E07.mkv", season: 1, episode: 7, y: 2023},
		{name: "群星渡口 第二季 第3集 2025 1080p", state: matchOK, id: "tv:5", folder: "群星渡口 (2023)", first: "群星渡口 S02E03", season: 2, episode: 3, y: 2023},
		{name: "The.Long.Shore.2018.1080p.WEB-DL", state: matchOK, id: "movie:6", folder: "漫长的海岸线 (2018)", y: 2018},                               // 换成英文才对上，名字还是界面语言的
		{name: "漫長的海岸線.2018.1080p", state: matchOK, id: "movie:6", folder: "漫长的海岸线 (2018)", y: 2018},                                              // 换成繁体才对上
		{name: "雾港.1999.1080p.BluRay", state: matchMaybe, folder: "雾港 (1999)", results: []string{"movie:7"}, y: 1999},                             // 连着年份才是片名：只当候选
		{name: "[纸鸢物语][第二季][第05集][1080p]", state: matchOK, id: "31", folder: "纸鸢物语 (2015)", first: "纸鸢物语 S02E05", season: 2, episode: 5, y: 2015}, // 归到第一季
		{name: "月下庭园 第二季 第1集 1080p", state: matchOK, id: "33", folder: "月下庭园", first: "月下庭园 S02E01", season: 2, episode: 1},                       // 只有第二季的条目：不写年份
		{name: "Snow.Line.2020.1080p.mkv", state: matchOK, id: "34", folder: "雪线 (2020)", y: 2020},
		{name: "无名海岸.2022.1080p.WEB-DL", state: matchNone, folder: "无名海岸 (2022)", y: 2022},
		{name: "[Abota][1080p] Nameless Coast Movie - Sailing / 无名海岸剧场版 启航 / Wu Ming Hai An Movie: Qi Hang", state: matchNone, folder: "无名海岸剧场版 启航", first: "无名海岸剧场版 启航"},
		{name: "离线地图工具 v2.3 x64", state: matchOther},
	} {
		v := m.ask(c.name, "/影视", nil)
		if v.State != c.state || v.Save.ID != c.id || v.Save.Folder != c.folder || v.Save.Year != c.y {
			t.Errorf("%s：%+v", c.name, v)
			continue
		}
		if c.first != "" && v.Lines[len(v.Lines)-1].Text != c.first {
			t.Errorf("%s 的文件名：%+v", c.name, v.Lines)
		}
		if got := func() int {
			if v.Save.Season == nil {
				return 0
			}
			return *v.Save.Season
		}(); c.season > 0 && got != c.season {
			t.Errorf("%s 的季：%d", c.name, got)
		}
		ids := []string{}
		for _, r := range v.Results {
			ids = append(ids, r.ID)
		}
		if !slices.Equal(ids, append([]string{}, c.results...)) {
			t.Errorf("%s 的候选：%v", c.name, ids)
		}
	}

	// 非中文界面：片名用界面语言的，中文名照样能和 Bangumi 对上
	v := m.ask("纸鸢物语 第1集 1080p", "/影视", map[string]any{"lang": "en"})
	if v.State != matchOK || v.Save.ID != "31" || v.Save.Title != "Kite Story" {
		t.Errorf("英文界面：%+v", v)
	}
}

// 资料库出错、没回话、没填密钥时，规则拆的名字照样能用。
func TestMatchDown(t *testing.T) {
	works := &shelfOfWorks{tmdb: []tmdbWork{{id: 1, year: 2021, zh: "雾港来信", own: "Fog Harbor Letters"}}, fail: map[string]int{"tmdb": 401, "bangumi": 503}}
	m, s := newMatching(t, works)
	const name = "雾港来信.2021.1080p.WEB-DL.mkv"
	if v := m.ask(name, "/影视", nil); v.State != matchDown || v.Save.Folder != "雾港来信 (2021)" || len(v.Lines) != 2 {
		t.Fatalf("两个来源都出错：%+v", v)
	}
	works.fail = nil
	if v := m.ask(name, "/影视", nil); v.State != matchOK { // 出错的不记着
		t.Fatalf("好了以后应该对得上：%+v", v)
	}
	n := s.count("/3/search")
	if m.ask(name, "/影视", nil); s.count("/3/search") != n {
		t.Fatal("一小时内同样的词不该再问")
	}

	// 选“只按资源名”时一次都不问
	before := len(s.hits)
	if v := m.ask("Another.Name.2020.1080p.mkv", "/影视", map[string]any{"quick": true}); v.State != matchRules || v.Save.Folder != "Another Name (2020)" || len(s.hits) != before {
		t.Fatalf("只按规则的：%+v", v)
	}

	// 没填密钥：不去碰 TMDB
	m.a.o.Store.Update(func(st *store.State) { st.Meta.TMDBKey = "" })
	if v := m.ask("另一部.2020.1080p.mkv", "/影视", nil); v.State != matchNone || s.count("/3/search") != n {
		t.Fatalf("没有密钥：%+v，TMDB 被问了 %d 次", v, s.count("/3/search")-n)
	}
}

// 书：漫画和小说各归各，作者对得上才认准。
func TestMatchBook(t *testing.T) {
	comic := func(id int, name, by string, series bool) bgmWork {
		return bgmWork{id: id, name: name, platform: "漫画", date: "2019-01-01", series: series, infobox: author(by), books: true}
	}
	novel := func(id int, name, by string, series bool) bgmWork {
		w := comic(id, name, by, series)
		w.platform = "小说"
		return w
	}
	works := &shelfOfWorks{
		bgm: []bgmWork{
			comic(1, "星港漫游", "林某", true), comic(2, "星港漫游 (3)", "林某", false), novel(3, "星港漫游", "赵某某", true),
			{id: 4, name: "纸上灯火", platform: "漫画", series: true, books: true, infobox: `[{"key":"原作","value":"周某某"},{"key":"作画","value":[{"v":"陈某某"},{"k":"助手","v":"吴某"}]}]`},
			comic(5, "龍之海", "鳥山明式", true),
			{id: 6, name: "Night Voyage", platform: "漫画", series: true, books: true, infobox: `[{"key":"别名","value":[{"v":"夜航记"}]},{"key":"作者","value":"沈某某"}]`},
			novel(7, "长夜行", "某某", true), novel(8, "渡口", "周某", true),
			comic(9, "同名漫画", "甲某", true), comic(10, "同名漫画", "乙某", true),
			comic(11, "海の歌", "Umi Taro", true),
		},
		ol: []olWork{{"/works/OL1W", "The Long Night", []string{"Jane Doe"}}, {"/works/OL2W", "Silent Harbor", []string{"John Roe"}}},
	}
	m, _ := newMatching(t, works)
	for _, c := range []struct{ name, dst, state, id, folder string }{
		{"[Comic][林某][星港漫游][第03卷].cbz", "/漫画", matchOK, "1", "星港漫游 (林某)"},
		{"[Comic][星港漫游][第01-12卷]", "/漫画", matchOK, "1", "星港漫游 (林某)"}, // 没写作者的漫画，只有一部同名
		{"星港漫游 (赵某某).epub", "/小说", matchOK, "3", "星港漫游 (赵某某)"},
		{"[Comic][陈某某][纸上灯火][第01卷]", "/漫画", matchOK, "4", "纸上灯火 (陈某某)"}, // 只写了作画的
		{"[Comic][周某某][纸上灯火][第01卷]", "/漫画", matchOK, "4", "纸上灯火 (周某某)"},
		{"[Comic][鸟山明式][龍之海][第01卷]", "/漫画", matchOK, "5", "龍之海 (鸟山明式)"}, // 简体繁体
		{"[Comic][林木][星港漫游][第01卷]", "/漫画", matchNone, "", "星港漫游 (林木)"},  // 两个字的作者不放宽
		{"[Comic][沈某某][夜航记][第01卷]", "/漫画", matchOK, "6", "Night Voyage (沈某某)"},
		{"[Comic][夜航记][第01卷]", "/漫画", matchMaybe, "", "夜航记"}, // 只有别名
		{"《长夜行》（精校版全本）作者：某某.txt", "/小说", matchOK, "7", "长夜行 (某某)"},
		{"渡口.epub", "/小说", matchMaybe, "", "渡口"}, // 小说没写作者
		{"[Comic][同名漫画][第01卷]", "/漫画", matchPick, "", "同名漫画"},
		{"[Comic][海野某某][海の歌][第01卷]", "/漫画", matchMaybe, "", "海の歌 (海野某某)"}, // 一边汉字一边外文，比不出来
		{"The Long Night - Jane Doe.epub", "/小说", matchOK, "/works/OL1W", "The Long Night (Jane Doe)"},
		{"Silent Harbor - Mary Major.epub", "/小说", matchNone, "", "Silent Harbor - Mary Major"},
		{"[星港漫游][林某][第01-12卷][完结]", "/漫画", matchOK, "1", "星港漫游 (林某)"},
	} {
		v := m.ask(c.name, c.dst, nil)
		if v.State != c.state || v.Save.ID != c.id || v.Save.Folder != c.folder {
			t.Errorf("%s：%+v", c.name, v)
		}
	}
	works.fail = map[string]int{"bangumi": 500, "openlibrary": 500}
	if v := m.ask("《没查过的书》作者：某某.txt", "/小说", nil); v.State != matchDown || v.Save.Folder != "没查过的书 (某某)" {
		t.Errorf("书的资料库连不上：%+v", v)
	}
}

// 选中一部、自己写的。
func TestMatchPick(t *testing.T) {
	works := &shelfOfWorks{
		tmdb: []tmdbWork{{id: 2, year: 1998, zh: "夏夜", own: "Summer Night"}, {id: 3, year: 2011, tv: true, zh: "夏夜", own: "Nuit"}},
		bgm: []bgmWork{{id: 31, name: "纸鸢物语", platform: "TV", date: "2015-04-01"}, {id: 32, name: "纸鸢物语 第二季", platform: "TV", date: "2017-04-01"},
			{id: 7, name: "长夜行", platform: "小说", series: true, books: true, infobox: author("某某")}},
	}
	m, s := newMatching(t, works)
	pick := func(name, dst, source, id string) matchView {
		return m.ask(name, dst, map[string]any{"pick": map[string]string{"source": source, "id": id}})
	}
	m.ask("夏夜.1080p", "/影视", nil)
	before := len(s.hits)
	if v := pick("夏夜.1080p", "/影视", "tmdb", "movie:2"); v.State != matchOK || v.Save.Folder != "夏夜 (1998)" || len(s.hits) != before {
		t.Fatalf("选了电影：%+v", v)
	}
	if v := pick("夏夜.1080p", "/影视", "tmdb", "tv:3"); v.Save.Kind != names.Series || v.Save.Folder != "夏夜 (2011)" {
		t.Fatalf("名字看着像电影、选的是剧：%+v", v)
	}
	s.body("/v0/subjects/32", `{"id":32,"type":2,"name":"纸鸢物语 第二季","platform":"TV","date":"2017-04-01"}`)
	if v := pick("完全认不出 第3集", "/影视", "bangumi", "32"); v.Save.ID != "31" || v.Save.Folder != "纸鸢物语 (2015)" {
		t.Fatalf("选了第二季的条目，要归到第一季：%+v", v)
	}
	m.ask("长夜行.epub", "/小说", nil)
	if v := pick("长夜行.epub", "/小说", "bangumi", "7"); v.Save.Author != "某某" || v.Save.Folder != "长夜行 (某某)" {
		t.Fatalf("选了书：%+v", v)
	}
	for _, bad := range []string{"movie:abc", "../x", "9999999999999999"} {
		if rec := call(m.s.match, "POST", "/x", map[string]any{"name": "夏夜", "dst": "/影视", "pick": map[string]string{"source": "tmdb", "id": bad}}); rec.Code != 400 {
			t.Errorf("编号 %q：%d", bad, rec.Code)
		}
	}

	own := func(save map[string]any) *httptest.ResponseRecorder {
		return call(m.s.match, "POST", "/x", map[string]any{"name": "x.mkv", "dst": "/影视", "lang": "zh", "save": save})
	}
	rec := own(map[string]any{"kind": "series", "title": " 我写的/名字 ", "year": 2020, "season": 2, "episode": 3})
	if !strings.Contains(rec.Body.String(), `"state":"own"`) || !strings.Contains(rec.Body.String(), `"text":"我写的 名字 S02E03.mkv"`) {
		t.Fatalf("自己写的：%s", rec.Body)
	}
	for _, c := range []struct {
		save map[string]any
		code string
	}{
		{map[string]any{"kind": "movie", "title": " / "}, "bad_work_title"},
		{map[string]any{"kind": "movie", "title": "x", "year": 99}, "bad_year"},
		{map[string]any{"kind": "series", "title": "x", "season": 100}, "bad_unit"},
		{map[string]any{"kind": "series", "title": "x", "episode": 5, "episode_to": 2}, "bad_unit"},
		{map[string]any{"kind": "comic", "title": "x", "season": 12000}, "bad_unit"},
		{map[string]any{"kind": "film", "title": "x"}, "bad_request"},
		{map[string]any{"kind": "movie", "title": "x", "folder": "../y"}, "bad_request"},
		{map[string]any{"kind": "movie", "title": "x", "source": "tmdb", "id": "../"}, "bad_request"},
	} {
		if rec := own(c.save); rec.Code != 400 || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%v 应该是 %s：%d %s", c.save, c.code, rec.Code, rec.Body)
		}
	}
}

func TestHomeFor(t *testing.T) {
	series := func(title string, year, season int) names.Target {
		return names.Target{Kind: names.Series, Title: title, Year: year, Season: new(season)}
	}
	movie := func(title string, year int) names.Target {
		return names.Target{Kind: names.Movie, Title: title, Year: year}
	}
	book := func(k names.Kind, title, author string) names.Target {
		return names.Target{Kind: k, Title: title, Author: author}
	}
	own := func(dir, media, source, id string) map[string][]owner {
		return map[string][]owner{dir: {{media: media, source: source, id: id}}}
	}
	for _, c := range []struct {
		name       string
		t          names.Target
		source, id string
		dirs       []string
		own        map[string][]owner
		want       home
	}{
		{"没有就新建", series("群星渡口", 2023, 1), "tmdb", "tv:5", []string{"别的"}, nil, home{folder: "群星渡口 (2023)"}},
		{"编号相同，名字不标准也放进去", series("群星渡口", 2023, 1), "tmdb", "tv:5", []string{"我的群星"}, own("我的群星", "video", "tmdb", "tv:5"), home{folder: "我的群星", joined: true}},
		{"换了语言也不另建", series("Ferry of Stars", 2023, 1), "tmdb", "tv:5", []string{"群星渡口 (2023)"}, own("群星渡口 (2023)", "video", "tmdb", "tv:5"), home{folder: "群星渡口 (2023)", joined: true}},
		{"第二季不放进写着第三季的", series("群星渡口", 2023, 2), "tmdb", "tv:5", []string{"群星渡口 第三季"}, own("群星渡口 第三季", "video", "tmdb", "tv:5"), home{folder: "群星渡口 (2023)"}},
		{"同一季的旧文件夹可以", series("群星渡口", 2023, 3), "", "", []string{"群星渡口 第三季"}, nil, home{folder: "群星渡口 第三季", joined: true}},
		{"去掉年份同名", series("群星渡口", 2023, 1), "", "", []string{"群星渡口"}, nil, home{folder: "群星渡口", joined: true}},
		{"没有年份的接上有年份的", series("群星渡口", 0, 2), "", "", []string{"群星渡口 (2023)"}, nil, home{folder: "群星渡口 (2023)", joined: true}},
		{"同名不同年不合并", series("群星渡口", 2023, 1), "", "", []string{"群星渡口 (1998)"}, nil, home{folder: "群星渡口 (2023)"}},
		{"两个都像就不猜", series("群星渡口", 0, 1), "", "", []string{"群星渡口 (1998)", "群星渡口 (2023)"}, nil, home{folder: "群星渡口"}},
		{"同名但编号是另一部", series("群星渡口", 2023, 1), "tmdb", "tv:5", []string{"群星渡口"}, own("群星渡口", "video", "tmdb", "tv:8"), home{folder: "群星渡口 (2023)"}},
		{"标准名被另一部占着", movie("灯塔回声", 2019), "tmdb", "movie:7", []string{"灯塔回声 (2019)"}, own("灯塔回声 (2019)", "video", "tmdb", "movie:9"), home{folder: "灯塔回声 (2019)", taken: true}},
		{"大小写不同算同一个", movie("Echo", 2019), "", "", []string{"echo (2019)"}, nil, home{folder: "echo (2019)", joined: true}},
		{"电影不认不标准的", movie("灯塔回声", 2019), "", "", []string{"灯塔回声"}, nil, home{folder: "灯塔回声 (2019)"}},
		{"没写作者的漫画接上", book(names.Comic, "星港漫游", ""), "", "", []string{"星港漫游 (林某)"}, nil, home{folder: "星港漫游 (林某)", joined: true}},
		{"没写作者的小说不接", book(names.Novel, "渡口", ""), "", "", []string{"渡口 (周某)"}, nil, home{folder: "渡口"}},
		{"作者不同另建", book(names.Comic, "星港漫游", "赵某"), "", "", []string{"星港漫游 (林某)"}, nil, home{folder: "星港漫游 (赵某)"}},
		{"括号里是年份能接", book(names.Comic, "星港漫游", "林某"), "", "", []string{"星港漫游 (2019)"}, nil, home{folder: "星港漫游 (2019)", joined: true}},
		{"括号里是完结能接", book(names.Comic, "星港漫游", "林某"), "", "", []string{"星港漫游 (完结)"}, nil, home{folder: "星港漫游 (完结)", joined: true}},
		{"完全版是另一部", book(names.Comic, "星港漫游", ""), "", "", []string{"星港漫游 (完全版)", "星港漫游 (上)"}, nil, home{folder: "星港漫游"}},
		{"漫画和小说同名同目录不混", book(names.Novel, "星港漫游", "林某"), "", "", []string{"星港漫游 (林某)"}, own("星港漫游 (林某)", "comic", "", ""), home{folder: "星港漫游 (林某)", taken: true}},
	} {
		if got := homeFor(c.t, c.source, c.id, shelfView{dirs: c.dirs, own: c.own}); got != c.want {
			t.Errorf("%s：%+v，应该是 %+v", c.name, got, c.want)
		}
	}
}

// 资料指着单个文件、已经删掉的文件夹时不用；还没下完的那一部，第二集进同一个文件夹。
func TestMatchShelf(t *testing.T) {
	m, _ := newMatching(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 5, year: 2023, tv: true, zh: "群星渡口", own: "Ferry of Stars"}}})
	const name = "群星渡口.S01E02.1080p.mkv"
	for _, n := range []string{"单个文件.mkv", "删掉了的"} {
		if err := m.a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: n, Source: "tmdb", SourceID: "tv:5", Title: "群星渡口"}); err != nil {
			t.Fatal(err)
		}
	}
	m.d.put("/影视", "单个文件.mkv", "x")
	if v := m.ask(name, "/影视", nil); v.Joined || v.Save.Folder != "群星渡口 (2023)" {
		t.Fatalf("不该用单个文件或者删掉的：%+v", v)
	}
	m.a.news.SetPlan(3, store.Plan{URL: m.a.o.Store.Lumibox().URL, Connection: m.a.o.Store.Lumibox().Connection, Created: 1, Dst: "/影视", Folder: "Ferry of Stars (2023)", Kind: "series", Source: "tmdb", ID: "tv:5"})
	if v := m.ask(name, "/影视", nil); !v.Joined || v.Save.Folder != "Ferry of Stars (2023)" || v.State != matchOK {
		t.Fatalf("应该进还没下完的那个文件夹：%+v", v)
	}
	m.a.news.SetPlan(3, store.Plan{URL: m.a.o.Store.Lumibox().URL, Connection: m.a.o.Store.Lumibox().Connection, Created: 1, Dst: "/影视", Folder: "Ferry of Stars (2023)", Kind: "series", Source: "tmdb", ID: "tv:5", Done: true})
	if v := m.ask(name, "/影视", nil); v.Joined {
		t.Fatalf("做完了、文件夹又不在了的不用：%+v", v)
	}
	rec := call(m.s.match, "POST", "/x", map[string]any{"name": name, "dst": "/没有这个"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dst_gone") {
		t.Fatalf("目录不在：%d %s", rec.Code, rec.Body)
	}
}

// 保存到哪里，只帮着分清说不准的。
func TestShelf(t *testing.T) {
	l := store.Libraries{Video: []string{"/媒体", "/合用"}, Comic: []string{"/媒体/漫画", "/合用"}, Novel: []string{"/小说"}}
	for dst, want := range map[string]names.Kind{"/媒体": "", "/媒体/漫画": names.Comic, "/媒体/漫画/新": names.Comic, "/小说": names.Novel, "/合用": "", "/软件": "", "/小说二": ""} {
		if got := shelf(l, dst); got != want {
			t.Errorf("%s：%q", dst, got)
		}
	}
}

// 搜索结果带着认出来的名字；搜的时候一次资料库都不问，Lumibox 十分钟只问一次。
func TestSearchGuess(t *testing.T) {
	h := newHarness(t)
	s := library(t, &shelfOfWorks{})
	d := tidyDrive(t)
	h.connect(d.URL)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/system/status", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"appName":"Prowlarr"}`)) })
	mux.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]any{}
		for i := range 100 {
			out = append(out, map[string]any{"title": fmt.Sprintf("群星渡口.S01E%02d.1080p.WEB-DL", i+1), "size": i, "seeders": 100 - i, "protocol": "torrent",
				"magnetUrl": fmt.Sprintf("magnet:?xt=urn:btih:%040d", i), "infoHash": fmt.Sprintf("%040d", i), "categories": []map[string]int{{"id": 5040}}})
		}
		json.NewEncoder(w).Encode(out)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if rec := h.do("PUT", "/api/v1/settings/indexer", `{"url":"`+srv.URL+`","key":"`+testIndexerKey+`"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	hits, asked := len(s.hits), 0
	search := func() (tidy string, body string) {
		body = h.do("GET", "/api/v1/resources?q=群星", "").Body.String()
		var out struct {
			Tidy  string
			Items []struct{ Guess names.Guess }
		}
		json.Unmarshal([]byte(body), &out)
		if len(out.Items) != 100 || out.Items[0].Guess.Titles[0] != "群星渡口" || *out.Items[0].Guess.Episode != 1 || out.Items[0].Guess.Quality != "1080p" {
			t.Fatalf("认出来的不对：%.600s", body)
		}
		return out.Tidy, body
	}
	d.mu.Lock()
	asked = d.asked
	d.mu.Unlock()
	if tidy, _ := search(); tidy != "ok" {
		t.Fatalf("新版应该能整理：%q", tidy)
	}
	search()
	d.mu.Lock()
	if d.asked != asked+1 {
		t.Fatalf("十分钟内只该问一次：%d", d.asked-asked)
	}
	d.mu.Unlock()
	if len(s.hits) != hits {
		t.Fatalf("搜索时不该碰资料库：%v", s.hits[hits:])
	}
}

func TestCanPlace(t *testing.T) {
	for token, want := range map[string]string{``: "old", `,"rename_inside":1`: "old", `,"rename_inside":1,"offline_place":1`: "ok", `,"offline_place":0`: "old"} {
		d := newDrive(t, nil)
		d.token = token
		a := infoHarness(t, d)
		if got := a.canPlace(t.Context()); got != want {
			t.Errorf("%q：%q，应该是 %q", token, got, want)
		}
	}
	d := newDrive(t, nil)
	a := infoHarness(t, d)
	d.Close()
	if got := a.canPlace(t.Context()); got != "" {
		t.Errorf("连不上时说不知道：%q", got)
	}
}

func TestLinkName(t *testing.T) {
	for in, want := range map[string]string{
		"magnet:?xt=urn:btih:aa&dn=Fog.Harbor.2021.1080p":                     "Fog.Harbor.2021.1080p",
		"magnet:?xt=urn:btih:aa":                                              "",
		"https://files.example.com/a/%E9%9B%BE%E6%B8%AF.2021.torrent?key=abc": "雾港.2021",
		"https://files.example.com/a/b.mkv":                                   "b.mkv",
		"https://files.example.com/":                                          "",
		"雾港.2021.1080p":                                                       "雾港.2021.1080p",
	} {
		if got := linkName(in); got != want {
			t.Errorf("%s：%q", in, got)
		}
	}
}

// 演示时不接 Lumibox，也能看到核对的每一种结果。
func TestDemoNames(t *testing.T) {
	st, err := store.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	a := newLB(Options{Store: st, Demo: true})
	s := &resources{a: a}
	rec := httptest.NewRecorder()
	s.search(rec, httptest.NewRequest("GET", "/api/v1/resources?q=x", nil))
	var list struct {
		Tidy  string
		Items []struct {
			ID, Title string
			Guess     names.Guess
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if list.Tidy != "ok" || len(list.Items) != len(demoResources) {
		t.Fatalf("演示的资源：%.300s", rec.Body)
	}
	seen := map[string][]string{}
	for _, it := range list.Items {
		if strings.Contains(it.Title, "慢船") {
			continue // 故意拖五秒的那条
		}
		dst := "/影视"
		switch it.Guess.Kind {
		case names.Comic:
			dst = "/漫画"
		case names.Novel:
			dst = "/小说"
		case names.Other:
			dst = "/软件"
		}
		var v matchView
		rec := call(s.match, "POST", "/x", map[string]any{"id": it.ID, "dst": dst, "lang": "zh"})
		json.Unmarshal(rec.Body.Bytes(), &v)
		key := v.State
		if v.Joined {
			key += "+"
		}
		seen[key] = append(seen[key], it.Title)
		t.Logf("%-6s %s → %s", key, it.Title, v.Save.Folder)
	}
	for _, want := range []string{"ok", "ok+", "maybe", "pick", "none", "down", "taken", "other"} {
		if len(seen[want]) == 0 {
			t.Errorf("演示里没有 %s", want)
		}
	}
}
