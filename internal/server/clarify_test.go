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

// Hermes 做到一半问你问题：页面上看得到问题和选项，铃铛里提醒，回答原样带着编号交回去，这一轮接着做完。
func TestClarify(t *testing.T) {
	var mu sync.Mutex
	got := []map[string]any{}
	asked, answered := make(chan struct{}), make(chan struct{})
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/models":
			fmt.Fprint(w, `{"data":[]}`)
		case r.Method == "POST" && r.URL.Path == "/v1/runs":
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"run_id":"r1"}`)
		case r.URL.Path == "/v1/runs/r1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			for _, e := range []string{
				`{"event":"clarify.request","kind":"clarify","prompt_id":"q1","execution_generation":2,"question":"装到哪台机器？","choices":["web-1","web-2"],"multi_select":false}`,
				`{"event":"clarify.request","kind":"clarify","prompt_id":"q2","execution_generation":2,"question":"要开哪些功能？","choices":["甲","乙"],"multi_select":true}`,
			} {
				fmt.Fprintf(w, "data: %s\n\n", e)
			}
			w.(http.Flusher).Flush()
			close(asked)
			select {
			case <-answered:
			case <-time.After(5 * time.Second):
			}
			fmt.Fprint(w, "data: {\"event\":\"clarify.settled\",\"prompt_id\":\"q2\"}\n\ndata: {\"event\":\"run.completed\",\"output\":\"装好了\"}\n\n")
		case r.URL.Path == "/v1/runs/r1/clarify":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			got = append(got, in)
			mu.Unlock()
			if in["request_id"] == "q2" {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"error":{"message":"clarify_not_pending"}}`)
				close(answered)
				return
			}
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer f.Close()
	h := newHarness(t)
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"`+f.URL+`","key":"k"}`); rec.Code != 200 {
		t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	var sent struct{ Chat, Run string }
	json.Unmarshal(h.do("POST", "/api/v1/chats/send", `{"text":"装一个"}`).Body.Bytes(), &sent)
	<-asked
	var it InboxItem
	for i := 0; i < 100 && it.ID == ""; i++ {
		for _, x := range getInbox(t, h).Inbox {
			if x.Kind == "agent" {
				it = x
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if it.Detail != "装到哪台机器？" || it.Link != "/agent?c="+sent.Chat {
		t.Fatalf("铃铛里应该提醒有问题要回答：%+v", it)
	}
	answer := func(id, text string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"id": id, "answer": text})
		return h.do("POST", "/api/v1/chats/runs/"+sent.Run+"/answer", string(b))
	}
	if rec := answer("q2", "甲"); rec.Code != 409 {
		t.Fatalf("还没轮到的问题不能先回答：%d", rec.Code)
	}
	if rec := answer("q1", "  "); rec.Code != 400 {
		t.Fatalf("空的回答：%d", rec.Code)
	}
	if rec := answer("q1", "web-2"); rec.Code != 200 {
		t.Fatalf("回答失败：%d %s", rec.Code, rec.Body)
	}
	if rec := answer("q2", "甲, 乙"); rec.Code != 409 || !strings.Contains(rec.Body.String(), "no_question") {
		t.Fatalf("Hermes 不等了要说清楚：%d %s", rec.Code, rec.Body)
	}
	// 等这一轮记进聊天记录再结束，不然它还在写已经删掉的临时目录
	saved := false
	for i := 0; i < 500 && !saved; i++ {
		time.Sleep(10 * time.Millisecond)
		saved = strings.Contains(h.do("GET", "/api/v1/chats/"+sent.Chat, "").Body.String(), `"state":"completed"`)
	}
	if !saved {
		t.Fatal("这一轮没有记进聊天记录")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0]["request_id"] != "q1" || got[0]["execution_generation"] != 2.0 || got[0]["answer"] != "web-2" || len(got[0]) != 3 {
		t.Fatalf("交回去的内容不对：%v", got)
	}
}
