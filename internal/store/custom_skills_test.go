package store

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCustomSkillsStorage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"version":35,"custom_skills":"untrusted","resource_epoch":"original"}`), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := st.Get(); s.Version != formatVersion || s.CustomSkills != "" || s.ResourceEpoch != "original" {
		t.Fatal("迁移应清除旧配置中的同名字段，保留已有设置")
	}
	marker := rand.Text()
	local := `{"version":1,"skills":[{"name":"` + marker + `"}]}`
	if err := st.Update(func(s *State) { s.CustomSkills = local }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(marker)) {
		t.Fatal("自定义技能没有加密落盘")
	}
	again, err := Open(dir, "")
	if err != nil || again.Get().CustomSkills != local {
		t.Fatal("重启后未读回自定义技能")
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
	if err != nil || p.config.CustomSkills != "" || again.Get().CustomSkills != local {
		t.Fatal("自定义技能必须留在本机，不进入备份")
	}
	p.config.CustomSkills = `{"version":1,"skills":[]}`
	if err := d.Restore(p); err != nil || again.Get().CustomSkills != local {
		t.Fatal("不能从备份覆盖本机自定义技能")
	}
}
