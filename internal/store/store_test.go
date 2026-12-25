package store

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHermesBindingMigration(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	h := Hermes{URL: "https://bot.example.com", Key: rand.Text(), Host: "web-1"}
	if err := st.SetHermes(h); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	raw, err := os.ReadFile(path)
	var old map[string]any
	if err != nil || json.Unmarshal(raw, &old) != nil {
		t.Fatal("读取测试配置失败")
	}
	old["version"] = 29
	old["hermes_binding"] = map[string]string{"id": NewID() + NewID()}
	raw, err = json.Marshal(old)
	if err != nil || os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("写入旧版本失败")
	}
	st, err = Open(dir, "")
	if err != nil || st.Hermes() != h || st.Get().HermesBinding.ID != "" {
		t.Fatal("旧版手动配置不能自动接管")
	}
}

func TestLumiboxConnectionMigration(t *testing.T) {
	dir := t.TempDir()
	old := `{"version":24,"lumibox":{"url":"https://files.example.com"},"progress":[{"kind":"video","name":"雾港来信"}]}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	first := st.Lumibox()
	if first.Connection == "" || st.Get().Progress[0].Name != "雾港来信" {
		t.Fatal("旧连接要有编号，保留旧进度")
	}
	first.Libraries.Video = []string{"/影视"}
	if err = st.SetLumibox(first); err != nil {
		t.Fatal(err)
	}
	st, err = Open(dir, "")
	if err != nil || st.Lumibox().Connection != first.Connection {
		t.Fatal("只换媒体目录或重启不能换连接编号")
	}
	other := first
	other.Token = rand.Text()
	for _, next := range []Lumibox{other, first, {}, first} {
		was := st.Lumibox()
		if err = st.SetLumibox(next); err != nil {
			t.Fatal(err)
		}
		if id := st.Lumibox().Connection; id == first.Connection || id == was.Connection || (id == "") != (next.URL == "") {
			t.Fatal("换令牌或断开重连不能复用旧编号")
		}
	}
}

func TestNewsConnectionMigration(t *testing.T) {
	dir := t.TempDir()
	old := `{"version":5,"origins":{"1":"https://files.example.com"},"names":{"1":"旧任务"},
	"plans":{"1":{"url":"https://files.example.com","folder":"旧计划"}},
	"renames":[{"id":"1","url":"https://files.example.com","state":"running"},{"id":"2","state":"done","ended":42}]}`
	if err := os.WriteFile(filepath.Join(dir, "news.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if jobs := n.Renames(); len(jobs) != 2 || jobs[0].Error != "rename_changed" || jobs[0].Ended == 0 || jobs[1].State != "done" {
		t.Fatalf("只停止无法核对的未完成改名：%+v", jobs)
	}
	if p := n.Plans()["1"]; p.Connection != "" || p.Folder != "旧计划" || n.TaskName("https://files.example.com", 1) != "" {
		t.Fatal("旧计划应该留档，不能根据网址归给当前连接")
	}
}

// TestRoundTrip 存一次再重新打开：令牌加密落盘、读回来是原文，写盘不留下临时文件。
func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	const token = "test-only-token-value"
	st, err := Open(dir, "test-only-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLumibox(Lumibox{URL: "https://files.example.com", Token: token}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if strings.Contains(string(raw), token) {
		t.Fatal("令牌不该明文落盘")
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json.tmp")); !os.IsNotExist(err) {
		t.Fatal("写完之后不该留下临时文件")
	}

	again, err := Open(dir, "test-only-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Lumibox(); got.Token != token || got.URL != "https://files.example.com" {
		t.Fatalf("读回来的设置不对：%+v", got)
	}
	if _, err := Open(dir, "another-passphrase"); err == nil {
		t.Fatal("口令不对时应该打不开")
	}
}

// TestMigrateSessions 版本 8 的设置里的会话迁移后有了对外编号，原来的会话照样有效。
func TestMigrateSessions(t *testing.T) {
	dir := t.TempDir()
	old := `{"version":8,"lumibox":{},"hostower":{},"hermes":{},"openclaw":{},"progress":[],"favorites":[],"meta":{},
		"auth":{"sessions":[{"hash":"aa","expires":4102444800},{"hash":"bb","expires":4102444800}]}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir, "test-only-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	s := st.Get()
	if s.Version != formatVersion || len(s.Auth.Sessions) != 2 {
		t.Fatalf("迁移后不对：%+v", s)
	}
	a, b := s.Auth.Sessions[0], s.Auth.Sessions[1]
	if len(a.ID) != 16 || len(b.ID) != 16 || a.ID == b.ID {
		t.Fatalf("会话的编号不对：%q %q", a.ID, b.ID)
	}
	if _, ok := st.CheckSession("aa", 0); !ok {
		t.Fatal("迁移后原来的会话应该还有效")
	}
}

// TestChatsKeepRecent 会话超过上限时丢掉最旧的，重新打开后还在。
func TestChatsKeepRecent(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range MaxChats + 3 {
		if err := c.Put(Chat{ID: string(rune('a'+i%26)) + strings.Repeat("x", i)}); err != nil {
			t.Fatal(err)
		}
	}
	again, err := OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(again.List()); n != MaxChats {
		t.Fatalf("应该只留 %d 个会话，得到 %d", MaxChats, n)
	}
	if err := again.Delete("not-there"); err != ErrNoChat {
		t.Fatalf("删不存在的会话应该报 ErrNoChat，得到 %v", err)
	}
}

// 15 → 16：已有的通知设置加上后来新添的几类，推送以外的东西不动。
func TestMigratePushEvents(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version":15,"push":{"events":["agent"]},"progress":[{"kind":"video","dir":"/v","name":"a"}]}`), 0o600)
	s, err := Open(dir, "x")
	if err != nil {
		t.Fatal(err)
	}
	st := s.Get()
	if len(st.Push.Events) != 5 || st.Push.Events[1] != "update" || len(st.Progress) != 1 {
		t.Fatalf("迁移不对：%+v", st)
	}
	st.Indexer.Key, st.Sunny.Eye.Key = "plain-a", "plain-b"
	if err := s.Update(func(x *State) { *x = st }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.json")); strings.Contains(string(b), "plain-") {
		t.Fatal("密钥没有加密")
	}
	if s, err = Open(dir, "x"); err != nil || s.Get().Indexer.Key != "plain-a" || s.Get().Sunny.Eye.Key != "plain-b" {
		t.Fatalf("重新打开读不回密钥：%v", err)
	}
}

// 以前派任务用的 MCP 令牌：升级以后从设置文件里删掉，别的不动。
func TestMigrateDropMCPToken(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	os.WriteFile(p, []byte(`{"version":22,"hosts":true,"hostower":{"url":"https://hostower.example.com","metrics_token":"","mcp_token":"v1:old","chat_token":""}}`), 0o600)
	s, err := Open(dir, "x")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "mcp_token") || s.Hostower().URL != "https://hostower.example.com" || !s.Get().Hosts {
		t.Fatalf("升级后不对：%s", b)
	}
}

// 会话令牌：以前连着 Hostower 的升级以后是没填，填上以后加密落盘。
func TestMigrateChatToken(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version":21,"hosts":true,"hostower":{"url":"https://hostower.example.com","metrics_token":"","mcp_token":""}}`), 0o600)
	s, err := Open(dir, "x")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Hostower()
	if h.URL != "https://hostower.example.com" || h.ChatToken != "" {
		t.Fatalf("升级后不对：%+v", h)
	}
	h.ChatToken = "htc_plain"
	if err := s.SetHostower(h); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.json")); strings.Contains(string(b), "htc_plain") {
		t.Fatal("会话令牌没有加密")
	}
	if s, err = Open(dir, "x"); err != nil || s.Hostower().ChatToken != "htc_plain" {
		t.Fatalf("重新打开读不回会话令牌：%v", err)
	}
}

// 主机的开关：已经连着 Hostower 的升级以后照样看得到，没连的收起来。
func TestMigrateHosts(t *testing.T) {
	for conf, want := range map[string]bool{`{}`: false, `{"url":"https://hostower.example.com"}`: true} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version":20,"hostower":`+conf+`}`), 0o600)
		s, err := Open(dir, "x")
		if err != nil {
			t.Fatal(err)
		}
		if s.Get().Hosts != want {
			t.Errorf("%s：应该是 %v", conf, want)
		}
	}
}

// 让 Agent 找资源：升级以后默认关着、还没选过目录；以前的更新记录照样在，没有哪个下载算是 Agent 交的，之后交的重新打开还认得。
func TestMigrateAgentResources(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version":23,"indexer":{"url":"https://prowlarr.example.com","key":"","kind":"prowlarr"}}`), 0o600)
	os.WriteFile(filepath.Join(dir, "news.json"), []byte(`{"version":1,"known":{},"updates":[],"downloads_seen":5,"names":{"7":"片子"}}`), 0o600)
	s, err := Open(dir, "x")
	if err != nil {
		t.Fatal(err)
	}
	if v := s.AgentRes(); v.Hash != "" || v.Dirs != nil || s.Get().Indexer.URL == "" {
		t.Fatalf("升级后不对：%+v", v)
	}
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if n.TaskName("", 7) != "片子" || n.DownloadsSeen() != 5 || n.FromAgent("", 7, now) {
		t.Fatal("以前的记录不对")
	}
	ids := []int64{}
	for id := range int64(newsNames + 5) {
		ids = append(ids, id)
	}
	if err := n.NameTasks("", ids, "它交的", true); err != nil {
		t.Fatal(err)
	}
	n.NameTasks("", []int64{50}, "你交的", false) // 编号重用了
	if n, err = OpenNews(dir); err != nil {
		t.Fatal(err)
	}
	if n.FromAgent("", 4, now) || !n.FromAgent("", newsNames+4, now) || n.FromAgent("", 50, now) || n.FromAgent("", 60, now-3600) || len(n.AgentTasks()) != newsNames-1 {
		t.Fatalf("只留最新的，编号重用了不算：%d", len(n.AgentTasks()))
	}
}

// Lumibox 清空了任务（或者换了一个）以后编号从头来：Agent 新交的照样记得住，挤掉的是最早交的。
func TestAgentTasksRestart(t *testing.T) {
	dir := t.TempDir()
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id := range int64(newsNames) {
		n.NameTasks("", []int64{1000 + id}, "以前交的", true)
	}
	n.mu.Lock()
	for id := range int64(newsNames) {
		n.s.Agent[strconv.FormatInt(1000+id, 10)] = time.Now().Unix() - 5000 + id
	}
	n.mu.Unlock()
	if err := n.NameTasks("", []int64{1}, "刚交的", true); err != nil {
		t.Fatal(err)
	}
	if n, err = OpenNews(dir); err != nil {
		t.Fatal(err)
	}
	tasks := n.AgentTasks()
	if _, old := tasks["1000"]; !n.FromAgent("", 1, time.Now().Unix()) || old || len(tasks) != newsNames {
		t.Fatalf("刚交的要记得住，挤掉最早的：%d 个，最早的还在：%v", len(tasks), old)
	}
}
