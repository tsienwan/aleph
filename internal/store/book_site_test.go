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

func TestBookSiteMigration(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	reader := testBookAccount()
	if err := st.Update(func(s *State) { s.BookAccount = reader }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟仍有已加密 OPDS 凭据的旧文件。伪造的新字段必须在解密前清除。
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	config["version"] = 37
	config["book_site"] = BookSite{Origin: "https://z-library.example", Cookie: rand.Text(), Revision: NewID()}
	raw, err = json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := again.Get(); s.Version != formatVersion || s.BookSite != (BookSite{}) || s.BookAccount != reader {
		t.Fatal("升级应清除旧文件的来源站字段并保留原有 OPDS 账号")
	}
}

func TestBookSiteStorage(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	want := BookSite{Origin: "https://z-library.example", Cookie: rand.Text(), Revision: NewID()}
	if err := st.Update(func(s *State) { s.BookSite = want }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(want.Origin)) || bytes.Contains(raw, []byte(want.Cookie)) {
		t.Fatal("来源站或 Cookie 明文落盘")
	}
	again, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if again.Get().BookSite != want || st.Get().BookSite != want {
		t.Fatal("保存或重开改变了来源站会话")
	}
	chats, err := OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	drafts, err := OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := Data{Store: again, Chats: chats, Drafts: drafts}
	b, err := d.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := Unpack(b)
	if err != nil {
		t.Fatal(err)
	}
	if p.config.BookSite != (BookSite{}) || again.Get().BookSite != want {
		t.Fatal("备份不应带走或修改本机来源站会话")
	}
	p.config.BookSite = BookSite{Origin: "https://z-lib.example", Cookie: rand.Text(), Revision: NewID()}
	if err := d.Restore(p); err != nil || again.Get().BookSite != want {
		t.Fatal("恢复不能替换现有来源站会话")
	}
	removed := BookSite{Revision: NewID()}
	if err := again.Update(func(s *State) { s.BookSite = removed }); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore(p); err != nil || again.Get().BookSite != removed {
		t.Fatal("恢复不能重新启用已断开的来源站会话")
	}
}
