package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// cueHermes 是听测试指挥的 Hermes：每一轮说什么、什么时候说完，都由测试用 cue 告诉它。
type cueHermes struct {
	*httptest.Server
	mu     sync.Mutex
	inputs []string                       // 每一轮收到的话（带图片时是整段 JSON）
	picks  []string                       // 每一轮的模型和思考强度
	tells  []string                       // 中途补的话
	lines  map[string]chan map[string]any // 每一轮要说的事件，按编号
	refuse int                            // 不为 0 时，发起一轮按它回错误
	steer  func(w http.ResponseWriter)    // 怎么回“现在就说”；空的是收下
	notes  map[string][]map[string]any    // 每一轮在它的会话里记成什么样；没有的就是读不到
	states map[string]string              // 每一轮的状态，重启时才用得着；没有的就是查不到
	did    []string                       // 收拾过哪几轮
	homes  []*harness                     // 重启以前的那几个 Aleph
}

func newCue(t *testing.T, h *harness) *cueHermes {
	f := &cueHermes{lines: map[string]chan map[string]any{}, notes: map[string][]map[string]any{}, states: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/v1/models":
			io.WriteString(w, `{"data":[]}`)
		case r.Method == "POST" && r.URL.Path == "/v1/runs":
			if f.refuse != 0 {
				w.WriteHeader(f.refuse)
				io.WriteString(w, `{"error":{"message":"模型出错了","code":"x"}}`)
				return
			}
			var in struct {
				Input   any
				Model   string
				Options struct {
					Effort string `json:"reasoning_effort"`
				} `json:"model_options"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			text, ok := in.Input.(string)
			if !ok {
				b, _ := json.Marshal(in.Input)
				text = string(b)
			}
			f.inputs, f.picks = append(f.inputs, text), append(f.picks, in.Model+"|"+in.Options.Effort)
			id := fmt.Sprintf("run-%d", len(f.inputs))
			f.lines[id] = make(chan map[string]any, 50)
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprintf(w, `{"run_id":%q}`, id)
		case len(p) == 3 && p[2] == "events":
			ch := f.lines[p[1]]
			f.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.(http.Flusher).Flush()
			for on := true; on; {
				select {
				case e := <-ch:
					b, _ := json.Marshal(e)
					fmt.Fprintf(w, "data: %s\n\n", b)
					w.(http.Flusher).Flush()
				case <-r.Context().Done():
					on = false // 说完了也不主动断开：Aleph 不该等它断
				}
			}
			f.mu.Lock()
		case r.Method == "GET" && len(p) == 2 && p[0] == "runs" && f.notes[p[1]] != nil:
			fmt.Fprintf(w, `{"status":"completed","session_id":"s-%s","created_at":1000.5}`, p[1])
		case r.Method == "GET" && len(p) == 2 && p[0] == "runs" && f.states[p[1]] != "":
			fmt.Fprintf(w, `{"status":%q,"admission_id":"adm-%s","execution_generation":3}`, f.states[p[1]], p[1])
		case len(p) == 3 && p[2] == "resolve-unknown":
			b, _ := io.ReadAll(r.Body)
			if want := `{"admission_id":"adm-` + p[1] + `","execution_generation":3}`; f.states[p[1]] != "unknown" || string(b) != want {
				w.WriteHeader(http.StatusConflict)
				io.WriteString(w, `{"error":{"message":"stale_generation","code":"stale_generation"}}`)
				return
			}
			f.states[p[1]] = "cancelled"
			f.did = append(f.did, "放开 "+p[1])
			io.WriteString(w, `{}`)
		case len(p) == 3 && p[2] == "cancel":
			f.did = append(f.did, "撤回 "+p[1])
			io.WriteString(w, `{}`)
		case strings.HasPrefix(r.URL.Path, "/api/sessions/s-"):
			run := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sessions/s-"), "/messages")
			json.NewEncoder(w).Encode(map[string]any{"data": append([]map[string]any{{"role": "user", "content": "以前说的", "timestamp": 900}}, f.notes[run]...)})
		case len(p) == 3 && p[2] == "stop":
			f.lines[p[1]] <- map[string]any{"event": "run.cancelled"}
			io.WriteString(w, `{}`)
		case len(p) == 3 && p[2] == "steer":
			var in struct{ Input string }
			json.NewDecoder(r.Body).Decode(&in)
			f.tells = append(f.tells, in.Input)
			if f.steer != nil {
				f.steer(w)
				return
			}
			io.WriteString(w, `{"accepted":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		for _, h := range append(f.homes, h) { // 等它们收完尾、不再写盘，数据目录才删得掉
			soon(t, "测试完了还在回答", func() bool {
				f.CloseClientConnections() // 还没说完的几轮一直连着，断开以后又查不到，就都结束了
				return !strings.Contains(h.do("GET", "/api/v1/chats", "").Body.String(), `"running":true`)
			})
		}
		f.Close()
	})
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"`+f.URL+`","key":"k"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	return f
}

// cue 让第 n 轮（从 1 数）说一件事；这一轮还没来时先等着。
func (f *cueHermes) cue(t *testing.T, n int, kind string, kv ...any) {
	t.Helper()
	e := map[string]any{"event": kind}
	for i := 0; i < len(kv); i += 2 {
		e[kv[i].(string)] = kv[i+1]
	}
	var ch chan map[string]any
	soon(t, fmt.Sprintf("第 %d 轮没有来", n), func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		ch = f.lines[fmt.Sprintf("run-%d", n)]
		return ch != nil
	})
	ch <- e
}

// note 说好第 n 轮在 Hermes 的会话里记成什么样，一条隔一秒。每条开头是谁说的：
// 我、它、插（中途补的，它在用工具时看到了）、用（它去用工具）、工（工具做完）。
func (f *cueHermes) note(n int, rows ...string) {
	var out []map[string]any
	for i, s := range rows {
		who, text, _ := strings.Cut(s, ":")
		m := map[string]any{"role": "user", "content": text, "timestamp": 1001 + i}
		switch who {
		case "它":
			m["role"] = "assistant"
		case "用":
			m["role"], m["tool_calls"] = "assistant", []any{map[string]any{"id": "x"}}
		case "工":
			m["role"] = "tool"
		case "插":
			m["content"], m["display_kind"] = "[OUT-OF-BAND USER MESSAGE — a direct message from the user]\n"+text+"\n[/OUT-OF-BAND USER MESSAGE]", "steer"
		}
		out = append(out, m)
	}
	f.mu.Lock()
	f.notes[fmt.Sprintf("run-%d", n)] = append(out, map[string]any{"role": "session_meta", "timestamp": 2000})
	f.mu.Unlock()
}

// restart 像 Hermes 重启：连着的都断开，第 n 轮它自己也说不清做完没有。
func (f *cueHermes) restart(n int) {
	f.mu.Lock()
	f.states[fmt.Sprintf("run-%d", n)] = "unknown"
	f.mu.Unlock()
	f.CloseClientConnections()
}

func (f *cueHermes) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.inputs)
}

func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

type sentReply struct {
	Chat, Run string
	Queued    bool
	Error     struct{ Code string }
}

func (h *harness) say(chat, id, text string) sentReply {
	h.t.Helper()
	b, _ := json.Marshal(map[string]any{"chat": chat, "id": id, "text": text})
	rec := h.do("POST", "/api/v1/chats/send", string(b))
	var out sentReply
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("发“%s”：%d %s", text, rec.Code, rec.Body)
	}
	return out
}

func (h *harness) view(chat string) chatView {
	h.t.Helper()
	var v chatView
	rec := h.do("GET", "/api/v1/chats/"+chat, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != http.StatusOK {
		h.t.Fatalf("读会话：%d %s", rec.Code, rec.Body)
	}
	return v
}

// peek 是一轮回答这一刻的样子。
func (h *harness) peek(run string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:8660/api/v1/chats/runs/"+run+"/stream", nil)
	req.AddCookie(h.cookie)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec.Body.String()
}

// line 把会话写成一行，好比对：我说的话、[回答:怎么结束的]，| 后面是还排着的，已经告诉它的前面有个 !。
func (v chatView) line() string {
	var out []string
	for _, m := range v.Chat.Messages {
		if m.Role == "user" {
			out = append(out, m.Text)
		} else {
			out = append(out, "["+m.Text+":"+m.State+"]")
		}
	}
	out = append(out, "|")
	for _, q := range v.Chat.Queue {
		if q.Told {
			q.Text = "!" + q.Text
		}
		out = append(out, q.Text)
	}
	return strings.Join(out, " ")
}

func (h *harness) want(chat, line, held string) chatView {
	h.t.Helper()
	var v chatView
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if v = h.view(chat); v.line() == line && v.Held == held {
			return v
		}
		if time.Now().After(end) {
			h.t.Fatalf("会话的样子不对：\n得到 %s（停着：%s）\n应该 %s（停着：%s）", v.line(), v.Held, line, held)
		}
	}
}

// reopen 用同一个数据目录再开一次，像 Aleph 重启。
func (h *harness) reopen(f *cueHermes) {
	h.t.Helper()
	old := *h
	f.homes = append(f.homes, &old)
	st, err := store.Open(h.dir, "")
	if err != nil {
		h.t.Fatal(err)
	}
	chats, err := store.OpenChats(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	h.au, h.su, h.h = build(Options{Version: "test", Store: st, Chats: chats})
	h.st, h.chats = st, chats
	if rec := h.do("GET", "/api/v1/chats", ""); rec.Code != http.StatusOK {
		h.t.Fatalf("重启以后读不到会话：%d %s", rec.Code, rec.Body)
	}
}

func TestQueue(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "m_aaaaaaaa", "一")
	if a.Queued || a.Run == "" {
		t.Fatalf("没在回答时不排队：%+v", a)
	}
	f.cue(t, 1, "message.delta", "delta", "答")
	b, c := h.say(a.Chat, "m_bbbbbbbb", "二"), h.say(a.Chat, "m_cccccccc", "三")
	if !b.Queued || !c.Queued || b.Run != a.Run {
		t.Fatalf("还在回答时要排队，并说出正在答的是哪一轮：%+v %+v", b, c)
	}
	// 没收到回应又发一次：不管已经发了还是排着，都只有一条
	if x, y := h.say(a.Chat, "m_bbbbbbbb", "二"), h.say("", "m_aaaaaaaa", "一"); x.Chat != a.Chat || y.Chat != a.Chat {
		t.Fatalf("重发的应该认出来：%+v %+v", x, y)
	}
	v := h.want(a.Chat, "一 | 二 三", "")
	if v.Run != a.Run {
		t.Fatalf("应该还在答第一条：%+v", v)
	}

	// 撤回一条：原样还回来
	rec := h.do("DELETE", "/api/v1/chats/"+a.Chat+"/queue/m_bbbbbbbb", "")
	var back struct {
		chatView
		Item store.Queued
	}
	json.Unmarshal(rec.Body.Bytes(), &back)
	if rec.Code != 200 || back.Item.Text != "二" || back.line() != "一 | 三" || back.Rev < v.Rev {
		t.Fatalf("撤回：%d %s", rec.Code, rec.Body)
	}
	// 页面没收到回应，又来撤回一次：照样还给它；没有的那条说清楚
	if rec := h.do("DELETE", "/api/v1/chats/"+a.Chat+"/queue/m_bbbbbbbb", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"item":{"id":"m_bbbbbbbb","text":"二"`) {
		t.Fatalf("又撤回一次：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", "/api/v1/chats/"+a.Chat+"/queue/m_aaaaaaaa", ""); rec.Code != 404 || !strings.Contains(rec.Body.String(), "queue_gone") {
		t.Fatalf("已经发出去的：%d %s", rec.Code, rec.Body)
	}
	h.say(a.Chat, "", "四")

	// 答完接着发下一条。结束的那一刻起，任何一次读到的都是“答完了、下一条已经在答”，没有中间的样子
	f.cue(t, 1, "run.completed", "output", "答完")
	var seen []string
	for seen == nil || seen[len(seen)-1] == "一 | 三 四" {
		v = h.view(a.Chat)
		if v.Run == "" || v.Held != "" {
			t.Fatalf("还有排着的，不该说没在答：%+v", v)
		}
		seen = append(seen, v.line())
	}
	if got := seen[len(seen)-1]; got != "一 [答完:completed] 三 | 四" || v.Run == a.Run {
		t.Fatalf("接着发的样子不对：%q %s", got, v.Run)
	}
	// 停下：只停正在答的，后面的接着发
	f.cue(t, 2, "message.delta", "delta", "说到一半")
	if rec := h.do("POST", "/api/v1/chats/runs/"+v.Run+"/stop", ""); rec.Code != 200 {
		t.Fatalf("停下：%d %s", rec.Code, rec.Body)
	}
	h.want(a.Chat, "一 [答完:completed] 三 [说到一半:cancelled] 四 |", "")
	f.cue(t, 3, "run.completed", "output", "好")
	v = h.want(a.Chat, "一 [答完:completed] 三 [说到一半:cancelled] 四 [好:completed] |", "")
	if v.Run != "" || !slices.Equal(f.got(), []string{"一", "三", "四"}) {
		t.Fatalf("Hermes 收到的顺序不对：%q %v", v.Run, f.got())
	}
	// 交出来的文件靠时间认是哪条回答的：同一秒里答完两条也不能一样
	if m := v.Chat.Messages; m[1].At >= m[3].At || m[3].At >= m[5].At {
		t.Fatalf("几条回答的时间要一条比一条晚：%+v", m)
	}
}

// 回答到一半 Hermes 重启了：那一轮它自己也说不清做完没有，不说一声的话，这个会话后面的它都不往下走。
func TestHermesRestart(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	did := func(want ...string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.Equal(f.did, want) {
			t.Fatalf("该收拾的是 %v，收拾了 %v", want, f.did)
		}
	}
	a := h.say("", "", "一")
	h.say(a.Chat, "", "二")
	f.cue(t, 1, "message.delta", "delta", "说到一半")
	soon(t, "没有收到", func() bool { return strings.Contains(h.peek(a.Run), "说到一半") })
	f.restart(1)
	v := h.want(a.Chat, "一 [说到一半:failed] | 二", "failed")
	if m := v.Chat.Messages[1]; m.Error != "Hermes 重启了，这一条没答完。" || v.Chat.Remote != "" {
		t.Fatalf("要写明原因：%+v", v.Chat)
	}
	did("放开 run-1")
	h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/go", "")
	f.cue(t, 2, "run.completed", "output", "好")
	h.want(a.Chat, "一 [说到一半:failed] 二 [好:completed] |", "")

	// Aleph 也一起重启了：再发一条时先收拾，再发起
	h.say(a.Chat, "", "三")
	soon(t, "没记下是哪一轮", func() bool { return h.view(a.Chat).Chat.Remote == "run-3" })
	h.reopen(f)
	f.mu.Lock()
	f.states["run-3"] = "unknown"
	f.mu.Unlock()
	h.say(a.Chat, "", "四")
	did("放开 run-1", "放开 run-3")
	f.cue(t, 4, "run.completed", "output", "好")
	if v := h.want(a.Chat, "一 [说到一半:failed] 二 [好:completed] 三 四 [好:completed] |", ""); v.Chat.Remote != "" {
		t.Fatalf("知道怎么结束的就不用再记着：%+v", v.Chat)
	}

	// 不知道是哪一轮挡着的：它说没做成的这一条其实还排着，要撤回来
	h.say(a.Chat, "", "五")
	f.cue(t, 5, "run.failed", "error", "unknown_execution")
	v = h.want(a.Chat, "一 [说到一半:failed] 二 [好:completed] 三 四 [好:completed] 五 [:failed] |", "")
	if m := v.Chat.Messages; !strings.Contains(m[len(m)-1].Error, "请开一个新话题") {
		t.Fatalf("要说清楚怎么办：%+v", m[len(m)-1])
	}
	did("放开 run-1", "放开 run-3", "撤回 run-5")
}

// 发的时候 Hermes 没开着：写进会话的原因要看得懂，不能是带着地址的英文原文。
func TestHermesOff(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "一")
	f.cue(t, 1, "run.completed", "output", "好")
	h.want(a.Chat, "一 [好:completed] |", "")
	f.Close()
	h.do("POST", "/api/v1/chats/send", `{"chat":"`+a.Chat+`","text":"二"}`)
	if m := h.want(a.Chat, "一 [好:completed] 二 [:failed] |", "").Chat.Messages; m[3].Error != "连不上 Hermes，它可能没开着，或者正在重启。" {
		t.Fatalf("原因写的是：%s", m[3].Error)
	}
}

// 排着的每一条都按发的时候选的来，附件也一样；满了要说清楚。
func TestQueuePicks(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	req := httptest.NewRequest("PUT", "http://127.0.0.1:8660/api/v1/chats/files?name=a.png", strings.NewReader("\x89PNG\r\n\x1a\n"+strings.Repeat("\x00", 40)))
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	req.AddCookie(h.cookie)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	var up struct{ File store.Attachment }
	json.Unmarshal(rec.Body.Bytes(), &up)

	a := h.say("", "", "一")
	for _, body := range []string{
		`{"chat":"` + a.Chat + `","id":"m_picked000","text":"二","model":{"model":"big","effort":"high"},"draft":"xiaohongshu"}`,
		`{"chat":"` + a.Chat + `","files":["` + up.File.ID + `"],"model":{"model":"small"}}`,
	} {
		if rec := h.do("POST", "/api/v1/chats/send", body); rec.Code != 200 {
			t.Fatalf("%s：%d %s", body, rec.Code, rec.Body)
		}
	}
	if !h.chats.Files()[up.File.ID] {
		t.Fatal("排着的附件也算还用着，不能被当成没发出去的清掉")
	}
	v := h.want(a.Chat, "一 | 二 ", "")
	if q := v.Chat.Queue; q[0].Draft != "xiaohongshu" || q[0].Model.Effort != "high" || q[1].Files[0].Name != "a.png" {
		t.Fatalf("排着的没记全：%+v", q)
	}
	for i := range 8 {
		h.say(a.Chat, "", fmt.Sprint(i))
	}
	if rec := h.do("POST", "/api/v1/chats/send", `{"chat":"`+a.Chat+`","text":"第十一条"}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "queue_full") {
		t.Fatalf("排满了：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/m_picked000/tell", ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "steer_text_only") {
		t.Fatalf("写草稿的不能现在就说：%d %s", rec.Code, rec.Body)
	}
	f.cue(t, 1, "run.completed", "output", "好")
	f.cue(t, 2, "run.completed", "output", "好")
	f.cue(t, 3, "message.delta", "delta", "看图")
	f.mu.Lock()
	if f.picks[1] != "big|high" || f.picks[2] != "small|" || !strings.HasPrefix(f.inputs[1], "二\n\n") || !strings.Contains(f.inputs[2], "data:image/png;base64,") {
		t.Fatalf("没按发的时候选的来：%q %.80q", f.picks, f.inputs)
	}
	f.mu.Unlock()
	if v := h.view(a.Chat); v.Chat.Model.Model != "small" || v.Chat.Messages[2].Draft != "xiaohongshu" || v.Chat.Messages[2].ID != "m_picked000" || len(v.Chat.Messages[4].Files) != 1 {
		t.Fatalf("发出去以后记的不对：%+v", v.Chat.Messages)
	}
	if rec := h.do("DELETE", "/api/v1/chats/"+a.Chat, ""); rec.Code != 409 || !strings.Contains(rec.Body.String(), "chat_queued") {
		t.Fatalf("还在回答时不能删：%d", rec.Code)
	}
}

// 没做成就停住，等你说接着发；重启以后也一样。
func TestQueueHeld(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "一")
	h.say(a.Chat, "", "二")
	h.say(a.Chat, "", "三")
	f.cue(t, 1, "run.failed", "error", "坏了")
	v := h.want(a.Chat, "一 [:failed] | 二 三", "failed")
	if v.Run != "" {
		t.Fatalf("停住时没在回答：%+v", v)
	}
	// 接着发：Hermes 不收，这一条算没做成，后面的还停着
	f.mu.Lock()
	f.refuse = 500
	f.mu.Unlock()
	if rec := h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/go", ""); rec.Code != 200 {
		t.Fatalf("接着发：%d %s", rec.Code, rec.Body)
	}
	h.want(a.Chat, "一 [:failed] 二 [:failed] | 三", "failed")

	// 重启：还在，还停着
	h.reopen(f)
	f.mu.Lock()
	f.refuse = 0
	f.mu.Unlock()
	h.want(a.Chat, "一 [:failed] 二 [:failed] | 三", "restart")
	// 再发一条新的：先把前面排着的发出去
	if x := h.say(a.Chat, "", "四"); !x.Queued || x.Run == "" {
		t.Fatalf("前面还排着，新的要排在后面：%+v", x)
	}
	f.cue(t, 2, "run.completed", "output", "好")
	f.cue(t, 3, "run.completed", "output", "好")
	h.want(a.Chat, "一 [:failed] 二 [:failed] 三 [好:completed] 四 [好:completed] |", "")
	if got := f.got(); !slices.Equal(got, []string{"一", "三", "四"}) {
		t.Fatalf("Hermes 收到的不对：%v", got)
	}

	// Agent 断开了：停着，点接着发时说清楚要先连上
	h.say(a.Chat, "", "五")
	h.say(a.Chat, "", "六")
	h.st.SetHermes(store.Hermes{})
	f.cue(t, 4, "run.completed", "output", "好")
	h.want(a.Chat, "一 [:failed] 二 [:failed] 三 [好:completed] 四 [好:completed] 五 [好:completed] | 六", "off")
	if rec := h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/go", ""); rec.Code != 409 || !strings.Contains(rec.Body.String(), "hermes_not_connected") {
		t.Fatalf("没连着时：%d %s", rec.Code, rec.Body)
	}
	// 停着的会话可以删，排着的一起没了
	if rec := h.do("DELETE", "/api/v1/chats/"+a.Chat, ""); rec.Code != 200 || len(h.chats.List()) != 0 {
		t.Fatalf("删会话：%d %s", rec.Code, rec.Body)
	}
}

// “再试一次”的那条不用等到后面排着的都发完：排在最前面，发完它再接着发别的。
func TestQueueRetry(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "一")
	h.say(a.Chat, "", "二")
	f.cue(t, 1, "run.failed", "error", "坏了")
	h.want(a.Chat, "一 [:failed] | 二", "failed")
	if rec := h.do("POST", "/api/v1/chats/send", fmt.Sprintf(`{"chat":%q,"text":"一","first":true}`, a.Chat)); rec.Code != http.StatusOK {
		t.Fatalf("再试一次：%d %s", rec.Code, rec.Body)
	}
	h.want(a.Chat, "一 [:failed] 一 | 二", "")
	f.cue(t, 2, "run.completed", "output", "好")
	f.cue(t, 3, "run.completed", "output", "好")
	h.want(a.Chat, "一 [:failed] 一 [好:completed] 二 [好:completed] |", "")
}

// 同时在回答的太多时，排着的等有空位自己接着发。
func TestQueueSlots(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "甲")
	f.cue(t, 1, "run.failed", "error", "坏了")
	h.want(a.Chat, "甲 [:failed] |", "")
	b := h.say(a.Chat, "", "乙")
	h.say(a.Chat, "", "丙")
	f.cue(t, 2, "run.failed", "error", "坏了")
	h.want(a.Chat, "甲 [:failed] 乙 [:failed] | 丙", "failed")
	for i := range maxRuns {
		h.say("", "", fmt.Sprint(i))
	}
	if rec := h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/go", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"held":"busy"`) {
		t.Fatalf("没有空位时：%d %s", rec.Code, rec.Body)
	}
	f.cue(t, 3, "run.completed", "output", "好")
	f.cue(t, 7, "run.completed", "output", "轮到了")
	h.want(b.Chat, "甲 [:failed] 乙 [:failed] 丙 [轮到了:completed] |", "")
}

// 几条一起到：一条不丢、一条不重，最后都答完。
func TestQueueTogether(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "起头")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			id := fmt.Sprintf("m_together%d", i)
			h.say(a.Chat, id, fmt.Sprint(i))
			h.say(a.Chat, id, fmt.Sprint(i))
		})
	}
	for n := range 9 {
		f.cue(t, n+1, "run.completed", "output", "好")
		if n == 0 {
			wg.Wait()
		}
	}
	soon(t, "没有都答完", func() bool { v := h.view(a.Chat); return v.Run == "" && len(v.Chat.Messages) == 18 })
	got := f.got()
	slices.Sort(got)
	if len(slices.Compact(got)) != 9 {
		t.Fatalf("丢了或者重了：%v", got)
	}
}

// 现在就说：Hermes 收下的，这一轮结束时放在回答前面；没来得及告诉它的，照常接着发。
func TestTell(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	tell := func(chat, id string) (int, string) {
		rec := h.do("POST", "/api/v1/chats/"+chat+"/queue/"+id+"/tell", "")
		return rec.Code, rec.Body.String()
	}
	a := h.say("", "", "一")
	h.say(a.Chat, "m_tell0001", "二")
	h.say(a.Chat, "m_tell0002", "三")
	h.say(a.Chat, "m_tell0003", "四")
	for _, x := range []struct {
		status     int
		body, code string
	}{
		{409, `{"error":{"message":"run is not accepting steer","code":"run_not_accepting_steer"}}`, "steer_late"},
		{404, `{"error":{"message":"gone","code":"run_not_found"}}`, "steer_late"},
		{404, "404: Not Found", "steer_unsupported"},
		{500, `{"error":{"message":"x","code":"steer_failed"}}`, "hermes_error"},
	} {
		f.mu.Lock()
		f.steer = func(w http.ResponseWriter) { w.WriteHeader(x.status); io.WriteString(w, x.body) }
		f.mu.Unlock()
		if code, body := tell(a.Chat, "m_tell0001"); code < 400 || !strings.Contains(body, x.code) {
			t.Fatalf("Hermes 回 %d 时：%d %s，应该是 %s", x.status, code, body, x.code)
		}
	}
	h.want(a.Chat, "一 | 二 三 四", "")
	f.mu.Lock()
	f.steer, f.tells = nil, nil
	f.mu.Unlock()
	if code, body := tell(a.Chat, "m_tell0002"); code != 200 || !strings.Contains(body, `"told":true`) {
		t.Fatalf("现在就说：%d %s", code, body)
	}
	tell(a.Chat, "m_tell0002") // 又点了一次：不会告诉它两遍
	if rec := h.do("DELETE", "/api/v1/chats/"+a.Chat+"/queue/m_tell0002", ""); rec.Code != 409 || !strings.Contains(rec.Body.String(), "queue_told") {
		t.Fatalf("告诉它了就收不回来：%d %s", rec.Code, rec.Body)
	}
	h.want(a.Chat, "一 | 二 !三 四", "")
	f.cue(t, 1, "run.completed", "output", "好")
	h.want(a.Chat, "一 三 [好:completed] 二 | 四", "")
	f.mu.Lock()
	if !slices.Equal(f.tells, []string{"三"}) {
		t.Fatalf("告诉 Hermes 的不对：%v", f.tells)
	}
	f.mu.Unlock()

	// 没来得及告诉它：Hermes 在结束时还回来，排到最前面接着发，不丢也不重
	tell(a.Chat, "m_tell0003")
	h.say(a.Chat, "", "五")
	f.cue(t, 2, "run.completed", "output", "好", "pending_steer", "四")
	h.want(a.Chat, "一 三 [好:completed] 二 [好:completed] 四 | 五", "")
	f.cue(t, 3, "run.completed", "output", "好")
	f.cue(t, 4, "run.completed", "output", "好")
	h.want(a.Chat, "一 三 [好:completed] 二 [好:completed] 四 [好:completed] 五 [好:completed] |", "")
	if got := f.got(); !slices.Equal(got, []string{"一", "二", "四", "五"}) {
		t.Fatalf("Hermes 收到的不对：%v", got)
	}

	// 告诉过它的，重启以后记进会话，不再发
	h.say(a.Chat, "", "六")
	h.say(a.Chat, "m_tell0004", "七")
	h.say(a.Chat, "", "八")
	tell(a.Chat, "m_tell0004")
	h.reopen(f)
	if v := h.view(a.Chat); !strings.HasSuffix(v.line(), " 六 七 | 八") || v.Held != "restart" {
		t.Fatalf("重启以后：%s（%s）", v.line(), v.Held)
	}
}

// 说了“现在就说”、它手上那一步还没做完，这一轮就被停下或者断了：Hermes 不会还回来，由这边认出它还没看到，接着发。
func TestTellCut(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "一")
	h.say(a.Chat, "m_tell0001", "二")
	h.say(a.Chat, "m_tell0002", "三")
	h.say(a.Chat, "m_tell0003", "四")
	tell := func(id string) { // 这一轮刚开始、Hermes 还没回应时接不了话，等一下就好
		t.Helper()
		soon(t, "没能告诉它 "+id, func() bool { return h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/"+id+"/tell", "").Code == 200 })
	}
	cue := func(mark, kind string, kv ...any) { // 说一件事，等这边记下来
		t.Helper()
		f.cue(t, 1, kind, kv...)
		soon(t, "没有记下 "+kind, func() bool { return strings.Contains(h.peek(a.Run), mark) })
	}
	cue(`"done":false`, "tool.started", "tool", "terminal", "tool_call_id", "t1")
	tell("m_tell0002")
	cue(`"done":true`, "tool.completed", "tool", "terminal", "tool_call_id", "t1") // 这一批做完，“三”它看到了
	tell("m_tell0003")
	cue("说到一半", "message.delta", "delta", "说到一半")
	h.do("POST", "/api/v1/chats/runs/"+a.Run+"/stop", "")
	h.want(a.Chat, "一 三 [说到一半:cancelled] 四 | 二", "")

	// 没做成的也一样，只是先停着
	tell("m_tell0001")
	f.cue(t, 2, "run.failed", "error", "坏了")
	h.want(a.Chat, "一 三 [说到一半:cancelled] 四 [:failed] | 二", "failed")
}

// 它已经在写答案、不再用工具时说的话，Hermes 会先答完手上这句，再在同一轮里接着答你说的，定稿只给后一段：
// 前一段不能丢，说的那句排在两段中间。
func TestTellAfter(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	tell := func(chat, id, text string) {
		t.Helper()
		h.say(chat, id, text)
		soon(t, "没能告诉它 "+text, func() bool { return h.do("POST", "/api/v1/chats/"+chat+"/queue/"+id+"/tell", "").Code == 200 })
	}
	cue := func(n int, run, mark, kind string, kv ...any) {
		t.Helper()
		f.cue(t, n, kind, kv...)
		soon(t, "没有记下 "+kind, func() bool { return strings.Contains(h.peek(run), mark) })
	}
	tool := func(n int, run, id string) {
		t.Helper()
		cue(n, run, `"id":"`+id, "tool.started", "tool", "terminal", "tool_call_id", id)
		f.cue(t, n, "tool.completed", "tool", "terminal", "tool_call_id", id)
	}
	a := h.say("", "", "一")
	tool(1, a.Run, "t1")
	tell(a.Chat, "m_after0001", "二") // 这句在它用工具时说的
	tool(1, a.Run, "t2")
	cue(1, a.Run, "甲", "message.delta", "delta", "甲答完了")
	tell(a.Chat, "m_after0002", "三")
	tell(a.Chat, "m_after0003", "四")
	h.say(a.Chat, "", "五")
	tool(1, a.Run, "t3")
	cue(1, a.Run, "乙", "message.delta", "delta", "乙答完了")
	f.note(1, "我:一", "用:", "工:", "用:", "工:", "插:二", "它:甲答完了", "我:三\n四", "用:看看", "工:", "它:乙答完了")
	f.cue(t, 1, "run.completed", "output", "乙答完了")
	v := h.want(a.Chat, "一 二 [甲答完了:completed] 三 四 [乙答完了:completed] 五 |", "")
	if m := v.Chat.Messages; len(m[2].Tools) != 2 || len(m[5].Tools) != 1 || m[2].At >= m[5].At || m[3].At < m[2].At {
		t.Fatalf("工具和时间要分到各自那一段：%+v", m)
	}
	// 结束那一刻推给页面的还是两段都在，不会先没了一段再冒出来
	if s := h.peek(a.Run); !strings.Contains(s, "甲答完了乙答完了") {
		t.Fatalf("结束时的样子：%s", s)
	}

	// 在接着答的那一段里点停下：说的那句已经答过了，不再发一遍
	b := v.Run
	cue(2, b, "丙", "message.delta", "delta", "丙")
	tell(a.Chat, "m_after0004", "六")
	cue(2, b, "丁", "message.delta", "delta", "丁")
	f.note(2, "我:五", "它:丙", "我:六", "它:丁")
	h.do("POST", "/api/v1/chats/runs/"+b+"/stop", "")
	h.want(a.Chat, "一 二 [甲答完了:completed] 三 四 [乙答完了:completed] 五 [丙:completed] 六 [丁:cancelled] |", "")

	// 它刚要用工具就被停下：工具没跑起来，说的那句却已经记进会话了，也不再发一遍；没记进去的才接着发
	c := h.say("", "", "七")
	tell(c.Chat, "m_after0005", "八")
	tell(c.Chat, "m_after0006", "九")
	f.note(3, "我:七", "用:", "工:", "插:八")
	h.do("POST", "/api/v1/chats/runs/"+c.Run+"/stop", "")
	h.want(c.Chat, "七 八 [:cancelled] 九 |", "")

	// 读不到会话：两段连着留在一起
	cue(4, h.view(c.Chat).Run, "戊", "message.delta", "delta", "戊")
	tell(c.Chat, "m_after0007", "十")
	f.cue(t, 4, "message.delta", "delta", "己")
	f.cue(t, 4, "run.completed", "output", "己")
	h.want(c.Chat, "七 八 [:cancelled] 九 十 [戊己:completed] |", "")
}

// pending_steer 是好几句连在一起的，要认出是哪几条没告诉它。
func TestTold(t *testing.T) {
	q := func(s string) store.Queued {
		return store.Queued{ID: s, Text: strings.Trim(s, "!"), Told: strings.HasPrefix(s, "!")}
	}
	for _, x := range []struct{ queue, pending, said, rest string }{
		{"!a !b c", "", "a b", "c"},
		{"!a !b c", "b", "a", "b c"},
		{"!a !b c", "a\nb\n", "", "a b c"},
		{"!a c !b", "b\na", "", "b a c"},                         // 先说的是后面那条：照说的先后
		{"!a !b c", "a", "b", "a c"},                             // 前面那句没赶上、后面那句赶上了
		{"!a c", "别处说的", "a", "别处说的 c"},                          // 不是从这里说的，也接着发
		{"!a b c", "c", "a", "c b"},                              // 说的时候没收到回应，还排着，不要发两遍
		{"!a b c", "a\nb", "", "a b c"},                          // 同上，和收到了回应的连在一起
		{"!a !ab c", "ab\n别的", "a", "ab\n别的 c"},                  // 对不全的整个当一条，只是有几个字一样的不算在里面
		{"!a !a !a a a a a a a a a", "a\na\n别的", "", "a\na\n别的"}, // 一样的话有好多条，也不会试个没完
	} {
		var queue []store.Queued
		for _, s := range strings.Fields(x.queue) {
			queue = append(queue, q(s))
		}
		said, rest := told(queue, x.pending)
		join := func(l []store.Queued) string {
			var out []string
			for _, q := range l {
				out = append(out, q.Text)
			}
			return strings.Join(out, " ")
		}
		if join(said) != x.said || join(rest) != x.rest || slices.ContainsFunc(rest, func(q store.Queued) bool { return q.Told || q.ID == "" }) {
			t.Errorf("%s 还回 %q：说了 %q，接着发 %q", x.queue, x.pending, join(said), join(rest))
		}
	}
}

// 计时：想的时间只算开始到出字、工具做完到下一步这几段；等你的时间哪边都不算。
func TestClock(t *testing.T) {
	at := time.Unix(1000, 0)
	k := startClock(at)
	v := RunView{State: "running"}
	step := func(sec int, fn func()) {
		was := paceOf(&v)
		fn()
		at = at.Add(time.Duration(sec) * time.Second)
		k.tick(was, paceOf(&v), at)
	}
	tool := func(done bool) {
		if done {
			v.Tools[len(v.Tools)-1].Done = true
		} else {
			v.Tools = append(v.Tools, store.ToolUse{})
		}
	}
	step(3, func() { v.Think = "想" }) // 还在想
	step(2, func() { tool(false) })   // 想了 5 秒，开始用工具
	step(10, func() { v.Approval = &Approval{} })
	step(100, func() { v.Approval = nil }) // 等你同意的 100 秒不算
	step(5, func() { tool(true) })
	step(4, func() { v.Question = &Question{} }) // 又想了 4 秒，问你
	step(50, func() { v.Question = nil })
	step(1, func() { v.Text = "字" }) // 再想 1 秒，出字
	step(7, func() { v.Text = "字字" })
	if got := k.elapsed(at.Add(time.Second)); got != 33*time.Second {
		t.Errorf("还在答时用了 %v，应该是 33 秒", got)
	}
	step(1, func() { v.State = "completed" })
	late := at.Add(time.Minute) // 收尾、重新打开都在结束以后，不能再往上涨
	if k.thought != 10*time.Second || k.elapsed(late) != 33*time.Second {
		t.Errorf("想了 %v、一共 %v，应该是 10 秒、33 秒", k.thought, k.elapsed(late))
	}
}

// 用时跟着回答记下来，刷新页面、重新订阅时也接得上。
func TestTook(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	a := h.say("", "", "一")
	f.cue(t, 1, "reasoning.delta", "delta", "想")
	time.Sleep(60 * time.Millisecond)
	f.cue(t, 1, "message.delta", "delta", "好")
	time.Sleep(60 * time.Millisecond)
	f.cue(t, 1, "run.completed", "output", "好")
	m := h.want(a.Chat, "一 [好:completed] |", "").Chat.Messages[1]
	if m.Thought < 50 || m.Took < m.Thought+50 || m.Took > 5000 {
		t.Fatalf("记的用时不对：想了 %d，一共 %d", m.Thought, m.Took)
	}
	if s := h.do("GET", "/api/v1/chats/runs/"+a.Run+"/stream", "").Body.String(); !strings.Contains(s, fmt.Sprintf(`"thought":%d`, m.Thought)) || !strings.Contains(s, `"elapsed":`) {
		t.Fatalf("事件流里没有用时：%s", s)
	}
}
