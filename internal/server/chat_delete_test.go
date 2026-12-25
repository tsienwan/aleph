package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func TestDeleteHermesProfileSession(t *testing.T) {
	h := newHarness(t)
	key := randomID("")
	roots := make(chan string, 1)
	deleted := make(chan string, 1)
	done := make(chan struct{})
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key || !strings.HasPrefix(r.URL.Path, "/p/library/") {
			t.Error("没有限定到正确智能体或密钥")
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/p/library/v1/runs":
			var in struct {
				ID string `json:"session_id"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			roots <- in.ID
			fmt.Fprint(w, `{"run_id":"run-1"}`)
		case r.Method == "GET" && r.URL.Path == "/p/library/v1/runs/run-1/events":
			fmt.Fprint(w, "data: {\"event\":\"run.completed\",\"output\":\"好了\"}\n\n")
		case r.Method == "DELETE":
			id := strings.TrimPrefix(r.URL.Path, "/p/library/api/sessions/")
			deleted <- id
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("有请求被删除操作阻塞")
			}
			fmt.Fprintf(w, `{"object":"hermes.session.deleted","id":%q,"deleted":true}`, id)
		default:
			t.Errorf("未知请求 %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer f.Close()
	hc := store.Hermes{URL: f.URL, Key: key}
	if err := h.st.SetHermes(hc); err != nil {
		t.Fatal(err)
	}
	rec := h.do("POST", "/api/v1/chats/send", `{"bot":{"profile":"library","name":"书舟"},"text":"找书"}`)
	var sent sentReply
	if json.Unmarshal(rec.Body.Bytes(), &sent) != nil || sent.Chat == "" {
		t.Fatalf("发起失败 %d %s", rec.Code, rec.Body)
	}
	soon(t, "回答未结束", func() bool { return h.view(sent.Chat).Run == "" })
	ch := h.view(sent.Chat).Chat
	if ch.Session != <-roots || ch.HermesTarget == "" || ch.HermesTarget != hermesChatTarget(hc, ch) {
		t.Fatal("没有绑定原会话")
	}
	path := "/api/v1/chats/" + ch.ID + "?hermes=" + ch.HermesTarget
	if err := h.st.SetHermes(store.Hermes{URL: f.URL + "/changed", Key: randomID("")}); err != nil {
		t.Fatal(err)
	}
	if rec := h.do("DELETE", path, ""); rec.Code != 409 || !strings.Contains(rec.Body.String(), "chat_delete_target") {
		t.Fatalf("切换实例后仍删除了话题 %s", rec.Body)
	}
	if rec := h.do("POST", "/api/v1/chats/send", `{"text":"后续","chat":"`+ch.ID+`"}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "chat_delete_target") {
		t.Fatalf("切换实例后仍向其他实例发送了消息 %s", rec.Body)
	}
	if err := h.st.SetHermes(hc); err != nil {
		t.Fatal(err)
	}
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.do("DELETE", path, "") }()
	select {
	case id := <-deleted:
		if id != ch.Session {
			t.Fatalf("删错编号 %s", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("没有请求删除 Hermes 会话")
	}
	if _, ok := h.chats.Get(ch.ID); !ok {
		t.Fatal("没等远端确认就删除了本地记录")
	}
	for _, r := range []struct{ method, path, body string }{
		{"DELETE", path, ""}, {"DELETE", "/api/v1/chats/" + ch.ID, ""},
		{"POST", "/api/v1/chats/send", `{"text":"等等","chat":"` + ch.ID + `"}`},
	} {
		if rec := h.do(r.method, r.path, r.body); rec.Code != 409 || !strings.Contains(rec.Body.String(), "chat_deleting") {
			t.Fatalf("并发操作没有挡住 %d %s", rec.Code, rec.Body)
		}
	}
	if rec := h.do("GET", "/api/v1/chats", ""); rec.Code != 200 {
		t.Fatal("影响了其他话题")
	}
	close(done)
	if rec := <-result; rec.Code != 200 {
		t.Fatalf("删除失败 %d %s", rec.Code, rec.Body)
	}
	if _, ok := h.chats.Get(ch.ID); ok {
		t.Fatal("本地记录没有删掉")
	}
}

func TestDeleteHermesRetriesAndCompatibility(t *testing.T) {
	h := newHarness(t)
	var attempt, reads atomic.Int32
	id := randomID("c_")
	session := "aleph-" + id
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sessions/"+session {
			t.Error("删到了其他助手")
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			if reads.Add(1) == 1 {
				fmt.Fprint(w, `{"object":"hermes.session","session":{"id":"unrelated"}}`)
				return
			}
			fmt.Fprintf(w, `{"object":"hermes.session","session":{"id":%q}}`, session)
			return
		}
		if r.Method != "DELETE" {
			t.Errorf("请求方法 %s", r.Method)
		}
		switch attempt.Add(1) {
		case 1:
			http.NotFound(w, r)
		case 2:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":{"code":"profile_unknown"}}`)
		case 3:
			w.WriteHeader(409)
			fmt.Fprint(w, `{"error":{"code":"session_active_turn"}}`)
		case 4:
			fmt.Fprint(w, `{"object":"hermes.session.deleted","id":"other","deleted":true}`)
		case 5:
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":{"message":"private detail"}}`)
		case 6:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":{"code":"session_not_found"}}`)
		default:
			t.Error("多余的远端请求")
		}
	}))
	defer f.Close()
	if err := h.st.SetHermes(store.Hermes{URL: f.URL, Key: randomID("")}); err != nil {
		t.Fatal(err)
	}
	ch := store.Chat{ID: id, Session: session, Agent: "hermes"}
	if err := h.chats.Put(ch); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/chats/" + id
	sync := path + "?hermes=" + h.view(id).Chat.HermesTarget
	for i, code := range []int{502, 502, 502, 409, 502, 502, 200} {
		rec := h.do("DELETE", sync, "")
		if rec.Code != code || strings.Contains(rec.Body.String(), "private detail") {
			t.Fatalf("第 %d 次失败 %d %s", i, rec.Code, rec.Body)
		}
		if _, ok := h.chats.Get(id); ok != (code != 200) {
			t.Fatal("本地记录与执行结果不符")
		}
		if int(reads.Load()) != i+1 || int(attempt.Load()) != i {
			t.Fatal("旧话题没有先核对对应助手里的会话")
		}
	}
	for _, bad := range []store.Chat{
		{ID: id, Session: session, Agent: "openclaw"},
		{ID: id, Session: session, Agent: "codex"},
		{ID: id, Session: "another-session", Agent: "hermes"},
		{ID: id, Session: session, Agent: "hermes", Bot: &store.Bot{Profile: ".."}},
	} {
		if err := h.chats.Put(bad); err != nil {
			t.Fatal(err)
		}
		if rec := h.do("DELETE", sync, ""); rec.Code != 409 {
			t.Errorf("没有拒绝跨助手删除 %s", rec.Body)
		}
		if rec := h.do("DELETE", path, ""); rec.Code != 200 {
			t.Errorf("本地删除失败 %s", rec.Body)
		}
	}
	if err := h.chats.Put(ch); err != nil {
		t.Fatal(err)
	}
	if rec := h.do("DELETE", path, ""); rec.Code != 200 || reads.Load() != 7 || attempt.Load() != 6 {
		t.Error("旧页面或只删本地时不应触达 Hermes")
	}
}

// 旧话题在页面打开后若恢复过备份或切换助手，即使恰好同名同编号也要重新核对。
func TestDeleteHermesStaleProfile(t *testing.T) {
	h := newHarness(t)
	var touched atomic.Int32
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		touched.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer f.Close()
	if err := h.st.SetHermes(store.Hermes{URL: f.URL, Key: randomID("")}); err != nil {
		t.Fatal(err)
	}
	id := randomID("c_")
	ch := store.Chat{ID: id, Session: "aleph-" + id, Agent: "hermes", Bot: &store.Bot{Profile: "books", Name: "书舟"}}
	if err := h.chats.Put(ch); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/chats/" + id + "?hermes=" + h.view(id).Chat.HermesTarget
	ch.Bot = &store.Bot{Profile: "archive", Name: "书舟"}
	if err := h.chats.Put(ch); err != nil {
		t.Fatal(err)
	}
	rec := h.do("DELETE", path, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "chat_delete_target") || touched.Load() != 0 {
		t.Fatal("助手发生变化时不该接触远端")
	}
	if fresh, ok := h.chats.Get(id); !ok || fresh.Bot.ID() != "archive" {
		t.Fatal("误删了其他助手的记录")
	}
}
