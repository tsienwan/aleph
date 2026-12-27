package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResourceFollowMigration(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.json")
	if err := os.WriteFile(file, []byte(`{"version":31,"favorites":[{"dir":"/影视","name":"旧收藏","connection":"other"}],"resource_follows":[{"title":"不应启用","auto":true}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st := s.Get()
	if len(st.ResourceFollows) != 0 || st.ResourceEpoch == "" || len(st.Favorites) != 1 || st.Favorites[0].Connection != "" || st.Favorites[0].Name != "旧收藏" {
		t.Fatal("迁移覆盖了原收藏或自动启用了订阅")
	}
	if err = s.Update(func(n *State) {
		n.ResourceFollows = []ResourceFollow{{ID: NewID(), Review: []int{1}, Done: []int{2}, Results: []FollowResult{{Title: "示例"}}}}
	}); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Get().ResourceEpoch != st.ResourceEpoch {
		t.Fatal("重启后不应改变订阅范围")
	}
	sub := s.Get().ResourceFollows[0]
	sub.Review[0] = 5
	sub.Done[0] = 6
	sub.Results[0].Title = ""
	again := s.Get().ResourceFollows[0]
	if again.Review[0] != 1 || again.Done[0] != 2 || again.Results[0].Title != "示例" {
		t.Fatal("订阅存在共享切片")
	}
	if err := s.ResetLogin(); err != nil || len(s.Get().ResourceFollows) > 0 {
		t.Fatal("重置登录后仍有自动任务")
	}
}
