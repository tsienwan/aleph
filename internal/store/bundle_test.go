package store

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"io"
	"strings"
	"testing"
	"time"
)

func TestHermesBindingBackup(t *testing.T) {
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
	h := Hermes{URL: "https://bot.example.com", Key: rand.Text()}
	b := HermesBinding{ID: NewID() + NewID(), Instance: NewID() + NewID(), Base: h.URL, Endpoint: "https://library.example.com/agent-resources"}
	if err := st.Update(func(s *State) { s.Hermes, s.HermesBinding = h, b }); err != nil {
		t.Fatal(err)
	}
	ref := NewID()
	if err := chats.Put(Chat{ID: "c_test", Messages: []Message{{Role: "assistant", Text: "想聊聊吗？", Proactive: true, ContactRef: ref}}}); err != nil {
		t.Fatal(err)
	}
	bundle, err := d.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := Unpack(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if p.config.Hermes != (Hermes{}) || p.config.HermesBinding != (HermesBinding{}) {
		t.Fatal("受管连接不应进入备份")
	}
	if m := p.chats.Chats[0].Messages[0]; !m.Proactive || m.ContactRef != "" {
		t.Fatal("备份应保留主动消息，但不携带本机的归属摘要")
	}
	if ch, _ := chats.Get("c_test"); ch.Messages[0].ContactRef != ref {
		t.Fatal("备份不能改动本机的归属摘要")
	}
	p.config.Hermes = Hermes{URL: "https://other.example.com", Key: rand.Text()}
	p.config.HermesBinding.ID = NewID() + NewID()
	if err := d.Restore(p); err != nil || st.Get().HermesBinding != b || st.Hermes() != h {
		t.Fatal("恢复不能覆盖本机绑定")
	}
	if st.SetHermes(Hermes{}) != nil || d.Restore(p) != nil || st.Hermes().URL != "" || st.Get().HermesBinding.ID != "" {
		t.Fatal("不能从备份导入绑定")
	}
}

// TestBundlePush：推送的私钥和收通知的设备不进备份；已经存下的备份里有，恢复时也不认。
func TestBundlePush(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "test-only-passphrase")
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
	st.Update(func(s *State) {
		s.Push = Push{Key: "vapid-key-1", Events: []string{"agent"}, Subs: []PushSub{{ID: "a", Endpoint: "https://web.push.apple.com/lost"}}}
	})
	plain, err := d.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// 换掉包里的 config.json，做出一份带着设备和私钥的旧备份
	z, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		t.Fatal(err)
	}
	var old bytes.Buffer
	w := zip.NewWriter(&old)
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		if f.Name == "config.json" {
			if strings.Contains(string(b), "vapid-key-1") || strings.Contains(string(b), "web.push.apple.com") {
				t.Fatal("备份里不该有推送的私钥和收通知的设备")
			}
			b = []byte(strings.Replace(string(b), `"subs":null`, `"subs":[{"id":"a","endpoint":"https://web.push.apple.com/lost"}]`, 1))
			if !strings.Contains(string(b), "web.push.apple.com") {
				t.Fatalf("没换成：%s", b)
			}
		}
		out, _ := w.Create(f.Name)
		out.Write(b)
	}
	w.Close()
	p, err := Unpack(old.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	st.Update(func(s *State) { s.Push = Push{Key: "vapid-key-2", Subs: []PushSub{{ID: "b"}}} })
	if err := d.Restore(p); err != nil {
		t.Fatal(err)
	}
	if got := st.Get().Push; got.Key != "vapid-key-2" || len(got.Subs) != 1 || got.Subs[0].ID != "b" || len(got.Events) != 1 {
		t.Fatalf("恢复不能动收通知的设备：%+v", got)
	}
}

// TestResetLogin：重置登录以后，以前登录过的设备进不来，也不再收到通知，让 Agent 找资源的密钥作废；别的设置不动。
func TestResetLogin(t *testing.T) {
	st, err := Open(t.TempDir(), "test-only-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	st.Update(func(s *State) {
		s.Lumibox.URL = "https://files.example.com"
		s.AgentRes = AgentRes{Hash: "bb", Dirs: []string{"/a"}}
		s.Auth = Auth{Password: "x", Sessions: []Session{{ID: "s", Hash: "aa", Expires: 1 << 40}}}
		s.Push = Push{Events: []string{"agent"}, Subs: []PushSub{{ID: "a", Session: "s"}}}
	})
	if err := st.ResetLogin(); err != nil {
		t.Fatal(err)
	}
	if s := st.Get(); s.Auth.Password != "" || len(s.Auth.Sessions) != 0 || len(s.Push.Subs) != 0 || len(s.Push.Events) != 1 || s.Lumibox.URL == "" || s.AgentRes.Hash != "" || len(s.AgentRes.Dirs) != 1 {
		t.Fatalf("重置得不对：%+v", s)
	}
}
