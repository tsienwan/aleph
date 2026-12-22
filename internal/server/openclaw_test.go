package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const testClawKey = "openclaw_test_key_only"

// 模拟 OpenClaw 网关的 OpenAI 兼容接口：一轮先给思考过程再给回答；消息里有“慢”时一直不说完，等 Aleph 断开。
func TestOpenClaw(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testClawKey {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"unauthorized"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"openclaw"},{"id":"openclaw/default"},{"id":"openclaw/ops"}]}`)
		case "/v1/chat/completions":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			bodies = append(bodies, in)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fl := w.(http.Flusher)
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"想一下\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n")
			fl.Flush()
			if strings.Contains(fmt.Sprint(in["messages"]), "慢") {
				<-r.Context().Done()
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"的。\"}}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer gw.Close()
	h := newHarness(t)

	if rec := h.do("POST", "/api/v1/chats/send", `{"agent":"openclaw","text":"你好"}`); !strings.Contains(rec.Body.String(), "openclaw_not_connected") {
		t.Fatalf("没连接时应该说清楚：%s", rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/openclaw", `{"url":"`+gw.URL+`","key":"wrong"}`); !strings.Contains(rec.Body.String(), "openclaw_unauthorized") {
		t.Fatalf("错的令牌应该被拒绝：%s", rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/openclaw", `{"url":"`+gw.URL+`","key":"`+testClawKey+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	if got := h.do("GET", "/api/v1/settings/openclaw", "").Body.String(); strings.Contains(got, testClawKey) {
		t.Fatalf("设置接口不应该带出令牌：%s", got)
	}
	if l := h.do("GET", "/api/v1/chats/models?agent=openclaw", "").Body.String(); !strings.Contains(l, `"models":["openclaw/ops"]`) || !strings.Contains(l, `"efforts":[]`) {
		t.Fatalf("助手列表不对：%s", l)
	}
	if rec := h.do("POST", "/api/v1/chats/send", `{"agent":"openclaw","text":"x","model":{"model":"gpt-5"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("OpenClaw 只能选它的助手，得到 %d", rec.Code)
	}

	rec := h.do("POST", "/api/v1/chats/send", `{"agent":"openclaw","text":"你好","model":{"model":"openclaw/ops","effort":"high"}}`)
	var sent struct{ Chat, Run string }
	json.Unmarshal(rec.Body.Bytes(), &sent)
	if rec.Code != http.StatusOK {
		t.Fatalf("发消息失败：%d %s", rec.Code, rec.Body)
	}
	var got struct {
		Chat struct {
			Agent    string
			Messages []struct{ Role, Text, Think, State string }
		}
		Run string
	}
	wait := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			json.Unmarshal(h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.Bytes(), &got)
			if got.Run == "" && len(got.Chat.Messages) == n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("回答没有结束：%+v", got)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait(2)
	if a := got.Chat.Messages[1]; got.Chat.Agent != "openclaw" || a.Text != "好的。" || a.Think != "想一下" || a.State != "completed" {
		t.Fatalf("回答记得不对：%+v", got.Chat)
	}
	mu.Lock()
	b := bodies[0]
	mu.Unlock()
	if b["user"] != "aleph-"+sent.Chat || b["model"] != "openclaw/ops" || b["stream"] != true {
		t.Fatalf("发给 OpenClaw 的不对：%v", b)
	}

	// 停下：断开连接，这一轮记成已停止。
	rec = h.do("POST", "/api/v1/chats/send", `{"chat":"`+sent.Chat+`","text":"慢慢说"}`)
	json.Unmarshal(rec.Body.Bytes(), &sent)
	time.Sleep(100 * time.Millisecond)
	if rec := h.do("POST", "/api/v1/chats/runs/"+sent.Run+"/approval", `{"choice":"once"}`); rec.Code != http.StatusConflict {
		t.Fatalf("OpenClaw 没有审批，得到 %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/chats/runs/"+sent.Run+"/stop", ""); rec.Code != http.StatusOK {
		t.Fatalf("停下失败：%d %s", rec.Code, rec.Body)
	}
	wait(4)
	if a := got.Chat.Messages[3]; a.State != "cancelled" || a.Text != "好" {
		t.Fatalf("停下以后记得不对：%+v", a)
	}
}
