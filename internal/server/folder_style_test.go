package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/names"
)

func TestFolderStylePreviewAndSubmit(t *testing.T) {
	for _, tc := range []struct {
		label, raw        string
		s                 saveAs
		old, folder, file string
		joined            bool
	}{
		{"多季同目录", "星海.S02E07.2025.1080p.mkv",
			saveAs{Kind: names.Series, Title: "星海", Year: 2021, Season: new(2), Episode: new(7), FolderStyle: "title"}, "星海", "星海", "星海 S02E07", true},
		{"同名剧集分别归档", "云中来信.S01E02.1080p.mkv",
			saveAs{Kind: names.Series, Title: "云中来信", Year: 2019, Season: new(1), Episode: new(2), FolderStyle: "year"}, "云中来信", "云中来信 (2019)", "云中来信 S01E02", false},
		{"旧版本不合并", "云中来信.S01E02.1080p.mkv",
			saveAs{Kind: names.Series, Title: "云中来信", Year: 1994, Season: new(1), Episode: new(2), FolderStyle: "year"}, "云中来信 (2019)", "云中来信 (1994)", "云中来信 S01E02", false},
		{"电影文件仍带年份", "潮声.2023.1080p.mkv",
			saveAs{Kind: names.Movie, Title: "潮声", Year: 2023, FolderStyle: "title"}, "潮声 (2023)", "潮声", "潮声 (2023)", false},
		{"无年份不回退旧目录", "云中来信.S02E01.1080p.mkv",
			saveAs{Kind: names.Series, Title: "云中来信", Season: new(2), Episode: new(1), FolderStyle: "title"}, "云中来信 (1994)", "云中来信", "云中来信 S02E01", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			v, site := newSaving(t, &shelfOfWorks{})
			v.l.landed("/影视/"+tc.old, "已有.mkv")
			m := v.ask(tc.raw, "/影视", map[string]any{"save": tc.s})
			if m.State != matchOwn || m.Joined != tc.joined || m.Save.Folder != tc.folder || m.Save.FolderStyle != tc.s.FolderStyle || m.Save.Year != tc.s.Year || m.Lines[0].Text != tc.folder || m.Lines[len(m.Lines)-1].Text != tc.file+".mkv" || site.count("") != 0 {
				t.Fatalf("手动预览有误：%+v", m)
			}
			rec := v.get(v.found(tc.raw, testMagnet), map[string]any{"dst": "/影视", "save": m.Save})
			got := v.l.sent()
			if rec.Code != 200 || len(got) != 1 || !strings.Contains(got[0], `"dst":"/影视/`+tc.folder+`"`) {
				t.Fatalf("确认时目录变了：%d %s，收到 %s", rec.Code, rec.Body, got)
			}
			if p := v.plan(1); p.Year != tc.s.Year || p.Title != tc.s.Title || p.Folder != tc.folder {
				t.Fatalf("整理时仍需保留年份和实际保存目录：%+v", p)
			}
		})
	}
}

func TestFolderStyleConflict(t *testing.T) {
	s := saveAs{Kind: names.Series, Title: "渡口", Year: 2021, Source: "tmdb", ID: "tv:1", FolderStyle: "title"}
	own := owner{media: "video", source: "tmdb", id: "tv:1"}
	sh := shelfView{dirs: []string{"渡口 (2021)"}, own: map[string][]owner{"渡口 (2021)": {own}}}
	if h := s.home(s.target(""), sh); h.folder != "渡口" || h.joined || h.taken {
		t.Fatal("显式目录不能被其他目录的资料编号覆盖", h)
	}
	sh.dirs = append(sh.dirs, "渡口")
	sh.own["渡口"] = []owner{{media: "video"}, {media: "video", source: "tmdb", id: "tv:2"}}
	if !s.home(s.target(""), sh).taken {
		t.Fatal("已有另一部同名作品，不得混入")
	}
	s.Source, s.ID = "", ""
	sh.own["渡口"] = []owner{{media: "video", year: 1994}}
	if !s.home(s.target(""), sh).taken {
		t.Fatal("没有资料编号时也不能混入已知的其他年份版本")
	}
	v, _ := newSaving(t, &shelfOfWorks{})
	v.d.put("/影视", "渡口", "文件")
	const raw = "渡口.S01E07.1080p.mkv"
	s.Folder = "指定的其他目录"
	rec := v.get(v.found(raw, testMagnet), map[string]any{"dst": "/影视", "save": s})
	var reply struct{ Match matchView }
	if rec.Code != http.StatusConflict || json.Unmarshal(rec.Body.Bytes(), &reply) != nil || reply.Match.State != matchTaken || reply.Match.Save.FolderStyle != "title" || reply.Match.Save.Folder != "渡口" || len(v.l.sent()) != 0 {
		t.Fatalf("重算目录时应保留样式并拦下同名文件：%d %s", rec.Code, rec.Body)
	}
}

func TestFolderStyleValidation(t *testing.T) {
	for _, s := range []saveAs{
		{Kind: names.Movie, Title: "渡口", FolderStyle: "../../"},
		{Kind: names.Series, Title: "渡口", FolderStyle: "year"},
		{Kind: names.Series, Title: "渡口", FolderStyle: "year", Year: 2100},
		{Kind: names.Comic, Title: "渡口", FolderStyle: "title"},
		{Kind: names.Other, Title: "渡口", FolderStyle: "title"},
	} {
		if code, _ := s.check(); code == "" {
			t.Fatalf("错误的目录格式不应通过：%+v", s)
		}
	}
}

func TestFolderStyleExisting(t *testing.T) {
	const dir = "/影视/海岸"
	const raw = "海岸.2021.1080p.mkv"
	v, site := newSaving(t, &shelfOfWorks{})
	v.l.landed(dir, "海岸 (2021).mkv")
	v.d.put(dir, "poster.jpg", pngHead)
	v.d.put(dir, "movie.nfo", `<movie><title>海岸</title><year>2021</year><plot>海边的故事。</plot></movie>`)
	m := v.ask(raw, "/影视", nil)
	if !m.Existing || m.Save.Folder != "海岸" || m.Save.Year != 2021 || m.Save.FolderStyle != "title" || m.Poster == "" {
		t.Fatalf("无年目录应保留当地资料：%+v", m)
	}
	manual := v.ask(raw, "/影视", map[string]any{"save": m.Save})
	if !manual.Existing || manual.Poster != m.Poster || site.count("") > 0 {
		t.Fatalf("不应丢失封面或重新联网：%+v", manual)
	}
	s := m.Save
	s.Year = 1994
	other := v.ask(raw, "/影视", map[string]any{"save": s})
	if other.State != matchTaken || other.Existing || other.Poster != "" || other.Overview != "" {
		t.Fatalf("换版后不能使用旧目录和封面：%+v", other)
	}
	if rec := v.get(v.found(raw, testMagnet), map[string]any{"dst": "/影视", "save": s}); rec.Code != http.StatusConflict || len(v.l.sent()) != 0 {
		t.Fatal("提交时没有阻止其他版本混入原目录")
	}
	s.FolderStyle = "year"
	own := v.ask(raw, "/影视", map[string]any{"save": s})
	if own.Existing || own.Poster != "" || own.Save.Folder != "海岸 (1994)" || own.State != matchOwn {
		t.Fatal("应允许单列年份目录", own)
	}
}

func TestFolderStyleReview(t *testing.T) {
	v, _, base := newReview(t, "星海.S02E08.1080p.mkv")
	v.reviewPost(base, "folder", `{"dst":"/影视","edit":{"save":{"kind":"series","title":"星海","folder_style":"year"}}}`, 400)
	child := v.reviewPost(base, "folder", `{"dst":"/影视","edit":{"child":"旧的自定义名字"}}`, 200)
	next := v.reviewPost(child, "folder", `{"dst":"/影视","edit":{"save":{"kind":"series","title":"星海","year":2021,"season":2,"episode":8,"folder_style":"title"}}}`, 200)
	if next.Folder != "/影视/星海" || next.Naming.Child != "" || next.Naming.Save.FolderStyle != "title" || next.Naming.SeasonDir != "Season 02" || next.Naming.File != "星海 S02E08.mkv" {
		t.Fatalf("手动设置没有替换旧自定义目录：%+v", next.Naming)
	}
	moved := v.reviewPost(next, "folder", `{"dst":"/收藏"}`, 200)
	if moved.Folder != "/收藏/星海" || moved.Naming.Save.FolderStyle != "title" || moved.Naming.Save.Year != 2021 {
		t.Fatalf("换根目录不应丢失格式：%+v", moved)
	}
	v.reviewPost(next, "approve", "", 409)
	v.reviewPost(moved, "approve", "", 200)
	if got := v.l.sent(); len(got) != 1 || !strings.Contains(got[0], `"dst":"/收藏/星海"`) || v.plan(1).Year != 2021 {
		t.Fatal(got)
	}
}
