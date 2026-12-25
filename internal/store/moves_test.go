package store

import (
	"os"
	"path/filepath"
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
