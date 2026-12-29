package store

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// 改名以后各样记录换到新名字上：里面的文件、装着它们的文件夹、并排的那一话都认；名字只是开头一样的不动。
func TestRenamed(t *testing.T) {
	st, err := Open(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	p := func(name, part string, pos float64) Progress {
		return Progress{Kind: "video", Dir: "/影视", Name: name, Part: part, Pos: pos}
	}
	st.Update(func(s *State) {
		s.Progress = []Progress{p("归航", "", 1), p("雾港", "Season 01/雾港 S01E01.mkv", 2), p("雾港", "^雾港 第2话.mkv", 3), p("雾港来信", "雾港 S01E01.mkv", 4), p("雾港", "", 5)}
		s.Favorites = []Favorite{{Kind: "video", Dir: "/影视", Name: "雾港"}, {Kind: "video", Dir: "/影视", Name: "归航"}}
		s.AgentRes.Dirs = []string{"/影视/雾港/花絮", "/影视/雾港来信"}
	})
	err = st.Renamed(Move{"/影视/雾港/Season 01", "雾港 S01E01.mkv", "归航 S01E01.mkv"}, Move{"/影视/雾港", "Season 01", "Season 1"},
		Move{"/影视", "雾港 第2话.mkv", "归航 第2话.mkv"}, Move{"/影视", "雾港", "归航"})
	if err != nil {
		t.Fatal(err)
	}
	s := st.Get()
	want := []Progress{p("归航", "Season 1/归航 S01E01.mkv", 2), p("归航", "^归航 第2话.mkv", 3), p("雾港来信", "雾港 S01E01.mkv", 4), p("归航", "", 5)}
	if len(s.Progress) != len(want) || len(s.Favorites) != 1 || s.AgentRes.Dirs[0] != "/影视/归航/花絮" || s.AgentRes.Dirs[1] != "/影视/雾港来信" {
		t.Fatalf("新名字上早就删掉的那部要让开：%+v", s)
	}
	for i := range want {
		if s.Progress[i] != want[i] {
			t.Errorf("第 %d 条：%+v，应该是 %+v", i, s.Progress[i], want[i])
		}
	}
}

func TestRenamedImportedBook(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLumibox(Lumibox{URL: "https://files.example.com", Token: NewID(),
		Scopes: []string{"/书架"}, Libraries: Libraries{Comic: []string{"/书架"}}}); err != nil {
		t.Fatal(err)
	}
	drive := st.Lumibox().Connection
	const old = "/书架/星海.azw3"
	const next = "/书架/星海 第1卷.azw3"
	first := ImportedBook{Drive: drive, Source: NewID(), Revision: NewID(), Kind: "comic", Title: "星海", Volume: "第1卷",
		Path: old, Digest: NewID(), Size: 122, Mtime: 17, Original: "/书架/收件箱/原件.azw3", Modified: 11}
	second := first
	second.Source, second.Revision, second.Original, second.Modified = NewID(), NewID(), old, 17
	// 即使旧记录大小和修改时间相同，也不能让目标原来的卷次盖过改名后的两条来源记录。
	stale := first
	stale.Source, stale.Path, stale.Digest, stale.Volume = NewID(), next, NewID(), "第9卷"
	other := first
	other.Path, other.Original, other.Modified = "/书架/别册.azw3", next, 17
	foreign := first
	foreign.Drive, foreign.Original = NewID(), next
	foreignTarget := stale
	foreignTarget.Drive = foreign.Drive
	box := BookInbox{Drive: drive, Revision: first.Revision, Dir: "/书架/收件箱"}
	if err := st.Update(func(s *State) {
		s.BookImports.Files = []ImportedBook{first, foreign, second, stale, other, foreignTarget}
		s.BookImports.Inboxes = map[string]BookInbox{first.Source: box}
		s.BookImports.ComicTitles = map[string]string{old: "星海 · 一"}
	}); err != nil {
		t.Fatal(err)
	}
	move := Move{"/书架", "星海.azw3", "星海 第1卷.azw3"}
	if err := st.Renamed(move); err != nil {
		t.Fatal(err)
	}
	if st, err = Open(dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.Renamed(move); err != nil {
		t.Fatal(err)
	}
	first.Path, second.Path, second.Original = next, next, next
	other.Original, other.Modified = "", 0
	want := []ImportedBook{first, foreign, second, other, foreignTarget}
	got := st.Get()
	if !slices.Equal(got.BookImports.Files, want) || st.ComicTitle("/书架", move.New) != "星海 · 一" {
		t.Fatal("改名、重启或重复核对丢失卷次、来源或书名，或串用了别的网盘记录")
	}
	if !maps.Equal(got.BookImports.Inboxes, map[string]BookInbox{first.Source: box}) ||
		!slices.Equal(got.Lumibox.Scopes, []string{"/书架"}) || got.Lumibox.Connection != drive {
		t.Fatal("改名改变了网盘或收件箱授权")
	}
}

func TestRenamedBookFolder(t *testing.T) {
	drive := NewID()
	first := ImportedBook{Drive: drive, Path: "/书架/星海/第一部/一.cbz", Volume: "1", Original: "/书架/星海/原件/一.cbz"}
	second := ImportedBook{Drive: drive, Path: "/书架/星海/二.cbz", Volume: "2"}
	prefix := ImportedBook{Drive: drive, Path: "/书架/星海来信/二.cbz", Volume: "3"}
	stale := ImportedBook{Drive: drive, Path: "/书架/归航/旧.cbz", Volume: "4"}
	b := BookImports{Files: []ImportedBook{first, second, prefix, stale}}
	m := Move{"/书架", "星海", "归航"}
	b.renameFiles("", m)
	b.renameFiles(NewID(), m)
	if !slices.Equal(b.Files, []ImportedBook{first, second, prefix, stale}) {
		t.Fatal("没有当前网盘授权时迁移了文件记录")
	}
	b.renameFiles(drive, Move{"/书架/星海/第一部", "一.cbz", "01.cbz"})
	b.renameFiles(drive, m)
	first.Path, first.Original = "/书架/归航/第一部/01.cbz", "/书架/归航/原件/一.cbz"
	second.Path = "/书架/归航/二.cbz"
	if !slices.Equal(b.Files, []ImportedBook{first, second, prefix}) {
		t.Fatal("文件夹改名没有正确迁移子目录、清除旧目标或保留同前缀的其他目录")
	}
}

// 下载计划跟着改名走，上级目录改名也算；改名的进度存得住，做完一天以后清掉。升级上来的没有这两样。
func TestNewsPlans(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "news.json"), []byte(`{"version":3,"known":{},"updates":[],"downloads_seen":5,"names":{}}`), 0o600)
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.Plans()) != 0 || len(n.Renames()) != 0 || n.DownloadsSeen() != 5 {
		t.Fatal("升级后不对")
	}
	zero := 0
	n.SetPlan(1, Plan{Created: 10, Dst: "/影视", Folder: "雾港", Season: &zero})
	n.SetPlan(2, Plan{Created: 11, Dst: "/影视/雾港", Folder: "雾港"})
	n.SetPlan(3, Plan{Created: 12, Dst: "/影视", Folder: "雾港来信"})
	n.PutRename(Rename{ID: "a", State: "running"})
	n.PutRename(Rename{ID: "b", State: "done", Ended: time.Now().Add(-25 * time.Hour).Unix()})
	n.PutRename(Rename{ID: "a", State: "running", Task: 7})
	if err := n.Renamed("", Move{"/影视", "雾港", "归航"}); err != nil {
		t.Fatal(err)
	}
	if n, err = OpenNews(dir); err != nil {
		t.Fatal(err)
	}
	ps := n.Plans()
	if ps["1"].Path() != "/影视/归航" || *ps["1"].Season != 0 || ps["2"].Path() != "/影视/归航/雾港" || ps["3"].Path() != "/影视/雾港来信" {
		t.Fatalf("计划没跟上：%+v", ps)
	}
	if rs := n.Renames(); len(rs) != 1 || rs[0].Task != 7 {
		t.Fatalf("改名的进度：%+v", rs)
	}
	for i := range int64(newsNames + 5) {
		n.SetPlan(100+i, Plan{Created: 100 + i})
	}
	if ps = n.Plans(); len(ps) != newsNames || ps["1"].Created != 0 {
		t.Fatalf("只留最新的：%d", len(ps))
	}
}

// 不同地址返回相同编号、时间的任务时，名字、Agent 权限和后台整理结果都不能串过去。
func TestPlanOrigin(t *testing.T) {
	const one, two = "https://one.example.com", "https://two.example.com"
	dir := t.TempDir()
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	when := time.Now().Unix()
	was := Plan{URL: one, Connection: one, Created: when, Agent: true, Dst: "/", Folder: "甲"}
	if err := n.NameTasks(one, []int64{8}, "旧任务", true); err != nil {
		t.Fatal(err)
	}
	if err := n.SetPlan(8, was); err != nil {
		t.Fatal(err)
	}
	n, err = OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !n.FromAgent(one, 8, when) || n.FromAgent(two, 8, when) || n.FromAgent(one, 8, when+1) || n.TaskName(two, 8) != "" {
		t.Fatal("来源或创建时间没有隔离")
	}
	if err := n.Renamed(two, Move{"/", "甲", "乙"}); err != nil {
		t.Fatal(err)
	}
	if n.Plans()["8"] != was {
		t.Fatal("错改了别处的计划")
	}
	next := Plan{URL: two, Connection: two, Created: when, Folder: "乙"}
	if err := n.SetPlan(8, next); err != nil {
		t.Fatal(err)
	}
	if err := n.UpdatePlan(8, was, Plan{Done: true}); err != nil || n.Plans()["8"] != next {
		t.Fatal("覆盖了新计划", err)
	}
	if err := n.DropPlan(8); err != nil {
		t.Fatal(err)
	}
	if err := n.UpdatePlan(8, next, Plan{Done: true}); err != nil || len(n.Plans()) != 0 {
		t.Fatal("复活了删除的计划", err)
	}
}
