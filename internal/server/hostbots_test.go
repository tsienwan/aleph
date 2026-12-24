package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

func testBot(profile, name, duty string) map[string]any {
	return map[string]any{"host": "web-2", "kind": "hermes", "profile": profile, "name": name, "duty": duty, "face": "drop.teal", "container": true, "online": true}
}

// 新建智能体：照原样交给 Hostower，批准的链接用保存的地址拼；旧一点的 Hostower 只给它的新建页。
func TestHostowerBots(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)
	if b := h.do("GET", "/api/v1/hostower/agents", "").Body.String(); strings.Contains(b, "new_bot") || strings.Contains(b, "lead_set") {
		t.Fatalf("没有容器版的 Hermes 时不该说能新建，旧版没说的也不替它说：%s", b)
	}
	f.mu.Lock()
	f.bots = []any{testBot("xhs-1a2b", "小红书编辑", "写小红书笔记")}
	f.mu.Unlock()
	b := h.do("GET", "/api/v1/hostower/agents", "").Body.String()
	if !strings.Contains(b, `"new_bots":true`) || !strings.Contains(b, `"lead_set":true`) || !strings.Contains(b, `"url":"`+f.URL+`/agents?view=bot\u0026id=web-2%2Fxhs-1a2b"`) || !strings.Contains(b, `"lead_url":"`+f.URL+`/agents?view=team\u0026lead=web-2%2Fhermes%2Fxhs-1a2b"`) {
		t.Fatalf("能新建时：%s", b)
	}

	rec := h.do("POST", "/api/v1/hostower/bots", `{"host":"web-2","name":" 旅行规划 ","duty":"安排路线","persona":"细心","face":"drop.teal","model":"m1"}`)
	if b := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(b, `"approve_url":"`+f.URL+`/requests/rq_9"`) ||
		!strings.Contains(b, `"tier_url":"`+f.URL+`/settings?tab=security"`) || strings.Contains(b, "elsewhere") || strings.Contains(b, "secret") {
		t.Fatalf("新建：%d %s", rec.Code, b)
	}
	if call, body := f.last(); call != "POST /chatlink/v1/bots" || body != `{"host":"web-2","name":"旅行规划","duty":"安排路线","persona":"细心","face":"drop.teal","model":"m1"}` {
		t.Fatalf("交给 Hostower 的不对：%s %s", call, body)
	}
	if b := h.do("GET", "/api/v1/hostower/bots/web-2/trip-1a2b", "").Body.String(); !strings.Contains(b, `"state":"ready"`) || strings.Contains(b, "tier_url") {
		t.Fatalf("进度：%s", b)
	}

	n := f.seen()
	for _, bad := range []string{`{"host":"web-2","name":" "}`, `{"host":"","name":"a"}`, `{"host":"web-2","name":"a","face":"../x"}`, `{"host":"web-2","name":"a","retry":"../x"}`,
		`{"host":"web-2","name":"` + strings.Repeat("长", maxBotName+1) + `"}`, `{"host":"web-2","name":"a","persona":"` + strings.Repeat("长", maxBotPersona+1) + `"}`} {
		if rec := h.do("POST", "/api/v1/hostower/bots", bad); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_bot") {
			t.Fatalf("%.60s：%d %s", bad, rec.Code, rec.Body)
		}
	}
	if rec := h.do("GET", "/api/v1/hostower/bots/web-2/default", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("default 不是智能体：%d", rec.Code)
	}
	if f.seen() != n {
		t.Fatal("不合规矩的不该去问 Hostower")
	}
	for status, want := range map[int]string{403: "Hostower 说的原因", 409: "Hostower 说的原因", 429: "bot_too_many", 404: "hostower_gone"} {
		f.mu.Lock()
		f.fail["/bots"] = status
		f.mu.Unlock()
		if rec := h.do("POST", "/api/v1/hostower/bots", `{"host":"web-2","name":"a"}`); rec.Code != status || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("Hostower 回 %d：%d %s", status, rec.Code, rec.Body)
		}
	}
}

// 在 Hostower 的会话里找内容、资料库、群聊里点名。
func TestHostowerFindLibrary(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)
	n := f.seen()
	if b := h.do("GET", "/api/v1/hostower/chats/search?q=%20", "").Body.String(); f.seen() != n || !strings.Contains(b, `"chats":[]`) {
		t.Fatalf("空的不该去问：%s", b)
	}
	if b := h.do("GET", "/api/v1/hostower/chats/search?q=%E7%A3%81%E7%9B%98", "").Body.String(); !strings.Contains(b, `"text":"磁盘用了一半"`) || !strings.Contains(b, `"open":[]`) {
		t.Fatalf("找内容：%s", b)
	}
	if b := h.do("GET", "/api/v1/hostower/library?key=web-1/claude&key=web-2/hermes/xhs-1a2b", "").Body.String(); !strings.Contains(b, "/out/a.png") {
		t.Fatalf("资料库：%s", b)
	}
	if call, _ := f.last(); call != "GET /chatlink/v1/library?key=web-1%2Fclaude&key=web-2%2Fhermes%2Fxhs-1a2b" {
		t.Fatalf("资料库：%s", call)
	}
	n = f.seen()
	for _, q := range []string{"", "?key=", "?key=a", "?key=a/b/c/d", "?key=web-1/hermes/default"} {
		if rec := h.do("GET", "/api/v1/hostower/library"+q, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s：%d", q, rec.Code)
		}
	}
	if f.seen() != n {
		t.Fatal("不合规矩的不该去问 Hostower")
	}
	h.do("POST", "/api/v1/hostower/chats", `{"chat":"ch-1","text":"你好","to":[{"host":"web-1","kind":"claude"}]}`)
	if _, body := f.last(); !strings.Contains(body, `"to":["web-1/claude"]`) {
		t.Fatalf("点名：%s", body)
	}
}

// 队友名单：只有直接连着的那个 Hermes 里的，不含自己；没读到过、没合并时没有。
func TestTeamNote(t *testing.T) {
	f := newChatlink(t)
	f.bots = []any{testBot("xhs-1a2b", "小红书编辑", "写小红书笔记\n和标题"), testBot("trip-1a2b", "旅行规划", "")}
	h := newHarness(t)
	h.link(f)
	o := newHO(Options{Store: h.st})
	if err := h.st.SetHermes(store.AgentConn{URL: "http://hermes.example.com", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if s := o.teamNote(nil, "c_1"); s != "" {
		t.Fatalf("还没读到过：%q", s)
	}
	c, _ := o.client()
	list, _, err := c.ChatAgents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	o.team.set(f.URL, list)
	if s := o.teamNote(nil, "c_1"); s != "" {
		t.Fatalf("没合并时不知道是不是同一个：%q", s)
	}
	h.st.SetAgentHost("hermes", "web-2")
	s := o.teamNote(nil, "c_1")
	for _, want := range []string{"「小红书编辑」（编号 xhs-1a2b）：写小红书笔记 和标题\n", "「旅行规划」（编号 trip-1a2b）\n", "-c aleph-c_1-hermes ", "来自队友："} {
		if !strings.Contains(s, want) {
			t.Fatalf("名单里没有 %q：%s", want, s)
		}
	}
	s = o.teamNote(&store.Bot{Profile: "xhs-1a2b", Name: "小红书编辑"}, "c_1")
	if strings.Contains(s, "编号 xhs-1a2b") || !strings.Contains(s, "旅行规划") || !strings.Contains(s, "-c aleph-c_1-xhs-1a2b ") || !strings.Contains(s, "来自队友「小红书编辑」：") {
		t.Fatalf("智能体的名单不对：%s", s)
	}
	list[slices.IndexFunc(list, func(a hostower.ChatAgent) bool { return a.Profile == "xhs-1a2b" })].Lead = true
	o.team.set(f.URL, list)
	for _, me := range []*store.Bot{nil, {Profile: "life-1a2b"}} {
		if s := o.teamNote(me, "c_1"); strings.Contains(s, "xhs-1a2b") || !strings.Contains(s, "trip-1a2b") {
			t.Fatalf("主 Agent 不该在别人的名单里：%s", s)
		}
	}
	if s := o.teamNote(&store.Bot{Profile: "xhs-1a2b"}, "c_1"); !strings.Contains(s, "trip-1a2b") {
		t.Fatalf("主 Agent 自己也有队友：%s", s)
	}
	o.reset()
	if s := o.teamNote(nil, "c_1"); s != "" {
		t.Fatalf("换了连接还留着：%q", s)
	}
}

// 主 Agent 的那一段：只给 Hostower 指定的那个；没有队友时也有。没合并、换了连接时没有。
func TestLeadNote(t *testing.T) {
	h := newHarness(t)
	f := newChatlink(t)
	h.link(f)
	o := newHO(Options{Store: h.st})
	if err := h.st.SetHermes(store.AgentConn{URL: "http://hermes.example.com", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	h.st.SetAgentHost("hermes", "web-2")
	boss := &store.Bot{Profile: "boss-1a2b", Name: "总管"}
	for _, c := range []struct {
		name       string
		lead       hostower.ChatAgent
		self, bots bool
	}{
		{"没指定", hostower.ChatAgent{}, false, false},
		{"是里面的智能体", hostower.ChatAgent{Host: "web-2", Kind: "hermes", Profile: "boss-1a2b", Lead: true}, false, true},
		{"是 Hermes 本身", hostower.ChatAgent{Host: "web-2", Kind: "hermes", Lead: true}, true, false},
		{"在别的主机上", hostower.ChatAgent{Host: "web-1", Kind: "hermes", Lead: true}, false, false},
		{"是别的助手", hostower.ChatAgent{Host: "web-2", Kind: "claude", Lead: true}, false, false},
	} {
		o.team.set(f.URL, []hostower.ChatAgent{{Host: "web-1", Kind: "codex"}, c.lead})
		if self, bots := o.leadNote(nil) != "", o.leadNote(boss) != ""; self != c.self || bots != c.bots || o.leadNote(&store.Bot{Profile: "trip-1a2b"}) != "" {
			t.Fatalf("主 Agent %s：Hermes 本身 %v，那个智能体 %v", c.name, self, bots)
		}
	}
	o.team.set(f.URL, []hostower.ChatAgent{{Host: "web-2", Kind: "hermes", Profile: "boss-1a2b", Lead: true}})
	if s := o.guide(boss, "c_1"); !strings.Contains(s, "dispatch_task") {
		t.Fatalf("没有队友时也要有：%q", s)
	}
	h.st.SetAgentHost("hermes", "")
	if s := o.guide(boss, "c_1"); s != "" {
		t.Fatalf("没合并时不知道是不是同一个：%q", s)
	}
	h.st.SetAgentHost("hermes", "web-2")
	o.reset()
	if s := o.guide(boss, "c_1"); s != "" {
		t.Fatalf("换了连接还留着：%q", s)
	}
}
