package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func entries(spec ...string) []lumibox.Entry {
	out := []lumibox.Entry{}
	for _, s := range spec {
		name, isDir := strings.CutSuffix(s, "/")
		out = append(out, lumibox.Entry{Name: name, IsDir: isDir})
	}
	return out
}

// TestGroupEntries 检查哪些会合并：同名不同格式留优先的那个，以系列名开头、跟着集数的并进系列。
func TestGroupEntries(t *testing.T) {
	g := groupEntries("novel", entries("西遊記.txt", "西遊記.epub", "西遊記.md", "红楼梦.txt", "封面.jpg", "封面.txt"))
	if !g.hidden["西遊記.txt"] || !g.hidden["西遊記.md"] || g.hidden["西遊記.epub"] || g.hidden["红楼梦.txt"] {
		t.Fatalf("小说合并不对：%+v", g)
	}
	if !slices.Equal(g.alts["西遊記.epub"], []string{"西遊記.md", "西遊記.txt"}) {
		t.Fatalf("其他格式的顺序不对：%v", g.alts)
	}
	if owner, _ := g.owner("西遊記.txt", "3"); owner != "西遊記.epub" {
		t.Fatalf("txt 应该归到 epub：%s", owner)
	}

	g = groupEntries("video", entries("电影.mkv", "电影.mp4", "电影.avi"))
	if g.hidden["电影.mp4"] || !g.hidden["电影.mkv"] || !g.hidden["电影.avi"] {
		t.Fatalf("视频应该留 mp4：%+v", g)
	}

	g = groupEntries("comic", entries(
		"Pepper&Carrot/",
		"Pepper&Carrot 第07话 The Wish/",
		"Pepper&Carrot 第08话.cbz",
		"Pepper&Carrot 2/",                 // 只有数字：多半是续集，另算一部
		"Pepper&Carrot 外传/",                // 不是集数
		"Pepper&Carrot Vol.3/",             // Vol.3 是集数
		"Pepper&CarrotEP9.zip",             // 紧挨着也认
		"Pepper&Carrot 第07话 The Wish 第2话/", // 两个系列都能并时并进名字最长的那个
	))
	want := map[string]string{
		"Pepper&Carrot 第07话 The Wish":     "Pepper&Carrot",
		"Pepper&Carrot 第08话.cbz":          "Pepper&Carrot",
		"Pepper&Carrot Vol.3":             "Pepper&Carrot",
		"Pepper&CarrotEP9.zip":            "Pepper&Carrot",
		"Pepper&Carrot 第07话 The Wish 第2话": "Pepper&Carrot 第07话 The Wish",
	}
	if len(g.series) != len(want) {
		t.Fatalf("系列合并不对：%v", g.series)
	}
	for k, v := range want {
		if g.series[k] != v {
			t.Fatalf("%s 应该并进 %s：%v", k, v, g.series)
		}
	}
	if owner, part := g.owner("Pepper&Carrot 第08话.cbz", ""); owner != "Pepper&Carrot" || part != "^Pepper&Carrot 第08话.cbz" {
		t.Fatalf("单独打开的一话应该算到系列上：%s %s", owner, part)
	}
	if got := seriesTitle("Pepper&Carrot", "Pepper&Carrot 第08话.cbz", false); got != "第08话" {
		t.Fatalf("并进来的一话的标题不对：%q", got)
	}

	// 视频、小说的“第二季”文件夹另算一部，只有文件会并进去
	g = groupEntries("video", entries("深海/", "深海 第二季/", "深海 第03集.mp4"))
	if g.series["深海 第二季"] != "" || g.series["深海 第03集.mp4"] != "深海" {
		t.Fatalf("视频的系列合并不对：%v", g.series)
	}
}

// seriesHarness 连上一个漫画库和一个小说库，里面有分开放的系列和同名不同格式的书。
func seriesHarness(t *testing.T) *harness {
	lists := map[string]string{
		"/漫画": `[{"name":"Pepper&Carrot","is_dir":true,"mtime":"1970-01-01T00:00:05Z"},` +
			`{"name":"Pepper&Carrot 第07话 The Wish","is_dir":true,"mtime":"1970-01-01T00:00:06Z"},` +
			`{"name":"Pepper&Carrot 第08话.cbz","size":9,"mtime":"1970-01-01T00:00:07Z"}]`,
		"/漫画/Pepper&Carrot":               `[{"name":"第01话.cbz","size":9},{"name":"第06话.cbz","size":9}]`,
		"/漫画/Pepper&Carrot 第07话 The Wish": `[{"name":"01.jpg","size":9},{"name":"02.jpg","size":9}]`,
		"/小说": `[{"name":"西遊記.txt","size":9},{"name":"西遊記.epub","size":9},{"name":"红楼梦.txt","size":9}]`,
	}
	lb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/token":
			w.Write([]byte(`{"user":{"id":1,"name":"tester"},"paths":["/"],"read_only":true}`))
		case "/api/v1/fs/list":
			body, ok := lists[r.URL.Query().Get("path")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(`{"error":{"code":"not_found","message":"目录不存在"}}`))
				return
			}
			w.Write([]byte(`{"items":` + body + `}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(lb.Close)
	dir := t.TempDir()
	st, _ := store.Open(dir, "")
	chats, _ := store.OpenChats(dir)
	au, _, hh := build(Options{Version: "test", Store: st, Chats: chats, Remux: RemuxOptions{Dir: filepath.Join(dir, "remux")}})
	h := &harness{t: t, h: hh, au: au, st: st, dir: dir}
	login(h)
	if rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lb.URL+`","token":"`+testToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%s", rec.Body)
	}
	h.do("PUT", "/api/v1/settings/libraries", `{"video":[],"comic":["/漫画"],"novel":["/小说"]}`)
	return h
}

// TestSeriesMerge 检查媒体库、详情页、继续看里合并之后的样子。
func TestSeriesMerge(t *testing.T) {
	h := seriesHarness(t)
	var media struct {
		Items    []Item
		Continue []Item
	}
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=comic", "").Body.Bytes(), &media)
	if len(media.Items) != 1 || media.Items[0].ID != "Pepper&Carrot" {
		t.Fatalf("漫画库应该只剩一项：%+v", media.Items)
	}
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=novel", "").Body.Bytes(), &media)
	if len(media.Items) != 2 || media.Items[0].ID != "红楼梦.txt" && media.Items[1].ID != "西遊記.epub" {
		t.Fatalf("小说库应该是红楼梦和 epub 的西遊記：%+v", media.Items)
	}

	// 系列的各话：文件夹里的两话，加上并排放着的两话，按集数排
	q := "kind=comic&dir=" + url.QueryEscape("/漫画") + "&name=" + url.QueryEscape("Pepper&Carrot")
	var item struct {
		Parts []part
		Alts  []string
	}
	json.Unmarshal(h.do("GET", "/api/v1/item?"+q, "").Body.Bytes(), &item)
	var titles []string
	for _, p := range item.Parts {
		titles = append(titles, p.Title)
	}
	if !slices.Equal(titles, []string{"第01话", "第06话", "第07话 The Wish", "第08话"}) {
		t.Fatalf("系列的各话不对：%+v", item.Parts)
	}
	if item.Parts[2].ID != "^Pepper&Carrot 第07话 The Wish" {
		t.Fatalf("并进来的一话的编号不对：%+v", item.Parts[2])
	}
	// 并进来的一话（图片文件夹）能翻页
	var pages struct{ Count int }
	rec := h.do("GET", "/api/v1/pages?"+q+"&part="+url.QueryEscape(item.Parts[2].ID), "")
	json.Unmarshal(rec.Body.Bytes(), &pages)
	if rec.Code != http.StatusOK || pages.Count != 2 {
		t.Fatalf("并进来的一话打不开：%d %s", rec.Code, rec.Body)
	}
	// 编号只能指向和系列并排的东西，带路径的不行
	if rec := h.do("GET", "/api/v1/pages?"+q+"&part="+url.QueryEscape("^../小说"), ""); rec.Code == http.StatusOK {
		t.Fatalf("带路径的编号不该打得开：%s", rec.Body)
	}

	// 详情页列出同名的其他格式
	nq := "kind=novel&dir=" + url.QueryEscape("/小说") + "&name=" + url.QueryEscape("西遊記.epub")
	json.Unmarshal(h.do("GET", "/api/v1/item?"+nq, "").Body.Bytes(), &item)
	if !slices.Equal(item.Alts, []string{"西遊記.txt"}) {
		t.Fatalf("其他格式不对：%v", item.Alts)
	}

	// 读的是 txt：继续看里算到 epub 那一项上；两种格式都读过时只留一条
	h.do("PUT", "/api/v1/progress", `{"kind":"novel","dir":"/小说","name":"西遊記.epub","pos":2,"total":10}`)
	time.Sleep(1100 * time.Millisecond) // 进度按秒排先后
	h.do("PUT", "/api/v1/progress", `{"kind":"novel","dir":"/小说","name":"西遊記.txt","pos":5,"total":10}`)
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=novel", "").Body.Bytes(), &media)
	if len(media.Continue) != 1 || media.Continue[0].ID != "西遊記.epub" || media.Continue[0].Progress != 0.5 {
		t.Fatalf("小说的继续看不对：%+v", media.Continue)
	}
	var home struct{ Continue []Item }
	json.Unmarshal(h.do("GET", "/api/v1/home", "").Body.Bytes(), &home)
	if len(home.Continue) != 1 || home.Continue[0].ID != "西遊記.txt" {
		t.Fatalf("首页的继续看应该只有最近读的那一条：%+v", home.Continue)
	}

	// 直接打开过并排的那一话：继续看里算到系列上，写看到哪一话
	h.do("PUT", "/api/v1/progress", `{"kind":"comic","dir":"/漫画","name":"Pepper&Carrot 第08话.cbz","pos":3,"total":10}`)
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=comic", "").Body.Bytes(), &media)
	if len(media.Continue) != 1 || media.Continue[0].ID != "Pepper&Carrot" || media.Continue[0].Subtitle != "第08话" {
		t.Fatalf("漫画的继续看不对：%+v", media.Continue)
	}
}

func TestRemuxDeadline(t *testing.T) {
	cases := []struct {
		mode string
		dur  float64
		want time.Duration
	}{
		{"copy", 7200, 6 * time.Hour},
		{"encode", 600, 2 * time.Hour},
		{"encode", 3 * 3600, 9 * time.Hour},
		{"encode", 10 * 3600, 12 * time.Hour},
	}
	for _, c := range cases {
		if got := remuxDeadline(c.mode, c.dur); got != c.want {
			t.Errorf("%s %.0f 秒：%v，应该是 %v", c.mode, c.dur, got, c.want)
		}
	}
}
