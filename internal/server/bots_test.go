package server

import (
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

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 和 Hermes 里的一个智能体聊：每个请求都走它自己的地址，别的会话不受影响；没带上密钥、已经删掉时说清楚。
func TestBotChat(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	her := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		p := r.URL.Path
		if rest, ok := strings.CutPrefix(p, "/p/"); ok {
			name, tail, _ := strings.Cut(rest, "/")
			switch name {
			case "nokey":
				w.WriteHeader(401)
				fmt.Fprint(w, `{"error":{"message":"Invalid gateway API key","code":"gateway_auth_failed"}}`)
				return
			case "gone":
				w.WriteHeader(404)
				fmt.Fprint(w, `{"error":"Unknown or unconfigured profile","code":"profile_unknown"}`)
				return
			}
			p = "/" + tail
		}
		switch {
		case p == "/v1/models":
			fmt.Fprint(w, `{"data":[]}`)
		case p == "/api/model/options":
			fmt.Fprintf(w, `{"providers":[{"slug":"x","models":["of %s"]}]}`, r.URL.Path)
		case p == "/v1/runs":
			io.Copy(io.Discard, r.Body)
			w.WriteHeader(202)
			fmt.Fprint(w, `{"run_id":"run-1","status":"started"}`)
		case strings.HasSuffix(p, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"event\":\"run.completed\",\"output\":\"好\"}\n\n")
		default:
			w.WriteHeader(404)
		}
	}))
	defer her.Close()

	h := newHarness(t)
	do := func(method, target string, body any) (int, map[string]any) {
		t.Helper()
		in := ""
		if body != nil {
			b, _ := json.Marshal(body)
			in = string(b)
		}
		rec := h.do(method, target, in)
		out := map[string]any{}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, out := do("PUT", "/api/v1/settings/hermes", map[string]any{"url": her.URL, "key": testHermesKey}); code != 200 {
		t.Fatalf("连接 Hermes：%d %v", code, out)
	}
	bot := map[string]any{"profile": "xhs-1a2b3c", "name": "小红书编辑", "face": "ghost.rose"}
	code, out := do("POST", "/api/v1/chats/send", map[string]any{"text": "你好", "agent": "hermes", "bot": bot})
	if code != 200 {
		t.Fatalf("发消息：%d %v", code, out)
	}
	id := out["chat"].(string)
	var ch map[string]any
	for i := 0; i < 100; i++ {
		_, out = do("GET", "/api/v1/chats/"+id, nil)
		if ch = out["chat"].(map[string]any); len(ch["messages"].([]any)) == 2 && out["run"] == "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b, _ := ch["bot"].(map[string]any); b["name"] != "小红书编辑" || b["profile"] != "xhs-1a2b3c" || b["face"] != "ghost.rose" {
		t.Errorf("会话没记下是和谁聊的：%v", ch["bot"])
	}
	// 接着聊：页面不用再说是谁
	if code, out := do("POST", "/api/v1/chats/send", map[string]any{"text": "再来", "chat": id}); code != 200 {
		t.Fatalf("接着聊：%d %v", code, out)
	}
	if code, out := do("POST", "/api/v1/chats/send", map[string]any{"text": "你好"}); code != 200 {
		t.Fatalf("和 Hermes 自己聊：%d %v", code, out)
	}
	mu.Lock()
	var runs []string
	for _, p := range paths {
		if strings.HasSuffix(p, "/v1/runs") {
			runs = append(runs, p)
		}
	}
	mu.Unlock()
	if want := []string{"POST /p/xhs-1a2b3c/v1/runs", "POST /p/xhs-1a2b3c/v1/runs", "POST /v1/runs"}; !slices.Equal(runs, want) {
		t.Errorf("走的地址不对：%v", runs)
	}
	_, out = do("GET", "/api/v1/chats", nil)
	if b, _ := json.Marshal(out["chats"]); strings.Count(string(b), `"bot":`) != 1 {
		t.Errorf("列表里只有一个会话是和智能体聊的：%s", b)
	}
	// 模型清单按智能体分开
	for q, want := range map[string]string{"": "of /api/model/options", "&bot=xhs-1a2b3c": "of /p/xhs-1a2b3c/api/model/options"} {
		_, out := do("GET", "/api/v1/chats/models?agent=hermes"+q, nil)
		if b, _ := json.Marshal(out); !strings.Contains(string(b), want) {
			t.Errorf("模型清单 %q：%s", q, b)
		}
	}
	for name, want := range map[string]string{"nokey": "bot_unauthorized", "gone": "bot_gone"} {
		code, out := do("POST", "/api/v1/chats/send", map[string]any{"text": "你好", "bot": map[string]any{"profile": name, "name": "x"}})
		if b, _ := json.Marshal(out); code != 502 || !strings.Contains(string(b), want) {
			t.Errorf("%s：%d %s", name, code, b)
		}
	}
	for _, bad := range []map[string]any{{"profile": "../x", "name": "x"}, {"profile": "default", "name": "x"}, {"profile": "ok"}, {"profile": "ok", "name": "x", "face": "a/b"}} {
		if code, _ := do("POST", "/api/v1/chats/send", map[string]any{"text": "你好", "bot": bad}); code != 400 {
			t.Errorf("%v 应该不收：%d", bad, code)
		}
	}
	if code, _ := do("POST", "/api/v1/chats/send", map[string]any{"text": "你好", "agent": "codex", "bot": bot}); code != 400 {
		t.Errorf("只有 Hermes 有智能体：%d", code)
	}
	if code, _ := do("GET", "/api/v1/chats/models?agent=hermes&bot=..%2Fx", nil); code != 400 {
		t.Errorf("编号不对：%d", code)
	}
}

func TestPeerKey(t *testing.T) {
	for want, p := range map[string]hostower.Peer{"web-1/claude": {Host: "web-1", Kind: "claude"}, "web-1/hermes/xhs": {Host: "web-1", Kind: "hermes", Profile: "xhs", Name: "不算在内"}} {
		if p.Key() != want {
			t.Errorf("%q", p.Key())
		}
	}
	if okPeer(hostower.Peer{Host: "a", Kind: "hermes", Profile: "a/b"}) || !store.OkProfile("a-1") {
		t.Error("编号不对的不收")
	}
}
