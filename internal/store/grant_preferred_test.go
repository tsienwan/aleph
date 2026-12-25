package store

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func preferredFixture() AgentRes {
	return AgentRes{
		PrimaryID: "legacy", Mode: "auto", Hash: NewID(), Revision: NewID(), Limit: 3,
		Dirs: []string{"/收藏/电影", "/收藏集"}, Preferred: map[string]string{"movie": "/收藏/电影", "series": "/收藏集"},
		Grants: []ResourceGrant{
			{ID: NewID(), Mode: "confirm", Hash: NewID(), Revision: NewID(), Limit: 2,
				Target: ResourceTarget{URL: "https://panel.example.com", Host: "web-1", Instance: "hermes"},
				Dirs:   []string{"/收藏", "/收藏/漫画"}, Preferred: map[string]string{"anime": "/收藏", "comic": "/收藏/漫画"}},
			{ID: NewID(), Mode: "search", Hash: NewID(), Revision: NewID(), Limit: 1},
		},
	}
}

func TestPreferredMigration(t *testing.T) {
	dir := t.TempDir()
	old := preferredFixture()
	// 即使旧格式里有未经验证的同名字段，也不能替用户选好目录。
	b, err := json.Marshal(State{Version: 27, AgentRes: old})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	old.Preferred, old.Grants[0].Preferred = nil, nil
	for range 2 {
		s, err := Open(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		if s.Get().Version != formatVersion || !reflect.DeepEqual(s.AgentRes(), old) {
			t.Fatal("迁移应保留目录、授权、配对目标和版本，不指定默认偏好")
		}
	}
}

func TestPreferredMoveAndClone(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(st *State) { st.AgentRes = preferredFixture() }); err != nil {
		t.Fatal(err)
	}
	for _, a := range []AgentRes{s.AgentRes(), s.Get().AgentRes} {
		list := a.Active()
		list[0].Preferred["movie"], list[1].Preferred["anime"] = "/别处", "/别处"
		if a.Preferred["movie"] != "/收藏/电影" || a.Grants[0].Preferred["anime"] != "/收藏" {
			t.Fatal("活动授权不能共享可写的偏好")
		}
		a.Preferred["movie"], a.Grants[0].Preferred["comic"] = "/别处", "/别处"
	}
	if err := s.Renamed(Move{Dir: "/", Old: "收藏", New: "书架"}, Move{Dir: "/书架", Old: "漫画", New: "连载"}); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	a := s.AgentRes()
	if !maps.Equal(a.Preferred, map[string]string{"movie": "/书架/电影", "series": "/收藏集"}) ||
		!maps.Equal(a.Grants[0].Preferred, map[string]string{"anime": "/书架", "comic": "/书架/连载"}) {
		t.Fatal("父目录与子目录改名都应同步更新，两份授权互不影响")
	}
	if err := s.ResetLogin(); err != nil || len(s.AgentRes().Preferred) != 0 || len(s.AgentRes().Active()) != 0 {
		t.Fatal("重置登录后不能保留分类偏好")
	}
}

func TestPreferredRestore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, NewID())
	if err != nil {
		t.Fatal(err)
	}
	chats, err := OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	drafts, err := OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := Data{Store: s, Chats: chats, Drafts: drafts}
	if err := s.Update(func(st *State) {
		st.Indexer = Indexer{URL: "https://index.example.com", Key: NewID()}
		st.Lumibox = Lumibox{URL: "https://box.example.com", Token: NewID(), Connection: NewID()}
		st.AgentRes = preferredFixture()
	}); err != nil {
		t.Fatal(err)
	}
	original := s.AgentRes()
	b, err := d.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := Unpack(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.config.AgentRes.Active()) != 0 || len(p.config.AgentRes.Preferred) != 0 {
		t.Fatal("授权和偏好不应写入备份")
	}
	p.config.AgentRes = preferredFixture()
	p.config.AgentRes.Preferred["movie"] = "/收藏集"
	if err := d.Restore(p); err != nil || !reflect.DeepEqual(s.AgentRes(), original) {
		t.Fatal("同连接恢复应保留本地偏好，不接收备份的授权或偏好")
	}
	p.config.Lumibox.Token = NewID()
	if err := d.Restore(p); err != nil {
		t.Fatal(err)
	}
	a := s.AgentRes()
	if len(a.Preferred) != 0 || len(a.Grants) != 1 || a.Grants[0].Mode != "search" || len(a.Grants[0].Preferred) != 0 {
		t.Fatal("更换网盘后只保留只读授权，不保留偏好")
	}
}
