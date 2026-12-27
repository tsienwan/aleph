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
		strings.Contains(e.do("GET", "/api/v1/resources/chats/ch-1?hostower=1", "").Body.String(), id[1]) {
		t.Fatal("网页回执必须和助手候选分离")
	}
	for _, body := range []string{
		candidateBody(chatCandidate{Card: id[1], Turn: turn}),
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
	}{{c.Card, 200}, {id[1], 409}} {
		w := e.do("POST", check, fmt.Sprintf(`{"turn":%q,"cards":[%q]}`, turn, choice.key))
		if w.Code != choice.want || strings.Contains(w.Body.String(), testIndexerKey) || strings.Contains(w.Body.String(), "/示例/") {
			t.Fatal("媒体库状态只能按网页回执查，不能返回凭据或目录", w.Code)
		}
	}
	if w := e.do("POST", "/api/v1/resources/"+c.Card+"/download", `{"dst":"/示例/镜像"}`); w.Code != http.StatusGone {
		t.Fatal("不能用网页回执绕过审批")
	}
	e.seed(0) // 索引已查不到这一条。点选原候选仍能预览，不应另行检索。
	w := e.do("POST", path, candidateBody(c))
	var picked struct{ Card string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &picked) != nil || picked.Card == "" || picked.Card == c.Card || e.sent() != 0 {
		t.Fatal("点选应进入待确认状态", w.Code, w.Body)
	}
	if len(e.candidates("ch-1?hostower=1")) != 0 || e.do("POST", path, candidateBody(c)).Code == 200 || len(e.queue()) != 2 {
		t.Fatal("同一候选重复产生请求")
	}
	for _, item := range e.chatCards(t, "ch-1?hostower=1") {
		if item.Card != picked.Card {
			continue
		}
		if item.Turn != turn || item.Title != c.Title || item.State != "pending" || len(item.Dirs) != 2 {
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
		return
	}
	t.Fatal("点选未返回本轮的审批卡")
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
}
