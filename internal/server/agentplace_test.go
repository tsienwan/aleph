package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

type agentSaving struct {
	*saving
	ar *agentRes
}

func newAgentSaving(t *testing.T, w *shelfOfWorks) (*agentSaving, *site) {
	v, s := newSaving(t, w)
	if err := v.a.o.Store.Update(func(st *store.State) { st.AgentRes.Dirs = []string{"/影视", "/漫画", "/小说", "/软件"} }); err != nil {
		t.Fatal(err)
	}
	return &agentSaving{v, newAgentRes(v.s)}, s
}

// save 像 Agent 那样存一条，返回给它看的话和这条的编号。
func (v *agentSaving) save(title, folder string, more map[string]any) (string, string) {
	id := v.found(title, testMagnet)
	v.s.mu.Lock()
	f := v.s.m[id]
	f.agent = true
	v.s.m[id] = f
	v.s.mu.Unlock()
	in := map[string]any{"id": id, "folder": folder}
	for k, x := range more {
		in[k] = x
	}
	b, _ := json.Marshal(in)
	text, _ := v.ar.save(mcpCall{ctx: v.t.Context(), args: b, still: func() bool { return true }})
	return text, id
}

// Agent 存的和自己下的一样：标准的文件夹和名字，下完一样有海报和资料。名字由 Aleph 定。
func TestAgentPlace(t *testing.T) {
	quickTidy(t)
	v, s := newAgentSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 900001, year: 2021, zh: "雾港来信", own: "Fog Harbor Letters"},
		{id: 2, year: 1998, zh: "夏夜", own: "Summer"}, {id: 3, year: 2011, zh: "夏夜", own: "Nuit"}, {id: 7, year: 2019, zh: "灯塔回声", own: "Echo"}},
		bgm: []bgmWork{{id: 101, name: "星港漫游", platform: "漫画", series: true, books: true, infobox: author("林某")}}})
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w500/fog.png")
	last := func() string { got := v.l.sent(); return got[len(got)-1] }

	for _, k := range []string{"name", "path", "title", "place", "url"} {
		if text, _ := v.save(fogTitle, "/影视", map[string]any{k: "/etc"}); !strings.HasPrefix(text, "参数不对") || len(v.l.sent()) != 0 {
			t.Fatalf("多传 %s 应该报错：%s", k, text)
		}
	}
	text, _ := v.save(fogTitle, "/影视", nil)
	if !strings.Contains(text, "存到 "+fogDir+"：") || !strings.Contains(last(), `"dst":"`+fogDir+`","place":{"kind":"movie","name":"雾港来信 (2021)","label":"1080p"}`) {
		t.Fatalf("标准的文件夹：%s\n%s", text, last())
	}
	p := v.plan(1)
	if !p.Agent || p.ID != "movie:900001" || p.Lang != "zh" {
		t.Fatalf("计划：%+v", p)
	}
	v.l.landed(fogDir, "雾港来信 (2021).mkv")
	v.l.end(1, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	same(t, "下完以后", v.d.wrote(), []string{fogDir + "/movie.nfo", fogDir + "/poster.png"})
	if _, ok := v.a.o.Infos.Get("video", "/影视", "雾港来信 (2021)"); !ok {
		t.Fatal("资料也要存下")
	}

	if v.save("夏夜.1080p.BluRay.mkv", "/影视", nil); !strings.Contains(last(), `"dst":"/影视/夏夜"`) || v.plan(2).ID != "" {
		t.Fatalf("几部同名的不替人选：%s", last())
	}
	if v.save("[Comic][林某][星港漫游][第01-12卷]", "/漫画", nil); !strings.Contains(last(), `"dst":"/漫画/星港漫游 (林某)","place":{"kind":"comic"`) {
		t.Fatalf("漫画：%s", last())
	}
	if text, _ := v.save("离线地图 v2.zip", "/软件", nil); last() != `links {"dst":"/软件","urls":["`+testMagnet+`"]}` || !strings.Contains(text, "存到 /软件：") {
		t.Fatalf("认不出是什么的原样存：%s", last())
	}
	// 名字被另一部占着：用资源名当文件夹，不混进去
	v.l.landed("/影视/灯塔回声 (2019)", "x.mkv")
	v.a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: "灯塔回声 (2019)", Source: "tmdb", SourceID: "movie:99", Title: "灯塔回声"})
	if v.save("灯塔回声.2019.1080p.mkv", "/影视", nil); !strings.Contains(last(), `"dst":"/影视/灯塔回声.2019.1080p"`) || !strings.Contains(last(), `"keep":true`) {
		t.Fatalf("不混进另一部：%s", last())
	}
	for _, c := range v.l.calls {
		t.Errorf("它没有取消、删除的路：%s", c)
	}

	v.d.token = "" // 旧版的 Lumibox：和以前一样
	v.a.placed = placing{}
	if v.save("雾港来信.2021.2160p.mkv", "/影视", nil); last() != `links {"dst":"/影视","urls":["`+testMagnet+`"]}` {
		t.Fatalf("旧版：%s", last())
	}
}

// 磁力链不用等，等资料库回话期间所有者拿掉目录，也不能再往里存。
func TestAgentPlaceRevokedWhileMatching(t *testing.T) {
	v, _ := newAgentSaving(t, &shelfOfWorks{})
	s := newSite(t)
	s.HandleFunc("GET /3/search/multi", func(w http.ResponseWriter, r *http.Request) {
		if err := v.a.o.Store.Update(func(st *store.State) { st.AgentRes.Dirs = []string{"/漫画"} }); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"results":[]}`))
	})
	s.HandleFunc("POST /v0/search/subjects", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[]}`))
	})
	text, id := v.save(fogTitle, "/影视", nil)
	if _, sent := v.ar.sent[id]; sent || !strings.Contains(text, "设置刚刚改过") || len(v.l.sent()) != 0 {
		t.Fatalf("已不允许存进这个目录：%s", text)
	}
}

// 核对得太慢：到时间就按资源名里的来，照样能存；没交成的不算次数。
func TestAgentPlaceSlow(t *testing.T) {
	was := agentMatch
	agentMatch = 300 * time.Millisecond
	defer func() { agentMatch = was }()
	v, _ := newAgentSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 1, year: 2021, zh: "雾港来信", own: "Fog"}}, delay: 5 * time.Second})
	at := time.Now()
	text, _ := v.save(fogTitle, "/影视", nil)
	if got := v.l.sent(); len(got) != 1 || !strings.Contains(got[0], `"dst":"`+fogDir+`"`) || time.Since(at) > 4*time.Second {
		t.Fatalf("超时也要存成标准的名字：%s %v", text, got)
	}
	v.a.news.PutRename(store.Rename{ID: "r", URL: v.a.o.Store.Lumibox().URL, Connection: v.a.o.Store.Lumibox().Connection, Dir: "/影视", Old: "雾港来信 (2021)", New: "雾港", Started: time.Now().Unix()})
	text, id := v.save(fogTitle, "/影视", nil)
	if _, sent := v.ar.sent[id]; sent || !strings.Contains(text, "正在改名") || len(v.l.sent()) != 1 {
		t.Fatalf("没交成的不算次数：%s", text)
	}
}
