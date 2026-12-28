package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/booksite"
	"github.com/tsienwan/aleph/internal/store"
)

const siteAccountPath = "/api/v1/settings/books/site"

func siteAccountSession() string {
	var key [16]byte
	rand.Read(key[:])
	return "remix_userid=12345; remix_userkey=" + hex.EncodeToString(key[:])
}

func siteAccountCall(t *testing.T, b bookSiteAccount, method string, in map[string]string, want int, code string, secrets ...string) {
	t.Helper()
	var body []byte
	if in != nil {
		body, _ = json.Marshal(in)
	}
	r := httptest.NewRequest(method, siteAccountPath, bytes.NewReader(body))
	w := httptest.NewRecorder()
	if method == "GET" {
		b.get(w, r)
	} else {
		b.change(w, r)
	}
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s 返回 %d，预期 %d 且禁止缓存", method, w.Code, want)
	}
	for _, s := range secrets {
		if s != "" && strings.Contains(w.Body.String(), s) {
			t.Fatal("响应暴露了登录信息或第三方错误")
		}
	}
	if want == http.StatusOK {
		site := b.st.Get().BookSite
		var out map[string]string
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || !maps.Equal(out, map[string]string{"origin": site.Origin, "revision": site.Revision}) {
			t.Fatal("成功时只能返回来源站和配置编号")
		}
	} else {
		var out struct{ Error struct{ Code string } }
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error.Code != code {
			t.Fatalf("%s 应返回错误 %s", method, code)
		}
	}
}

func TestBookSiteAccount(t *testing.T) {
	h := newHarness(t)
	reader := store.BookAccount{URL: "https://books.example.com", User: rand.Text(), Password: rand.Text(), Revision: store.NewID()}
	if err := h.st.Update(func(s *store.State) { s.BookAccount = reader }); err != nil {
		t.Fatal(err)
	}
	const first = "https://z-library.example"
	const other = "https://z-lib.example"
	user, password := rand.Text()+"@example.com", " "+rand.Text()+" "
	cookie, second := siteAccountSession(), siteAccountSession()
	login, check := 0, 0
	b := bookSiteAccount{st: h.st,
		login: func(_ context.Context, origin, u, p string) (string, error) {
			login++
			if origin != first || u != user || p != password {
				t.Fatal("账号、密码或登录站点不符")
			}
			return cookie, nil
		},
		check: func(_ context.Context, origin, c string) error {
			check++
			if origin != other || c != second {
				t.Fatal("检查使用了其他站点的会话，或带上了无关 Cookie")
			}
			return nil
		},
	}
	siteAccountCall(t, b, "GET", nil, 200, "")
	in := map[string]string{"revision": "", "origin": " HTTPS://Z-LIBRARY.example:443/ ", "user": user, "password": password, "cookie": ""}
	siteAccountCall(t, b, "PUT", in, 200, "", user, password, cookie)
	old := h.st.Get().BookSite
	if login != 1 || old.Revision == "" || old.Origin != first || old.Cookie != cookie {
		t.Fatal("邮箱登录没有保存验证过的来源和会话")
	}
	raw, err := json.Marshal(h.st.Get())
	if err != nil || bytes.Contains(raw, []byte(user)) || bytes.Contains(raw, []byte(password)) {
		t.Fatal("设置不应保留来源站邮箱或密码")
	}
	in = map[string]string{"revision": old.Revision, "origin": other, "user": "", "password": "", "cookie": "Cookie: lang=en; " + second}
	siteAccountCall(t, b, "PUT", in, 200, "", cookie, second)
	current := h.st.Get().BookSite
	if check != 1 || current.Revision == old.Revision || current.Cookie != second || current.Origin != other {
		t.Fatal("替换账号后没有刷新会话和配置编号")
	}
	siteAccountCall(t, b, "GET", nil, 200, "", cookie, second)
	siteAccountCall(t, b, "PUT", in, 409, "book_changed")
	ref := map[string]string{"revision": current.Revision}
	siteAccountCall(t, b, "POST", ref, 200, "", second)
	if check != 2 || h.st.Get().BookSite != current {
		t.Fatal("检查不能更改来源站设置")
	}
	siteAccountCall(t, b, "DELETE", ref, 200, "", second, other)
	removed := h.st.Get().BookSite
	if removed.Revision == current.Revision || removed.Revision == "" || removed != (store.BookSite{Revision: removed.Revision}) {
		t.Fatal("断开后只能留下新的配置编号")
	}
	for _, method := range []string{"DELETE", "POST"} {
		siteAccountCall(t, b, method, map[string]string{"revision": removed.Revision}, 409, "book_changed")
	}
	in["revision"] = ""
	siteAccountCall(t, b, "PUT", in, 409, "book_changed")
	if login != 1 || check != 2 || h.st.Get().BookAccount != reader || len(h.st.AgentRes().Active()) != 0 {
		t.Fatal("断开后触发了额外请求，或修改了 OPDS 连接、助手授权")
	}
}

func TestBookSiteAccountValidation(t *testing.T) {
	h := newHarness(t)
	b := bookSiteAccount{st: h.st}
	base := map[string]string{
		"revision": "", "origin": "https://zlib.example", "user": rand.Text() + "@example.com", "password": rand.Text(), "cookie": "",
	}
	for key := range base {
		in := maps.Clone(base)
		delete(in, key)
		if key == "revision" {
			siteAccountCall(t, b, "PUT", in, 409, "book_changed")
		} else {
			siteAccountCall(t, b, "PUT", in, 400, "bad_request")
		}
	}
	for _, origin := range []string{"https://books.example.com", "http://zlib.example", "https://zlib.example/config", "https://zlib.example:9443"} {
		in := maps.Clone(base)
		in["origin"] = origin
		siteAccountCall(t, b, "PUT", in, 400, "book_site_target")
	}
	for key, value := range map[string]string{"cookie": siteAccountSession(), "user": "invalid", "password": "new\nline"} {
		in := maps.Clone(base)
		in[key] = value
		siteAccountCall(t, b, "PUT", in, 400, "credential_invalid")
	}
	base["user"], base["password"] = "", ""
	for _, invalid := range []string{"sid=" + rand.Text(), siteAccountSession() + "; cf_clearance=" + rand.Text(), "Cookie: a=b\nX-Test: value"} {
		base["cookie"] = invalid
		siteAccountCall(t, b, "PUT", base, 400, "credential_cookie")
	}
	if h.st.Get().BookSite != (store.BookSite{}) {
		t.Fatal("非法输入修改了图书会话")
	}
}

func TestBookSiteAccountStaleAndFailed(t *testing.T) {
	h := newHarness(t)
	old := store.BookSite{Revision: store.NewID(), Origin: "https://zlib.example", Cookie: siteAccountSession()}
	next := store.BookSite{Revision: store.NewID(), Origin: old.Origin, Cookie: siteAccountSession()}
	if err := h.st.Update(func(s *store.State) { s.BookSite = old }); err != nil {
		t.Fatal(err)
	}
	in := map[string]string{"revision": old.Revision, "origin": old.Origin, "user": "", "password": "", "cookie": next.Cookie}
	trouble := rand.Text()
	b := bookSiteAccount{st: h.st, check: func(context.Context, string, string) error { return errors.New(trouble) }}
	siteAccountCall(t, b, "PUT", in, 502, "book_site_unavailable", trouble, next.Cookie)
	if h.st.Get().BookSite != old {
		t.Fatal("登录失败覆盖了原会话")
	}
	for _, result := range []error{nil, booksite.ErrLogin} {
		b.check = func(context.Context, string, string) error {
			if err := h.st.Update(func(s *store.State) { s.BookSite = next }); err != nil {
				t.Fatal(err)
			}
			return result
		}
		for _, method := range []string{"POST", "PUT"} {
			if err := h.st.Update(func(s *store.State) { s.BookSite = old }); err != nil {
				t.Fatal(err)
			}
			input := in
			if method == "POST" {
				input = map[string]string{"revision": old.Revision}
			}
			siteAccountCall(t, b, method, input, 409, "book_changed")
			if h.st.Get().BookSite != next {
				t.Fatal("旧响应覆盖了新会话")
			}
		}
	}
}

func TestBookSiteAccountRoutes(t *testing.T) {
	h := newHarness(t)
	if w := h.do("GET", siteAccountPath, ""); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("已登录所有者无法查看来源站状态")
	}
	if h.do("GET", siteAccountPath+"?cookie=1", "").Code != 400 {
		t.Fatal("查询不接受额外参数")
	}
	for _, body := range []string{`{"revision":"","url":""}`, `{"revision":null}`, `{"revision":"","revision":""}`, `{}{}`} {
		if h.do("PUT", siteAccountPath, body).Code != 400 {
			t.Fatal("没有拦截额外参数、空值或重复字段")
		}
	}
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	for _, method := range []string{"PUT", "DELETE", "POST"} {
		path := siteAccountPath
		if method == "POST" {
			path += "/check"
		}
		if w := h.do(method, path, "{}"); w.Code != 403 || !strings.Contains(w.Body.String(), "need_verify") {
			t.Fatal("图书网站操作须近期验证")
		}
	}
	h.cookie = nil
	if h.do("GET", siteAccountPath, "").Code != http.StatusUnauthorized {
		t.Fatal("未登录可访问图书网站连接")
	}
}
