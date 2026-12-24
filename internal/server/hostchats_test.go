package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

const testChatToken = "htc_test_token_only"

var pngHead = "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 64)

// fakeChatlink 模拟 Hostower 的会话入口，记下每次收到的“方法 路径?参数”和正文。fail 里有的路径按它回错误。
type fakeChatlink struct {
	*httptest.Server
	mu     sync.Mutex
	calls  []string
	bodies []string
	fail   map[string]int // 路径 → 状态码
	files  map[string]string
	alias  map[string]string // 不为 nil 时是认得主机别名的新版本：真名 → 别名
	bots   []any             // 不为 nil 时是能新建智能体的新版本，web-2 上是容器版的 Hermes，这些是里面的智能体
	edit   map[string]any    // 不为 nil 时是能修改智能体的新版本，这是 web-2 上 xhs-1a2b 现在的内容
}

func (f *fakeChatlink) seen() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeChatlink) last() (call, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1], f.bodies[len(f.bodies)-1]
}

func newChatlink(t *testing.T) *fakeChatlink {
	f := &fakeChatlink{fail: map[string]int{}, files: map[string]string{}}
	chat := map[string]any{
		"id": "ch-1", "title": "看看磁盘", "lead": true, "peers": []any{map[string]any{"host": "web-1", "kind": "claude"}}, "at": "2026-01-02T00:00:00Z",
		"turns": []any{map[string]any{"at": "2026-01-02T00:00:00Z", "text": "看看磁盘", "replies": []any{
			map[string]any{"host": "web-1", "kind": "claude", "request": "rq_1", "state": "pending",
				"switch": map[string]any{"from": "gpt-x", "model": "deepseek-x", "provider": "b", "why": "limit", "raw": "不认识的不往外带"}}}}},
		"waiting": []any{map[string]any{"id": "rq_1", "level": "L1", "approveUrl": "https://elsewhere.example.com/phish"}}, "mine": true, "secret": "不认识的不往外带",
	}
	say := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p, ok := strings.CutPrefix(r.URL.Path, "/chatlink/v1")
		if !ok {
			io.WriteString(w, "<!doctype html>")
			return
		}
		f.mu.Lock()
		f.calls, f.bodies = append(f.calls, r.Method+" "+r.URL.RequestURI()), append(f.bodies, string(body))
		status, file := f.fail[p], f.files[r.URL.Query().Get("path")]
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+testChatToken || r.Header.Get("Cookie") != "" {
			say(w, 401, map[string]any{"error": "会话令牌无效或已过期"})
			return
		}
		if status != 0 {
			say(w, status, map[string]any{"error": "Hostower 说的原因"})
			return
		}
		switch r.Method + " " + p {
		case "GET /chats":
			out := map[string]any{"chats": []any{map[string]any{"id": "ch-1", "title": "看看磁盘", "peers": chat["peers"], "at": chat["at"], "open": []any{"rq_1"}, "waiting": true},
				map[string]any{"id": "../x", "title": "怪编号", "at": chat["at"]}}, "groups": map[string]any{"web-1/claude+web-2/hermes": "巡检组"}}
			if f.alias != nil {
				out["aliases"] = f.alias
			}
			say(w, 200, out)
		case "PUT /chats/ch-1/title":
			say(w, 200, map[string]any{"title": "看看 磁盘"})
		case "PUT /groups":
			say(w, 200, map[string]any{"name": "巡检组"})
		case "GET /agents":
			list := []any{map[string]any{"host": "web-1", "kind": "claude", "title": "Claude Code", "online": true, "lead": true, "canWrite": true, "dir": "/srv/secret"},
				map[string]any{"host": "web-1", "kind": "hermes", "online": true}, map[string]any{"host": "web-2", "kind": "hermes", "online": true, "container": f.bots != nil}}
			for _, b := range f.bots {
				list = append(list, b)
			}
			out := map[string]any{"agents": list, "newBots": f.bots != nil, "editBots": f.edit != nil}
			if f.bots != nil {
				out["leadSet"] = true
			}
			if f.alias != nil {
				out["aliases"] = f.alias
			}
			say(w, 200, out)
		case "POST /bots":
			say(w, 200, map[string]any{"bot": map[string]any{"host": "web-2", "kind": "hermes", "profile": "trip-1a2b", "name": "旅行规划", "state": "pending",
				"wait": map[string]any{"id": "rq_9", "level": "L1", "approveUrl": "https://elsewhere.example.com/phish"}, "secret": "不认识的不往外带"}})
		case "GET /bots/web-2/trip-1a2b":
			say(w, 200, map[string]any{"bot": map[string]any{"host": "web-2", "kind": "hermes", "profile": "trip-1a2b", "name": "旅行规划", "state": "ready"}})
		case "GET /bots/web-2/xhs-1a2b", "PUT /bots/web-2/xhs-1a2b":
			say(w, 200, map[string]any{"bot": map[string]any{"host": "web-2", "kind": "hermes", "profile": "xhs-1a2b", "name": "小红书编辑", "face": "drop.teal", "state": "ready", "edit": f.edit}})
		case "GET /chats/search":
			say(w, 200, map[string]any{"chats": []any{map[string]any{"id": "ch-1", "title": "看看磁盘", "peers": chat["peers"], "at": chat["at"], "turn": 0, "who": "web-1/claude", "text": "磁盘用了一半", "n": 2}}})
		case "GET /library":
			say(w, 200, map[string]any{"files": []any{map[string]any{"chat": "ch-1", "title": "看看磁盘", "turn": 0, "at": chat["at"], "host": "web-1", "kind": "claude", "path": "/out/a.png"}}})
		case "GET /models":
			say(w, 200, map[string]any{"caps": map[string]any{"providers": []any{map[string]any{"id": "a", "name": "A", "auth": "free", "models": []any{
				map[string]any{"id": "m1", "efforts": nil}, map[string]any{"id": "m2", "efforts": []any{}}}}}, "follow": []any{"low"}}, "efforts": []any{"low", "high"}})
		case "GET /chats/ch-1":
			say(w, 200, chat)
		case "POST /chats":
			say(w, 200, map[string]any{"chat": chat, "error": "有一台没提交成"})
		case "POST /chats/ch-1/stop":
			say(w, 200, map[string]any{"chat": chat})
		case "GET /chats/ch-1/file":
			if file == "" {
				say(w, 404, map[string]any{"error": "文件不存在"})
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			io.WriteString(w, file)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (h *harness) link(f *fakeChatlink) {
	h.t.Helper()
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`","chat_token":"`+testChatToken+`"}`); rec.Code != http.StatusOK {
		h.t.Fatalf("连接 Hostower 会话：%d %s", rec.Code, rec.Body)
	}
}

// 会话令牌：试过才存、加密落盘、不回给浏览器，改地址要重填，能单独去掉。
func TestChatTokenSettings(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`","chat_token":"htc_wrong"}`); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "hostower_unauthorized") || h.st.Hostower().URL != "" {
		t.Fatalf("错的会话令牌不应该保存：%d %s", rec.Code, rec.Body)
	}
	if boot := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(boot, `"hostower_chats":false`) {
		t.Fatalf("没连时：%s", boot)
	}
	h.link(f)
	rec := h.do("GET", "/api/v1/settings/hostower", "")
	if b := rec.Body.String(); !strings.Contains(b, `"chats":true`) || strings.Contains(b, testChatToken) {
		t.Fatalf("设置接口：%s", b)
	}
	if boot := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(boot, `"hostower_chats":true`) || strings.Contains(boot, testChatToken) {
		t.Fatalf("连上以后：%s", boot)
	}
	if b, _ := os.ReadFile(filepath.Join(h.dir, "config.json")); strings.Contains(string(b), testChatToken) {
		t.Fatal("设置文件里有明文的会话令牌")
	}
	if st, err := store.Open(h.dir, ""); err != nil || st.Hostower().ChatToken != testChatToken {
		t.Fatalf("重新打开后令牌不对：%v", err)
	}
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"https://other.example.com"}`); !strings.Contains(rec.Body.String(), "token_required") || h.st.Hostower().URL != f.URL {
		t.Fatalf("换地址不重填令牌应该被拒绝：%s", rec.Body)
	}
	// 沿用已存的令牌时不再去试；唯一的令牌不能去掉。
	n := f.seen()
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`"}`); rec.Code != http.StatusOK || f.seen() != n || h.st.Hostower().ChatToken != testChatToken {
		t.Fatalf("沿用令牌：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`","clear":"chat"}`); !strings.Contains(rec.Body.String(), "token_required") {
		t.Fatalf("一个令牌都不剩应该被拒绝：%s", rec.Body)
	}
	h.st.Update(func(s *store.State) { s.Hostower.MetricsToken = "p" })
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`","clear":"chat"}`); rec.Code != http.StatusOK || h.st.Hostower().ChatToken != "" || h.st.Hostower().MetricsToken != "p" {
		t.Fatalf("单独去掉会话令牌：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", "/api/v1/hostower/chats", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "hostower_no_token") {
		t.Fatalf("没有会话令牌时：%d %s", rec.Code, rec.Body)
	}
	// 旧版本的 Hostower 不认识会话入口，回的是网页。
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<!doctype html>")
	}))
	defer old.Close()
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+old.URL+`","chat_token":"`+testChatToken+`"}`); !strings.Contains(rec.Body.String(), "hostower_no_link") {
		t.Fatalf("旧版本要说清楚：%d %s", rec.Code, rec.Body)
	}
}

func TestHostowerChats(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)

	body := h.do("GET", "/api/v1/hostower/chats", "").Body.String()
	if !strings.Contains(body, `"url":"`+f.URL+`/agents?chat=ch-1"`) || strings.Count(body, `"url"`) != 1 || !strings.Contains(body, `"open":[]`) {
		t.Fatalf("会话列表：%s", body)
	}
	body = h.do("GET", "/api/v1/hostower/chats/ch-1", "").Body.String()
	// 去批准的地址用保存的地址拼，不用回应里带的；不认识的字段不往外带。
	if !strings.Contains(body, `"approve_url":"`+f.URL+`/requests/rq_1"`) || strings.Contains(body, "elsewhere") || strings.Contains(body, "secret") || !strings.Contains(body, `"files":[]`) || !strings.Contains(body, `"mine":true`) {
		t.Fatalf("会话：%s", body)
	}
	if !strings.Contains(body, `"switch":{"from":"gpt-x","model":"deepseek-x","provider":"b","why":"limit"}`) {
		t.Fatalf("换了备用模型要说明：%s", body)
	}
	if body = h.do("GET", "/api/v1/hostower/agents", "").Body.String(); !strings.Contains(body, `"canWrite":true`) || strings.Contains(body, "/srv") {
		t.Fatalf("助手：%s", body)
	}
	// 主机名里的怪字符原样当参数的值，不会变成别的参数。
	body = h.do("GET", "/api/v1/hostower/models?host=db+%22%26kind%3Dx%2F%E4%BA%8C%22&kind=claude", "").Body.String()
	if call, _ := f.last(); call != "GET /chatlink/v1/models?host=db+%22%26kind%3Dx%2F%E4%BA%8C%22&kind=claude" {
		t.Fatalf("问模型：%s", call)
	}
	// null 是不知道，空列表是调不了，不能混。
	if !strings.Contains(body, `"id":"m1","name":"","efforts":null`) || !strings.Contains(body, `"id":"m2","name":"","efforts":[]`) || !strings.Contains(body, `"auth":"free"`) {
		t.Fatalf("模型：%s", body)
	}

	rec := h.do("POST", "/api/v1/hostower/chats", `{"agents":[{"host":"web/1 &?","kind":"claude"}],"text":" 你好 ","write":true,"model":"m1","effort":"low"}`)
	if _, sent := f.last(); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"warning":"Hostower：有一台没提交成"`) ||
		sent != `{"agents":["web/1 \u0026?/claude"],"text":"你好","write":true,"model":"m1","effort":"low"}` {
		t.Fatalf("新开会话：%d %s 发出去的是 %s", rec.Code, rec.Body, sent)
	}
	h.do("POST", "/api/v1/hostower/chats", `{"chat":"ch-1","agents":[{"host":"web-1","kind":"claude"}],"text":"接着说"}`)
	if _, sent := f.last(); sent != `{"chat":"ch-1","text":"接着说","write":false}` {
		t.Fatalf("接着说：%s", sent)
	}
	if rec := h.do("POST", "/api/v1/hostower/chats/ch-1/stop", ""); rec.Code != http.StatusOK {
		t.Fatalf("停下：%d %s", rec.Code, rec.Body)
	}

	// 不对的请求不往 Hostower 发。
	n := f.seen()
	for _, x := range [][3]string{
		{"POST", "/api/v1/hostower/chats", `{"agents":[{"host":"web-1","kind":"claude"}],"text":"  "}`},
		{"POST", "/api/v1/hostower/chats", `{"agents":[{"host":"web-1","kind":"claude"}],"text":"` + strings.Repeat("长", 4001) + `"}`},
		{"POST", "/api/v1/hostower/chats", `{"agents":[],"text":"你好"}`},
		{"POST", "/api/v1/hostower/chats", `{"agents":[{"host":"","kind":"claude"}],"text":"你好"}`},
		{"POST", "/api/v1/hostower/chats", `{"chat":"../x","text":"你好"}`},
		{"GET", "/api/v1/hostower/models?host=web-1", ""},
		{"GET", "/api/v1/hostower/chats/a%2Fb", ""},
		{"POST", "/api/v1/hostower/chats/a%3Fb/stop", ""},
		{"GET", "/api/v1/hostower/chats/ch-1/file?turn=-1&host=web-1&kind=claude&path=/a.png", ""},
		{"GET", "/api/v1/hostower/chats/ch-1/file?turn=0&host=web-1&kind=claude", ""},
	} {
		if rec := h.do(x[0], x[1], x[2]); rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s 应该是 400，得到 %d %s", x[0], x[1], rec.Code, rec.Body)
		}
	}
	if f.seen() != n {
		t.Fatal("不对的请求不该发给 Hostower")
	}

	// Hostower 回的错误各有各的说法。
	for status, want := range map[int]struct {
		code   int
		body   string
		reason bool
	}{
		400: {400, "hostower_refused", true}, 401: {502, "hostower_unauthorized", true}, 403: {403, "hostower_refused", true}, 404: {404, "hostower_gone", false},
		409: {409, "hostower_chat_busy", false}, 413: {413, "hostower_file_too_large", false}, 429: {429, "hostower_too_many", false}, 500: {502, "hostower_error", true},
	} {
		f.mu.Lock()
		f.fail = map[string]int{"/chats/ch-1": status}
		f.mu.Unlock()
		rec := h.do("GET", "/api/v1/hostower/chats/ch-1", "")
		if rec.Code != want.code || !strings.Contains(rec.Body.String(), `"`+want.body+`"`) || strings.Contains(rec.Body.String(), "Hostower 说的原因") != want.reason {
			t.Errorf("Hostower 回 %d 时：%d %s", status, rec.Code, rec.Body)
		}
	}
	f.Close()
	if rec := h.do("GET", "/api/v1/hostower/chats", ""); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "hostower_unreachable") || strings.Contains(rec.Body.String(), testChatToken) {
		t.Fatalf("连不上时：%d %s", rec.Code, rec.Body)
	}
}

// 主机的别名：名单、会话列表和铃铛里带着，只用来显示；认助手、发消息用的还是真名。
func TestHostowerAliases(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)
	read := func(path string) string { return h.do("GET", "/api/v1"+path, "").Body.String() }
	if a, c := read("/hostower/agents"), read("/hostower/chats"); strings.Contains(a, `"alias"`) || strings.Contains(c, `"alias"`) {
		t.Fatalf("那边没说就没有：%s %s", a, c)
	}
	name := func(s string) {
		f.mu.Lock()
		f.alias = map[string]string{"web-1": s, "没用到的": "x"}
		f.mu.Unlock()
	}
	name(" 官网\u202e\n主站" + strings.Repeat("长", 40))
	want := `"host":"web-1","alias":"官网 主站` + strings.Repeat("长", 27) + `","kind":"claude"`
	if a := read("/hostower/agents"); strings.Count(a, `"alias"`) != 2 || !strings.Contains(a, want) || !strings.Contains(a, `"host":"web-2","kind":"hermes"`) || strings.Contains(a, "没用到的") {
		t.Fatalf("名单：%s", a)
	}
	name("官网")
	if c := read("/hostower/chats"); !strings.Contains(c, `"peers":[{"host":"web-1","alias":"官网","kind":"claude"}]`) || strings.Contains(c, "没用到的") {
		t.Fatalf("会话列表：%s", c)
	}
	if a := getInbox(t, h).Inbox[0]; a.ID != "approval:rq_1" || a.Detail != "官网" {
		t.Fatalf("铃铛：%+v", a)
	}
	// 页面交回来的带着别名，也只按真名说是谁。
	h.do("POST", "/api/v1/hostower/chats", `{"agents":[{"host":"web-1","alias":"官网","kind":"claude"}],"text":"你好"}`)
	if _, sent := f.last(); sent != `{"agents":["web-1/claude"],"text":"你好","write":false}` {
		t.Fatalf("发出去的：%s", sent)
	}
	// 去掉别名：下次读就回到真名，不用重新连接。
	name("")
	if a := read("/hostower/agents"); strings.Contains(a, `"alias"`) {
		t.Fatalf("去掉以后：%s", a)
	}
}

// 回复里的文件：按内容认类型，网页不会被当网页打开，一小会儿内不让 Hostower 重读。
func TestHostowerChatFile(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)
	f.files["/tmp/截图 1.png"] = pngHead
	f.files["/tmp/a.png"] = "<html><script>alert(1)</script></html>"
	f.files["/tmp/说明.md"] = "# 标题"
	f.files["/tmp/big.zip"] = strings.Repeat("x", hostower.MaxChatFile+1)
	at := func(p string) string {
		return "/api/v1/hostower/chats/ch-1/file?turn=0&host=web-1&kind=claude&path=" + p
	}

	n := f.seen()
	info := h.do("GET", at("/tmp/%E6%88%AA%E5%9B%BE%201.png")+"&info=1", "")
	if !strings.Contains(info.Body.String(), `"type":"image/png"`) || !strings.Contains(info.Body.String(), `"size":72`) || info.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("文件的说明：%s", info.Body)
	}
	rec := h.do("GET", at("/tmp/%E6%88%AA%E5%9B%BE%201.png"), "")
	hd := rec.Header()
	if rec.Body.String() != pngHead || hd.Get("Content-Type") != "image/png" || !strings.HasPrefix(hd.Get("Content-Disposition"), "inline") || !strings.Contains(hd.Get("Content-Security-Policy"), "sandbox") ||
		hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Cache-Control") != "private, max-age=3600" {
		t.Fatalf("图片：%d %v", rec.Code, hd)
	}
	if f.seen() != n+1 {
		t.Fatalf("同一个文件应该只读一次，读了 %d 次", f.seen()-n)
	}
	// 名字是图片、内容是网页：当文件下载，不直接显示。
	rec = h.do("GET", at("/tmp/a.png"), "")
	if hd := rec.Header(); hd.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(hd.Get("Content-Disposition"), "attachment") {
		t.Fatalf("网页：%v", hd)
	}
	if b := h.do("GET", at("/tmp/%E8%AF%B4%E6%98%8E.md")+"&info=1", "").Body.String(); !strings.Contains(b, `"type":"text/markdown"`) {
		t.Fatalf("文档：%s", b)
	}
	if rec := h.do("GET", at("/tmp/big.zip"), ""); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("太大的文件：%d", rec.Code)
	}
	if rec := h.do("GET", at("/etc/passwd"), ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "hostower_gone") {
		t.Fatalf("没有的文件：%d %s", rec.Code, rec.Body)
	}
	// 没登录看不到，换了连接也不留着。
	me := h.cookie
	h.cookie = nil
	if rec := h.do("GET", at("/tmp/a.png"), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("没登录应该是 401，得到 %d", rec.Code)
	}
	h.cookie = me
	n = f.seen()
	h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`"}`)
	h.do("GET", at("/tmp/a.png"), "")
	if f.seen() != n+1 {
		t.Fatal("重新连接以后应该重新去取")
	}
}

// 主机收起来、部署时禁用了主机：会话接口都拒绝，一次都不去问 Hostower。
func TestHostowerChatsHidden(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)
	n := f.seen()
	paths := [][3]string{{"GET", "agents", ""}, {"GET", "models?host=web-1&kind=claude", ""}, {"GET", "chats", ""}, {"GET", "chats/ch-1", ""}, {"POST", "chats/ch-1/stop", ""},
		{"PUT", "chats/ch-1/title", `{"title":"x"}`}, {"PUT", "groups", `{"name":"x","peers":[{"host":"web-1","kind":"claude"},{"host":"web-2","kind":"hermes"}]}`},
		{"POST", "chats", `{"chat":"ch-1","text":"你好"}`}, {"GET", "chats/ch-1/file?turn=0&host=web-1&kind=claude&path=/a.png", ""}}
	check := func(status int, code string) {
		t.Helper()
		for _, x := range paths {
			if rec := h.do(x[0], "/api/v1/hostower/"+x[1], x[2]); rec.Code != status || !strings.Contains(rec.Body.String(), code) {
				t.Errorf("%s %s：%d %s", x[0], x[1], rec.Code, rec.Body)
			}
		}
		if boot := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(boot, `"hostower_chats":false`) {
			t.Errorf("启动信息：%s", boot)
		}
		if f.seen() != n {
			t.Fatal("不该去问 Hostower")
		}
	}
	h.do("PUT", "/api/v1/settings/hosts", `{"on":false}`)
	check(http.StatusConflict, "hostower_not_connected")
	h.do("PUT", "/api/v1/settings/hosts", `{"on":true}`)
	h.st.DisableHosts()
	check(http.StatusForbidden, "hosts_disabled")
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+f.URL+`","chat_token":"`+testChatToken+`"}`); rec.Code != http.StatusForbidden || f.seen() != n {
		t.Fatalf("禁用以后不能连：%d", rec.Code)
	}
}

// 直接连着的 Hermes 和 Hostower 里的合并：同时只认一台主机；密钥重填还算数，换了地址就不算了；禁用主机时不记也不带进来。
func TestMergeAgent(t *testing.T) {
	f, a, b := newChatlink(t), newFakeHermes(t), newFakeHermes(t)
	defer a.Close()
	defer b.Close()
	h := newHarness(t)
	h.link(f)
	own := func() (out []string) {
		var v struct {
			Agents []struct {
				Host, Kind string
				Own        bool
			}
		}
		json.Unmarshal(h.do("GET", "/api/v1/hostower/agents", "").Body.Bytes(), &v)
		if len(v.Agents) != 3 {
			t.Fatalf("应该有三个助手：%+v", v)
		}
		for _, x := range v.Agents {
			if x.Own {
				out = append(out, x.Host+"/"+x.Kind)
			}
		}
		return out
	}
	merge := func(body string, want int) {
		t.Helper()
		if rec := h.do("PUT", "/api/v1/hostower/agents/own", body); rec.Code != want {
			t.Fatalf("%s：%d %s", body, rec.Code, rec.Body)
		}
	}
	is := func(want ...string) {
		t.Helper()
		if got := own(); !slices.Equal(got, want) {
			t.Fatalf("合并了的应该是 %v，得到 %v", want, got)
		}
	}
	connect := func(url, more string) {
		t.Helper()
		if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"`+url+`","key":"`+testHermesKey+`"`+more+`}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "web-") {
			t.Fatalf("连接 Hermes：%d %s", rec.Code, rec.Body)
		}
	}

	merge(`{"host":"web-1","kind":"hermes","on":true}`, http.StatusBadRequest) // 还没直接连着
	connect(a.URL, "")
	is()
	merge(`{"host":"","kind":"hermes","on":true}`, http.StatusBadRequest)
	merge(`{"host":"web-1","kind":"claude","on":true}`, http.StatusBadRequest)
	n := f.seen()
	merge(`{"host":"web-1","kind":"hermes","on":true}`, http.StatusOK)
	merge(`{"host":"web-2","kind":"hermes","on":true}`, http.StatusOK)
	if f.seen() != n {
		t.Fatal("合并只改 Aleph 自己，不该去问 Hostower")
	}
	is("web-2/hermes")
	connect(a.URL, "")
	is("web-2/hermes")
	merge(`{"host":"web-2","kind":"hermes","on":false}`, http.StatusOK)
	is()
	connect(a.URL, `,"host":"web-1"`) // 用 Hostower 一键开启的，知道是哪台
	is("web-1/hermes")
	connect(b.URL, "")
	is()

	h.st.DisableHosts()
	merge(`{"host":"web-1","kind":"hermes","on":true}`, http.StatusForbidden)
	connect(b.URL, `,"host":"web-1"`)
	if got := h.st.Hermes().Host; got != "" {
		t.Fatalf("禁用主机以后不该记下主机名：%s", got)
	}
}

// 给存在 Hostower 的会话和群改名：名字先收拾干净再交过去，不合适的不去问。
func TestHostowerChatNames(t *testing.T) {
	f := newChatlink(t)
	h := newHarness(t)
	h.link(f)
	if b := h.do("GET", "/api/v1/hostower/chats", "").Body.String(); !strings.Contains(b, `"groups":{"web-1/claude+web-2/hermes":"巡检组"}`) {
		t.Fatalf("群名：%s", b)
	}
	if rec := h.do("PUT", "/api/v1/hostower/chats/ch-1/title", `{"title":"  看看  磁盘 "}`); rec.Code != http.StatusOK || rec.Body.String() != `{"title":"看看 磁盘"}`+"\n" {
		t.Fatalf("改会话名：%d %s", rec.Code, rec.Body)
	}
	if call, sent := f.last(); call != "PUT /chatlink/v1/chats/ch-1/title" || sent != `{"title":"看看 磁盘"}` {
		t.Fatalf("交过去的：%s %s", call, sent)
	}
	pair := `"peers":[{"host":"web-1","kind":"claude"},{"host":"web-2","kind":"hermes","profile":"trip-1a2b"}]`
	for _, name := range []string{" 巡检  组 ", ""} {
		if rec := h.do("PUT", "/api/v1/hostower/groups", `{"name":"`+name+`",`+pair+`}`); rec.Code != http.StatusOK {
			t.Fatalf("改群名 %q：%d %s", name, rec.Code, rec.Body)
		}
		if _, sent := f.last(); !strings.Contains(sent, `"name":"`+strings.Join(strings.Fields(name), " ")+`"`) || !strings.Contains(sent, `"profile":"trip-1a2b"`) {
			t.Fatalf("交过去的：%s", sent)
		}
	}
	n := f.seen()
	for _, x := range [][2]string{
		{"chats/ch-1/title", `{"title":" "}`}, {"chats/ch-1/title", `{"title":"` + strings.Repeat("长", 81) + `"}`}, {"chats/..%2Fx/title", `{"title":"x"}`},
		{"groups", `{"name":"` + strings.Repeat("长", 41) + `",` + pair + `}`}, {"groups", `{"name":"x","peers":[{"host":"web-1","kind":"claude"}]}`}, {"groups", `{"name":"x","peers":[{"host":"web-1","kind":"claude"},{"host":"web-1","kind":""}]}`},
	} {
		if rec := h.do("PUT", "/api/v1/hostower/"+x[0], x[1]); rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s：%d", x[0], x[1], rec.Code)
		}
	}
	if f.seen() != n {
		t.Fatal("不合适的名字不该去问 Hostower")
	}
}
