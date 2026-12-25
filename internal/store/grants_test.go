package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGrantMigration(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	hash := NewID()
	put("config.json", map[string]any{"version": 25, "agent_res": map[string]any{"hash": hash, "dirs": []string{"/甲"}, "created": 1}})
	now := time.Now().Unix()
	put("news.json", map[string]any{"version": 6, "agent": map[string]int64{"42": now}, "origins": map[string]string{"42": "box"}})
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	grants := st.AgentRes().Active()
	if len(grants) != 1 || grants[0].ID != "legacy" || grants[0].Name != "原有授权" || grants[0].Mode != "auto" || grants[0].Hash != hash || grants[0].Limit != 10 || grants[0].Revision == "" {
		t.Fatal("迁移应保留原授权")
	}
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n.FromGrant("box", 42, now, "new") || !n.FromGrant("box", 42, now, "legacy") || n.Charges()["42"].At != now {
		t.Fatal("历史任务和用量只归原授权")
	}
	if err := st.Update(func(s *State) {
		s.AgentRes.PutGrant(ResourceGrant{ID: "new", Name: "新助手", Mode: "confirm", Dirs: []string{"/乙"}, Hash: NewID(), Revision: NewID(), Limit: 3})
	}); err != nil {
		t.Fatal(err)
	}
	copy := st.AgentRes()
	copy.Dirs[0] = "/丙"
	copy.Grants[0].Dirs[0] = "/丁"
	if a := st.AgentRes(); a.Dirs[0] != "/甲" || a.Grants[0].Dirs[0] != "/乙" {
		t.Fatal("授权快照不能共享可写切片")
	}
	if err := st.ResetLogin(); err != nil || len(st.AgentRes().Active()) != 0 {
		t.Fatal("重置登录必须一并清除全部资源授权")
	}
}

func TestGrantTargetMigration(t *testing.T) {
	dir := t.TempDir()
	g := ResourceGrant{ID: NewID(), Name: "旅行", Mode: "search", Limit: 3, Hash: NewID(), Revision: NewID()}
	// 未经目标校验的旧文件即使多写了字段，也不能让旧密钥得到绑定身份。
	g.Target = ResourceTarget{URL: "https://hostower.example.com", Host: "web-2", Instance: "first"}
	raw, err := json.Marshal(State{Version: 26, AgentRes: AgentRes{Grants: []ResourceGrant{g}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		list := s.AgentRes().Active()
		if len(list) != 1 || list[0].Target != (ResourceTarget{}) || list[0].ID != g.ID || list[0].Hash != g.Hash || list[0].Revision != g.Revision || list[0].Mode != g.Mode || list[0].Limit != g.Limit {
			t.Fatal("旧密钥和权限应保留，不能继承任何目标")
		}
	}
}

func TestGrantUnknownUsage(t *testing.T) {
	dir := t.TempDir()
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := Delivery{At: time.Now().Unix(), Key: NewID() + NewID(), Owner: TaskOwner{Grant: "room"}}
	if err := n.BeginDelivery(d); err != nil {
		t.Fatal(err)
	}
	if err := n.DismissDelivery(d.Key); err != nil {
		t.Fatal(err)
	}
	again, err := OpenNews(dir)
	if err != nil || len(again.Deliveries()) != 0 || len(again.Charges()) != 1 {
		t.Fatal("忽略后重启不能返还不确定的名额")
	}
}

func TestGrantRestore(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, NewID())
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
	d := Data{Store: st, Chats: chats, Drafts: drafts}
	if err := st.Update(func(s *State) {
		s.Indexer = Indexer{URL: "https://example.com", Key: NewID()}
		s.Lumibox = Lumibox{URL: "https://example.com", Token: NewID()}
		s.AgentRes = AgentRes{Mode: "auto", Hash: NewID(), Grants: []ResourceGrant{{ID: "a", Mode: "search", Hash: NewID()}, {ID: "b", Mode: "confirm", Hash: NewID()}}}
	}); err != nil {
		t.Fatal(err)
	}
	b, err := d.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := Unpack(b)
	if err != nil {
		t.Fatal(err)
	}
	p.config.Lumibox.Token = NewID()
	if err := d.Restore(p); err != nil {
		t.Fatal(err)
	}
	if a := st.AgentRes().Active(); len(a) != 1 || a[0].ID != "a" {
		t.Fatal("只更换网盘应保留仅搜索授权")
	}
	p.config.Indexer.Key = NewID()
	if err := d.Restore(p); err != nil {
		t.Fatal(err)
	}
	if len(st.AgentRes().Active()) != 0 {
		t.Fatal("更换索引必须清除全部授权")
	}
}
