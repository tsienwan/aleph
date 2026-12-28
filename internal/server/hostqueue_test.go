package server

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

func init() { linkPoll = 15 * time.Millisecond }

// cueHostower 是听测试指挥的 Hostower：只有一个会话 ch-1，上一条没答完时不收新的，什么时候答完由测试说。
type cueHostower struct {
	*httptest.Server
	mu    sync.Mutex
	turns []map[string]any
	sent  []string // 收下的每一条的正文
	calls int
	fail  map[string]int // “方法 路径” → 状态码
	lose  bool           // 收下以后不给回应，直接断开
	after int            // 不为 0 时，收下以后回这个状态码：前面的代理等不及了
}

func newCueHostower(t *testing.T) *cueHostower {
	f := &cueHostower{fail: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p := strings.TrimPrefix(r.URL.Path, "/chatlink/v1")
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		say := func(status int, v any) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(v)
		}
		if status := f.fail[r.Method+" "+p]; status != 0 {
			say(status, map[string]any{"error": "Hostower 说的原因"})
			return
		}
		chat := func() map[string]any {
			return map[string]any{"id": "ch-1", "title": "看看磁盘", "turns": f.turns,
				"peers": []hostower.Peer{{Host: "web-1", Kind: "claude"}}}
		}
		switch r.Method + " " + p {
		case "GET /chats":
			say(200, map[string]any{"chats": []any{}})
		case "GET /chats/ch-1":
			say(200, chat())
		case "POST /chats":
			if f.busy() {
				say(409, map[string]any{"error": "上一条还没回复完，等它结束再发"})
				return
			}
			var in struct{ Text string }
			json.Unmarshal(body, &in)
			f.sent = append(f.sent, string(body))
			reply := map[string]any{"host": "web-1", "kind": "claude", "request": fmt.Sprintf("rq_%d", len(f.sent)), "state": "running", "start": time.Now().Add(-90 * time.Second)}
			f.turns = append(f.turns, map[string]any{"text": in.Text, "at": time.Now(), "replies": []map[string]any{reply}})
			if f.lose {
				panic(http.ErrAbortHandler)
			}
			if f.after != 0 {
				say(f.after, map[string]any{})
				return
			}
			say(200, map[string]any{"chat": chat()})
		case "POST /chats/ch-1/stop":
			f.end("cancelled")
			say(200, map[string]any{"chat": chat()})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (h *harness) linkFar(f *cueHostower) {
	h.t.Helper()
	if err := h.st.Update(func(s *store.State) { s.Hostower, s.Hosts = store.Hostower{URL: f.URL, ChatToken: testChatToken}, true }); err != nil {
		h.t.Fatal(err)
	}
}

// busy、end 的调用方拿着 f.mu。
func (f *cueHostower) busy() bool {
	return len(f.turns) > 0 && f.turns[len(f.turns)-1]["replies"].([]map[string]any)[0]["state"] == "running"
}

func (f *cueHostower) end(state string) {
	r := f.turns[len(f.turns)-1]["replies"].([]map[string]any)[0]
	r["state"], r["text"], r["end"] = state, "好了", time.Now()
}

func (f *cueHostower) finish(state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.end(state)
}

func (f *cueHostower) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func (f *cueHostower) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.turns))
	for i, x := range f.turns {
		out[i] = x["text"].(string)
	}
	return out
}

func (f *cueHostower) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type farQueue struct {
	Queued bool
	Queue  []store.HostQueued
	Held   string
	Text   string            `json:"held_text"`
	Item   *store.HostQueued `json:"item"`
	Chat   *struct {
		MessageIDs map[string]string `json:"message_ids"`
		Turns      []struct {
			Text    string
			Replies []struct{ Elapsed int64 }
		}
		Queue []store.HostQueued
		Held  string
		Text  string `json:"held_text"`
	}
}

func (h *harness) far(method, path, body string) farQueue {
	h.t.Helper()
	rec := h.do(method, "/api/v1/hostower/chats"+path, body)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("%s %s：%d %s", method, path, rec.Code, rec.Body)
	}
	var out farQueue
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func (h *harness) farSay(id, text string) farQueue {
	h.t.Helper()
	return h.far("POST", "", fmt.Sprintf(`{"id":%q,"chat":"ch-1","text":%q}`, id, text))
}

func (h *harness) farHeld(why string) farQueue {
	h.t.Helper()
	var got farQueue
	soon(h.t, "没有停在 "+why, func() bool {
		got = h.far("GET", "/ch-1", "")
		return got.Chat.Held == why
	})
	return got
}

// farLeft 等到队里只剩 n 条：那边收到了不等于这边记完了，测试收尾删目录时不能还在写。
func (h *harness) farLeft(n int) {
	h.t.Helper()
	soon(h.t, fmt.Sprintf("队里不是剩 %d 条", n), func() bool { return len(h.far("GET", "/ch-1", "").Chat.Queue) == n })
}

func farTexts(q []store.HostQueued) []string {
	out := []string{}
	for _, x := range q {
		out = append(out, x.Text)
	}
	return out
}

// 新会话、排队、重新读取和重复提交都按实际回执关联。文字完全相同的两条也能区分。
func TestFarMessageIDs(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	const first = `{"id":"m_aaaaaaaa","agents":[{"host":"web-1","kind":"claude"}],"text":" 找书 "}`
	want := map[string]string{"rq_1": "m_aaaaaaaa"}
	check := func(v farQueue) {
		t.Helper()
		if v.Chat == nil || !maps.Equal(v.Chat.MessageIDs, want) {
			t.Fatalf("消息关联不符，期望 %v，实际 %+v", want, v.Chat)
		}
	}
	check(h.far("POST", "", first))
	if f.asked() != 1 {
		t.Fatal("关联消息不应多发请求")
	}
	if v := h.farSay("m_bbbbbbbb", "找书"); !v.Queued {
		t.Fatal("第二条应当排队")
	}
	check(h.farSay("m_bbbbbbbb", "找书"))
	f.finish("ok")
	h.farLeft(0)
	f.finish("ok")
	want["rq_2"] = "m_bbbbbbbb"
	check(h.far("GET", "/ch-1", ""))
	check(h.far("POST", "", first))
	check(h.farSay("m_bbbbbbbb", "找书"))
	if got := f.texts(); !slices.Equal(got, []string{"找书", "找书"}) {
		t.Fatalf("重复提交多发了消息：%v", got)
	}
	want["rq_3"] = "m_cccccccc"
	check(h.farSay("m_cccccccc", "找书"))
	delete(want, "rq_3")
	check(h.far("POST", "/ch-1/stop", ""))
}

func TestFarMessageIdentity(t *testing.T) {
	conf := store.Hostower{URL: "https://example.com", ChatToken: store.NewID()}
	m := hostower.LinkMessage{Chat: "ch-1", Text: "找书"}
	fresh := func() *hostower.LinkChat {
		return &hostower.LinkChat{ID: m.Chat, Peers: []hostower.Peer{{Host: "web-1", Kind: "hermes", Profile: "books"}},
			Turns: []hostower.LinkTurn{{At: time.Unix(100, 1), Text: m.Text, Replies: []hostower.LinkReply{
				{Host: "web-1", Kind: "hermes", Profile: "books", Request: "rq_1", State: "ok"},
			}}}}
	}
	h := &ho{}
	h.hear(conf, "m_aaaaaaaa", m, fresh(), "")
	if h.messageIDs(conf, fresh())["rq_1"] != "m_aaaaaaaa" {
		t.Fatal("没有识别回执")
	}
	for name, change := range map[string]func(*hostower.LinkChat){
		"换会话":  func(c *hostower.LinkChat) { c.ID = "ch-2" },
		"群聊":   func(c *hostower.LinkChat) { c.Peers = append(c.Peers, c.Peers[0]) },
		"定时工作": func(c *hostower.LinkChat) { c.Turns[0].Auto = true },
		"主动消息": func(c *hostower.LinkChat) { c.Turns[0].Proactive = true },
		"汇总":   func(c *hostower.LinkChat) { c.Turns[0].Summary = true },
		"正文不符": func(c *hostower.LinkChat) { c.Turns[0].Text += "！" },
		"时间不符": func(c *hostower.LinkChat) { c.Turns[0].At = time.Unix(100, 2) },
		"换助手":  func(c *hostower.LinkChat) { c.Peers[0].Profile, c.Turns[0].Replies[0].Profile = "art", "art" },
		"代答":   func(c *hostower.LinkChat) { c.Turns[0].Replies[0].Host = "web-2" },
		"请求不符": func(c *hostower.LinkChat) { c.Turns[0].Replies[0].Request = "rq_2" },
		"请求重复": func(c *hostower.LinkChat) { c.Turns = append(c.Turns, c.Turns[0]) },
		"失败":   func(c *hostower.LinkChat) { c.Turns[0].Replies[0].State = "failed" },
	} {
		t.Run(name, func(t *testing.T) {
			c := fresh()
			change(c)
			if len(h.messageIDs(conf, c)) != 0 {
				t.Fatal("读回的会话和发送回执对不上")
			}
			other := &ho{}
			other.hear(conf, "m_aaaaaaaa", m, c, "")
			if len(other.messageIDs(conf, fresh())) != 0 {
				t.Fatal("不能靠后来的会话补回执")
			}
		})
	}
	changed := conf
	changed.URL = "https://other.example.com"
	if len(h.messageIDs(changed, fresh())) != 0 {
		t.Fatal("换了 Hostower 仍能读到原来的关联")
	}
	changed = conf
	changed.ChatToken = store.NewID()
	if len(h.messageIDs(changed, fresh())) != 0 {
		t.Fatal("换了会话令牌仍能读到原来的关联")
	}
	other := &ho{}
	other.hear(conf, "m_aaaaaaaa", m, fresh(), "没有保存成功")
	other.hear(conf, "m_bbbbbbbb", hostower.LinkMessage{Agents: []string{"web-2/hermes/books"}, Text: m.Text}, fresh(), "")
	if len(other.messageIDs(conf, fresh())) != 0 {
		t.Fatal("有警告或选错助手的回执不能关联")
	}
	later := fresh()
	later.Turns[0].At = time.Unix(110, 1)
	h.hear(conf, "m_bbbbbbbb", m, later, "")
	if len(h.messageIDs(conf, fresh())) != 0 || len(h.messageIDs(conf, later)) != 0 {
		t.Fatal("两个消息编号指向同一个请求")
	}
}

// 上一条没答完时替它排着，答完了才发下一条；发的时候选的模型、改文件、点名都照旧。没有排着的时候一次都不多问。
func TestFarQueue(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	if a := h.farSay("m_aaaaaaaa", "一"); a.Queued || a.Chat == nil || len(a.Chat.Queue) != 0 {
		t.Fatalf("没在回答时不排队：%+v", a)
	}
	n := f.asked()
	time.Sleep(6 * linkPoll)
	if f.asked() != n {
		t.Fatal("没有排着的时候不该去问 Hostower")
	}
	b := h.far("POST", "", `{"id":"m_bbbbbbbb","chat":"ch-1","text":"二","write":true,"provider":"p","model":"m1","effort":"high","to":[{"host":"web-1","kind":"claude"}]}`)
	c := h.farSay("m_cccccccc", "三")
	if !b.Queued || !c.Queued || c.Held != "" || !slices.Equal(farTexts(c.Queue), []string{"二", "三"}) {
		t.Fatalf("排队：%+v", c)
	}
	// 没收到回应再交一次：还是那一条
	if again := h.farSay("m_cccccccc", "三"); again.Chat == nil || len(again.Chat.Queue) != 2 {
		t.Fatalf("同一条又交一次：%+v", again)
	}
	time.Sleep(4 * linkPoll)
	if got := f.texts(); !slices.Equal(got, []string{"一"}) {
		t.Fatalf("上一条没答完就发了：%v", got)
	}
	f.finish("ok")
	soon(t, "答完以后没有接着发", func() bool { return len(f.texts()) == 2 })
	f.mu.Lock()
	sent := f.sent[1]
	f.mu.Unlock()
	if sent != `{"chat":"ch-1","to":["web-1/claude"],"text":"二","write":true,"provider":"p","model":"m1","effort":"high"}` {
		t.Fatalf("发出去的和当时选的不一样：%s", sent)
	}
	// 读到的会话和队伍对得上：同一条不会两边都有
	if v := h.far("GET", "/ch-1", ""); len(v.Chat.Turns) != 2 || !slices.Equal(farTexts(v.Chat.Queue), []string{"三"}) || v.Chat.Turns[1].Replies[0].Elapsed < 90_000 {
		t.Fatalf("发出第二条以后：%+v", v.Chat)
	}
	// 停下的只是正在答的这一条，排着的接着发
	h.far("POST", "/ch-1/stop", "")
	soon(t, "停下以后没有接着发", func() bool { return slices.Equal(f.texts(), []string{"一", "二", "三"}) })
	h.farLeft(0)
	f.finish("ok")
	n = f.asked()
	time.Sleep(6 * linkPoll)
	if f.asked() != n {
		t.Fatal("发完以后不该再去问 Hostower")
	}
}

// 没做成、那边报错、令牌没了：停住写明原因，不一直重试；点“接着发”或者再发一条就接着来。
func TestFarQueueHeld(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	h.farSay("m_aaaaaaaa", "一")
	h.farSay("m_bbbbbbbb", "二")
	h.farSay("m_cccccccc", "三")
	f.finish("denied")
	h.farHeld(holdFailed)
	n := f.asked()
	time.Sleep(6 * linkPoll)
	if f.asked() != n || len(f.texts()) != 1 {
		t.Fatal("停住以后不该再问、再发")
	}

	// 撤回一条，还回来的就是当时那条
	if x := h.far("DELETE", "/ch-1/queue/m_cccccccc", ""); x.Item == nil || x.Item.Text != "三" || !slices.Equal(farTexts(x.Queue), []string{"二"}) || x.Held != holdFailed {
		t.Fatalf("撤回：%+v", x)
	}
	if x := h.far("DELETE", "/ch-1/queue/m_cccccccc", ""); x.Item == nil || x.Item.Text != "三" { // 没收到回应又来一次
		t.Fatalf("又撤回一次：%+v", x)
	}
	if rec := h.do("DELETE", "/api/v1/hostower/chats/ch-1/queue/m_aaaaaaaa", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "queue_gone") {
		t.Fatalf("撤回已经没有的：%d %s", rec.Code, rec.Body)
	}

	// 那边不让发：停住，写着那边的原因，那条还在
	f.set(func() { f.fail["POST /chats"] = 403 })
	if x := h.far("POST", "/ch-1/queue/go", ""); x.Held != "" {
		t.Fatalf("接着发：%+v", x)
	}
	if x := h.farHeld("hostower_refused"); x.Chat.Text != "Hostower：Hostower 说的原因" || len(x.Chat.Queue) != 1 {
		t.Fatalf("报错停住：%+v", x.Chat)
	}
	// 再发一条新的：前面排着的先发
	f.set(func() { delete(f.fail, "POST /chats") })
	h.farSay("m_dddddddd", "四")
	soon(t, "没有接着发", func() bool { return slices.Equal(f.texts(), []string{"一", "二"}) })
	// “再试一次”的排在最前面
	h.far("POST", "", `{"id":"m_eeeeeeee","chat":"ch-1","text":"五","first":true}`)
	f.finish("ok")
	soon(t, "没有接着发", func() bool { return slices.Equal(f.texts(), []string{"一", "二", "五"}) })

	// 读会话一直出错：试几次就停
	// 收到上一条消息时队列可能还在落盘。先等到确实发生重试，再检查是否停住。
	f.set(func() {
		n = f.calls
		f.fail["GET /chats/ch-1"] = 500
	})
	soon(t, "没有重试到上限", func() bool { return f.asked() >= n+linkMisses })
	time.Sleep(5 * linkPoll)
	if got := f.asked() - n; got != linkMisses {
		t.Fatalf("读会话失败后请求了 %d 次，应该是 %d 次", got, linkMisses)
	}
	f.set(func() { delete(f.fail, "GET /chats/ch-1") })
	h.farHeld("hostower_error")
	// 会话在那边删了
	f.set(func() {
		n = f.calls
		f.fail["GET /chats/ch-1"] = 404
	})
	h.far("POST", "/ch-1/queue/go", "")
	soon(t, "没有读取已删除的会话", func() bool { return f.asked() > n })
	f.set(func() { delete(f.fail, "GET /chats/ch-1") })
	h.farHeld("hostower_gone")

	// 主机收起来了：一次都不问；再打开时还停着
	h.far("POST", "/ch-1/queue/go", "")
	h.do("PUT", "/api/v1/settings/hosts", `{"on":false}`)
	time.Sleep(4 * linkPoll)
	n = f.asked()
	time.Sleep(4 * linkPoll)
	if f.asked() != n {
		t.Fatal("主机收起来以后还在问")
	}
	h.do("PUT", "/api/v1/settings/hosts", `{"on":true}`)
	h.farHeld(holdOff)
}

// 发的时候断了、其实那边收下了：点“接着发”不会再发一遍。
func TestFarQueueUnsure(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	h.farSay("m_aaaaaaaa", "一")
	h.farSay("m_bbbbbbbb", "二")
	h.farSay("m_cccccccc", "三")
	f.set(func() {
		f.lose = true
		f.end("ok")
	})
	h.farHeld("hostower_unreachable")
	f.set(func() { f.lose = false })
	h.far("POST", "/ch-1/queue/go", "")
	soon(t, "没认出那条已经发出去了", func() bool {
		return slices.Equal(farTexts(h.far("GET", "/ch-1", "").Chat.Queue), []string{"三"})
	})
	f.finish("ok")
	soon(t, "没有接着发", func() bool { return len(f.texts()) == 3 })
	if got := f.texts(); !slices.Equal(got, []string{"一", "二", "三"}) {
		t.Fatalf("发重了：%v", got)
	}
	h.farLeft(0)
	if ids := h.far("GET", "/ch-1", "").Chat.MessageIDs; ids["rq_2"] != "" {
		t.Fatalf("没有收到发送回执，不该按正文关联消息：%v", ids)
	}
}

// 前面的代理回 502、其实那边收下了，中间还插进来一条定时工作自己发的：也不会再发一遍。
func TestFarQueueProxy(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	h.farSay("m_aaaaaaaa", "一")
	h.farSay("m_bbbbbbbb", "二")
	f.set(func() {
		f.after = 502
		f.end("ok")
	})
	h.farHeld("hostower_error")
	f.set(func() {
		f.after = 0
		f.end("ok")
		auto := map[string]any{"text": "早上好", "auto": true, "replies": []map[string]any{{"host": "web-1", "kind": "claude", "state": "ok"}}}
		f.turns = slices.Insert(f.turns, 1, auto)
	})
	h.far("POST", "/ch-1/queue/go", "")
	h.farLeft(0)
	if got := f.texts(); !slices.Equal(got, []string{"一", "早上好", "二"}) {
		t.Fatalf("发重了：%v", got)
	}
}

// 上一条没做成，点“接着发”时头一下正好没读到：等一会儿读到了照样接着发，不是又停回去。
func TestFarQueueAgain(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	h.farSay("m_aaaaaaaa", "一")
	h.farSay("m_bbbbbbbb", "二")
	f.finish("failed")
	h.farHeld(holdFailed)
	f.set(func() { f.fail["GET /chats/ch-1"] = 429 })
	n := f.asked()
	h.far("POST", "/ch-1/queue/go", "")
	soon(t, "没有去问", func() bool { return f.asked() > n })
	f.set(func() { delete(f.fail, "GET /chats/ch-1") })
	h.farLeft(0)
	if got := f.texts(); !slices.Equal(got, []string{"一", "二"}) {
		t.Fatalf("没有接着发：%v", got)
	}
}

// 那边说问得太频繁了：歇够一分钟再问，不连着问三次就停住，让你回来点“接着发”。
func TestFarQueueTooMany(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	h.farSay("m_aaaaaaaa", "一")
	h.farSay("m_bbbbbbbb", "二")
	f.set(func() {
		f.end("ok")
		f.fail["GET /chats/ch-1"] = 429
	})
	n := f.asked()
	soon(t, "没有去问", func() bool { return f.asked() > n })
	time.Sleep(8 * linkPoll)
	if got := f.asked(); got > n+1 {
		t.Fatalf("还在接着问：%d 次", got-n)
	}
	f.set(func() { delete(f.fail, "GET /chats/ch-1") })
	soon(t, "歇完没有接着发", func() bool { return slices.Equal(f.texts(), []string{"一", "二"}) })
	h.farLeft(0)
}

// 重启以后队伍还在，停着等你；排满了说清楚；换了一个 Hostower，以前排着的不算数。
func TestFarQueueKept(t *testing.T) {
	h := newHarness(t)
	f := newCueHostower(t)
	h.linkFar(f)
	h.farSay("m_aaaaaaaa", "一")
	for i := range store.MaxQueued {
		h.farSay(fmt.Sprintf("m_%08d", i), fmt.Sprint("排", i))
	}
	if rec := h.do("POST", "/api/v1/hostower/chats", `{"chat":"ch-1","text":"多了"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "queue_full") {
		t.Fatalf("排满了：%d %s", rec.Code, rec.Body)
	}
	b, _ := os.ReadFile(filepath.Join(h.dir, "hostqueue.json"))
	if !strings.HasPrefix(string(b), `{"version":1,`) || strings.Contains(string(b), testChatToken) {
		t.Fatalf("存下来的：%s", b)
	}

	h2 := *h
	st, err := store.Open(h.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	chats, err := store.OpenChats(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	h.do("PUT", "/api/v1/settings/hosts", `{"on":false}`) // 让原来那个停下来
	time.Sleep(4 * linkPoll)
	h2.au, h2.su, h2.h = build(Options{Version: "test", Store: st, Chats: chats})
	h2.st = st
	n := f.asked()
	time.Sleep(4 * linkPoll)
	if f.asked() != n {
		t.Fatal("重启以后不该自己去问")
	}
	v := h2.far("GET", "/ch-1", "")
	if v.Chat.Held != holdRestart || len(v.Chat.Queue) != store.MaxQueued || v.Chat.Queue[0].Text != "排0" {
		t.Fatalf("重启以后：%+v", v.Chat)
	}
	f.finish("ok")
	h2.far("POST", "/ch-1/queue/go", "")
	soon(t, "没有接着发", func() bool { return len(f.texts()) == 2 })
	h2.farLeft(store.MaxQueued - 1)

	g := newCueHostower(t)
	h2.linkFar(g)
	if v := h2.far("GET", "/ch-1", ""); len(v.Chat.Queue) != 0 || v.Chat.Held != "" {
		t.Fatalf("换了一个 Hostower 以后：%+v", v.Chat)
	}
}
