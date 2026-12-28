package store

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestBookSiteMigration(t *testing.T) {
	for _, version := range []int{37, 38} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			dir := t.TempDir()
			st, err := Open(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			reader := testBookAccount()
			skills, credentials := rand.Text(), rand.Text()
			// 37 版可能夹带同名字段，38 版则已有加密的网站会话。
			site := map[string]string{"origin": "https://books.example.com", "cookie": rand.Text(), "revision": NewID()}
			if version == 38 {
				site["origin"], site["cookie"] = st.seal(site["origin"]), st.seal(site["cookie"])
			}
			saved := reader
			saved.User, saved.Password = st.seal(reader.User), st.seal(reader.Password)
			old, err := json.Marshal(map[string]any{
				"version": version, "book_site": site, "book_account": saved,
				"custom_skills": st.seal(skills), "custom_credentials": st.seal(credentials),
			})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, old, 0600); err != nil {
				t.Fatal(err)
			}
			// 首次升级应立即清理磁盘上的会话，重新启动时其余凭据仍可解密。
			for range 2 {
				again, err := Open(dir, "")
				if err != nil {
					t.Fatal(err)
				}
				s := again.Get()
				if s.Version != formatVersion || s.DefaultBookAccount() != reader || s.CustomSkills != skills || s.CustomCredentials != credentials {
					t.Fatal("迁移没有保留 OPDS 账号、自定义技能或凭据")
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, forbidden := range []string{"book_site", site["cookie"], site["revision"], reader.Password, skills, credentials} {
					if bytes.Contains(raw, []byte(forbidden)) {
						t.Fatal("升级后残留来源站会话或凭据明文")
					}
				}
			}
		})
	}
}

func TestBookSiteLegacyBackup(t *testing.T) {
	// 备份即使夹带已废弃的字段也不能恢复来源站会话。
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, content := range map[string]any{
		"manifest.json": manifest{Format: bundleFormat},
		"config.json":   map[string]any{"version": 38, "book_site": map[string]string{"cookie": rand.Text()}, "book_account": testBookAccount()},
		"chats.json":    map[string]int{"version": len(chatMigrations) + 1},
		"drafts.json":   map[string]int{"version": len(draftMigrations) + 1},
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(w).Encode(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := Unpack(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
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
	local := testBookAccount()
	if err := st.Update(func(s *State) { s.BookSources = testSources(local) }); err != nil {
		t.Fatal(err)
	}
	d := Data{Store: st, Chats: chats, Drafts: drafts}
	if err := d.Restore(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil || bytes.Contains(raw, []byte("book_site")) || st.Get().DefaultBookAccount() != local {
		t.Fatal("恢复旧备份后不应出现网站会话或替换本机 OPDS 账号")
	}
}
