package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func (e *agentEnv) candidates(chat string) []chatCandidate {
	e.t.Helper()
	w := e.do("GET", "/api/v1/resources/chats/"+chat, "")
	var v struct{ Candidates []chatCandidate }
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		e.t.Fatal("未读到候选")
	}
	for _, secret := range []string{e.key, testIndexerKey, "magnet:", "http://", "https://", "reply_to", "revision", "scope"} {
		if strings.Contains(w.Body.String(), secret) {
			e.t.Fatal("检索卡片泄露了链接、凭据或路由信息")
		}
	}
	return v.Candidates
}

func candidateBody(c chatCandidate) string {
	return fmt.Sprintf(`{"card":%q,"turn":%q}`, c.Card, c.Turn)
}

// 使用面板主助手委派给另一主机的真实回执。已经有一条待确认请求，点选也只能另建待确认请求。
func (e *agentEnv) checkCandidateReview(c chatCandidate, text, turn string) {
	t := e.t
	t.Helper()
	const path = "/api/v1/resources/chats/ch-1/pick?hostower=1"
	id := resID.FindStringSubmatch(text)
	if len(id) != 2 || c.Turn != turn || c.Name != "检索员" || c.Card == "" || strings.Contains(text, c.Card) ||
		c.Ref == "" || !strings.Contains(text, " · 行标 "+c.Ref) ||
		strings.Contains(e.do("GET", "/api/v1/resources/chats/ch-1?hostower=1", "").Body.String(), id[1]) {
		t.Fatal("网页回执必须和助手候选分离")
	}
	for _, body := range []string{
		candidateBody(chatCandidate{Card: id[1], Turn: turn}),
		candidateBody(chatCandidate{Card: c.Ref, Turn: turn}),
		candidateBody(chatCandidate{Card: c.Card, Turn: store.NewID()}),
		fmt.Sprintf(`{"card":%q,"turn":%q,"dst":"/其他"}`, c.Card, c.Turn),
		fmt.Sprintf(`{"card":%q,"turn":%q,"link":"https://example.com"}`, c.Card, c.Turn),
	} {
		if w := e.do("POST", path, body); w.Code == 200 {
			t.Fatal("接受了不可信的候选、链接或目录")
		}
	}
	if code, _ := e.post(path, "", "https://other.example.com", candidateBody(c)); code != http.StatusForbidden {
		t.Fatal("必须检查来源", code)
	}
	const check = "/api/v1/resources/chats/ch-1/library?hostower=1"
	for _, choice := range []struct {
		key  string
		want int
	}{{c.Card, 200}, {id[1], 409}, {c.Ref, 409}} {
		w := e.do("POST", check, fmt.Sprintf(`{"turn":%q,"cards":[%q]}`, turn, choice.key))
		if w.Code != choice.want || strings.Contains(w.Body.String(), testIndexerKey) || strings.Contains(w.Body.String(), "/示例/") {
			t.Fatal("媒体库状态只能按网页回执查，不能返回凭据或目录", w.Code)
		}
	}
	if w := e.do("POST", "/api/v1/resources/"+c.Card+"/download", `{"dst":"/示例/镜像"}`); w.Code != http.StatusGone {
		t.Fatal("不能用网页回执绕过审批")
	}
	if w := e.do("POST", "/api/v1/resources/"+c.Ref+"/download", `{"dst":"/示例/镜像"}`); w.Code != http.StatusGone {
		t.Fatal("行标不能当作网页下载编号")
	}
	if msg, _ := e.tool("save_resource", map[string]any{"id": c.Ref, "folder": "/示例/资料"}); !strings.Contains(msg, "没有这个编号") {
		t.Fatal("行标不能当作助手保存编号")
	}
	e.seed(0) // 索引已查不到这一条。点选原候选仍能预览，不应另行检索。
	w := e.do("POST", path, candidateBody(c))
	var picked struct{ Card string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &picked) != nil || picked.Card == "" || picked.Card == c.Card || e.sent() != 0 {
		t.Fatal("点选应进入待确认状态", w.Code, w.Body)
	}
	rows := e.candidates("ch-1?hostower=1")
	again := e.do("POST", path, candidateBody(c))
	if len(rows) != 1 || rows[0].Card != c.Card || rows[0].Review != picked.Card || rows[0].Ref != c.Ref ||
		again.Code != 200 || again.Body.String() != w.Body.String() || len(e.queue()) != 2 {
		t.Fatal("待确认时点选原结果必须定位到同一张卡，且仅有一个未决请求")
	}
	// 已拒绝的请求、助手工具回执和旧网页均不能重放。用户要从当前会话重新点选。
	oldApproval := ""
	for _, item := range e.chatCards(t, "ch-1?hostower=1") {
		if item.Card == picked.Card {
			oldApproval = item.ID
		}
	}
	if oldApproval == "" || e.do("POST", requestsPath+"/"+oldApproval+"/reject", "{}").Code != 200 {
		t.Fatal("拒绝本次请求失败")
	}
	rows = e.candidates("ch-1?hostower=1")
	if len(rows) != 1 || rows[0].Review != "" || rows[0].Card == c.Card || rows[0].Ref != c.Ref || rows[0].Expires != c.Expires || rows[0].Title != c.Title ||
		e.do("POST", path, candidateBody(c)).Code != http.StatusGone {
		t.Fatal("拒绝只允许所有者在有效期内重新点选，旧页面不能重放")
	}
	for _, key := range []string{id[1], c.Card, picked.Card, rows[0].Card, oldApproval} {
		if msg, _ := e.tool("save_resource", map[string]any{"id": key, "folder": "/示例/资料"}); !strings.Contains(msg, "没有这个编号") {
			t.Fatal("拒绝后不能恢复助手提交能力")
		}
	}
	previous := picked.Card
	w = e.do("POST", path, candidateBody(rows[0]))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &picked) != nil || picked.Card == previous || e.sent() != 0 ||
		len(e.queue()) != 2 || e.do("POST", requestsPath+"/"+oldApproval+"/approve", "{}").Code == 200 {
		t.Fatal("重新选择必须建立独立的新审批")
	}
	for _, item := range e.chatCards(t, "ch-1?hostower=1") {
		if item.Card != picked.Card {
			continue
		}
		if item.ID == oldApproval || item.Turn != turn || item.Title != c.Title || item.State != "pending" || len(item.Dirs) != 2 {
			t.Fatal("预览未沿用接单者授权和本轮真实候选")
		}
		if e.do("POST", requestsPath+"/"+item.ID+"/folder", `{"dst":"/其他"}`).Code == 200 {
			t.Fatal("不应接受授权外的保存目录")
		}
		w = e.do("POST", requestsPath+"/"+item.ID+"/folder", `{"dst":"/示例/资料"}`)
		var review requestView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &review) != nil || review.ID == item.ID || e.sent() != 0 {
			t.Fatal("选目录后须重新核对预览")
		}
		if e.do("POST", requestsPath+"/"+review.ID+"/approve", "{}").Code != 200 || e.sent() != 1 {
			t.Fatal("正确确认后须使用原候选下载")
		}
		if e.do("POST", path, candidateBody(rows[0])).Code != http.StatusGone ||
			e.do("POST", requestsPath+"/"+review.ID+"/approve", "{}").Code == 200 || len(e.candidates("ch-1?hostower=1")) != 0 || e.sent() != 1 {
			t.Fatal("已交付的候选不能再建立审批或重复下载")
		}
		if err := e.st.Update(func(st *store.State) { st.AgentRes = store.AgentRes{} }); err != nil {
			t.Fatal(err)
		}
		var response struct{ Routed []string }
		body := e.do("GET", "/api/v1/resources/chats/ch-1?hostower=1", "").Body
		if json.Unmarshal(body.Bytes(), &response) != nil || len(response.Routed) != 1 || response.Routed[0] != turn || len(e.chatCards(t, "ch-1?hostower=1")) != 0 {
			t.Fatal("撤权后只保留本轮走过授权流程的标记")
		}
		return
	}
	t.Fatal("点选未返回本轮的审批卡")
}

func TestDisplayCandidates(t *testing.T) {
	row := func(card, review string) chatCandidate {
		return chatCandidate{
			Card: card, Ref: "R" + store.NewID(), Review: review, Turn: "first", Title: "示例镜像", Source: "站一", Size: 3 << 30,
			found: found{grant: "one", revision: "current", chat: &candidateRoute{
				origin: store.CardOrigin{Scope: "chat", Turn: "first"}, connection: "disk", card: card,
			}},
			grant: store.ResourceGrant{Target: store.ResourceTarget{Host: "web-1", Instance: "video", Profile: "main"}},
		}
	}
	newest, older := row("new", ""), row("old", "")
	if len(displayCandidates([]chatCandidate{newest, older})) != 2 {
		t.Fatal("没有下载地址时不能根据显示信息合并")
	}
	const link = "https://example.com/item"
	newest.found.Link, older.found.Link = link, link
	newest.Seeders, older.Seeders = 9, 100
	first, second := row("first", "review-1"), row("second", "review-2")
	first.found.Link, second.found.Link = link, link
	for _, tc := range []struct {
		rows []chatCandidate
		want string
	}{
		{[]chatCandidate{newest, older}, "new"},
		{[]chatCandidate{newest, first, older}, "first"},
		{[]chatCandidate{newest, older, first}, "first"},
		{[]chatCandidate{first, newest, second, older}, "first,second"},
	} {
		var cards []string
		refs := make(map[string]int)
		for _, item := range displayCandidates(tc.rows) {
			cards = append(cards, item.Card)
			refs[item.Ref]++
			for _, alias := range item.Aliases {
				refs[alias]++
			}
		}
		for _, item := range tc.rows {
			if refs[item.Ref] != 1 {
				t.Fatal("原表格的每个行标必须恰好对应一张回执，审批替换也不能丢失")
			}
		}
		if strings.Join(cards, ",") != tc.want {
			t.Fatalf("展示候选 %v，应为 %s", cards, tc.want)
		}
	}
	for reason, change := range map[string]func(*chatCandidate){
		"会话":   func(c *chatCandidate) { c.found.chat.origin.Scope = "other" },
		"轮次":   func(c *chatCandidate) { c.found.chat.origin.Turn = "other"; c.Turn = "other" },
		"主机":   func(c *chatCandidate) { c.grant.Target.Host = "other" },
		"实例":   func(c *chatCandidate) { c.grant.Target.Instance = "other" },
		"助手":   func(c *chatCandidate) { c.grant.Target.Profile = "other" },
		"授权":   func(c *chatCandidate) { c.found.grant = "other" },
		"授权版本": func(c *chatCandidate) { c.found.revision = "other" },
		"连接":   func(c *chatCandidate) { c.found.chat.connection = "other" },
		"标题":   func(c *chatCandidate) { c.Title += " 2" },
		"来源":   func(c *chatCandidate) { c.Source = "站二" },
		"字节":   func(c *chatCandidate) { c.Size++ },
		"地址":   func(c *chatCandidate) { c.found.Link += "-2" },
	} {
		other := row("other", "")
		other.found.Link = link
		change(&other)
		if results := displayCandidates([]chatCandidate{newest, other}); len(results) != 2 || len(results[0].Aliases)+len(results[1].Aliases) != 0 {
			t.Errorf("%s不同的候选不能合并", reason)
		}
	}
}

func TestCandidateExpiryAndIsolation(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.bindCardMode(t, store.ResourceTarget{Host: "web-1", Instance: "video", Profile: "main"}, "auto")
	s := newAgentRes(&resources{a: &lb{o: Options{Store: e.st}}})
	g, _ := s.authenticate(hashAgentKey(e.key))
	items, err := s.rs.lookFor(t.Context(), "示例", true, g)
	if err != nil || len(items) != 1 {
		t.Fatal(err)
	}
	id := items[0].ID
	base := s.rs.m[id]
	base.chat = &candidateRoute{card: store.NewID() + store.NewID(), connection: e.st.Lumibox().Connection, origin: store.CardOrigin{Scope: "chat", Turn: "first"}}
	s.rs.m[id] = base
	if len(s.chatCandidates("chat")) != 1 || len(s.chatCandidates("other")) != 0 {
		t.Fatal("候选未按会话隔离")
	}
	// 同一助手用不同关键词命中同一个索引地址，页面仅展示最新回执，原编号仍可核验。
	repeated := base
	repeated.exp = base.exp.Add(time.Second)
	repeated.chat = &candidateRoute{card: store.NewID(), connection: base.chat.connection, origin: base.chat.origin}
	secondID := store.NewID()
	s.rs.m[secondID] = repeated
	if shown := displayCandidates(s.chatCandidates("chat")); len(shown) != 1 || shown[0].Card != repeated.chat.card || len(s.chatCandidates("chat")) != 2 {
		t.Fatal("展示去重不应修改原候选或点选范围")
	}
	delete(s.rs.m, secondID)
	for _, change := range []func(*found){
		func(f *found) { f.exp = time.Now().Add(-time.Minute) },
		func(f *found) { f.from.Key = store.NewID() },
		func(f *found) { f.grant = store.NewID() },
		func(f *found) { f.revision = store.NewID() },
		func(f *found) { f.agent = false },
		func(f *found) { f.chat.connection = store.NewID() },
	} {
		f := base
		route := *base.chat
		f.chat = &route
		change(&f)
		s.rs.m[id] = f
		if len(s.chatCandidates("chat")) != 0 {
			t.Fatal("候选已失效")
		}
	}
	delete(s.rs.m, id)
	s.reofferLocked(approval{candidate: base, grant: g, connection: base.chat.connection, card: &store.DownloadCard{CardOrigin: base.chat.origin}})
	rows := s.chatCandidates("chat")
	if len(rows) != 1 || rows[0].result == id || len(s.chatCandidates("other")) != 0 {
		t.Fatal("拒绝后候选只能留在原会话，必须换内部编号")
	}
	in, err := json.Marshal(map[string]string{"id": rows[0].result})
	if err != nil {
		t.Fatal(err)
	}
	c := mcpCall{grant: g, ctx: t.Context(), args: in, still: func() bool { return true }}
	if msg, _ := s.save(c); !strings.Contains(msg, "没有这个编号") || len(s.approvals) != 0 || e.sent() != 0 {
		t.Fatal("即使知道内部编号，助手也不能主动重新提交")
	}
}
