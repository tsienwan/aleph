package store

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResourceFollowSaveMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"version":33,"resource_epoch":"epoch","resource_follows":[
		{"id":"one","title":"星川漫游","kind":"series","season":1,"year":2021,"auto":true,
		 "save_title":"未确认","save_year":2002,"folder_style":"title","folder":"/影视","library":"library",
		 "grant":"grant","scope":"scope","rev":"revision","paused":true,"checked":50,"next":80,"status":"uncertain",
		 "done":[1,2],"review":[3],"seen":["ignored"],"results":[{"id":"hit","title":"星川漫游 S01E04","new_at":48}]},
		{"id":"two","kind":"movie","title":"雾港来信","year":2010,"paused":false}
	]}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		t.Helper()
		s, err := Open(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	st := s.Get()
	if st.Version != formatVersion || st.ResourceEpoch != "epoch" || len(st.ResourceFollows) != 2 || st.ResourceFollows[1].Paused {
		t.Fatal("迁移改变了原有的订阅或授权范围")
	}
	want := ResourceFollow{
		FollowRule: FollowRule{Title: "星川漫游", Kind: "series", Season: 1, Year: 2021, Auto: true, Folder: "/影视", Grant: "grant"},
		ID:         "one", Library: "library", Scope: "scope", Rev: "revision", Paused: true, Checked: 50, Next: 80, Status: "uncertain",
		Done: []int{1, 2}, Review: []int{3}, Seen: []string{"ignored"}, Results: []FollowResult{{ID: "hit", Title: "星川漫游 S01E04", NewAt: 48}},
	}
	if !reflect.DeepEqual(st.ResourceFollows[0], want) {
		t.Fatalf("旧订阅应保留历史并继续自动识别：%+v", st.ResourceFollows[0])
	}
	for _, f := range st.ResourceFollows {
		if title, year := f.SaveWork(); title != f.Title || year != f.Year {
			t.Fatal("旧订阅不应自动指定保存片名")
		}
	}
	if err := s.Update(func(st *State) {
		f := &st.ResourceFollows[1]
		f.SaveTitle, f.FolderStyle = "港湾", "title"
	}); err != nil {
		t.Fatal(err)
	}
	f := open().Get().ResourceFollows[1]
	if title, year := f.SaveWork(); title != "港湾" || year != 0 || f.Year != 2010 || f.FolderStyle != "title" {
		t.Fatalf("重启后明确留空的年份不能拿搜索年份补回：%+v", f)
	}
}
