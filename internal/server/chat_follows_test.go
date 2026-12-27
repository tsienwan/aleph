package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

const followExample = "帮我追更《星川漫游》年番，有新的一集就自动下载到影视目录"

func (h *followFixture) topic(text string) (cardRoute, store.ResourceGrant) {
	st := h.ar.st.Get()
	g := st.AgentRes.Grants[0]
	p := hostower.Peer{Host: g.Target.Host, Instance: g.Target.Instance, Profile: g.Target.Profile, Kind: "hermes"}
	r := cardRoute{origin: store.CardOrigin{Scope: hostedScope(st.Hostower, "topic"), Turn: store.NewID()}, chat: "topic", hostower: true,
		grants: map[string]string{g.ID: g.Revision}, follow: h.svc.intent(st, text), peers: []cardPeer{{Peer: p}}}
	if r.follow == nil {
		h.t.Fatal("未识别追更要求", text)
	}
	return r, g
}

func (h *followFixture) allowChat(enable bool) {
	h.t.Helper()
	w := httptest.NewRecorder()
	body := fmt.Sprintf(`{"grant":%q,"scope":%q,"enabled":%v}`, h.in.Grant, h.in.Scope, enable)
	h.svc.permission(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
	if w.Code != 200 {
		h.t.Fatal("无法调整订阅授权", w.Code)
	}
}

func TestChatFollowIntent(t *testing.T) {
	c := parseFollowIntent(followExample)
	if c == nil || !c.explicit || !c.annual || c.folder != "影视目录" || c.title != watchTitle {
		t.Fatalf("没有认出明确的指令 %+v", c)
	}
	for _, text := range []string{"不要" + followExample, "比如" + followExample, followExample + "吗？", "让另一个智能体" + followExample, followExample + "。再追《其他作品》", "帮我追更《星川漫游》，只提醒我", "这是用户的原话：" + followExample, "帮我追更《星川漫游》年番，自动下载到https://example.com/影视目录"} {
		if cmd := parseFollowIntent(text); cmd != nil && cmd.explicit {
			t.Error("不能直接创建", text)
		}
	}
	if cmd := parseFollowIntent("订阅《星川漫游》，自动下载到第2季1080p中文字幕目录"); cmd == nil || !cmd.explicit || cmd.season != 0 || cmd.quality != 0 || cmd.keyword != "" || cmd.folder != "第2季1080p中文字幕目录" {
		t.Fatal("不能从目录名猜测订阅条件")
	}
	if followDestination([]string{"/电影/影视", "/电视剧/影视"}, "影视") != "" {
		t.Fatal("同名目录不能猜测")
	}
	h := newHarness(t)
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	if w := h.do("POST", "/api/v1/resource-follows/permission", `{"enabled":true}`); w.Code != 403 || !strings.Contains(w.Body.String(), "need_verify") {
		t.Fatal("授权必须刚验证过", w.Code)
	}
}

func TestFollowDestinationSuffix(t *testing.T) {
	dirs := []string{"/影视/动漫", "/影视/动漫文件夹"}
	for text, want := range map[string]string{
		"/影视/动漫文件夹目录": "/影视/动漫文件夹",
		"动漫文件夹目录":     "/影视/动漫文件夹",
		"动漫目录":        "/影视/动漫",
		"动漫文件夹":       "",
		"/影视/动漫文件夹":   "",
	} {
		cmd := parseFollowIntent("追更《星川漫游》年番，自动下载到" + text)
		if cmd == nil || !cmd.explicit || followDestination(dirs, cmd.folder) != want {
			t.Errorf("没有保留完整目录名或未拦截歧义 %s", text)
		}
	}
}

func TestChatFollowDraft(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.update(func(st *store.State) { st.ResourceFollows = nil })
	r, g := h.topic(followExample)
	h.svc.prepare(t.Context(), r, g, true)
	rows := h.svc.proposalsFor(r.origin.Scope)
	if len(rows) != 1 || len(h.ar.st.Get().ResourceFollows) != 0 || len(h.svc.proposalsFor(hostedScope(h.panel.conf, "other"))) != 0 {
		t.Fatal("草稿越权或串会话", len(rows))
	}
	p := rows[0]
	if p.Saved || !p.Rule.Auto || !p.Rule.Continuous || p.Rule.From != 8 || p.Rule.Folder != "/影视" {
		t.Fatalf("草稿错误 %+v", p.Rule)
	}
	in := followInput{FollowRule: p.Rule, Scope: p.Scope, Proposal: p.Card}
	post := func(in followInput) error {
		return h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), "", "", in)
	}
	changed := in
	changed.From = 0
	if post(changed) == nil {
		t.Fatal("会话自动保存不能清空已核对的起点")
	}
	changed = in
	changed.Grant = store.NewID()
	if post(changed) == nil {
		t.Fatal("串授权")
	}
	if err := post(in); err != nil {
		t.Fatal(err)
	}
	if post(in) == nil || len(h.ar.st.Get().ResourceFollows) != 1 || !h.svc.proposalsFor(r.origin.Scope)[0].Saved {
		t.Fatal("重复创建")
	}
	r, g = h.topic("暂停追更《星川漫游》")
	h.svc.prepare(t.Context(), r, g, true)
	rows = h.svc.proposalsFor(r.origin.Scope)
	if len(rows) != 2 || rows[1].Action != "pause" || h.current().Paused {
		t.Fatal("暂停需要确认")
	}
	p = rows[1]
	h.update(func(st *store.State) { st.AgentRes.Grants[0].Target.Instance = "other" })
	if len(h.svc.proposalsFor(r.origin.Scope)) != 0 || h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), p.ID, "pause", followInput{Rev: p.Rev, Proposal: p.Card}) == nil {
		t.Fatal("不能跨实例操作")
	}
}

// 模拟登录用户直接通过 Hostower 对话。只允许本轮接单的实例出卡，确认后任务页能看到同一订阅。
func TestChatFollowThroughHostower(t *testing.T) {
	h := newHarness(t)
	v := newFollowFixture(t, "confirm", watchEpisode)
	const at = "2026-01-02T00:00:00.123Z"
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /chatlink/v1/chats":
			fmt.Fprintf(w, `{"chat":{"id":"ch-1","mine":true,"peers":[{"host":"web-2","kind":"hermes","instance":"second","profile":"trip"}],"turns":[{"at":%q,"text":%q,"replies":[{"host":"web-2","kind":"hermes","profile":"trip","state":"running","request":"rq_1"}]}]}}`, at, followExample)
		case "GET /chatlink/v1/agents":
			fmt.Fprint(w, `{"resourceTargets":[{"host":"web-2","instance":"second","profile":"trip","online":true}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer panel.Close()
	cfg := v.ar.st.Get()
	if err := h.st.Update(func(st *store.State) {
		st.Hosts = true
		st.Hostower = store.Hostower{URL: panel.URL, ChatToken: store.NewID()}
		st.Lumibox = cfg.Lumibox
		st.Indexer = cfg.Indexer
		g := cfg.AgentRes.Grants[0]
		g.Target.URL = panel.URL
		st.AgentRes.PutGrant(g)
	}); err != nil {
		t.Fatal(err)
	}
	if w := h.do("POST", "/api/v1/hostower/chats", fmt.Sprintf(`{"text":%q,"agents":[{"host":"web-2","kind":"hermes","profile":"trip"}]}`, followExample)); w.Code != 200 {
		t.Fatal("消息未接收", w.Code)
	}
	var reply struct{ Follows []followProposal }
	for stop := time.Now().Add(4 * time.Second); time.Now().Before(stop); {
		w := h.do("GET", "/api/v1/resources/chats/ch-1?hostower=1", "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatal("读取会话卡片失败", w.Code)
		}
		if len(reply.Follows) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(reply.Follows) != 1 {
		t.Fatal("没有唯一的卡片", len(reply.Follows))
	}
	p := reply.Follows[0]
	if p.Turn != at || p.Rule.Auto || p.Rule.From != 8 || !p.RequestedAuto || p.Rule.Title != watchTitle || p.Rule.Grant != v.in.Grant || p.Rule.Folder != "/影视" {
		t.Fatalf("卡片错误 %+v", p.Rule)
	}
	body, _ := json.Marshal(followInput{FollowRule: p.Rule, Scope: p.Scope, Proposal: p.Card})
	if w := h.do("POST", "/api/v1/resource-follows", string(body)); w.Code != 200 {
		t.Fatal("无法确认订阅", w.Code)
	}
	if w := h.do("GET", "/api/v1/resource-follows", ""); w.Code != 200 || !strings.Contains(w.Body.String(), watchTitle) || len(h.st.Get().ResourceFollows) != 1 || len(v.l.sent()) != 0 {
		t.Fatal("确认结果与订阅页不符")
	}
	if w := h.do("GET", "/api/v1/resources/chats/ch-2?hostower=1", ""); strings.Contains(w.Body.String(), p.Card) {
		t.Fatal("订阅卡串会话")
	}
}

// 直连用户通过实际会话发送，不依赖助手调用保存工具，即使回答在检索前结束也应把结果放在原轮。
func TestChatFollowDirect(t *testing.T) {
	h := newHarness(t)
	v := newFollowFixture(t, "auto", watchTitle+" EP288 1080p")
	cfg := v.ar.st.Get()
	g := cfg.AgentRes.Grants[0]
	endpoint := linkOrigin + "/agent-resources"
	instance, identity, binding := store.NewID()+store.NewID(), store.NewID()+store.NewID(), store.NewID()+store.NewID()
	id := g.ID
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/plugins/aleph-link/targets":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(hermes.LinkDirectory{Version: 1, Instance: instance, Binding: binding, URL: endpoint, Targets: []hermes.LinkProfile{{Profile: "trip", Name: "星河", Identity: identity, Online: true, State: "managed", Grant: id, URL: endpoint}}})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/v1/runs"):
			var in struct{ Instructions string }
			if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.Contains(in.Instructions, followGuide) {
				t.Error("未说明订阅处理方式")
			}
			w.WriteHeader(202)
			fmt.Fprintf(w, `{"run_id":"run-%s","status":"started"}`, store.NewID())
		case strings.HasSuffix(r.URL.Path, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"event":"message.delta","delta":"已收到。"}

data: {"event":"run.completed"}

`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gate.Close()
	g.Target = store.ResourceTarget{URL: gate.URL, Kind: pluginLink, Host: directLink, Endpoint: endpoint, Instance: instance, Identity: identity, Profile: "trip"}
	if err := h.st.Update(func(st *store.State) {
		st.Hermes = store.Hermes{URL: gate.URL, Key: store.NewID()}
		st.HermesBinding = store.HermesBinding{Base: gate.URL, Endpoint: endpoint, ID: binding, Instance: instance}
		st.Lumibox = cfg.Lumibox
		st.Indexer = cfg.Indexer
		st.AgentRes.PutGrant(g)
	}); err != nil {
		t.Fatal(err)
	}
	var opts struct{ Grants []struct{ ID, Scope string } }
	if w := h.do("GET", "/api/v1/resource-follows", ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &opts) != nil || len(opts.Grants) != 1 || opts.Grants[0].ID != g.ID {
		t.Fatal("没有读到直连权限", w.Code)
	}
	if w := h.do("POST", "/api/v1/resource-follows/permission", fmt.Sprintf(`{"grant":%q,"scope":%q,"enabled":true}`, g.ID, opts.Grants[0].Scope)); w.Code != 200 {
		t.Fatal("无法设置直连免确认授权", w.Code)
	}
	var sent struct{ Run, Chat string }
	if w := h.do("POST", "/api/v1/chats/send", fmt.Sprintf(`{"bot":{"profile":"trip","name":"星河"},"text":%q}`, followExample)); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.Run == "" {
		t.Fatal("消息未接收", w.Code)
	}
	var reply struct{ Follows []followProposal }
	for stop := time.Now().Add(4 * time.Second); time.Now().Before(stop); {
		w := h.do("GET", "/api/v1/resources/chats/"+sent.Chat, "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatal("读取订阅结果失败", w.Code)
		}
		if len(reply.Follows) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	fs := h.st.Get().ResourceFollows
	if len(reply.Follows) != 1 || reply.Follows[0].Turn != sent.Run || !reply.Follows[0].Saved || len(fs) != 1 || !fs[0].Auto || fs[0].From != 289 || fs[0].Grant != g.ID || len(v.l.sent()) != 0 {
		t.Fatal("直连没有按本轮用户原话创建对应追更", len(reply.Follows), len(fs))
	}
}

func TestChatFollowContinuous(t *testing.T) {
	for _, title := range []string{watchTitle + " EP289 1080p", watchTitle + " 第289集 1080p"} {
		h := newFollowFixture(t, "auto", title, watchTitle+" EP288 1080p", watchTitle+" S02E290 1080p")
		h.update(func(st *store.State) { f := &st.ResourceFollows[0]; f.Continuous = true; f.From = 289 })
		f := h.run()
		if f.Status != "sent" || len(h.l.sent()) != 1 || len(f.Done) != 1 || f.Done[0] != 289 {
			t.Errorf("年番单集 %s 状态 %s 送出 %d 次，记录 %v", title, f.Status, len(h.l.sent()), f.Done)
		}
	}
}

func TestChatFollowEditStart(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.update(func(st *store.State) { f := &st.ResourceFollows[0]; f.From = 0; f.Auto = false })
	r, g := h.topic("把《星川漫游》改成年番，自动下载到影视目录")
	h.svc.prepare(t.Context(), r, g, true)
	ps := h.svc.proposalsFor(r.origin.Scope)
	if len(ps) != 1 || ps[0].Action != "edit" || !ps[0].NeedsEpisode || !ps[0].Rule.Auto || !ps[0].Rule.Continuous || h.current().Auto {
		t.Fatal("从提醒改自动保存需要核对起始集")
	}
	p := ps[0]
	in := followInput{FollowRule: p.Rule, Rev: p.Rev, Scope: p.Scope, Proposal: p.Card}
	change := func() error {
		return h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), p.ID, "", in)
	}
	if change() == nil {
		t.Fatal("不能默许从头补集")
	}
	in.From = 8
	if err := change(); err != nil || !h.current().Auto || h.current().From != 8 {
		t.Fatal("核对后未按填写的起点保存", err)
	}
}

func TestChatFollowAuto(t *testing.T) {
	for _, name := range []string{"explicit", "queued", "delegated", "other", "rotate", "unknown", "two-seasons", "pack", "disable"} {
		t.Run(name, func(t *testing.T) {
			titles := []string{watchTitle + " EP288 1080p"}
			if name == "pack" {
				titles = []string{watchEpisode, watchTitle + " S01E08-E09 1080p"}
			}
			if name == "unknown" {
				titles = nil
			}
			if name == "two-seasons" {
				titles = []string{watchEpisode, watchTitle + " S02E01 1080p"}
			}
			h := newFollowFixture(t, "auto", titles...)
			h.update(func(st *store.State) { st.ResourceFollows = nil })
			h.allowChat(true)
			cmd := followExample
			if name == "two-seasons" {
				cmd = strings.Replace(cmd, "年番", "", 1)
			}
			r, g := h.topic(cmd)
			switch name {
			case "disable":
				h.update(func(st *store.State) { st.Hosts = false })
				h.allowChat(false)
				h.update(func(st *store.State) { st.Hosts = true })
				if len(h.ar.st.Get().ChatFollowPermits) > 0 {
					t.Fatal("关闭后许可重新生效")
				}
			case "rotate":
				h.allowChat(false)
				h.allowChat(true)
			case "delegated":
				r.follow.delegated = true
			case "other":
				r.peers[0].Instance = "first"
			}
			h.svc.prepare(t.Context(), r, g, name != "queued")
			rows := h.svc.proposalsFor(r.origin.Scope)
			if len(rows) != 1 {
				t.Fatal("未产生追更卡片")
			}
			p := rows[0]
			if (name == "unknown" || name == "two-seasons" || name == "pack") && (!p.NeedsEpisode || p.Rule.From != 0) {
				t.Fatal("不确定起点时应先核对", p.Rule.From)
			}
			if name == "explicit" {
				if !p.Saved || !h.current().Auto || h.current().From != 289 || !h.current().Continuous {
					t.Fatalf("年番自动追更未创建，最新 %d，起点 %d", p.Latest, p.Rule.From)
				}
				if f := h.run(); len(f.Results) > 0 || len(h.l.sent()) != 0 {
					t.Fatal("不应回补旧集")
				}
			} else if p.Saved || len(h.ar.st.Get().ResourceFollows) > 0 {
				t.Fatal("不应自动创建")
			}
		})
	}
}
