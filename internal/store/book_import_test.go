package store

import (
	"testing"
)

func TestBookImportVersions(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Lumibox{URL: "https://files.example.com", Token: NewID()}
	if err := st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	drive := st.Lumibox().Connection
	f := ImportedBook{Drive: drive, Source: NewID(), Path: "/书架/星海.azw3", Kind: "comic", Title: "星海", Digest: NewID()}
	other := f
	other.Digest = NewID()
	prog := Progress{Kind: "comic", Dir: "/书架", Name: "星海.azw3", Pos: 15, Total: 60}
	if err := st.Update(func(s *State) {
		s.RememberBook(f)
		s.BookImports.ComicTitles = map[string]string{f.Path: "星海 · 旧版"}
		s.Progress = []Progress{prog}
		s.RememberBook(other)
		s.BookImports.Inboxes = map[string]BookInbox{f.Source: {Drive: drive, Dir: "/收件箱"}}
	}); err != nil {
		t.Fatal(err)
	}
	detached := st.Get()
	if len(detached.BookImports.ComicTitles) != 0 {
		t.Fatal("换版沿用了旧版书名")
	}
	if len(detached.Progress) != 0 || len(detached.BookImports.Positions) != 1 {
		t.Fatal("换版沿用了旧版页码")
	}
	delete(detached.BookImports.Inboxes, f.Source)
	detached.BookImports.Positions[0].Position.Pos = 16
	detached.BookImports.Files[0].Path = "/错误"
	current := st.Get()
	if current.BookImports.Inboxes[f.Source].Dir != "/收件箱" || current.BookImports.Positions[0].Position.Pos != 15 || current.BookImports.Files[0].Path != f.Path {
		t.Fatal("读取副本修改了已保存的记录")
	}
	st, err = Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(s *State) { s.RememberBook(f) }); err != nil {
		t.Fatal(err)
	}
	if got := st.Get(); len(got.Progress) != 1 || got.Progress[0] != prog || len(got.BookImports.Positions) != 0 || len(got.BookImports.Files) != 1 {
		t.Fatal("换回同版后没有恢复阅读位置")
	}
	cfg.Token = NewID()
	if err := st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if got := st.Get(); len(got.BookImports.Files) != 0 || len(got.BookImports.Inboxes) != 0 || got.Lumibox.Connection == drive {
		t.Fatal("更换令牌后沿用了旧网盘的导入记录")
	}
}
