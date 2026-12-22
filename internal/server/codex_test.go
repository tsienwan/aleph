package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// TestCodexChat 用一个假的 Aleph 节点，检查 Codex 的事件记成回答和工具、会话编号记下来并在下一条消息里带上。
func TestCodexChat(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	var titleAsks []string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer node-key" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"密钥不对"}`)
			return
		}
		if r.URL.Path == "/v1/info" {
			io.WriteString(w, `{"agent":"codex","version":"codex-cli 0.0.0","sandbox":"read-only","workdir":"proj"}`)
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		if in["ephemeral"] == true {
			// 起标题的一次性问答
			mu.Lock()
			titleAsks = append(titleAsks, in["text"].(string))
			mu.Unlock()
			io.WriteString(w, `{"type":"item.completed","item":{"id":"i","type":"agent_message","text":"标题：“查看工作目录”。\n"}}`+"\n"+`{"type":"turn.completed"}`+"\n")
			return
		}
		mu.Lock()
		got = append(got, in)
		mu.Unlock()
		for _, l := range []string{
			`{"type":"thread.started","thread_id":"01a29897-037d-7cd3-a6a3-46452f7c65c0"}`,
			`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"配置里有不认识的设置"}}`,
			`{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"我先看看目录。","phase":"commentary"}}`,
			`{"type":"item.started","item":{"id":"item_2","type":"command_execution","command":"ls","aggregated_output":"","exit_code":null,"status":"in_progress"}}`,
			`{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"ls","aggregated_output":"hello.txt\n","exit_code":0,"status":"completed"}}`,
			`{"type":"item.completed","item":{"id":"item_3","type":"agent_message","text":"里面有 hello.txt。","phase":"final_answer"}}`,
			`{"type":"turn.completed","usage":{}}`,
		} {
			io.WriteString(w, l+"\n")
		}
	}))
	defer node.Close()

	h := newHarness(t)
	autoTitles = true
	defer func() { autoTitles = false }()
	if rec := h.do("POST", "/api/v1/chats/send", `{"agent":"codex","text":"看看目录"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "codex_not_connected") {
		t.Fatalf("没连节点时应该说没连：%d %s", rec.Code, rec.Body)
	}
	h.st.SetCodex(store.AgentConn{URL: node.URL, Key: "node-key"})

	var sent struct{ Chat string }
	json.Unmarshal(h.do("POST", "/api/v1/chats/send", `{"agent":"codex","text":"看看目录","model":{"model":"gpt-x"}}`).Body.Bytes(), &sent)
	if sent.Chat == "" {
		t.Fatal("没开出会话")
	}
	waitIdle(t, h, sent.Chat)
	var gotChat struct{ Chat store.Chat }
	json.Unmarshal(h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.Bytes(), &gotChat)
	ch := gotChat.Chat
	last := ch.Messages[len(ch.Messages)-1]
	if last.State != "completed" || last.Text != "我先看看目录。\n\n里面有 hello.txt。" {
		t.Fatalf("回答不对：%+v", last)
	}
	if len(last.Tools) != 1 || last.Tools[0].Tool != "shell" || last.Tools[0].Preview != "ls" || last.Tools[0].Result != "hello.txt" || !last.Tools[0].Done {
		t.Fatalf("工具不对：%+v", last.Tools)
	}
	if ch.Session != "01a29897-037d-7cd3-a6a3-46452f7c65c0" || ch.Model.Model != "" {
		t.Fatalf("会话编号应该换成 Codex 的、模型不该带过去：%q %+v", ch.Session, ch.Model)
	}

	// 第一轮答完以后自动起标题（一次性问答，不进会话）
	title := func() (string, string) {
		var c struct{ Chat store.Chat }
		json.Unmarshal(h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.Bytes(), &c)
		return c.Chat.Title, c.Chat.TitleBy
	}
	for i := 0; i < 100; i++ {
		if _, by := title(); by == "auto" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ti, by := title(); ti != "查看工作目录" || by != "auto" {
		t.Fatalf("自动起的标题不对：%q %q", ti, by)
	}
	mu.Lock()
	if len(titleAsks) != 1 || !strings.Contains(titleAsks[0], "看看目录") || !strings.Contains(titleAsks[0], "里面有 hello.txt") {
		t.Fatalf("起标题时问的不对：%v", titleAsks)
	}
	mu.Unlock()

	h.do("POST", "/api/v1/chats/send", `{"chat":"`+sent.Chat+`","text":"再看看"}`)
	waitIdle(t, h, sent.Chat)
	// 第二轮答完不再起标题；回答记进去以后标题还在
	if ti, _ := title(); ti != "查看工作目录" {
		t.Fatalf("后面的回答不该改掉标题：%q", ti)
	}
	// 手动改标题；改过以后自动起的不能盖掉
	if rec := h.do("PUT", "/api/v1/chats/"+sent.Chat+"/title", `{"title":"  "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("空标题应该拒绝：%d", rec.Code)
	}
	h.do("PUT", "/api/v1/chats/"+sent.Chat+"/title", `{"title":"  我的 项目  "}`)
	if ti, by := title(); ti != "我的 项目" || by != "user" {
		t.Fatalf("手动改的标题不对：%q %q", ti, by)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(titleAsks) != 1 {
		t.Fatalf("只该在第一轮以后起一次标题：%d", len(titleAsks))
	}
	if len(got) != 2 || got[0]["thread"] != nil || got[1]["thread"] != "01a29897-037d-7cd3-a6a3-46452f7c65c0" {
		t.Fatalf("第二条应该接着 Codex 的会话：%v", got)
	}

	var view struct {
		Codex struct {
			Connected bool
			Node      struct{ Sandbox string }
		}
	}
	json.Unmarshal(h.do("GET", "/api/v1/settings/codex", "").Body.Bytes(), &view)
	if !view.Codex.Connected || view.Codex.Node.Sandbox != "read-only" {
		t.Fatalf("设置页看到的不对：%+v", view)
	}
}

func TestUnwrapShell(t *testing.T) {
	for _, c := range [][2]string{
		{`"C:\\WINDOWS\\System32\\WindowsPowerShell\\v1.0\\powershell.exe" -Command "Get-Content -LiteralPath .\\hello.txt -Raw"`, `Get-Content -LiteralPath .\hello.txt -Raw`},
		{`/bin/bash -lc 'ls -la'`, `ls -la`},
		{`bash -lc "git status"`, `git status`},
		{`ls`, `ls`},
	} {
		if got := unwrapShell(c[0]); got != c[1] {
			t.Errorf("%s → %q，应为 %q", c[0], got, c[1])
		}
	}
}

func TestCleanTitle(t *testing.T) {
	for _, c := range [][2]string{
		{"标题：“查看工作目录”。", "查看工作目录"},
		{"## 「整理照片」\n解释……", "整理照片"},
		{"\n\n  Fix the login bug.  ", "Fix the login bug"},
		{"**秋天露营笔记**", "秋天露营笔记"},
	} {
		if got := cleanTitle(c[0]); got != c[1] {
			t.Errorf("%q → %q，应为 %q", c[0], got, c[1])
		}
	}
}
