package server

import (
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

func setupContact(t *testing.T, h *harness, path string) contactView {
	t.Helper()
	res := h.do("GET", path, "")
	var v contactView
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &v) != nil || v.Enabled || !v.Available || v.Binding == "" {
		t.Fatalf("默认设置 %v %s", res.Code, res.Body)
	}
	v.Enabled, v.Interval, v.Timezone = true, 60, "UTC"
	v.QuietStart, v.QuietEnd = "", ""
	return v
}

func putContact(t *testing.T, h *harness, path string, v contactView, status int) contactView {
	t.Helper()
	data, _ := json.Marshal(v)
	res := h.do("PUT", path, string(data))
	var out contactView
	if res.Code != status || (status == 200 && (json.Unmarshal(res.Body.Bytes(), &out) != nil || v.Enabled != out.Enabled || out.Binding == v.Binding)) {
		t.Fatalf("保存设置返回 %d %s", res.Code, res.Body)
	}
	return out
}

type contactFixture struct {
	*harness
	p                                 *proactive
	when                              time.Time
	who                               string
	endpoint, instance, key, identity string
	calls                             atomic.Int32
	notifications                     atomic.Int32
	reply                             func(*contactFixture) string
}

func newContactFixture(t *testing.T) *contactFixture {
	h := newHarness(t)
	x := &contactFixture{harness: h, when: time.Now().Truncate(time.Second).UTC(), endpoint: "https://example.com/agent-resources", key: randomID(""), instance: store.NewID() + store.NewID(), identity: store.NewID() + store.NewID()}
	id := randomID("c_")
	x.who = id
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+x.key {
			t.Error("身份不匹配")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/plugins/aleph-link/targets":
			_ = json.NewEncoder(w).Encode(hermes.LinkDirectory{Proactive: true, Version: 1, Instance: x.instance, URL: x.endpoint, Targets: []hermes.LinkProfile{{Identity: x.identity, State: "empty", Profile: "reader", Online: true}}})
		case "/p/reader/api/sessions/aleph-" + id:
			fmt.Fprintf(w, "{\"object\":\"hermes.session\",\"session\":{\"id\":%q}}", "aleph-"+id)
		case "/plugins/aleph-link/proactive":
			x.calls.Add(1)
			var in hermes.CheckIn
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Identity != x.identity || in.URL != x.endpoint || in.Instance != x.instance || in.Profile != "reader" || len(in.History) != 2 || in.History[0].Text != "想读短篇" || in.History[1].Role != "assistant" {
				t.Error("推理输入越界或丢失")
			}
			text := "上次提过短篇，想听一个适合午休读的故事吗？"
			if x.reply != nil {
				text = x.reply(x)
			}
			topic := "chat"
			if text == "" {
				topic = ""
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"version": 1, "instance": in.Instance, "identity": in.Identity, "profile": in.Profile, "text": text, "topic": topic})
		default:
			t.Errorf("不应调用这个接口 %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	hc := store.Hermes{URL: f.URL, Key: x.key}
	if err := h.st.Update(func(s *store.State) {
		s.Hermes = hc
		s.HermesBinding = store.HermesBinding{Instance: x.instance, Endpoint: x.endpoint}
	}); err != nil {
		t.Fatal(err)
	}
	ch := store.Chat{Agent: "hermes", Bot: &store.Bot{Profile: "reader", Name: "读书"}, ID: id, Session: "aleph-" + id, Updated: x.when.Unix(), Messages: []store.Message{{Role: "user", Text: "密码和密钥不能发送"}, {Role: "user", Text: "想读短篇", At: x.when.Unix() - 40}, {Role: "assistant", State: "completed", Text: "先看这本短篇集。", At: x.when.Unix()}}}
	ch.HermesTarget = hermesChatTarget(hc, ch)
	if err := h.chats.Put(ch); err != nil {
		t.Fatal(err)
	}
	other := store.Chat{Agent: "hermes", ID: randomID("c_"), Updated: x.when.Unix() + 1, Messages: []store.Message{{Role: "user", Text: "主助手私有内容"}}}
	other.Session = "aleph-" + other.ID
	other.HermesTarget = hermesChatTarget(hc, other)
	if err := h.chats.Put(other); err != nil {
		t.Fatal(err)
	}
	x.p = &proactive{c: newChat(Options{Store: h.st, Chats: h.chats}), now: func() time.Time { return x.when }, notify: func(id, name string) {
		if id != x.who || name != "读书" {
			t.Error("通知发给了错误的话题")
		}
		x.notifications.Add(1)
	}}
	return x
}
func (x *contactFixture) enable(t *testing.T) contactView {
	path := "/api/v1/proactive?chat=" + x.who
	v := setupContact(t, x.harness, path)
	verifyNow(x.harness)
	saved := putContact(t, x.harness, path, v, 200)
	x.when = x.when.Add(61 * time.Minute)
	return saved
}

func TestProactiveDirect(t *testing.T) {
	x := newContactFixture(t)
	old := x.enable(t)
	putContact(t, x.harness, "/api/v1/proactive?bot=reader", old, 200)
	x.when = x.when.Add(time.Minute)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { x.p.tick(t.Context()) })
	}
	wg.Wait()
	if x.calls.Load() != 1 || x.notifications.Load() != 1 {
		t.Fatalf("重复或漏发 %d %d", x.calls.Load(), x.notifications.Load())
	}
	ch := x.view(x.who).Chat
	m := ch.Messages[len(ch.Messages)-1]
	if len(ch.Messages) != 4 || !m.Proactive || m.Role != "assistant" {
		t.Fatal("没有正确投递到会话")
	}
	ch.Messages = append(ch.Messages, store.Message{Role: "user", Text: "好呀"})
	turn := hermes.Turn{Text: "好呀", Guide: madeGuide}
	quoteProactive(ch, &turn)
	if !strings.Contains(turn.Text, m.Text) || !strings.HasSuffix(turn.Text, "好呀") || strings.Contains(turn.Guide, m.Text) || !strings.HasPrefix(turn.Guide, madeGuide) {
		t.Fatal("接话上下文必须作为引用留在输入里")
	}
	ch.Messages = append(ch.Messages, store.Message{Role: "assistant", Text: "聊一聊"}, store.Message{Role: "user", Text: "好的"})
	turn = hermes.Turn{Text: "好的"}
	quoteProactive(ch, &turn)
	if turn.Text != "好的" || turn.Guide != "" {
		t.Fatal("普通对话重复引用了主动消息")
	}
	if err := x.st.SetHermes(store.Hermes{URL: x.st.Hermes().URL, Key: randomID("")}); err != nil || len(x.st.Get().Proactive) > 0 {
		t.Fatal("换钥后残留授权")
	}
}

func TestProactiveSilentAndStale(t *testing.T) {
	for _, mode := range []string{"silent", "disable", "busy", "delete", "user", "otherInstance", "unsafe", "quiet", "stale"} {
		t.Run(mode, func(t *testing.T) {
			x := newContactFixture(t)
			v := x.enable(t)
			switch mode {
			case "otherInstance":
				x.identity = store.NewID() + store.NewID()
			case "stale":
				x.when = x.when.Add(15 * 24 * time.Hour)
			case "quiet":
				_ = x.st.Update(func(s *store.State) {
					s.Proactive[0].QuietStart = x.when.Add(time.Minute).Format("15:04")
					s.Proactive[0].QuietEnd = x.when.Add(time.Hour).Format("15:04")
				})
			}
			started, proceed := make(chan struct{}), make(chan struct{})
			x.reply = func(x *contactFixture) string {
				close(started)
				<-proceed
				if mode == "silent" {
					return ""
				}
				if mode == "unsafe" {
					return "<think>思考过程</think>"
				}
				return "聊一聊吧？"
			}
			ended := make(chan struct{})
			go func() { x.p.tick(t.Context()); close(ended) }()
			select {
			case <-started:
				switch mode {
				case "disable":
					v.Enabled = false
					putContact(t, x.harness, "/api/v1/proactive?bot=reader", v, 200)
				case "busy":
					x.p.c.mu.Lock()
					x.p.c.busy[x.who] = "active"
					x.p.c.mu.Unlock()
				case "delete":
					_ = x.chats.Delete(x.who)
				case "quiet":
					x.when = x.when.Add(time.Minute)
				case "user":
					_, _ = x.chats.Edit(x.who, func(c *store.Chat) error {
						c.Messages = append(c.Messages, store.Message{Role: "user", Text: "继续"})
						return nil
					})
				}
				close(proceed)
				<-ended
			case <-ended:
				if mode != "otherInstance" && mode != "stale" {
					t.Fatal("未开始推理")
				}
			}
			if x.notifications.Load() != 0 || x.st.Get().Proactive[0].Sent != 0 {
				t.Error("静默或过期后仍投递")
			}
			if ch, ok := x.chats.Get(x.who); ok && ch.Messages[len(ch.Messages)-1].Proactive {
				t.Error("污染会话")
			}
		})
	}
}

func TestProactivePrivateTurn(t *testing.T) {
	ch := store.Chat{Messages: []store.Message{
		{Role: "user", Text: "此前的话题"}, {Role: "assistant", Text: "好的"},
		{Role: "user", Text: "密码"}, {Role: "assistant", Text: "收到"},
		{Role: "user", Text: "最近的话题"}, {Role: "assistant", Text: "有的"},
	}}
	if got := recent(ch, time.UTC); len(got) != 2 || got[0].Text != "最近的话题" {
		t.Fatal("不能把敏感消息前后的片段拼在一起")
	}
	for _, who := range []string{"user", "assistant"} {
		x := newContactFixture(t)
		x.enable(t)
		if _, err := x.chats.Edit(x.who, func(ch *store.Chat) error {
			for _, role := range []string{"user", "assistant"} {
				text := "谢谢"
				if role == who {
					text = "不应复述密码"
				}
				ch.Messages = append(ch.Messages, store.Message{Role: role, Text: text, At: x.when.Add(-time.Hour).Unix(), State: "completed"})
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		x.p.tick(t.Context())
		if x.calls.Load() != 0 {
			t.Error("最近一轮不完整时仍推理", who)
		}
	}
}

func TestProactiveClock(t *testing.T) {
	v := store.Proactive{Contact: store.Contact{Enabled: true, Interval: 180, DailyLimit: 2, QuietStart: "22:00", QuietEnd: "08:00", Timezone: "Asia/Shanghai", Chat: true}}
	loc := contactLocation(v.Contact)
	invalid := v.Contact
	invalid.Timezone = "Invalid/Zone"
	if loc == nil || canContact(v, time.Now(), contactLocation(invalid)) {
		t.Fatal("时区不可用时必须跳过本轮")
	}
	for _, sample := range []struct {
		at   string
		want bool
	}{{"13:59", true}, {"14:00", false}, {"23:59", false}, {"00:00", true}} {
		at, _ := time.Parse("2006-01-02 15:04", "2026-02-03 "+sample.at)
		if got := canContact(v, at, loc); got != sample.want {
			t.Errorf("%s 得到 %v", sample.at, got)
		}
	}
	v.Day, v.Sent = "2026-02-03", 2
	if canContact(v, time.Date(2026, 2, 3, 3, 0, 0, 0, time.UTC), loc) || !canContact(v, time.Date(2026, 2, 4, 3, 0, 0, 0, time.UTC), loc) {
		t.Fatal("每日限额未随本地日期重置")
	}
	v.QuietStart, v.QuietEnd = "10:00", "12:00"
	if !quiet(v.Contact, time.Date(2026, 2, 3, 11, 15, 0, 0, time.UTC)) {
		t.Error("同日时段失效")
	}
	v.QuietStart = v.QuietEnd
	if validContact(v.Contact) {
		t.Fatal("不应接受相同起止时间")
	}
	v.QuietStart = ""
	if validContact(v.Contact) {
		t.Fatal("不应接受半个区间")
	}
}

func TestProactiveBinding(t *testing.T) {
	x := newContactFixture(t)
	path := "/api/v1/proactive?bot=reader"
	v := setupContact(t, x.harness, path)
	x.au.mu.Lock()
	clear(x.au.stepUp)
	x.au.mu.Unlock()
	putContact(t, x.harness, path, v, 403)
	verifyNow(x.harness)
	v.Timezone = "missing/zone"
	putContact(t, x.harness, path, v, 400)
	v.Timezone = "UTC"
	x.identity = store.NewID() + store.NewID()
	putContact(t, x.harness, path, v, 409)
	if len(x.st.Get().Proactive) != 0 {
		t.Fatal("页面未刷新，授权到了不同实例")
	}
}

func TestProactiveEmptySettings(t *testing.T) {
	x := newContactFixture(t)
	path := "/api/v1/proactive?bot=reader"
	v := setupContact(t, x.harness, path)
	verifyNow(x.harness)
	v.Enabled = false
	data, _ := json.Marshal(v)
	res := x.do("PUT", path, string(data))
	var unchanged contactView
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &unchanged) != nil ||
		unchanged.Binding != v.Binding || unchanged.Enabled || len(x.st.Get().Proactive) != 0 {
		t.Fatal("关闭未开启的助手不应返回无法使用的校验值")
	}
	v.Binding, v.Enabled = unchanged.Binding, true
	putContact(t, x.harness, path, v, 200)
	x.p.c.o.Chats = nil
	if _, ok := x.p.who(httptest.NewRequest("GET", "/api/v1/proactive?chat="+x.who, nil), x.st.Get()); ok {
		t.Fatal("没有会话存储时不允许按会话设置")
	}
}

func TestProactiveMissingInstance(t *testing.T) {
	x := newContactFixture(t)
	x.instance = ""
	res := x.do("GET", "/api/v1/proactive?bot=reader", "")
	var out contactView
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &out) != nil || out.Available {
		t.Fatal("缺少实例身份时不应提供主动沟通")
	}
	if _, _, err := hermes.New(x.st.Hermes().URL, x.key).CheckIn(t.Context(), hermes.CheckIn{Identity: x.identity}); err == nil || x.calls.Load() != 0 {
		t.Fatal("缺少实例身份时不应发起推理请求")
	}
}

func TestProactiveHostower(t *testing.T) {
	h := newHarness(t)
	key, proof := randomID(""), randomID("")
	a, b := digestFields("north"), digestFields("south")
	var calls, sends atomic.Int32
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("未限定到会话令牌")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/chatlink/v1/agents" {
			if r.URL.Query().Get("proactive") != "1" || r.URL.Query().Get("host") == "" || r.URL.Query().Get("profile") != "reader" {
				t.Error("没有限定主动查询范围")
			}
			rows := []map[string]any{}
			for host, id := range map[string]string{"north": a, "south": b} {
				rows = append(rows, map[string]any{"host": host, "profile": "reader", "kind": "hermes", "online": true, "container": true, "proactive_id": id})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"agents": rows})
			return
		}
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil || in["proactive_id"] != a || in["text"] != nil || in["history"] != nil {
			t.Error("跨主机或伪造历史")
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/chatlink/v1/proactive":
			calls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]string{"topic": "followup", "text": "昨天说的小说读完了吗？", "proof": proof, "chat": "chat-a"})
		case "/chatlink/v1/proactive/send":
			if in["proof"] != proof || in["until"] == nil {
				t.Error("缺少二次确认")
			}
			if sends.Add(1) == 1 {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"error":"话题已改变"}`)
				return
			}
			fmt.Fprint(w, "{\"chat\":\"chat-a\"}")
		default:
			t.Error("调用了普通会话接口")
		}
	}))
	defer f.Close()
	if err := h.st.Update(func(s *store.State) { s.Hosts = true; s.Hostower = store.Hostower{URL: f.URL, ChatToken: key} }); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/proactive?kind=hermes&profile=reader&host="
	verifyNow(h)
	v := setupContact(t, h, path+"north")
	putContact(t, h, path+"south", v, 409)
	putContact(t, h, path+"north", v, 200)
	_ = setupContact(t, h, path+"south")
	now := time.Now().UTC().Add(61 * time.Minute).Truncate(time.Minute)
	var got string
	p := proactive{c: newChat(Options{Store: h.st, Chats: h.chats}), hw: newHO(Options{Store: h.st, Chats: h.chats}), now: func() time.Time { return now }, notify: func(id, name string) { got = id }}
	p.tick(t.Context())
	if v := h.st.Get().Proactive[0]; v.Sent != 0 || v.Last != "" || got != "" || v.Next <= now.Unix() {
		t.Fatal("失效的提议占用了名额或没有保留下一轮检查时间")
	}
	p.tick(t.Context())
	if calls.Load() != 1 || sends.Load() != 1 {
		t.Fatal("提议被拒后立即重复推理")
	}
	now = now.Add(61 * time.Minute)
	p.tick(t.Context())
	if calls.Load() != 2 || sends.Load() != 2 || got != "h.chat-a" || len(h.chats.List()) != 0 {
		t.Fatal("未按主机隔离或未确认投递")
	}
	h.st.DisableHosts()
	if h.do("GET", path+"north", "").Code == 200 {
		t.Error("禁用主机后仍能访问")
	}
	now = now.Add(24 * time.Hour)
	p.tick(t.Context())
	if calls.Load() != 2 {
		t.Fatal("禁用主机后仍然调用")
	}
}
