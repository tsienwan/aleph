package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type inboxReply struct {
	Inbox       []InboxItem `json:"inbox"`
	Unreachable []string    `json:"unreachable"`
}

func getInbox(t *testing.T, h *harness) inboxReply {
	t.Helper()
	rec := h.do("GET", "/api/v1/inbox", "")
	var out inboxReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("铃铛接口不对：%d %s", rec.Code, rec.Body)
	}
	return out
}

func TestInbox(t *testing.T) {
	h := newHarness(t)
	// 什么都没连接：空的，也不算“连不上”。
	if got := getInbox(t, h); len(got.Inbox) != 0 || len(got.Unreachable) != 0 {
		t.Fatalf("没连接时应该是空的：%+v", got)
	}

	ht, calls := fakeHostower(t)
	defer ht.Close()
	lbx := fakeLumibox(t)
	h.connect(lbx.URL)
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+ht.URL+`","mcp_token":"`+testMCPToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接 Hostower 失败：%d %s", rec.Code, rec.Body)
	}
	before := len(*calls)

	got := getInbox(t, h)
	if len(got.Inbox) != 2 || len(got.Unreachable) != 0 {
		t.Fatalf("应该是一条待批准、一条失败的下载：%+v", got)
	}
	a, d := got.Inbox[0], got.Inbox[1]
	// 待批准的排在前面；链接用我们保存的地址拼，在 Hostower 上打开；已经执行完的请求不算。
	if a.Kind != "approval" || a.ID != "approval:r-2" || a.Title != "重启 web 服务" || a.Level != "L2" || a.Detail != "web-1、web-2" ||
		a.Link != ht.URL+"/requests/r-2" || !a.External || a.At == 0 {
		t.Errorf("待批准的请求不对：%+v", a)
	}
	// 只有最近一天失败的离线下载；别的任务、正在下的、很久以前失败的都不算。
	if d.Kind != "download" || d.ID != "download:8" || d.Title != "https://example.com/b.iso" || d.Detail != "连接超时" || d.Link != "/downloads" || d.External {
		t.Errorf("失败的下载不对：%+v", d)
	}

	// 每次调 Hostower 都会写审计：一分钟内再看铃铛不再去问。
	getInbox(t, h)
	if n := len(*calls) - before; n != 1 {
		t.Errorf("Hostower 应该只被问一次，问了 %d 次：%v", n, *calls)
	}

	// Lumibox 连不上：其余照常，说一声是哪个连不上。
	lbx.Close()
	old := inboxLumiTTL
	inboxLumiTTL = 0
	defer func() { inboxLumiTTL = old }()
	got = getInbox(t, h)
	if len(got.Unreachable) != 1 || got.Unreachable[0] != "lumibox" || len(got.Inbox) != 1 || got.Inbox[0].Kind != "approval" {
		t.Fatalf("Lumibox 连不上时不对：%+v", got)
	}
	if strings.Contains(h.do("GET", "/api/v1/inbox", "").Body.String(), testMCPToken) {
		t.Fatal("铃铛接口露出了令牌")
	}
}
