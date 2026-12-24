package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

const testHermesKey = "hermes_test_key_only"

// fakeHermes 模拟 Hermes 的接口服务：一轮回答先说一句、用一次工具、请求审批，
// 等 Aleph 应答以后再说完。
type fakeHermes struct {
	*httptest.Server
	mu      sync.Mutex
	inputs  []string // 每轮收到的 input 原文（JSON）
	models  []string // 每轮收到的 model / provider / model_options
	session string
	choice  string
	asked   chan struct{}
	answer  chan struct{}
}

func newFakeHermes(t *testing.T) *fakeHermes {
	f := &fakeHermes{asked: make(chan struct{}), answer: make(chan struct{})}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testHermesKey {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"bad key","code":"invalid_api_key"}}`)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[]}`)
		case r.Method == "GET" && r.URL.Path == "/api/model/options":
			fmt.Fprint(w, `{"providers":[{"slug":"openrouter","label":"OpenRouter","models":[{"id":"vendor/model-a"},"vendor/model-b"]},{"slug":"empty","models":[]}]}`)
		case r.Method == "POST" && r.URL.Path == "/v1/runs":
			var in struct {
				Input    json.RawMessage `json:"input"`
				Session  string          `json:"session_id"`
				Model    string          `json:"model"`
				Provider string          `json:"provider"`
				Options  json.RawMessage `json:"model_options"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			f.mu.Lock()
			f.inputs = append(f.inputs, string(in.Input))
			f.models = append(f.models, in.Provider+"|"+in.Model+"|"+string(in.Options))
			f.session = in.Session
			run := fmt.Sprintf("run-%d", len(f.inputs))
			f.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprintf(w, `{"run_id":%q,"status":"started"}`, run)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/runs/run-") && r.URL.Path != "/v1/runs/run-1/events" && strings.HasSuffix(r.URL.Path, "/events"):
			// 后面几轮：直接说完。
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"event\":\"message.delta\",\"delta\":\"看到了\"}\n\ndata: {\"event\":\"run.completed\"}\n\n")
		case r.Method == "GET" && r.URL.Path == "/v1/runs/run-1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fl := w.(http.Flusher)
			emit := func(v map[string]any) {
				b, _ := json.Marshal(v)
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			}
			emit(map[string]any{"event": "reasoning.available", "text": "先看看目录"})
			emit(map[string]any{"event": "message.delta", "delta": "你好"})
			fmt.Fprint(w, ": keepalive\n\n")
			emit(map[string]any{"event": "tool.started", "tool": "terminal", "preview": "ls /tmp", "tool_call_id": "t1"})
			emit(map[string]any{"event": "tool.completed", "tool": "terminal", "tool_call_id": "t1", "duration": 0.5, "error": false, "preview": "a b"})
			emit(map[string]any{"event": "approval.request", "kind": "approval", "prompt_id": "p-1", "execution_generation": 3, "command": "rm -rf /tmp/x", "description": "删掉临时文件", "choices": []string{"once", "session", "always", "deny"}})
			emit(map[string]any{"event": "approval.request", "kind": "approval", "prompt_id": "p-2", "execution_generation": 3, "command": "rm -rf /tmp/y", "description": "再删一个"})
			close(f.asked)
			select {
			case <-f.answer:
			case <-time.After(5 * time.Second):
			}
			emit(map[string]any{"event": "approval.settled", "prompt_id": "p-1", "execution_generation": 3})
			emit(map[string]any{"event": "approval.settled", "prompt_id": "p-2", "execution_generation": 3})
			emit(map[string]any{"event": "message.delta", "delta": "，删好了。"})
			emit(map[string]any{"event": "run.completed", "output": "你好，删好了。"})
		case r.Method == "POST" && r.URL.Path == "/v1/runs/run-1/approval":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if len(in) != 3 || in["execution_generation"] != 3.0 || in["choice"] == nil {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":{"message":"invalid_params","code":"invalid_params"}}`)
				return
			}
			if in["request_id"] == "p-2" {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"error":{"message":"approval_not_pending","code":"approval_not_pending"}}`)
				close(f.answer)
				return
			}
			f.mu.Lock()
			f.choice, _ = in["choice"].(string)
			f.mu.Unlock()
			fmt.Fprint(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	return f
}

func TestChat(t *testing.T) {
	f := newFakeHermes(t)
	defer f.Close()
	h := newHarness(t)

	// 没连接时说清楚。
	if rec := h.do("POST", "/api/v1/chats/send", `{"text":"你好"}`); rec.Code != http.StatusConflict {
		t.Fatalf("没连接时应该是 409，得到 %d %s", rec.Code, rec.Body)
	}
	// 密钥不对就不保存；公网的 http 不行。
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"`+f.URL+`","key":"wrong"}`); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "hermes_unauthorized") {
		t.Fatalf("错的密钥应该被拒绝，得到 %d %s", rec.Code, rec.Body)
	}
	if h.st.Hermes().URL != "" {
		t.Fatal("密钥不对时不应该保存")
	}
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"http://hermes.example.com","key":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("公网地址的 http 应该被拒绝，得到 %d", rec.Code)
	}
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"`+f.URL+`/v1/","key":"`+testHermesKey+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	if got := h.do("GET", "/api/v1/settings/hermes", "").Body.String(); strings.Contains(got, testHermesKey) || !strings.Contains(got, `"url":"`+f.URL+`"`) {
		t.Fatalf("设置接口不应该带出密钥，地址要去掉 /v1：%s", got)
	}
	if !strings.Contains(h.do("GET", "/api/v1/boot", "").Body.String(), `"hermes":true`) {
		t.Fatal("连上以后启动信息里 hermes 应该是 true")
	}
	raw, _ := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if strings.Contains(string(raw), testHermesKey) {
		t.Fatal("密钥不应该明文落盘")
	}

	// 发一条消息：立即拿到会话和这一轮的编号。
	if rec := h.do("POST", "/api/v1/chats/send", `{"text":"   "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("空消息应该被拒绝，得到 %d", rec.Code)
	}
	rec := h.do("POST", "/api/v1/chats/send", `{"text":"帮我删掉 /tmp/x"}`)
	var sent struct{ Chat, Run string }
	json.Unmarshal(rec.Body.Bytes(), &sent)
	if rec.Code != http.StatusOK || sent.Chat == "" || sent.Run == "" {
		t.Fatalf("发消息失败：%d %s", rec.Code, rec.Body)
	}
	// 同一个会话上一条没说完就再发：排队，能撤回（别的见 queue_test.go）。
	if rec := h.do("POST", "/api/v1/chats/send", `{"chat":"`+sent.Chat+`","id":"m_again0000","text":"再来"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"queued":true`) {
		t.Fatalf("还在回答时应该排队，得到 %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", "/api/v1/chats/"+sent.Chat+"/queue/m_again0000", ""); rec.Code != http.StatusOK {
		t.Fatalf("撤回：%d %s", rec.Code, rec.Body)
	}

	// 等 Hermes 请求审批，再从页面应答。
	select {
	case <-f.asked:
	case <-time.After(5 * time.Second):
		t.Fatal("Hermes 没有收到读事件流的请求")
	}
	// 铃铛里出现“Agent 等你确认”，点进去是这个会话。
	var waiting InboxItem
	for i := 0; i < 50 && waiting.ID == ""; i++ {
		for _, it := range getInbox(t, h).Inbox {
			if it.Kind == "agent" {
				waiting = it
			}
		}
		if waiting.ID == "" {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if waiting.ID != "agent:"+sent.Run || waiting.Detail != "删掉临时文件" || waiting.Link != "/agent?c="+sent.Chat || waiting.External {
		t.Fatalf("铃铛里没有等你确认的这一条：%+v", waiting)
	}
	if rec := h.do("POST", "/api/v1/chats/runs/"+sent.Run+"/approval", `{"choice":"always"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("不给选“以后都允许”，得到 %d", rec.Code)
	}
	// 两件事一起问：只能应答正看着的那一件，批完换下一件；Hermes 已经不等的那件收起来并说明。
	// “这次对话都允许”只有 Hermes 给了这个选项时才能选（p-2 没给）
	for _, x := range []struct {
		id, choice, code string
		status           int
	}{{"p-2", "once", "no_approval", 409}, {"p-1", "session", "", 200}, {"p-1", "once", "no_approval", 409}, {"p-2", "session", "bad_choice", 400}, {"p-2", "once", "approval_gone", 409}} {
		rec := h.do("POST", "/api/v1/chats/runs/"+sent.Run+"/approval", `{"choice":"`+x.choice+`","id":"`+x.id+`"}`)
		if rec.Code != x.status || !strings.Contains(rec.Body.String(), x.code) {
			t.Fatalf("应答 %s：%d %s，应该是 %d %s", x.id, rec.Code, rec.Body, x.status, x.code)
		}
	}
	for _, it := range getInbox(t, h).Inbox {
		if it.Kind == "agent" {
			t.Fatalf("应答以后铃铛里不该还有：%+v", it)
		}
	}

	// 等这一轮结束并记进聊天记录。
	var got struct {
		Chat struct {
			Title    string
			Messages []struct {
				Role, Text, State, Think string
				Tools                    []struct {
					Tool, Preview, Result string
					Done                  bool
				}
			}
		}
		Run string
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		json.Unmarshal(h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.Bytes(), &got)
		if got.Run == "" && len(got.Chat.Messages) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("回答没有结束：%+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	a := got.Chat.Messages[1]
	if a.Role != "assistant" || a.Text != "你好，删好了。" || a.Think != "先看看目录" || a.State != "completed" || len(a.Tools) != 1 || !a.Tools[0].Done || a.Tools[0].Preview != "ls /tmp" || a.Tools[0].Result != "a b" {
		t.Fatalf("回答记得不对：%+v", a)
	}
	if got.Chat.Title != "帮我删掉 /tmp/x" {
		t.Fatalf("标题应该取第一条消息：%q", got.Chat.Title)
	}
	f.mu.Lock()
	if f.choice != "session" || len(f.inputs) != 1 || f.inputs[0] != `"帮我删掉 /tmp/x"` || f.models[0] != "||" || f.session != "aleph-"+sent.Chat {
		t.Fatalf("Hermes 收到的不对：choice=%q inputs=%v session=%q", f.choice, f.inputs, f.session)
	}
	f.mu.Unlock()

	// 结束后订阅还能拿到最后的样子，然后流就关掉。
	stream := h.do("GET", "/api/v1/chats/runs/"+sent.Run+"/stream", "")
	if !strings.Contains(stream.Body.String(), `"state":"completed"`) || !strings.Contains(stream.Body.String(), "你好，删好了。") {
		t.Fatalf("事件流不对：%s", stream.Body)
	}
	if rec := h.do("POST", "/api/v1/chats/runs/nope/stop", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的回答应该是 404，得到 %d", rec.Code)
	}

	// 模型列表：认得出的服务和模型列出来，没有模型的服务不列。
	// 选模型时列不列某一家：关掉再打开
	for _, x := range []struct {
		body string
		code int
		hid  bool
	}{{`{"id":"openrouter","show":false}`, 200, true}, {`{"id":"openrouter","show":true}`, 200, false}, {`{"id":"","show":true}`, 400, false}} {
		if rec := h.do("PUT", "/api/v1/settings/hermes/providers", x.body); rec.Code != x.code {
			t.Fatalf("%s 返回 %d：%s", x.body, rec.Code, rec.Body)
		}
		if l := h.do("GET", "/api/v1/chats/models", "").Body.String(); strings.Contains(l, `"hidden":true`) != x.hid {
			t.Fatalf("%s 之后：%s", x.body, l)
		}
	}
	if l := h.do("GET", "/api/v1/chats/models", "").Body.String(); !strings.Contains(l, `"id":"openrouter","name":"OpenRouter","models":["vendor/model-a","vendor/model-b"]`) || strings.Contains(l, "empty") || !strings.Contains(l, `"xhigh"`) {
		t.Fatalf("模型列表不对：%s", l)
	}

	// 附件：传一张图片和一个文本文件。
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 40)
	up := func(name, ctype, body string) (string, int) {
		req := httptest.NewRequest("PUT", "http://127.0.0.1:8660/api/v1/chats/files?name="+name, strings.NewReader(body))
		req.Header.Set("Origin", "http://127.0.0.1:8660")
		req.Header.Set("Content-Type", ctype)
		req.AddCookie(h.cookie)
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		var out struct{ File struct{ ID, Type string } }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.File.ID + "|" + out.File.Type, rec.Code
	}
	img, code := up("a.png", "text/html", png)
	if code != http.StatusOK || !strings.HasSuffix(img, "|image/png") {
		t.Fatalf("图片上传不对（类型要按内容认）：%d %s", code, img)
	}
	img = strings.Split(img, "|")[0]
	doc, _ := up("notes.txt", "text/plain", "hello")
	doc = strings.Split(doc, "|")[0]
	if rec := h.do("GET", "/api/v1/chats/files/"+img, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("看图片不对：%d %v", rec.Code, rec.Header())
	}
	if rec := h.do("GET", "/api/v1/chats/files/"+doc, ""); rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("别的文件应该按下载处理：%v", rec.Header())
	}
	// 没有对外地址时，图片以外的文件发不出去。
	if rec := h.do("POST", "/api/v1/chats/send", `{"chat":"`+sent.Chat+`","files":["`+doc+`"]}`); !strings.Contains(rec.Body.String(), "files_need_public_url") {
		t.Fatalf("应该要求对外地址：%s", rec.Body)
	}
	if rec := h.do("POST", "/api/v1/chats/send", `{"chat":"`+sent.Chat+`","text":"x","model":{"effort":"extreme"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("不认识的思考强度应该被拒绝，得到 %d", rec.Code)
	}
	// 只发一张图：图片直接放进消息里，带上选的模型和思考强度。
	rec = h.do("POST", "/api/v1/chats/send", `{"chat":"`+sent.Chat+`","files":["`+img+`"],"model":{"provider":"openrouter","model":"vendor/model-a","effort":"high"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("发图片失败：%d %s", rec.Code, rec.Body)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		json.Unmarshal(h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.Bytes(), &got)
		if got.Run == "" && len(got.Chat.Messages) == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("第二轮没有结束：%+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.mu.Lock()
	if in := f.inputs[1]; !strings.Contains(in, `"type":"image_url"`) || !strings.Contains(in, "data:image/png;base64,") || !strings.Contains(in, "请看附件") {
		t.Fatalf("图片应该放进消息里：%s", in)
	}
	if f.models[1] != `openrouter|vendor/model-a|{"reasoning_effort":"high"}` {
		t.Fatalf("模型选择没带过去：%s", f.models[1])
	}
	f.mu.Unlock()
	if body := h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.String(); !strings.Contains(body, `"files":[{"id":"`+img+`","name":"a.png"`) || !strings.Contains(body, `"model":"vendor/model-a"`) {
		t.Fatalf("记录里应该有附件和选的模型：%s", body)
	}

	// 列表、删除。
	if l := h.do("GET", "/api/v1/chats", "").Body.String(); !strings.Contains(l, sent.Chat) || strings.Contains(l, "messages") {
		t.Fatalf("会话列表不对：%s", l)
	}
	if rec := h.do("DELETE", "/api/v1/chats/"+sent.Chat, ""); rec.Code != http.StatusOK {
		t.Fatalf("删除失败：%d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/chats/"+sent.Chat, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("删掉以后应该读不到，得到 %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/chats/files/"+img, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("会话删掉后附件也应该删掉，得到 %d", rec.Code)
	}

	// 断开：密钥删掉，地址变了要重新填密钥。
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"http://127.0.0.1:1"}`); !strings.Contains(rec.Body.String(), "hermes_key_required") {
		t.Fatalf("换地址时应该要求重新填密钥：%s", rec.Body)
	}
	h.do("DELETE", "/api/v1/settings/hermes", "")
	if h.st.Hermes().Key != "" {
		t.Fatal("断开后密钥应该删掉")
	}
}

// 给 Agent 的下载链接：签名对、没过期才给；不用登录。
func TestAgentFileLink(t *testing.T) {
	c := &chat{att: newAttachments(t.TempDir())}
	os.MkdirAll(c.att.dir, 0o700)
	m := attachMeta(t, c.att, "f_0123456789abcdef01234567", "报告.txt", "hello")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /agent-files/{id}/{name}", c.agentFile)
	get := func(u string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", u, nil))
		return rec
	}
	link := strings.TrimPrefix(c.att.link("https://aleph.example.com/", m), "https://aleph.example.com")
	if rec := get(link); rec.Code != http.StatusOK || rec.Body.String() != "hello" || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("签名对的链接应该能下载：%d %s", rec.Code, rec.Body)
	}
	if rec := get(strings.Replace(link, "sig=", "sig=00", 1)); rec.Code != http.StatusForbidden {
		t.Fatalf("签名不对应该拒绝，得到 %d", rec.Code)
	}
	old := time.Now().Add(-time.Minute).Unix()
	if rec := get(fmt.Sprintf("/agent-files/%s/x?exp=%d&sig=%s", m.ID, old, c.att.sign(m.ID, old))); rec.Code != http.StatusForbidden {
		t.Fatalf("过期的链接应该拒绝，得到 %d", rec.Code)
	}
	other := newAttachments(t.TempDir())
	exp := time.Now().Add(time.Hour).Unix()
	if rec := get(fmt.Sprintf("/agent-files/%s/x?exp=%d&sig=%s", m.ID, exp, other.sign(m.ID, exp))); rec.Code != http.StatusForbidden {
		t.Fatalf("别的密钥签的链接应该拒绝，得到 %d", rec.Code)
	}
}

func attachMeta(t *testing.T, at *attachments, id, name, body string) store.Attachment {
	t.Helper()
	m := store.Attachment{ID: id, Name: name, Type: "text/plain", Size: int64(len(body))}
	b, _ := json.Marshal(m)
	if os.WriteFile(at.path(id), []byte(body), 0o600) != nil || os.WriteFile(at.path(id)+".json", b, 0o600) != nil {
		t.Fatal("写测试附件失败")
	}
	return m
}
