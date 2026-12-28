package store

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testBookAccount() BookAccount {
	return BookAccount{URL: "https://books.example.com", User: rand.Text(), Password: rand.Text(), Revision: NewID()}
}

func testSources(a BookAccount) []BookSource {
	return []BookSource{{BookAccount: a, ID: NewID(), Kind: "opds", Name: "OPDS"}}
}

func TestBookAccountMigration(t *testing.T) {
	dir := t.TempDir()
	// 即便旧配置已带有同名字段，也不能把它当作所有者设置的账号。
	raw, err := json.Marshal(map[string]any{"version": 34, "book_account": testBookAccount(), "resource_epoch": "epoch"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := st.Get(); s.Version != formatVersion || s.DefaultBookAccount() != (BookAccount{}) || s.ResourceEpoch != "epoch" {
		t.Fatal("旧配置应保持图书账号未连接，保留原有的资源连接编号")
	}
}

func TestBookAccountRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	want := testBookAccount()
	if err := st.Update(func(s *State) { s.BookSources = testSources(want) }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(want.User)) || bytes.Contains(raw, []byte(want.Password)) {
		t.Fatal("图书账号或密码明文落盘")
	}
	again, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Get().DefaultBookAccount() != want || again.Get().DefaultBookAccount() != want {
		t.Fatal("图书连接写入后或重开时发生变化")
	}
	if len(again.AgentRes().Active()) != 0 {
		t.Fatal("连接图书账号不能给助手授权")
	}
}

func TestBookAccountBackup(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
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
	local := testBookAccount()
	if err := st.Update(func(s *State) { s.BookSources = testSources(local) }); err != nil {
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
	if len(p.config.BookSources) != 0 || len(p.config.BookImports.Inboxes) != 0 || st.Get().DefaultBookAccount() != local {
		t.Fatal("备份不能携带图书连接或修改本机账号")
	}
	p.config.BookSources = testSources(testBookAccount())
	p.config.BookSources[0].URL = "https://other.example.com"
	if err := d.Restore(p); err != nil || st.Get().DefaultBookAccount() != local {
		t.Fatal("恢复不能替换本机图书连接")
	}
	if err := st.Update(func(s *State) { s.BookSources = nil }); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore(p); err != nil || st.Get().DefaultBookAccount() != (BookAccount{}) {
		t.Fatal("恢复不能重新启用已断开的图书连接")
	}
}
