package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func (e *agentEnv) bindCardTarget(t *testing.T, target store.ResourceTarget) {
	t.Helper()
	e.bindCardMode(t, target, "confirm")
}

func (e *agentEnv) bindCardMode(t *testing.T, target store.ResourceTarget, mode string) {
	t.Helper()
	id, key := e.issue("检索员", mode, 10)
	e.key = key
	if err := e.st.Update(func(st *store.State) {
		for i := range st.AgentRes.Grants {
			g := &st.AgentRes.Grants[i]
			if g.ID == id {
				g.Target = target
				g.Dirs = []string{"/示例/镜像", "/示例/资料"}
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
}
func (e *agentEnv) chatCards(t *testing.T, id string) []downloadCard {
	t.Helper()
	w := e.do("GET", "/api/v1/resources/chats/"+id, "")
	var out struct{ Items []downloadCard }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Items == nil || strings.Contains(w.Body.String(), e.key) || strings.Contains(w.Body.String(), "scope") {
		t.Fatalf("读取会话卡片失败 %d", w.Code)
	}
	return out.Items
}

// 两个真实的 HTTP 会话同时请同一个助手检索同名文件。给模型的本轮说明经 MCP 传回，绝不从回复文字生成确认卡。
func TestDirectDownloadRoutes(t *testing.T) {
	for _, mode := range []string{"confirm", "auto"} {
		t.Run(mode, func(t *testing.T) { directDownloadRoutes(t, mode) })
	}
}

func directDownloadRoutes(t *testing.T, mode string) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.items[0]["title"] = "example-desktop.iso"
	codes := make(chan string, 2)
	done := make(chan struct{})
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/v1/runs"):
			var msg struct {
				Instructions string
				Input        json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
				t.Error(err)
			}
			m := regexp.MustCompile(`reply_to="([0-9a-f]{32})"`).FindStringSubmatch(msg.Instructions)
			if len(m) != 2 || !strings.Contains(msg.Instructions, "aleph-resources") || strings.Contains(string(msg.Input), "reply_to") {
				t.Error("临时位置码应该只出现在本轮说明里")
				w.WriteHeader(400)
				return
			}
			if !strings.Contains(msg.Instructions, resourceTableHint) || !strings.Contains(msg.Instructions, resourceRefTableHint) ||
				strings.Contains(string(msg.Input), resourceTableHint) || strings.Contains(string(msg.Input), resourceRefTableHint) {
				t.Error("汇总队友搜索结果的排版说明只应出现在本轮说明中")
			}
			codes <- m[1]
			w.WriteHeader(202)
			fmt.Fprintf(w, `{"run_id":"run-%s","status":"started"}`, store.NewID())
		case strings.HasSuffix(r.URL.Path, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			select {
			case <-done:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, "data: {\"event\":\"message.delta\",\"delta\":\"等待确认\"}\n\ndata: {\"event\":\"run.completed\"}\n\n")
		default:
			w.WriteHeader(404)
		}
	}))
	defer gate.Close()
	defer func() {
		select {
		case <-done:
		default:
			close(done)
		}
	}()
	instance := store.NewID() + store.NewID()
	target := store.ResourceTarget{Kind: pluginLink, URL: gate.URL, Host: directLink, Endpoint: "https://media.example.com/agent-resources", Instance: instance, Identity: store.NewID() + store.NewID(), Profile: "search"}
	if err := e.st.Update(func(st *store.State) {
		st.Hermes = store.Hermes{URL: gate.URL, Key: store.NewID()}
		st.HermesBinding = store.HermesBinding{Base: gate.URL, Endpoint: target.Endpoint, ID: store.NewID() + store.NewID(), Instance: instance}
	}); err != nil {
		t.Fatal(err)
	}
	e.bindCardMode(t, target, mode)
	type sent struct{ Chat, Run string }
	send := func(body string) (sent, string) {
		w := e.do("POST", "/api/v1/chats/send", body)
		var v sent
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Run == "" {
			t.Fatalf("发送聊天失败：%d %s", w.Code, w.Body)
		}
		return v, <-codes
	}
	a, ca := send(`{"text":"帮忙找镜像，委派给队友，保存目录稍后定"}`)
	b, cb := send(`{"bot":{"profile":"search","name":"检索员"},"text":"我要同一份文件"}`)
	if ca == cb {
		t.Fatal("不同话题的位置码不能相同")
	}
	// 不带位置码、伪造位置码的老客户端照常检索，但不会凭相同标题或助手名归入会话。
	for _, args := range []map[string]any{{"query": "desktop"}, {"query": "desktop", "reply_to": store.NewID() + store.NewID()}} {
		if text, ok := e.tool("find_resources", args); !ok || strings.Contains(text, "行标") {
			t.Fatal("未核验位置码不能提供本轮行标")
		}
	}
	if len(e.candidates(a.Chat))+len(e.candidates(b.Chat)) != 0 {
		t.Fatal("旧客户端或虚假的位置码产生了卡片")
	}
	text, _ := e.tool("find_resources", map[string]any{"query": "desktop", "reply_to": ca})
	rows := e.candidates(a.Chat)
	if len(rows) != 1 || rows[0].Turn != a.Run || rows[0].Title != "example-desktop.iso" || len(e.candidates(b.Chat)) != 0 ||
		len(e.candidates(a.Chat+"?hostower=1")) != 0 || strings.Contains(text, rows[0].Card) {
		t.Fatal("委派检索没有按原会话隔离")
	}
	if w := e.do("POST", "/api/v1/resources/chats/"+b.Chat+"/pick", candidateBody(rows[0])); w.Code != http.StatusGone {
		t.Fatal("另一会话不应使用本次回执")
	}
	if !strings.Contains(text, " · 行标 "+rows[0].Ref) || !strings.Contains(text, "|序号|名称|做种|大小|来源|行标|") {
		t.Fatal("本轮只有一个候选时也要返回行标说明")
	}
	// 两个链接不同的同名资源不能共用行标。重复检索同一条时，之前的行标只在原轮次有效。
	e.seed(2)
	title := "[示例组][" + strings.Repeat("星海漫游", 54) + "][1080p]"
	e.items[0]["title"], e.items[1]["title"] = title, title
	e.items[0]["infoHash"], e.items[1]["infoHash"] = strings.Repeat("a", 40), strings.Repeat("b", 40)
	refs := map[string]bool{rows[0].Ref: true}
	validRef := regexp.MustCompile(`^R[0-9a-f]{16}$`)
	var last [2]string
	for pass := range 2 {
		text, ok := e.tool("find_resources", map[string]any{"query": "星海", "reply_to": cb})
		lines := strings.Split(strings.TrimSpace(text), "\n")
		same := e.candidates(b.Chat)
		if !ok || len(same) != 2 || len(lines) != 3 || strings.Contains(text, cb) || strings.Contains(text, testIndexerKey) {
			t.Fatal("同名资源必须保留两行，不得泄露位置码或密钥")
		}
		for i, row := range same {
			id := resID.FindStringSubmatch(lines[i+1])
			if !validRef.MatchString(row.Ref) || refs[row.Ref] ||
				len(id) != 2 || row.Ref[1:] == id[1] || row.Turn != b.Run || strings.Contains(text, row.Card) ||
				!strings.Contains(lines[i+1], " · 行标 "+row.Ref) || !strings.HasSuffix(lines[i+1], title) ||
				len(row.Aliases) != pass || pass > 0 && row.Aliases[0] != last[i] {
				t.Fatal("行标必须与该行的真实候选一一对应，独立于保存编号和网页操作卡")
			}
			refs[row.Ref] = true
			last[i] = row.Ref
		}
	}
	e.seed(1)
	save := func(code string) string {
		ids := e.find("desktop")
		if len(ids) != 1 {
			t.Fatal("没有搜到测试资源")
		}
		msg, ok := e.tool("save_resource", map[string]any{"id": ids[0], "reply_to": code})
		if !ok {
			t.Fatal(msg)
		}
		return msg
	}
	finish := func() {
		close(done)
		for _, v := range []sent{a, b} {
			until := time.Now().Add(4 * time.Second)
			for {
				ch, _ := e.chats.Get(v.Chat)
				if len(ch.Messages) == 2 && ch.Messages[1].Run == v.Run {
					break
				}
				if time.Now().After(until) {
					t.Fatal("结束后的回答丢失卡片锚点")
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	if mode == "auto" {
		if msg := save(ca); !strings.Contains(msg, "等待所有者") || len(e.chatCards(t, a.Chat)) != 1 || e.sent() != 0 {
			t.Fatal("自动保存助手接到委派也必须先等待用户选目录确认", msg)
		}
		saveTo := func(code string) {
			t.Helper()
			msg, ok := e.tool("save_resource", map[string]any{"id": e.find("desktop")[0], "reply_to": code, "folder": "/示例/资料"})
			if !ok {
				t.Fatal(msg)
			}
		}
		saveTo(store.NewID() + store.NewID())
		if e.sent() != 0 || len(e.queue()) != 2 {
			t.Fatal("无法核实来源时不能变为自动下载")
		}
		// 去掉刚才的同目录请求，避免正常的重复提醒也触发确认。
		for _, q := range e.queue() {
			if q.Dst != "" {
				if w := e.do("POST", requestsPath+"/"+q.ID+"/reject", "{}"); w.Code != 200 {
					t.Fatal(w.Code)
				}
			}
		}
		saveTo(cb)
		if e.sent() != 1 || len(e.queue()) != 1 {
			t.Fatal("本人直接调用仍应遵循自动保存权限")
		}
		finish()
		return
	}
	if msg := save(cb); !strings.Contains(msg, "原会话") || len(e.chatCards(t, a.Chat)) != 0 {
		t.Fatal("目录确认串到了别的会话", msg)
	}
	if msg := save(ca); !strings.Contains(msg, "原会话") {
		t.Fatal(msg)
	}
	aa, bb := e.chatCards(t, a.Chat), e.chatCards(t, b.Chat)
	if len(aa) != 1 || len(bb) != 1 || aa[0].Turn != a.Run || bb[0].Turn != b.Run || aa[0].ID == bb[0].ID || aa[0].Dst != "" || e.sent() != 0 {
		t.Fatal("卡片未精确关联到原始轮次")
	}
	if v := e.do("POST", requestsPath+"/"+aa[0].ID+"/folder", `{"dst":"/示例/资料"}`); v.Code != 200 {
		t.Fatal(v.Code, v.Body)
	}
	updated := e.chatCards(t, a.Chat)[0]
	if updated.Card != aa[0].Card || updated.ID == aa[0].ID || updated.Dst != "/示例/资料" || e.chatCards(t, b.Chat)[0].Dst != "" {
		t.Fatal("改目录后应保留归属、轮换审批编号")
	}
	if w := e.do("POST", requestsPath+"/"+updated.ID+"/approve", "{}"); w.Code != 200 || e.sent() != 1 {
		t.Fatal("未能按审批提交", w.Code, w.Body)
	}
	if e.do("POST", requestsPath+"/"+aa[0].ID+"/approve", "{}").Code == 200 || e.sent() != 1 {
		t.Fatal("旧页面不可再次提交")
	}
	finish()
	if msg := save(ca); strings.Contains(msg, "原会话") || len(e.chatCards(t, a.Chat)) > 1 {
		t.Fatal("已结束的话题不能被重放")
	}
	if len(e.chatCards(t, b.Chat+"?hostower=1")) != 0 {
		t.Fatal("直连与面板命名空间必须隔离")
	}
}

func TestSearchOnlyTableHint(t *testing.T) {
	e := newAgentEnv(t, "")
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Aleph-Resource-Table") != "1" || r.Header.Get("X-Aleph-Reply") != "" {
			t.Error("只搜索时只应传递表格提示")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"chat":{"id":"ch-1","mine":true}}`)
	}))
	defer panel.Close()
	h := store.Hermes{URL: "https://example.com", Key: store.NewID()}
	if err := e.st.Update(func(st *store.State) {
		st.Hermes = h
		st.Hosts = true
		st.Hostower = store.Hostower{URL: panel.URL, ChatToken: store.NewID()}
	}); err != nil {
		t.Fatal(err)
	}
	a := &agentRes{st: e.st}
	id := "c_" + (store.NewID() + store.NewID())[:24]
	ch := store.Chat{Agent: "hermes", ID: id, Session: "aleph-" + id}
	const team = "委派\nEOF\n"
	if guide, _ := a.directGuide(ch, h, "first", true, team); guide != team {
		t.Fatal("未配对时不应附加说明")
	}
	e.bindCardMode(t, store.ResourceTarget{URL: panel.URL, Host: "web-2", Instance: "books", Profile: "search"}, "search")
	got, _ := a.directGuide(ch, h, "next", true, team)
	if strings.Count(got, resourceTableHint) != 2 || strings.Contains(got, "行标") || strings.Contains(got, "reply_to") || strings.Contains(got, "save_resource") || len(a.routes.active) != 0 {
		t.Fatal("只搜索时主助手和委派范例应只有排版提示，不应分配位置码")
	}
	if w := e.do("POST", "/api/v1/hostower/chats", `{"text":"找镜像","agents":[{"host":"web-1","kind":"hermes","profile":"main"}]}`); w.Code != 200 {
		t.Fatal("发送失败", w.Code, w.Body)
	}
}

// 用真实 Aleph 会话端点和 MCP 入口验证经 Hostower 委派。两处目标故意使用同一个 profile。
func TestLinkedDownloadRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, peer  string
		lead, match bool
	}{
		{"delegated", "first", true, true},
		{"different", "first", false, false},
		{"own", "books", false, true},
		{"legacy", "", true, false},
		{"cancelled", "books", false, false},
		{"replaced", "books", false, false},
		{"ended-self", "books", true, false},
		{"ended-peer", "books", false, true},
		{"ended-remote", "first", true, true},
		{"future", "books", false, false},
		{"expired", "books", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAgentEnv(t, "")
			e.seed(1)
			code := make(chan string, 1)
			token := store.NewID()
			host := "web-1"
			if tc.peer == "books" {
				host = "web-2"
			}
			const turn = "2026-01-02T00:00:00.123Z"
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "POST /chatlink/v1/chats":
					k := r.Header.Get("X-Aleph-Reply")
					code <- k
					if len(k) != 32 {
						t.Error("没有位置码")
					}
					// 模拟工具先到、Hostower 回执稍后到。
					time.Sleep(40 * time.Millisecond)
					fmt.Fprintf(w, `{"chat":{"id":"ch-1","lead":%t,"mine":true,"peers":[{"host":%q,"kind":"hermes","instance":%q,"profile":"main"}],"turns":[{"at":%q,"text":"找镜像","replies":[{"host":%q,"kind":"hermes","profile":"main","state":"running","request":"rq_1"}]}]}}`, tc.lead, host, tc.peer, turn, host)
				case "GET /chatlink/v1/chats/ch-1":
					state, req := "running", "rq_1"
					if tc.name == "cancelled" {
						state = "cancelled"
					}
					if tc.name == "replaced" {
						req = "rq_2"
					}
					var end string
					delay, done := map[string]time.Duration{
						"ended-self": -time.Second, "ended-peer": -time.Second, "ended-remote": -time.Second,
						"future": time.Hour, "expired": -3 * time.Minute,
					}[tc.name]
					if done {
						state = "ok"
						end = fmt.Sprintf(`,"end":%q`, time.Now().Add(delay).Format(time.RFC3339Nano))
					}
					fmt.Fprintf(w, `{"id":"ch-1","turns":[{"at":%q,"replies":[{"host":%q,"kind":"hermes","profile":"main","state":%q,"request":%q%s}]}]}`, turn, host, state, req, end)
				case "GET /chatlink/v1/agents":
					if r.URL.Query().Get("resources") != "1" {
						t.Error("没有核对目标清单")
					}
					fmt.Fprint(w, `{"resourceTargets":[{"host":"web-2","instance":"books","profile":"search","online":true}]}`)
				default:
					t.Error("未预期的接口", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer s.Close()
			if err := e.st.Update(func(st *store.State) { st.Hosts = true; st.Hostower = store.Hostower{URL: s.URL, ChatToken: token} }); err != nil {
				t.Fatal(err)
			}
			profile := "search"
			if tc.name == "ended-self" {
				profile = "main"
			}
			mode := "confirm"
			if tc.name == "delegated" || tc.name == "ended-peer" || tc.name == "different" {
				mode = "auto" // 跨主机、同实例委派或来源不明时都不得直接下载。
			}
			e.bindCardMode(t, store.ResourceTarget{URL: s.URL, Host: "web-2", Instance: "books", Profile: profile}, mode)
			id := e.find("镜像")[0]
			sent := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				sent <- e.do("POST", "/api/v1/hostower/chats", fmt.Sprintf(`{"text":"找镜像","agents":[{"host":%q,"kind":"hermes","profile":"main"}]}`, host))
			}()
			var k string
			select {
			case k = <-code:
			case resp := <-sent:
				t.Fatal("发送失败", resp.Code, resp.Body)
			case <-time.After(3 * time.Second):
				t.Fatal("未送达")
			}
			msg, ok := e.tool("save_resource", map[string]any{"id": id, "reply_to": k})
			w := <-sent
			if w.Code != 200 || strings.Contains(w.Body.String(), k) || strings.Contains(w.Body.String(), `"instance"`) || !ok || strings.Contains(msg, "原会话") != tc.match || e.sent() != 0 {
				t.Fatal("发送和保存的归属异常", w.Code, msg)
			}
			cards := e.chatCards(t, "ch-1?hostower=1")
			if tc.match {
				if len(cards) != 1 || cards[0].Turn != turn {
					t.Fatal("缺少本轮卡片")
				}
			} else if len(cards) != 0 {
				t.Fatal("不应把这份授权关联到会话")
			}
			if len(e.chatCards(t, "ch-1")) != 0 {
				t.Fatal("跨命名空间")
			}
			text, _ := e.tool("find_resources", map[string]any{"query": "镜像", "reply_to": k})
			rows := e.candidates("ch-1?hostower=1")
			if tc.match != (len(rows) == 1) || len(e.candidates("ch-1")) != 0 || tc.match != strings.Contains(text, " · 行标 R") {
				t.Fatal("检索结果未按实际的接单主机和实例隔离")
			}
			if tc.name == "delegated" {
				e.checkCandidateReview(rows[0], text, turn)
			}
			if err := e.st.Update(func(st *store.State) { st.Hostower.ChatToken = store.NewID() }); err != nil {
				t.Fatal(err)
			}
			if len(e.chatCards(t, "ch-1?hostower=1"))+len(e.candidates("ch-1?hostower=1")) != 0 {
				t.Fatal("切换面板连接后看到另一连接的保存请求")
			}
		})
	}
}

func TestRouteCapacity(t *testing.T) {
	s := &agentRes{}
	for i := range 290 {
		s.registerRoute(fmt.Sprint(i), cardRoute{origin: store.CardOrigin{Scope: "same", Turn: fmt.Sprint(i)}})
	}
	if len(s.routes.active) != 256 || s.routes.active["289"].origin.Turn != "289" || s.routes.active["288"].origin.Turn != "288" {
		t.Fatal("新委派丢失")
	}
}
