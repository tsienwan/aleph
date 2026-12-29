package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func TestBookMediaUsesConfirmedLabels(t *testing.T) {
	m := setupBookDrive(t)
	data, _, _ := kindleFixture(t, 8)
	p := m.preview("原书 Vol.1.azw3", string(data))
	p.Title, p.Volume, p.Kind = "星港", "Vol.41-48", "comic"
	m.api("POST", "/save", importSaveBody(p, "/漫画", "保留原文件名.azw3"), 200, nil)
	m.do("PUT", "/api/v1/progress", `{"kind":"comic","dir":"/漫画","name":"保留原文件名.azw3","pos":3,"total":10}`)
	rec := m.do("GET", "/api/v1/media?kind=comic", "")
	var result struct {
		Items, Continue []Item
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Items) != 1 || len(result.Continue) != 1 {
		t.Fatalf("未按文件身份找到书架和续读条目 %s", rec.Body)
	}
	for _, item := range []Item{result.Items[0], result.Continue[0]} {
		if item.BookLabels == nil || item.BookTitle != p.Title || !slices.Equal(item.BookVolumes, []string{p.Volume}) ||
			item.Title != "保留原文件名" || item.ID != "保留原文件名.azw3" {
			t.Fatalf("文件名与导入标签应保持独立 %+v", item)
		}
	}
	raw := rec.Body.String()
	if !strings.Contains(raw, `"book_title":"星港"`) || !strings.Contains(raw, `"book_volumes":["Vol.41-48"]`) ||
		strings.Contains(raw, m.drive) || strings.Contains(raw, m.st.Get().BookImports.Files[0].Digest) {
		t.Fatal("媒体条目只应附带已确认的书名、卷次")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reads != 0 {
		t.Fatal("查看书架不能额外下载书籍")
	}
}

func TestBookMediaDirectory(t *testing.T) {
	m := setupBookDrive(t)
	data, _, _ := kindleFixture(t, 8)
	p := m.preview("原书 Vol.1.azw3", string(data))
	p.Title, p.Volume, p.Kind = "星港", "Vol.41-48", "comic"
	m.api("POST", "/save", importSaveBody(p, "/漫画", "保留原文件名.azw3"), 200, nil)
	const path = "/api/v1/media?kind=comic&book_dir=/漫画"
	for _, bad := range []string{path + "/其他", "/api/v1/media?kind=video&book_dir=/漫画", "/api/v1/media?kind=novel&book_dir=/漫画"} {
		if rec := m.do("GET", bad, ""); rec.Code != 404 {
			t.Fatalf("分卷查询只允许当前类别的书库目录：%d", rec.Code)
		}
	}
	check := func(done bool, progress float64) {
		t.Helper()
		rec := m.do("GET", path, "")
		var result struct{ Items []Item }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Items) != 1 {
			t.Fatalf("读取分卷失败 %s", rec.Body)
		}
		it := result.Items[0]
		if it.BookLabels == nil || it.BookTitle != p.Title || !slices.Equal(it.BookVolumes, []string{p.Volume}) ||
			it.ID != "保留原文件名.azw3" || it.Progress != progress || it.Finished != done {
			t.Fatalf("分卷的标签或独立进度不匹配 %+v", it)
		}
	}
	m.do("PUT", "/api/v1/progress", `{"kind":"comic","dir":"/漫画","name":"保留原文件名.azw3","pos":3,"total":10}`)
	check(false, 0.3)
	m.do("PUT", "/api/v1/progress", `{"kind":"comic","dir":"/漫画","name":"保留原文件名.azw3","pos":10,"total":10}`)
	check(true, 0)
	m.mu.Lock()
	reads := m.reads
	m.mu.Unlock()
	if reads != 0 {
		t.Fatal("分卷列表不读取文件内容")
	}
	rec := m.do("GET", "/api/v1/item?kind=comic&dir=/漫画&name=保留原文件名.azw3", "")
	var labels BookLabels
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &labels) != nil || labels.BookTitle != p.Title || !slices.Equal(labels.BookVolumes, []string{p.Volume}) {
		t.Fatalf("详情和书架的卷次不一致 %s", rec.Body)
	}
}

func TestBookMediaOnlyCurrentFile(t *testing.T) {
	id, rev, drive := store.NewID(), store.NewID(), store.NewID()
	cfg := store.Lumibox{URL: "https://books.example.com", Token: store.NewID(), Connection: drive, Scopes: []string{"/小说"}, Libraries: store.Libraries{Novel: []string{"/小说", "/其他"}}}
	s := store.State{Lumibox: cfg, BookSources: []store.BookSource{{ID: id, BookAccount: store.BookAccount{Revision: rev}}}}
	f := store.ImportedBook{Drive: drive, Source: id, Revision: rev, Path: "/小说/原文.txt", Kind: "novel", Title: "星港", Size: 999, Mtime: 345}
	files := []lumibox.Entry{{Name: "原文.epub", Size: 30, Mtime: 678}, {Name: "原文.txt", Size: f.Size, Mtime: f.Mtime}}
	g := groupEntries("novel", files)
	c := lumibox.New(cfg.URL, cfg.Token)
	check := func(file store.ImportedBook) *BookLabels {
		s.BookImports.Files = []store.ImportedBook{file}
		return indexImportedBooks(&s, c, "novel")["/小说"].labels(files, g)["原文.epub"]
	}
	if labels := check(f); labels == nil || labels.BookTitle != f.Title || len(labels.BookVolumes) != 0 {
		t.Fatal("被合并的格式应提供书名")
	}
	if indexImportedBooks(&s, c, "video") != nil || indexImportedBooks(&s, lumibox.New(cfg.URL, store.NewID()), "novel") != nil {
		t.Fatal("视频或过期网盘连接不应读取书名索引")
	}
	for name, mutate := range map[string]func(*store.ImportedBook){
		"换网盘":   func(b *store.ImportedBook) { b.Drive = store.NewID() },
		"换来源":   func(b *store.ImportedBook) { b.Source = store.NewID() },
		"换凭据":   func(b *store.ImportedBook) { b.Revision = store.NewID() },
		"类别不同":  func(b *store.ImportedBook) { b.Kind = "comic" },
		"同名换目录": func(b *store.ImportedBook) { b.Path = "/小说/其他/原文.txt" },
		"目录不规范": func(b *store.ImportedBook) { b.Path = "/小说//原文.txt" },
		"大小变化":  func(b *store.ImportedBook) { b.Size++ },
		"时间变化":  func(b *store.ImportedBook) { b.Mtime++ },
	} {
		copy := f
		mutate(&copy)
		if check(copy) != nil {
			t.Errorf("%s后使用了错误版本", name)
		}
	}
	f.Path = "/其他/原文.txt"
	s.BookImports.Files = []store.ImportedBook{f}
	if len(indexImportedBooks(&s, c, "novel")["/其他"]) != 0 {
		t.Fatal("目录已不在网盘可读范围内")
	}
	files[1].Mtime, f.Mtime, f.Path = 0, 0, "/小说/原文.txt"
	if check(f) != nil {
		t.Fatal("不能凭同名同大小推断文件版本")
	}
}

func TestBookMediaMergedVolumes(t *testing.T) {
	files := entries("星港/", "星港 Vol.11.cbz", "星港 Vol.2.cbz", "星港 Vol.2.zip")
	d := importedDirectory{}
	for i, v := range []string{"11", "2", "2"} {
		e := &files[i+1]
		e.Size, e.Mtime = 1, 2
		d[e.Name] = &store.ImportedBook{Size: e.Size, Mtime: e.Mtime, Title: "别名", Volume: v}
	}
	g := groupEntries("comic", files)
	if got := d.labels(files, g)["星港"]; got == nil || got.BookTitle != "别名" || !slices.Equal(got.BookVolumes, []string{"2", "11"}) {
		t.Fatal("没有正确合并并排的卷次或同卷的多个格式")
	}
	d["星港 Vol.11.cbz"].Title = "另一部作品"
	if d.labels(files, g)["星港"] != nil {
		t.Fatal("不能将有歧义的书目卷次汇总给其中一本")
	}
}
