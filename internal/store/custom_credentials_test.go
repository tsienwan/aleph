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

func TestCustomCredentialsStorage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"version":36,"custom_credentials":"untrusted","resource_epoch":"original"}`), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := st.Get(); s.Version != formatVersion || s.CustomCredentials != "" || s.ResourceEpoch != "original" {
		t.Fatal("迁移未移除未验证的凭据字段或改变了其他设置")
	}
	row := map[string]string{"id": "cred_" + NewID(), "name": rand.Text(), "kind": "password", "origin": "https://catalog.example.com", "revision": NewID(), "user": rand.Text(), "secret": rand.Text()}
	raw, err := json.Marshal(map[string]any{"version": 1, "credentials": []map[string]string{row}})
	if err != nil {
		t.Fatal(err)
	}
	const skills = `{"version":1,"skills":[]}`
	if err := st.Update(func(s *State) { s.CustomCredentials = string(raw); s.CustomSkills = skills }); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"id", "name", "origin", "user", "secret", "revision"} {
		if bytes.Contains(saved, []byte(row[field])) {
			t.Fatal("凭据未整份加密", field)
		}
	}
	again, err := Open(dir, "")
	if err != nil || again.Get().CustomCredentials != string(raw) || again.Get().CustomSkills != skills {
		t.Fatal("重启没有还原凭据或旧技能")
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
	bundle, err := d.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := Unpack(bundle)
	if err != nil || p.config.CustomCredentials != "" || p.config.CustomSkills != "" || again.Get().CustomCredentials != string(raw) {
		t.Fatal("凭据或技能进入备份，或打包时影响了原配置")
	}
	p.config.CustomCredentials = rand.Text()
	if err := d.Restore(p); err != nil || again.Get().CustomCredentials != string(raw) || again.Get().CustomSkills != skills {
		t.Fatal("恢复覆盖了本机凭据或技能")
	}
	if err := again.Update(func(s *State) { s.CustomCredentials = "" }); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore(p); err != nil || again.Get().CustomCredentials != "" {
		t.Fatal("恢复重新导入了已清除的凭据")
	}
}
