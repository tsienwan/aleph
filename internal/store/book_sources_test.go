package store

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMultiBookMigrationAndSecrets(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	first := testBookAccount()
	first.URL += "/custom/reader/"
	old := first
	old.User, old.Password = st.seal(old.User), st.seal(old.Password)
	raw, err := json.Marshal(map[string]any{
		"version": 39, "book_account": old,
		"book_sources": []any{map[string]any{"name": "旧文件中预置的连接", "revision": NewID(), "kind": "website"}},
		"book_site":    map[string]string{"cookie": rand.Text()},
		"book_imports": BookImports{Inboxes: map[string]BookInbox{"existing": {Dir: "/旧授权"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	st, err = Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	s := st.Get()
	b, ok := s.BookSource("")
	if len(s.BookSources) != 1 || !ok || b.ID == "" || b.Kind != "opds" || b.BookAccount != first || len(s.BookImports.Inboxes) > 0 {
		t.Fatal("没有安全迁移旧版连接")
	}
	source := BookSource{BookAccount: testBookAccount(), Name: "家庭书库", ID: NewID(), Kind: "opds"}
	cookie := BookSource{BookAccount: BookAccount{URL: "https://read.example.com", Password: rand.Text(), Revision: NewID()}, Name: "个人网站", ID: NewID(), Kind: "webform"}
	if err := st.Update(func(s *State) { s.BookSources = append(s.BookSources, source, cookie) }); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"book_account", "book_site", first.User, first.Password, source.User, source.Password, cookie.Password} {
		if bytes.Contains(disk, []byte(secret)) {
			t.Fatal("配置包含明文凭据或已移除的旧结构")
		}
	}
	copy := st.Get()
	copy.BookSources[0].Password = ""
	again, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Get().BookSources, again.Get().BookSources) || !slices.Equal(st.Get().BookSources, []BookSource{b, source, cookie}) {
		t.Fatal("克隆或重启改变了其他来源的凭据")
	}
	if err = st.Update(func(s *State) { s.BookImports.Inboxes = map[string]BookInbox{source.ID: {Dir: "/漫画"}} }); err != nil {
		t.Fatal(err)
	}
	if err = st.SetLumibox(Lumibox{URL: "https://drive.example.com", Token: rand.Text()}); err != nil {
		t.Fatal(err)
	}
	if len(st.Get().BookImports.Inboxes) > 0 {
		t.Fatal("换网盘后保留了原来的授权")
	}
}
