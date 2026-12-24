package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

type personJSON struct {
	State, Ref, Name, Photo, Born, Died, Place, About, Source string
	AboutLang                                                 string `json:"about_lang"`
	Works                                                     []Item
}

func (a *lb) person(t *testing.T, work, ref, who, lang string) (int, personJSON) {
	t.Helper()
	rec := call(a.metaPerson, "POST", "/api/v1/meta/person", map[string]string{"kind": "video", "dir": "/影视", "name": work, "ref": ref, "who": who, "lang": lang})
	var out personJSON
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

const linBio = `{"id":900101,"name":"林见川","birthday":"1980-05-02","deathday":null,"place_of_birth":"雾港市","profile_path":"/lin2.png","biography":"",
	"translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"biography":"An actor."}},{"iso_639_1":"zh","iso_3166_1":"TW","data":{"biography":"演員。"}},{"iso_639_1":"zh","iso_3166_1":"CN","data":{"biography":""}},{"iso_639_1":"es","iso_3166_1":"ES","data":{"biography":"Un actor."}}]}}`

func personLB(t *testing.T) *lb {
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("甲/", "乙/", "丙/"), "/影视/甲": files("甲.mkv"), "/影视/乙": files("乙.mkv"), "/影视/丙": files("丙.mkv")})
	a := infoHarness(t, d)
	wait := personWait
	t.Cleanup(func() { personWait = wait })
	for i, name := range []string{"甲", "乙"} {
		a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: name, Title: name, Source: "tmdb", SourceID: fmt.Sprint("movie:90000", i+1), Year: "2020", Filled: time.Now().UnixMilli(),
			People: []store.Credit{{Ref: "tmdb:900101", Role: "沈渡"}}}, store.Person{Ref: "tmdb:900101", Name: "林见川"})
	}
	return a
}

// 第一次点开才取，以后换语言、换作品都不再取；没有简中用繁中，再没有用英文；空的当没有。
func TestPerson(t *testing.T) {
	s := newSite(t)
	s.body("/3/person/900101", linBio)
	a := personLB(t)
	code, p := a.person(t, "甲", "tmdb:900101", "", "zh")
	if code != 200 || p.State != "ok" || p.Name != "林见川" || p.Born != "1980-05-02" || p.Died != "" || p.Place != "雾港市" || p.About != "演員。" || p.AboutLang != "zh-TW" || p.Photo == "" || p.Source != "tmdb" {
		t.Fatalf("介绍不对：%d %+v", code, p)
	}
	if len(p.Works) != 1 || p.Works[0].ID != "乙" || p.Works[0].Subtitle != "2020" {
		t.Fatalf("库里的别的作品不对：%+v", p.Works)
	}
	if _, p = a.person(t, "乙", "tmdb:900101", "", "fr"); p.About != "An actor." || p.AboutLang != "en" {
		t.Fatalf("没有法文应该用英文：%+v", p)
	}
	if who, _ := a.o.Infos.Person("tmdb:900101"); s.count("/3/person/") != 1 || who.Bios["es"] != "" {
		t.Fatalf("应该只取一次，只存界面有的语言：%d %+v", s.count("/3/person/"), who.Bios)
	}
	// 选另一部作品不清掉取过的生平
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "甲", Source: "tmdb", SourceID: "movie:5", People: []store.Credit{{Ref: "tmdb:900101"}}}, store.Person{Ref: "tmdb:900101", Name: "林见川"})
	if _, p = a.person(t, "甲", "tmdb:900101", "", "zh"); p.About != "演員。" {
		t.Fatalf("生平不该没了：%+v", p)
	}
	// 不在这部作品里的编号、不在库里的作品都不理
	for _, c := range [][2]string{{"甲", "tmdb:1"}, {"丙", "tmdb:900101"}, {"没有这部", "tmdb:900101"}, {"甲", "tmdb:900101/../../x"}} {
		if code, _ := a.person(t, c[0], c[1], "", "zh"); code != 404 {
			t.Errorf("%v 应该是 404，得到 %d", c, code)
		}
	}
	if s.count("/3/person/") != 1 {
		t.Fatal("不该为它们访问外面")
	}
}

// 满 150 天先给旧的，再点是新的；更新失败、网站上没有这个人时旧的还在。
func TestPersonOld(t *testing.T) {
	s := newSite(t)
	a := personLB(t)
	age := func() {
		a.o.Infos.Learn("tmdb:900101", func(p *store.Person) {
			p.Bios, p.Read = map[string]string{"en": "Old."}, time.Now().Add(-infoOld-time.Hour).UnixMilli()
		})
		a.asked = rests{}
	}
	for _, c := range []struct {
		code int
		want string
		hits int
	}{{200, "演員。", 1}, {503, "Old.", 1}, {404, "Old.", 1}} {
		s = newSite(t)
		s.HandleFunc("GET /3/person/900101", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(c.code); w.Write([]byte(linBio)) })
		age()
		if _, p := a.person(t, "甲", "tmdb:900101", "", "zh"); p.About != "Old." || p.State != "ok" {
			t.Fatalf("应该先给旧的：%+v", p)
		}
		<-a.ask("tmdb:900101", "zh")
		for range 2 {
			if _, p := a.person(t, "甲", "tmdb:900101", "", "zh"); p.About != c.want || p.State != "ok" {
				t.Fatalf("网站回 %d 以后不对：%+v", c.code, p)
			}
		}
		if s.count("/3/person/") > 2 {
			t.Fatalf("网站回 %d：不该反复取，%d 次", c.code, s.count("/3/person/"))
		}
	}
}

// 几个人同时点只取一次；网站半天不回时按时返回“取不到”；连不上的过一阵才再试；没有密钥时说没有密钥。
func TestPersonDown(t *testing.T) {
	s := newSite(t)
	a := personLB(t)
	hold := make(chan struct{})
	s.HandleFunc("GET /3/person/900101", func(w http.ResponseWriter, r *http.Request) { <-hold; w.WriteHeader(503) })
	personWait = 30 * time.Millisecond
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, p := a.person(t, "甲", "tmdb:900101", "", "zh"); p.State != "down" || p.Name != "林见川" || len(p.Works) != 1 {
				t.Errorf("应该说取不到，别的照样有：%+v", p)
			}
		})
	}
	wg.Wait()
	done := a.asks.now("tmdb:900101")
	close(hold)
	<-done
	a.person(t, "甲", "tmdb:900101", "", "zh")
	if s.count("/3/person/") != 1 {
		t.Fatalf("应该只取一次：%d", s.count("/3/person/"))
	}
	a.asked = rests{}
	a.o.Store.Update(func(s *store.State) { s.Meta.TMDBKey = "" })
	if _, p := a.person(t, "甲", "tmdb:900101", "", "zh"); p.State != "no_key" {
		t.Fatalf("应该说没有密钥：%+v", p)
	}
}

// 老资料里没有编号的人：先补全这部，再按名字和职务找到他；找不到的说没有介绍；角色的介绍在作品里。
func TestPersonByName(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", fogMovie)
	s.body("/3/person/900101", linBio)
	a := personLB(t)
	a.o.Infos.PutImage("00000000000000000000000000000001-p1.img", []byte(pngHead))
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "丙", Source: "tmdb", SourceID: "movie:900001", People: []store.Credit{{Name: "林见川", Role: "沈渡"}, {Name: "查无此人", PhotoOld: "00000000000000000000000000000001-p1.img"}}})
	if _, p := a.person(t, "丙", "", "林见川", "zh"); p.State != "ok" || p.Ref != "tmdb:900101" || p.About != "演員。" || len(p.Works) != 1 || p.Works[0].ID != "乙" {
		t.Fatalf("应该补全以后找到他：%+v", p)
	}
	if _, p := a.person(t, "丙", "", "查无此人", "zh"); p.State != "ok" || p.About != "" || p.Name != "查无此人" || p.Photo == "" {
		t.Fatalf("找不到的应该说没有介绍：%+v", p)
	}
	a.o.Infos.Put(store.Info{Kind: "comic", Dir: "/漫画", Name: "x"})
	if code, _ := a.person(t, "丙", "", "林见川2", "zh"); code != 404 {
		t.Fatalf("这部里没有的名字应该是 404：%d", code)
	}
}

// Bangumi 和 Open Library 的人：不说是哪种语言；日期不全的只写年份；Open Library 的日期照原文。
func TestPersonOther(t *testing.T) {
	s := newSite(t)
	s.body("/v0/persons/4455", `{"id":4455,"summary":"画漫画的。","birth_year":1975,"birth_mon":null,"birth_day":null,"images":{"medium":""}}`)
	s.body("/authors/OL12345A.json", `{"bio":{"type":"/type/text","value":"Writes books."},"birth_date":"31 July 1965","photos":[-1]}`)
	a := personLB(t)
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "丙", Source: "bangumi", SourceID: "1", People: []store.Credit{{Ref: "bangumi:4455"}, {Ref: "openlibrary:OL12345A"}, {Name: "沈渡", Job: "character", About: "会开船。"}}},
		store.Person{Ref: "bangumi:4455", Name: "画师"}, store.Person{Ref: "openlibrary:OL12345A", Name: "Jane Doe"})
	if _, p := a.person(t, "丙", "bangumi:4455", "", "zh"); p.About != "画漫画的。" || p.AboutLang != "" || p.Born != "1975" || p.Source != "bangumi" {
		t.Fatalf("Bangumi 的人不对：%+v", p)
	}
	if _, p := a.person(t, "丙", "openlibrary:OL12345A", "", "zh"); p.About != "Writes books." || p.Born != "31 July 1965" || p.Photo != "" {
		t.Fatalf("Open Library 的人不对：%+v", p)
	}
	rec := call(a.metaPerson, "POST", "/", map[string]string{"kind": "video", "dir": "/影视", "name": "丙", "who": "沈渡", "job": "character"})
	if !strings.Contains(rec.Body.String(), "会开船。") || !strings.Contains(rec.Body.String(), `"works":[]`) {
		t.Fatalf("角色的介绍应该在：%s", rec.Body)
	}
}

// 库里的别的作品：不列自己，也不列另一个库里的同一部；不在库里的、网盘里找不到的不列；最多 12 部。
func TestWorks(t *testing.T) {
	a := personLB(t)
	put := func(kind, dir, name, id string, gone int64) {
		a.o.Infos.Put(store.Info{Kind: kind, Dir: dir, Name: name, Title: name, Source: "tmdb", SourceID: id, Gone: gone, People: []store.Credit{{Ref: "tmdb:900101"}}})
	}
	put("video", "/影视二", "甲（另一份）", "movie:900001", 0)
	put("video", "/影视二", "乙（另一份）", "movie:900002", 0)
	put("video", "/别处", "不在库里", "movie:3", 0)
	put("video", "/影视", "删掉的", "movie:4", 5)
	put("novel", "/小说", "长夜行", "x", 0)
	it, _ := a.o.Infos.Get("video", "/影视", "甲")
	got := []string{}
	for _, w := range a.worksOf(it, "tmdb:900101") {
		got = append(got, w.Kind+w.ID)
	}
	if strings.Join(got, ",") != "video乙,novel长夜行" {
		t.Fatalf("得到 %v", got)
	}
	for i := range 20 {
		put("video", "/影视", fmt.Sprint("多", i), fmt.Sprint("movie:", 100+i), 0)
	}
	if n := len(a.worksOf(it, "tmdb:900101")); n != maxWorks {
		t.Fatalf("最多 12 部，得到 %d", n)
	}
}
