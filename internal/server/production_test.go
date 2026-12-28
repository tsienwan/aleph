package server

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

type productionFixture struct {
	c   *chat
	mux *http.ServeMux
}

func newProduction(t *testing.T) productionFixture {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	chats, err := store.OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := newChat(Options{Store: st, Chats: chats})
	m := http.NewServeMux()
	registerProduction(m, c)
	m.HandleFunc("GET /api/v1/chats/{id}", c.get)
	m.HandleFunc("POST /api/v1/chats/runs/{id}/approval", c.approve)
	m.HandleFunc("POST /api/v1/chats/runs/{id}/stop", c.stop)
	m.HandleFunc("POST /api/v1/drafts/{id}/confirm", c.confirmDraft)
	return productionFixture{c, m}
}

func (f productionFixture) call(path string, body any) *httptest.ResponseRecorder {
	method := "POST"
	b, _ := json.Marshal(body)
	if s, ok := body.(string); ok {
		b = []byte(s)
	}
	if body == nil {
		method, b = "GET", nil
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(b)))
	return w
}

func (f productionFixture) agents(t *testing.T, secrets ...string) []productionAgent {
	t.Helper()
	w := f.call("production/agents", nil)
	var out struct{ Agents []productionAgent }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Agents == nil {
		t.Fatal("助手目录不可用")
	}
	for _, s := range secrets {
		if s != "" && strings.Contains(w.Body.String(), s) {
			t.Fatal("目录包含内部字段")
		}
	}
	return out.Agents
}

func productionInput(agent string) productionTurn {
	return productionTurn{ID: randomID("m_"), Agent: agent, Platform: "xiaohongshu", Stage: "plan", Brief: "城市散步", Inputs: []string{}}
}

type productionAck struct{ Chat, Run string }

func (f productionFixture) send(t *testing.T, in productionTurn) productionAck {
	t.Helper()
	w := f.call("production/turns", in)
	var ack productionAck
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ack) != nil || ack.Run == "" || !localTopic.MatchString(ack.Chat) {
		t.Fatal("未取得对话和轮次", w.Code)
	}
	return ack
}

func (f productionFixture) wait(t *testing.T, in productionTurn, ack productionAck, state string) store.Chat {
	t.Helper()
	f.c.mu.Lock()
	ru := f.c.runs[ack.Run]
	f.c.mu.Unlock()
	if ru == nil {
		t.Fatal("轮次不存在")
	}
	select {
	case <-ru.settled:
	case <-time.After(4 * time.Second):
		t.Fatal("等待轮次结束超时")
	}
	w := f.call("chats/"+ack.Chat, nil)
	var v chatView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Run != "" ||
		len(v.Chat.Messages) != 2 || strings.Contains(w.Body.String(), "production_") {
		t.Fatal("会话详情格式不对或带有本机摘要")
	}
	u, a := v.Chat.Messages[0], v.Chat.Messages[1]
	if u.Role != "user" || u.ID != in.ID || a.Role != "assistant" || a.Proactive || a.Run != ack.Run || a.State != state {
		t.Fatal("首问、轮次或回答状态不对应", a.State)
	}
	ch, _ := f.c.o.Chats.Get(ack.Chat)
	if ch.ProductionTarget == "" || ch.ProductionRequest == "" || contactTopic(f.c.o.Store.Hermes(), ch) {
		t.Fatal("丢失了制作会话的身份限制")
	}
	return ch
}

func TestProductionInput(t *testing.T) {
	f := newProduction(t)
	base := productionInput(strings.Repeat("a", 64))
	for _, change := range []func(*productionTurn){
		func(x *productionTurn) { x.Agent = "hermes" },
		func(x *productionTurn) { x.ID = "m_a" },
		func(x *productionTurn) { x.Platform = "other" },
		func(x *productionTurn) { x.Stage = "publish" },
		func(x *productionTurn) { x.Stage = "copy" },
		func(x *productionTurn) { x.Inputs = nil },
		func(x *productionTurn) { x.Inputs = []string{"越级"} },
		func(x *productionTurn) { x.Brief = "\t" },
		func(x *productionTurn) { x.Brief = "内容\x00" },
		func(x *productionTurn) { x.Brief = strings.Repeat("字", 2001) },
		func(x *productionTurn) { x.Stage, x.Inputs = "copy", []string{strings.Repeat("字", 6001)} },
		func(x *productionTurn) { x.Stage, x.Inputs = "review", []string{"甲", "  ", "乙"} },
	} {
		in := base
		change(&in)
		if w := f.call("production/turns", in); w.Code != 400 {
			t.Fatal("非法阶段或素材没有拦截", w.Code)
		}
	}
	b, _ := json.Marshal(base)
	for _, tail := range []string{`,"stage":"plan"}`, `,"extra":true}`, `}{}`, `,"Agent":"x"}`} {
		if w := f.call("production/turns", string(b[:len(b)-1])+tail); w.Code != 400 {
			t.Fatal("额外字段没有拦截")
		}
	}
	if w := f.call("production/turns", base); w.Code != 409 || len(f.c.o.Chats.List()) != 0 {
		t.Fatal("未绑定也能发送")
	}
}

func TestProductionHermes(t *testing.T) {
	f := newProduction(t)
	key := rand.Text()
	id := func() string { return store.NewID() + store.NewID() }
	const endpoint = "https://media.example.com/agent-resources"
	dir := hermes.LinkDirectory{Version: 1, Binding: id(), Instance: id(), URL: endpoint, Targets: []hermes.LinkProfile{
		{Profile: "editor", Name: "编辑", Identity: id(), Online: true, State: "empty"},
		{Profile: "offline", Identity: id(), State: "empty"},
		{Profile: "bad", Identity: id(), State: "conflict", Online: true},
	}}
	var mu sync.Mutex
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plugins/aleph-link/targets":
			mu.Lock()
			defer mu.Unlock()
			json.NewEncoder(w).Encode(dir)
		case "/p/editor/v1/runs":
			calls.Add(1)
			var x struct {
				Input, Instructions string
				Session             string `json:"session_id"`
			}
			if json.NewDecoder(r.Body).Decode(&x) != nil || x.Instructions != productionGuide ||
				!strings.HasPrefix(x.Session, "aleph-c_") || !strings.Contains(x.Input, "城市散步") ||
				strings.Contains(x.Input, key) || r.Header.Get("Authorization") != "Bearer "+key {
				t.Error("接收身份或正文错误")
			}
			fmt.Fprint(w, `{"run_id":"unit"}`)
		case "/p/editor/v1/runs/unit/events":
			fmt.Fprint(w, "data: {\"event\":\"run.completed\",\"output\":\"备选路线\"}\n\n")
		default:
			t.Error("非预期助手、工具或接口")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	h := store.Hermes{URL: srv.URL, Key: key}
	b := store.HermesBinding{ID: dir.Binding, Instance: dir.Instance, Base: srv.URL, Endpoint: endpoint}
	if err := f.c.o.Store.Update(func(s *store.State) { s.Hermes, s.HermesBinding = h, b }); err != nil {
		t.Fatal(err)
	}
	list := f.agents(t, key, dir.Binding, dir.Instance, dir.Targets[0].Identity, srv.URL)
	if len(list) != 1 || list[0].Name != "编辑" || list[0].Profile != "editor" {
		t.Fatal("未按在线身份筛选")
	}
	in := productionInput(list[0].ID)
	// 重复点击和中断重试只能进入同一轮。
	replies := make(chan *httptest.ResponseRecorder, 6)
	for range cap(replies) {
		go func() { replies <- f.call("production/turns", in) }()
	}
	var ack productionAck
	for range cap(replies) {
		w := <-replies
		var a productionAck
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.Run == "" || ack.Run != "" && a != ack {
			t.Fatal("重复请求进入了不同轮次")
		}
		ack = a
	}
	ch := f.wait(t, in, ack, "completed")
	if f.send(t, in) != ack || calls.Load() != 1 || ch.Messages[1].Text != "备选路线" {
		t.Fatal("同轮重发或回复异常")
	}
	other := in
	other.Brief += "另一个话题"
	if w := f.call("production/turns", other); w.Code != 409 {
		t.Fatal("重用消息编号改写了请求")
	}
	mu.Lock()
	dir.Targets[0].Identity = id()
	mu.Unlock()
	if w := f.call("production/turns", in); w.Code != 409 || f.agents(t)[0].ID == in.Agent {
		t.Fatal("同名助手换人后复用旧编号")
	}
	mu.Lock()
	dir.Instance = id()
	mu.Unlock()
	if len(f.agents(t)) != 0 || calls.Load() != 1 {
		t.Fatal("切换实例后仍能发送")
	}
}

func TestProductionStages(t *testing.T) {
	f := newProduction(t)
	key := rand.Text()
	type wire struct {
		Input   string
		Session string `json:"session_id"`
	}
	inbox := make(chan wire, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plugins/aleph-link/targets":
			w.WriteHeader(404)
		case "/v1/runs":
			var x wire
			json.NewDecoder(r.Body).Decode(&x)
			inbox <- x
			fmt.Fprint(w, `{"run_id":"unit"}`)
		case "/v1/runs/unit/events":
			fmt.Fprint(w, "data: {\"event\":\"run.completed\",\"output\":\"内容\"}\n\n")
		default:
			t.Error("不应请求其他接口")
		}
	}))
	defer srv.Close()
	if err := f.c.o.Store.SetHermes(store.Hermes{URL: srv.URL, Key: key}); err != nil {
		t.Fatal(err)
	}
	list := f.agents(t, key)
	if len(list) != 1 || list[0].Profile != "" {
		t.Fatal("无插件时缺少默认助手")
	}
	seen := map[string]bool{}
	for _, platform := range []string{"xiaohongshu", "douyin", "bilibili", "tiktok", "post:城市周刊", "video:City Walk"} {
		for i, stage := range productionStages {
			in := productionInput(list[0].ID)
			in.Platform, in.Stage = platform, stage
			for n := range i {
				in.Inputs = append(in.Inputs, productionLabels[n]+strings.Repeat("字", 5996))
			}
			ack := f.send(t, in)
			ch := f.wait(t, in, ack, "completed")
			x := <-inbox
			if x.Session != "aleph-"+ack.Chat || seen[x.Session] || !strings.Contains(x.Input, productionGuide) ||
				strings.Count(x.Input, "```draft") != map[bool]int{true: 1}[stage == "final"] ||
				(stage == "final") != (ch.Messages[0].Draft == platform) {
				t.Fatal("上下文串用或成稿格式不对")
			}
			seen[x.Session] = true
			for _, material := range in.Inputs {
				if !strings.Contains(x.Input, material) {
					t.Fatal("前序材料被截断")
				}
			}
			want := "分镜"
			if platform == "xiaohongshu" || platform == "post:城市周刊" {
				want = "逐图"
			}
			if stage == "visual" && !strings.Contains(x.Input, want) {
				t.Fatal("没有区分画面方案")
			}
		}
	}
}

func TestProductionApprovalAndStop(t *testing.T) {
	for _, action := range []string{"deny", "stop"} {
		t.Run(action, func(t *testing.T) {
			f := newProduction(t)
			decision := make(chan string, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/plugins/aleph-link/targets":
					w.WriteHeader(404)
				case "/v1/runs":
					fmt.Fprint(w, `{"run_id":"unit"}`)
				case "/v1/runs/unit/events":
					fmt.Fprint(w, "data: {\"event\":\"approval.request\",\"prompt_id\":\"one\",\"command\":\"测试\"}\n\n")
					w.(http.Flusher).Flush()
					select {
					case d := <-decision:
						if d != action {
							t.Error("审批未按请求处理")
						}
						if d == "stop" {
							fmt.Fprint(w, "data: {\"event\":\"run.cancelled\"}\n\n")
						} else {
							fmt.Fprint(w, "data: {\"event\":\"run.failed\",\"error\":\"拒绝\"}\n\n")
						}
					case <-r.Context().Done():
					case <-time.After(4 * time.Second):
						t.Error("等待审批请求超时")
					}
				case "/v1/runs/unit/approval":
					var b struct {
						Choice  string
						Request string `json:"request_id"`
					}
					if json.NewDecoder(r.Body).Decode(&b) != nil || b.Request != "one" {
						t.Error("审批对象不一致")
					}
					decision <- b.Choice
				case "/v1/runs/unit/stop":
					decision <- "stop"
				default:
					t.Error("意料外请求")
				}
			}))
			defer srv.Close()
			h := store.Hermes{URL: srv.URL, Key: rand.Text()}
			st := f.c.o.Store
			if err := st.SetHermes(h); err != nil {
				t.Fatal(err)
			}
			in := productionInput(f.agents(t)[0].ID)
			ack := f.send(t, in)
			f.c.mu.Lock()
			ru := f.c.runs[ack.Run]
			f.c.mu.Unlock()
			for {
				v, changed := ru.snapshot()
				if v.State != "running" {
					t.Fatal("未等待用户的明确决定")
				}
				if v.Approval != nil && v.Approval.ID == "one" {
					break
				}
				select {
				case <-changed:
				case <-time.After(2 * time.Second):
					t.Fatal("没有收到审批")
				}
			}
			path := "chats/runs/" + ack.Run + "/"
			if err := st.SetHermes(store.Hermes{URL: srv.URL, Key: rand.Text()}); err != nil {
				t.Fatal(err)
			}
			if w := f.call(path+"approval", `{"id":"one","choice":"once"}`); w.Code != 409 {
				t.Fatal("新凭据代收了旧审批")
			}
			if err := st.SetHermes(h); err != nil {
				t.Fatal(err)
			}
			if action == "deny" {
				if w := f.call(path+"approval", `{"id":"one","choice":"deny"}`); w.Code != 200 {
					t.Fatal("拒绝审批失败")
				}
				f.wait(t, in, ack, "failed")
			} else {
				if w := f.call(path+"stop", `{}`); w.Code != 200 {
					t.Fatal("停止失败")
				}
				f.wait(t, in, ack, "cancelled")
			}
		})
	}
}

func TestProductionBoundPublish(t *testing.T) {
	for _, kind := range []string{"codex", "openclaw"} {
		t.Run(kind, func(t *testing.T) {
			f := newProduction(t)
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch r.URL.Path {
				case "/v1/turns":
					fmt.Fprintln(w, `{"type":"item.completed","item":{"type":"agent_message","text":"草稿"}}`)
					fmt.Fprintln(w, `{"type":"turn.completed"}`)
				case "/v1/chat/completions":
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"草稿\"}}]}\n\ndata: [DONE]\n\n")
				default:
					t.Error("非预期请求")
				}
			}))
			defer srv.Close()
			st := f.c.o.Store
			set := st.SetCodex
			if kind == "openclaw" {
				set = st.SetOpenClaw
			}
			if err := set(store.AgentConn{URL: srv.URL, Key: rand.Text()}); err != nil {
				t.Fatal(err)
			}
			in := productionInput(f.agents(t)[0].ID)
			in.Stage, in.Inputs = "final", []string{"选题", "文案", "分镜", "审核"}
			if kind == "codex" {
				x := in
				long := strings.Repeat("文", 6000)
				x.Inputs = []string{long, long, long, long}
				if w := f.call("production/turns", x); w.Code != 400 || len(f.c.o.Chats.List()) != 0 {
					t.Fatal("超出节点限制的输入不应截短或发送")
				}
			}
			ack := f.send(t, in)
			ch := f.wait(t, in, ack, "completed")
			if ch.Agent != kind || ch.Messages[1].Text != "草稿" {
				t.Fatal("直连回复未进入对应会话")
			}
			d := store.Draft{ID: randomID("d_"), Chat: ack.Chat, Status: "draft", Platform: in.Platform, Body: "请核对再发", Ver: randomID("")}
			if err := f.c.o.Drafts.Put(d); err != nil {
				t.Fatal(err)
			}
			if err := set(store.AgentConn{URL: srv.URL, Key: rand.Text()}); err != nil {
				t.Fatal(err)
			}
			if w := f.call("production/turns", in); w.Code != 409 {
				t.Fatal("密钥更换后仍接受原目标")
			}
			if w := f.call("drafts/"+d.ID+"/confirm", map[string]string{"ver": d.Ver}); w.Code != 409 {
				t.Fatal("确认发布转交给了新服务")
			}
			if got, _ := f.c.o.Drafts.Get(d.ID); got.Status != "draft" || calls.Load() != 1 {
				t.Fatal("目标切换后不应确认或发送")
			}
		})
	}
}

func TestProductionBackup(t *testing.T) {
	f := newProduction(t)
	st := f.c.o.Store
	conn := store.AgentConn{URL: "https://node.example.com", Key: rand.Text()}
	if err := st.SetCodex(conn); err != nil {
		t.Fatal(err)
	}
	a := f.c.productionAgents(t.Context(), "codex")[0]
	ch := store.Chat{ID: randomID("c_"), Agent: "codex", ProductionTarget: a.target, ProductionRequest: rand.Text()}
	if err := f.c.o.Chats.Put(ch); err != nil {
		t.Fatal(err)
	}
	data := store.Data{Store: st, Chats: f.c.o.Chats, Drafts: f.c.o.Drafts}
	raw, err := data.Pack("test", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if orig, _ := data.Chats.Get(ch.ID); orig.ProductionTarget != ch.ProductionTarget {
		t.Fatal("打包改变了本机绑定")
	}
	p, err := store.Unpack(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := data.Restore(p); err != nil {
		t.Fatal(err)
	}
	x, ok := data.Chats.Get(ch.ID)
	if !ok || x.ProductionTarget == "" || x.ProductionTarget == ch.ProductionTarget || x.ProductionRequest != "" {
		t.Fatal("备份未清除摘要或恢复后绕过绑定")
	}
	if _, ok := f.c.productionConn(t.Context(), x.Agent, "", x.ProductionTarget); ok {
		t.Fatal("恢复的会话错误地绑定到了当前服务")
	}
}

func TestProductionNoFallback(t *testing.T) {
	f := newProduction(t)
	st := f.c.o.Store
	var status atomic.Int32
	var swapped atomic.Bool
	var sent atomic.Int32
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		w.WriteHeader(404)
	}))
	defer next.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/plugins/aleph-link/targets" {
			sent.Add(1)
		}
		if swapped.Load() {
			if err := st.SetHermes(store.Hermes{URL: next.URL, Key: rand.Text()}); err != nil {
				t.Error(err)
			}
		}
		w.WriteHeader(int(status.Load()))
	}))
	defer first.Close()
	if err := st.Update(func(s *store.State) {
		s.Hermes = store.Hermes{URL: first.URL, Key: rand.Text()}
		s.ResourceLinks = []store.ResourceLink{{Kind: "plugin", URL: next.URL, Key: rand.Text()}}
	}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []int32{200, 401, 403, 503} {
		status.Store(code)
		if len(f.agents(t)) != 0 {
			t.Fatal("认证失败或目录异常不能回退到默认助手")
		}
	}
	status.Store(404)
	in := productionInput(f.agents(t)[0].ID)
	swapped.Store(true)
	if w := f.call("production/turns", in); w.Code != 409 || sent.Load() != 0 || len(f.c.o.Chats.List()) != 0 {
		t.Fatal("目录核对中切换的服务接到了原消息，或访问了其他资源实例")
	}
}
