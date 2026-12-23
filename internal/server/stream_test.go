package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

// liveRun 起一个只有事件流接口的服务，里面有一轮正在回答的 r1。
func liveRun(t *testing.T) (*run, string) {
	t.Helper()
	ru := &run{view: RunView{ID: "r1", Chat: "c1", State: "running"}, changed: make(chan struct{})}
	c := &chat{runs: map[string]*run{"r1": ru}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /runs/{id}/stream", c.stream)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return ru, srv.URL + "/runs/r1/stream"
}

// frame 是事件流里的一条：整份的 RunView，或者带着 add 的增量。
type frame struct {
	RunView
	Add *struct{ Text, Think string }
	Run *RunView

	size int
}

// listener 像页面那样订阅：收到增量就接到上一次的样子后面。
type listener struct {
	t    *testing.T
	body *bufio.Reader
	stop func()
	last *RunView
	size int // 一共收了多少字节
}

func listen(t *testing.T, url string) *listener {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" || res.Header.Get("Content-Encoding") != "" {
		t.Fatalf("事件流的响应头不对：%v", res.Header)
	}
	stop := func() { res.Body.Close() }
	t.Cleanup(stop)
	return &listener{t: t, body: bufio.NewReader(res.Body), stop: stop}
}

// next 读一条并拼好。
func (l *listener) next() frame {
	l.t.Helper()
	for {
		line, err := l.body.ReadString('\n')
		if err != nil {
			l.t.Fatalf("事件流断了：%v", err)
		}
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data: ")
		if !ok {
			continue
		}
		f := frame{size: len(data)}
		if err := json.Unmarshal([]byte(data), &f); err != nil {
			l.t.Fatal(err)
		}
		l.size += f.size
		v := f.RunView
		if f.Add != nil {
			if l.last == nil {
				l.t.Fatal("新连接的第一条应该是整份")
			}
			v = *f.Run
			v.Text, v.Think = l.last.Text+f.Add.Text, l.last.Think+f.Add.Think
			if v.Tools == nil {
				v.Tools = l.last.Tools
			}
		}
		l.last = &v
		return f
	}
}

// until 一直读到拼出来的样子满足 ok，返回最后那一条。
func (l *listener) until(ok func(RunView) bool) frame {
	l.t.Helper()
	for {
		if f := l.next(); ok(*l.last) {
			return f
		}
	}
}

func say(ru *run, kind string, kv ...any) {
	raw := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		raw[kv[i].(string)] = kv[i+1]
	}
	apply(ru, hermes.Event{Type: kind, Raw: raw})
}

func sameView(t *testing.T, got, want RunView) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("拼出来的和后端记的不一样：\n%s\n%s", g, w)
	}
}

// 页面说了自己会拼（delta=1）：第一次和最后一次发整份，中间只发新增的那一截，拼出来和后端记的一样。
func TestStreamDelta(t *testing.T) {
	ru, url := liveRun(t)
	say(ru, "reasoning.delta", "delta", "先想想")
	for i := range 12 {
		id := fmt.Sprintf("t%d", i)
		say(ru, "tool.started", "tool", "terminal", "tool_call_id", id, "preview", strings.Repeat("预", 200))
		say(ru, "tool.completed", "tool", "terminal", "tool_call_id", id, "preview", strings.Repeat("果", 500))
	}
	l := listen(t, url+"?delta=1")
	if f := l.next(); f.Add != nil || len(f.Tools) != 12 || f.Think != "先想想" {
		t.Fatalf("第一条应该是整份：%+v", f)
	}
	// 文字和思考各长一截：只带新的，工具没变就不带
	say(ru, "message.delta", "delta", "你好，")
	say(ru, "reasoning.delta", "delta", "，再看看")
	f := l.until(func(v RunView) bool { return v.Think == "先想想，再看看" })
	if f.Add == nil || f.Run.Text != "" || f.Run.Think != "" || f.Run.Tools != nil || f.size > 300 {
		t.Fatalf("中间应该只发新增的，得到 %d 字节：%+v", f.size, f)
	}
	now, _ := ru.snapshot()
	sameView(t, *l.last, now)
	// 工具变了就带上全部工具；审批每次都是现在的样子
	say(ru, "tool.started", "tool", "terminal", "tool_call_id", "t12", "preview", "ls")
	say(ru, "approval.request", "prompt_id", "p1", "command", "rm x")
	f = l.until(func(v RunView) bool { return v.Approval != nil })
	if f.Add == nil || f.Add.Text != "" || len(l.last.Tools) != 13 || l.last.Approval.Command != "rm x" {
		t.Fatalf("工具和审批没带过来：%+v", f)
	}
	say(ru, "approval.settled", "prompt_id", "p1")
	say(ru, "message.delta", "delta", "世界🌻")
	l.until(func(v RunView) bool { return strings.HasSuffix(v.Text, "🌻") })
	now, _ = ru.snapshot()
	sameView(t, *l.last, now)
	if now.Approval != nil || now.Text != "你好，世界🌻" {
		t.Fatalf("后端记的不对：%+v", now)
	}

	// 中途断开再连：新的连接从整份开始，接着拼也一样
	l.stop()
	say(ru, "message.delta", "delta", "。断开时说的。")
	l = listen(t, url+"?delta=1")
	if f := l.next(); f.Add != nil || f.Text != "你好，世界🌻。断开时说的。" || len(f.Tools) != 13 {
		t.Fatalf("重新连上应该先收到整份：%+v", f)
	}
	say(ru, "message.delta", "delta", "接着说")
	if f := l.until(func(v RunView) bool { return strings.HasSuffix(v.Text, "接着说") }); f.Add == nil {
		t.Fatal("重新连上以后也应该发增量")
	}
	// 结束时换成定稿（和前面流出来的不是一回事）：发整份，然后关掉
	say(ru, "run.completed", "output", "定稿")
	f = l.until(func(v RunView) bool { return v.State != "running" })
	now, _ = ru.snapshot()
	if f.Add != nil || f.Text != "定稿" {
		t.Fatalf("最后一条应该是整份：%+v", f)
	}
	sameView(t, *l.last, now)
	if _, err := l.body.ReadString('x'); err == nil {
		t.Fatal("结束以后事件流应该关掉")
	}
}

// 没说自己会拼的（升级以后还没刷新的旧页面）照旧每次收整份，不会停在“正在回答…”。
func TestStreamWhole(t *testing.T) {
	ru, url := liveRun(t)
	l := listen(t, url)
	l.next()
	for _, s := range []string{"一", "二", "三"} {
		say(ru, "message.delta", "delta", s)
		f := l.until(func(v RunView) bool { return strings.HasSuffix(v.Text, s) })
		now, _ := ru.snapshot()
		if f.Add != nil || f.Run != nil || f.Text != now.Text || f.State != "running" || f.Tools == nil {
			t.Fatalf("应该是整份：%+v", f)
		}
	}
	say(ru, "run.completed")
	if f := l.until(func(v RunView) bool { return v.State == "completed" }); f.Text != "一二三" {
		t.Fatalf("最后一条不对：%+v", f)
	}
}

// 长回答：边说边收，最后拼出来的一个字不差，流量是增量的量级，不是整份乘以次数。
func TestStreamDeltaLong(t *testing.T) {
	ru, url := liveRun(t)
	say(ru, "tool.started", "tool", "terminal", "tool_call_id", "t", "preview", strings.Repeat("预", 400))
	l := listen(t, url+"?delta=1")
	l.next()
	var want strings.Builder
	n := 0
	for i := range 8 {
		for j := range 50 {
			s := fmt.Sprintf("第%d段第%d句，", i, j)
			want.WriteString(s)
			say(ru, "message.delta", "delta", s)
		}
		l.until(func(v RunView) bool { return v.Text == want.String() })
		n++
	}
	if whole := len(want.String()); l.size > whole*3 { // 每次重发整份时是六倍多
		t.Fatalf("回答一共 %d 字节，%d 次推送收了 %d 字节", whole, n, l.size)
	}
	now, _ := ru.snapshot()
	sameView(t, *l.last, now)
}

// 回答存进会话以后、收尾之前读会话：不能既给出这条回答，又说这一轮还在跑，不然页面上会出现两遍。
func TestChatReadWhileWrapping(t *testing.T) {
	chats, err := store.OpenChats(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ru := &run{view: RunView{ID: "r1", Chat: "c1", State: "running"}, changed: make(chan struct{})}
	c := &chat{o: Options{Chats: chats}, runs: map[string]*run{"r1": ru}, busy: map[string]string{"c1": "r1"}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /chats/{id}", c.get)
	read := func() (run string, n int) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/chats/c1", nil))
		var out struct {
			Chat store.Chat
			Run  string
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err, rec.Body)
		}
		return out.Run, len(out.Chat.Messages)
	}
	put := func(roles ...string) {
		t.Helper()
		ch := store.Chat{ID: "c1", Agent: "hermes"}
		for _, r := range roles {
			ch.Messages = append(ch.Messages, store.Message{Role: r, Text: "一段话"})
		}
		if err := chats.Put(ch); err != nil {
			t.Fatal(err)
		}
	}
	put("user", "assistant", "user")
	if run, n := read(); run != "r1" || n != 3 {
		t.Fatalf("还在回答时要说出是哪一轮：%q，%d 条", run, n)
	}
	ru.update(func(v *RunView) { v.State = "completed" })
	if run, _ := read(); run != "r1" {
		t.Fatalf("答完了但还没存进会话时，页面要靠这一轮拿到结尾：%q", run)
	}
	put("user", "assistant", "user", "assistant")
	if run, n := read(); run != "" || n != 4 {
		t.Fatalf("已经存进会话了，不该再说还在跑：%q，%d 条", run, n)
	}
}
