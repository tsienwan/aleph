package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

func TestRememberedTitle(t *testing.T) {
	m, _ := newMatching(t, &shelfOfWorks{})
	const raw = "群星渡口.S01E02.2023.1080p.mkv"
	write := saveAs{Kind: names.Series, Title: "群星列车", Year: 2022, Season: new(1), Episode: new(9)}
	view := m.ask(raw, "/影视", map[string]any{"save": write})
	if view.State != matchOwn || view.Correction == "" {
		t.Fatalf("手改后应该可以选择记住：%+v", view)
	}
	quick := map[string]any{"quick": true}
	if m.ask(raw, "/影视", quick).State == matchRemembered {
		t.Fatal("未同意就记住了作品名")
	}
	update := func(v matchView, forget bool, want int) {
		t.Helper()
		res := call(m.s.correct, "POST", "/api/v1/names/correction", map[string]any{"name": raw, "dst": "/影视", "save": v.Save, "stamp": v.Correction, "forget": forget})
		if res.Code != want {
			t.Fatalf("更新作品名：%d %s", res.Code, res.Body)
		}
	}
	update(view, false, http.StatusOK)
	update(view, false, http.StatusConflict)
	next := m.ask("群星渡口.S01E03.2023.2160p.mkv", "/影视二", nil)
	if next.State != matchRemembered || next.Save.Title != write.Title || next.Save.Year != write.Year ||
		next.Save.Episode == nil || *next.Save.Episode != 3 || next.Save.Folder != "群星列车 (2022)" {
		t.Fatalf("同一季沿用作品名，集数要从新资源读：%+v", next)
	}
	for _, title := range []string{"群星渡口.S02E03.2023.2160p.mkv", "群星渡口.S01E03.2024.2160p.mkv", "群星渡口.2023.1080p.mkv"} {
		if v := m.ask(title, "/影视", quick); v.State == matchRemembered {
			t.Fatalf("不同季、不同年、不同种类不能套用：%s", title)
		}
	}
	update(next, true, http.StatusOK)
	if v := m.ask(raw, "/影视", quick); v.State == matchRemembered {
		t.Fatal("已撤销的名字仍在用")
	}
	update(view, false, http.StatusOK)
	cfg := m.a.o.Store.Lumibox()
	cfg.User = "another"
	if err := m.a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	update(next, true, http.StatusConflict)
	if v := m.ask(raw, "/影视", quick); v.State == matchRemembered {
		t.Fatal("换了账号却沿用了旧记忆")
	}
	if r := call(m.s.match, "POST", "/api/v1/names/match", map[string]any{"name": raw, "dst": "/影视", "save": view.Save}); r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "download_stale") {
		t.Fatalf("旧预览应该失效：%d %s", r.Code, r.Body)
	}
}

func TestCorrectionScope(t *testing.T) {
	cfg := store.Lumibox{URL: "https://example.com", Connection: store.NewID(), User: "reader"}
	g := names.Guess{Kind: names.Comic, Titles: []string{"星港漫游"}, Author: "林某", Season: new(1)}
	key := correctionKey(cfg, g, false)
	g.Season = new(2)
	if correctionKey(cfg, g, false) != key {
		t.Error("同一本书的下一卷也该用得上")
	}
	g.Author = "周某"
	if correctionKey(cfg, g, false) == key {
		t.Error("不能串作者")
	}
	g.Author = "林某"
	for _, change := range []func(*store.Lumibox){
		func(c *store.Lumibox) { c.User = "new" },
		func(c *store.Lumibox) { c.Connection = store.NewID() },
		func(c *store.Lumibox) { c.URL = "https://media.example.com" },
	} {
		other := cfg
		change(&other)
		if correctionKey(other, g, false) == key {
			t.Error("不能跨连接和账号")
		}
	}
}

func TestRememberedResourceLibrary(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	v.d.put("/影视", "群星列车 (2022).mkv", "x")
	id := v.found("群星渡口.2023.1080p.mkv", "")
	match := call(v.s.match, "POST", "/api/v1/names/match", map[string]any{"id": id, "dst": "/影视", "save": saveAs{Kind: names.Movie, Title: "群星列车", Year: 2022}})
	var view matchView
	if json.Unmarshal(match.Body.Bytes(), &view) != nil || view.Correction == "" {
		t.Fatalf("没有预览：%s", match.Body)
	}
	correct := call(v.s.correct, "POST", "/api/v1/names/correction", map[string]any{"id": id, "dst": "/影视", "save": view.Save, "stamp": view.Correction})
	if correct.Code != 200 {
		t.Fatalf("%d：%s", correct.Code, correct.Body)
	}
	r := call(v.s.library, "POST", "/api/v1/resources/library", map[string]any{"ids": []string{id}})
	if !strings.Contains(r.Body.String(), "\"downloaded\":true") {
		t.Fatalf("纠正后的作品名没有用于查重：%s", r.Body)
	}
}
