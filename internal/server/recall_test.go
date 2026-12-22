package server

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/memory"
)

// Agent 查记忆：默认关着，只认密钥，只能查，别主动提的和暂停时都查不到。
func TestRecall(t *testing.T) {
	h := newHarness(t)
	call := func(key, origin, body string) (int, string) {
		r := httptest.NewRequest("POST", "/agent-memory", strings.NewReader(body))
		r.AddCookie(h.cookie)
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	ask := func(q string) string {
		return `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recall_shared_memories","arguments":{"query":"` + q + `"}}}`
	}
	if c, _ := call("x", "", list); c != 401 {
		t.Fatalf("没打开时不该应答：%d", c)
	}
	key := regexp.MustCompile(`aleph_mem_[\w-]+`).FindString(h.do("POST", "/api/v1/sunny/memory/agent", "").Body.String())
	if key == "" {
		t.Fatal("打开时应该给一次密钥")
	}
	if got := h.do("GET", "/api/v1/sunny/memory", "").Body.String(); strings.Contains(got, key) || !strings.Contains(got, `"agent":true`) {
		t.Fatalf("之后只说开着，不再给密钥：%s", got)
	}
	if c, _ := call("", "", list); c != 401 {
		t.Fatalf("只有登录的 Cookie 不行：%d", c)
	}
	if c, _ := call(key, "http://evil.example.com", list); c != 401 {
		t.Fatalf("网页发来的不理：%d", c)
	}
	if c, got := call(key, "", `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`); c != 200 || !strings.Contains(got, "2025-03-26") {
		t.Fatalf("握手：%d %s", c, got)
	}
	if c, got := call(key, "", list); c != 200 || len(got) > 900 {
		t.Fatalf("工具说明要短（每次对话都带着）：%d 字节 %d", c, len(got))
	}
	add := func(kind, text string) string {
		it, err := h.su.book.Add(memory.Item{Kind: kind, Text: text, Source: "hand", Weight: 5})
		if err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	add(memory.Like, "节奏慢的老电影")
	id := add(memory.Recent, "在学吉他")
	if _, got := call(key, "", ask("推荐一部电影")); !strings.Contains(got, "节奏慢的老电影") || strings.Contains(got, "吉他") {
		t.Fatalf("只给有关的：%s", got)
	}
	if _, got := call(key, "", ask("")); !strings.Contains(got, "节奏慢的老电影") {
		t.Fatalf("空着应该给概要：%s", got)
	}
	if _, got := call(key, "", ask("数据库迁移失败")); !strings.Contains(got, "没有找到") {
		t.Fatalf("没关系的事不该给：%s", got)
	}
	h.do("PUT", "/api/v1/sunny/memory/"+id, `{"quiet":true}`)
	if _, got := call(key, "", ask("吉他")); strings.Contains(got, "在学吉他") {
		t.Fatalf("别主动提的不给 Agent：%s", got)
	}
	h.do("PUT", "/api/v1/sunny/memory", `{"paused":true}`)
	if _, got := call(key, "", ask("电影")); strings.Contains(got, "老电影") {
		t.Fatalf("暂停时什么都不给：%s", got)
	}
	h.do("DELETE", "/api/v1/sunny/memory/agent", "")
	if c, _ := call(key, "", list); c != 401 {
		t.Fatalf("关掉以后旧密钥马上失效：%d", c)
	}
}
