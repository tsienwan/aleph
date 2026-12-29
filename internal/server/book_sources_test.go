package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/store"
)

func TestBookSourcesIndependentConnections(t *testing.T) {
	h := newHarness(t)
	calls := 0
	b := bookSettings{st: h.st, probe: func(_ context.Context, address, user, password string) string {
		calls++
		if address != "https://books.example.com/reader" || user == "" || password == "" {
			t.Fatal("没有独立验证阅读器账号")
		}
		if calls == 2 {
			return "browse"
		}
		return "ok"
	}}
	for _, title := range []string{"个人", "家庭"} {
		user, pass := rand.Text(), rand.Text()
		bookRequest(t, b, "PUT", map[string]any{"name": title, "kind": "opds", "url": "https://books.example.com/reader", "user": user, "password": pass, "enabled": true, "revision": ""}, 200, "", user, pass)
	}
	s := h.st.Get()
	if len(s.BookSources) != 2 || s.BookSources[0].ID == s.BookSources[1].ID || s.BookSources[0].Revision == s.BookSources[1].Revision || !s.BookSources[1].BrowseOnly {
		t.Fatal("同平台不同连接未独立保存")
	}
	first, second := s.BookSources[0], s.BookSources[1]
	if err := h.st.Update(func(s *store.State) {
		s.BookImports.Inboxes = map[string]store.BookInbox{first.ID: {Dir: "/个人"}, second.ID: {Dir: "/家庭"}}
	}); err != nil {
		t.Fatal(err)
	}
	bookRequest(t, b, "POST", map[string]string{"source_id": second.ID, "revision": first.Revision}, 409, "book_changed")
	bookRequest(t, b, "PUT", map[string]any{"source_id": first.ID, "revision": first.Revision, "enabled": false}, 200, "")
	s = h.st.Get()
	if s.BookSources[1] != second || !s.BookSources[0].Disabled || s.BookSources[0].Revision == first.Revision ||
		s.DefaultBookAccount() != second.BookAccount || len(s.BookImports.Inboxes) != 1 || s.BookImports.Inboxes[second.ID].Dir != "/家庭" || calls != 2 {
		t.Fatal("停用一个账号错误影响了另一个账号")
	}
	bookRequest(t, b, "DELETE", map[string]string{"source_id": first.ID, "revision": first.Revision}, 409, "book_changed")
	bookRequest(t, b, "DELETE", map[string]string{"source_id": first.ID, "revision": s.BookSources[0].Revision}, 200, "", first.User, first.Password)
	if now := h.st.Get(); len(now.BookSources) != 1 || now.BookSources[0] != second {
		t.Fatal("删除了错误的来源")
	}
}

func TestWebsiteAndOfficialSettings(t *testing.T) {
	h := newHarness(t)
	key := rand.Text()
	var requested []string
	b := bookSettings{st: h.st, metadata: func(_ context.Context, kind, secret string) error {
		requested = append(requested, kind)
		if kind == "googlebooks" && secret != key || kind == "openlibrary" && secret != "" {
			t.Fatal("官方书目密钥越界")
		}
		return nil
	}}
	website := map[string]string{"name": "站点", "kind": "website", "url": "https://books.example.com/home", "revision": ""}
	bookRequest(t, b, "PUT", website, 200, "")
	website["password"] = key
	bookRequest(t, b, "PUT", website, 400, "book_source", key)
	site := h.st.Get().BookSources[0]
	bookRequest(t, b, "POST", map[string]string{"source_id": site.ID, "revision": site.Revision}, 400, "book_source")
	in := map[string]string{"name": "书目", "kind": "googlebooks", "revision": ""}
	bookRequest(t, b, "PUT", in, 422, "book_key")
	in["password"], in["url"] = key, "https://other.example.com"
	bookRequest(t, b, "PUT", in, 400, "book_source", key)
	delete(in, "url")
	bookRequest(t, b, "PUT", in, 200, "", key)
	in["kind"] = "openlibrary"
	bookRequest(t, b, "PUT", in, 400, "book_source", key)
	delete(in, "password")
	bookRequest(t, b, "PUT", in, 200, "", key)
	if !reflect.DeepEqual(requested, []string{"googlebooks", "openlibrary"}) {
		t.Fatal("网页入口或非法请求不应访问远端")
	}
	if cfg := h.st.Get().DefaultBookAccount(); cfg.URL != "" || cfg.Password != "" {
		t.Fatal("非 OPDS 账号不应作为兼容登录")
	}
}

func TestBookScopeSavedRevision(t *testing.T) {
	h := newHarness(t)
	b := bookSettings{st: h.st, webform: func(context.Context, string, string, string) error { return nil }}
	for i := range 2 {
		rec := httptest.NewRecorder()
		in := `{"name":"书库","kind":"webform","url":"https://books.example.com/","revision":"","enabled":true}`
		b.connect(rec, httptest.NewRequest("PUT", booksPath, strings.NewReader(in)))
		var view struct {
			Saved string `json:"saved_revision"`
		}
		sources := h.st.Get().BookSources
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &view) != nil ||
			len(sources) != i+1 || view.Saved == "" || view.Saved != sources[i].Revision {
			t.Fatal("应能精确识别刚保存的同名来源")
		}
	}
}

func TestWebFormCookieChangesAreAtomic(t *testing.T) {
	h := newHarness(t)
	old, newCookie := "reader="+rand.Text(), "reader="+rand.Text()
	address := "https://books.example.com/"
	calls := 0
	var failure error
	b := bookSettings{st: h.st, webform: func(_ context.Context, url, user, secret string) error {
		calls++
		if url != address || user != "" || calls == 1 && secret != old || calls > 1 && secret != newCookie {
			t.Fatal("未使用本次明确填写的凭据")
		}
		return failure
	}}
	in := map[string]string{"kind": "webform", "name": "漫画", "url": address, "revision": "", "password": old}
	bookRequest(t, b, "PUT", in, 200, "", old)
	v := h.st.Get().BookSources[0]
	rec := httptest.NewRecorder()
	b.get(rec, nil)
	var view struct {
		Sources []struct{ Cookie, Search, Browse, Authenticated bool }
	}
	if json.Unmarshal(rec.Body.Bytes(), &view) != nil || len(view.Sources) != 1 || !view.Sources[0].Search || view.Sources[0].Browse || !view.Sources[0].Authenticated || !view.Sources[0].Cookie {
		t.Fatal("未正确声明网页登录与搜索能力")
	}
	in["source_id"], in["revision"] = v.ID, v.Revision
	in["url"], in["password"] = "https://other.example.com/", ""
	bookRequest(t, b, "PUT", in, 422, "book_form_login", old)
	in["url"] = address
	for _, invalid := range []string{
		"cf_clearance=" + rand.Text(), "Cookie: ", "Cookie: " + newCookie + "\r\nX-Other: " + rand.Text(),
		"Set-Cookie: " + newCookie, newCookie + "; Path=/", old + "; " + newCookie, rand.Text(),
	} {
		in["password"] = invalid
		bookRequest(t, b, "PUT", in, 422, "book_form_cookie", old, newCookie, invalid)
	}
	if calls != 1 {
		t.Fatal("地址变更后复用了旧 Cookie，或请求了浏览器验证凭据")
	}
	in["password"] = newCookie
	for err, code := range map[error]string{
		bookcatalog.ErrWebChallenge: "book_form_challenge", bookcatalog.ErrWebLogin: "book_form_login",
		bookcatalog.ErrWebForm: "book_form", bookcatalog.ErrWebDownload: "book_form_download",
		bookcatalog.ErrWebRedirect: "book_form_redirect", bookcatalog.ErrWebLoop: "book_form_loop", bookcatalog.ErrWebForbidden: "book_form_forbidden",
		bookcatalog.ErrWebIdentity: "book_form_identity", bookcatalog.ErrWebLoginForm: "book_form_signin",
		bookcatalog.ErrWebRequired: "book_form_required",
	} {
		failure = err
		bookRequest(t, b, "PUT", in, 422, code, old, newCookie)
		if h.st.Get().BookSources[0] != v {
			t.Fatal("验证失败覆盖了已有登录")
		}
	}
	failure = bookcatalog.ErrWebConnect
	bookRequest(t, b, "PUT", in, 502, "book_form_connect", old, newCookie)
	failure = nil
	in["password"] = "cookie: " + newCookie
	bookRequest(t, b, "PUT", in, 200, "", old, newCookie)
	if got := h.st.Get().BookSources[0]; got.ID != v.ID || got.Revision == v.Revision || got.Password != newCookie {
		t.Fatal("更新登录未撤销旧授权")
	}
	bookRequest(t, b, "POST", map[string]string{"source_id": v.ID, "revision": v.Revision}, 409, "book_changed")
}

// 同一个网站在不同访问方式下可能返回完全不同的页面。探测失败不留下连接或泄露响应内容。
func TestBookFormDiagnostics(t *testing.T) {
	h := newHarness(t)
	secret, private := rand.Text(), rand.Text()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("向不明确的登录入口提交了表单")
		}
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/public":
			if r.Header.Get("Cookie") != "" {
				t.Error("免登录发送了 Cookie")
			}
			w.WriteHeader(http.StatusUnauthorized)
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/offline":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/unsupported":
			w.Header().Set("Content-Type", "application/json")
		case "/verify":
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
		case "/moved":
			w.Header().Set("Location", "/redirected?ticket="+private)
			w.WriteHeader(http.StatusFound)
		case "/search":
			fmt.Fprint(w, `<form action="/find"><input type="search" name="q"></form>`)
		case "/external":
			fmt.Fprint(w, `<a href="/logout">登出</a><form action="https://other.example.com/find"><input name="q"></form>`)
		default:
			t.Error("访问了未声明的地址")
		}
		fmt.Fprint(w, private)
	}))
	defer srv.Close()
	b := newBookSettings(h.st, srv.Client())
	for _, tc := range []struct {
		path, user, password, code string
		status                     int
	}{
		{"/public", "", "", "book_form_required", 422},
		{"/blocked", "", "reader=" + secret, "book_form_forbidden", 422},
		{"/missing", "", "reader=" + secret, "book_form_missing", 422},
		{"/offline", "", "", "book_form_response", 502},
		{"/unsupported", rand.Text(), secret, "book_form_response", 502},
		{"/verify", "", "reader=" + secret, "book_form_challenge", 422},
		{"/moved", "", "reader=" + secret, "book_form_redirect", 422},
		{"/search", "", "reader=" + secret, "book_form_identity", 422},
		{"/search", rand.Text(), secret, "book_form_signin", 422},
		{"/external", "", "reader=" + secret, "book_feed_target", 400},
	} {
		in := map[string]string{"kind": "webform", "name": "测试书站", "url": srv.URL + tc.path, "revision": "", "user": tc.user, "password": tc.password}
		bookRequest(t, b, "PUT", in, tc.status, tc.code, secret, private)
		if len(h.st.Get().BookSources) != 0 {
			t.Fatal("错误保存了未验证的来源")
		}
	}
}

func TestCrossSourceReferenceRejected(t *testing.T) {
	h := mockShelf(t)
	first := h.st.Get().BookSources[0]
	other := first
	// 即使编号之外所有参数碰巧相同，仍不能跨来源使用发放给另一连接的翻页和下载引用。
	other.ID = store.NewID()
	if err := h.st.Update(func(s *store.State) { s.BookSources = append(s.BookSources, other) }); err != nil {
		t.Fatal(err)
	}
	verifyNow(h.harness)
	request := fmt.Sprintf(`{"source_id":%q,"revision":%q,"query":"星港","cursor":""}`, first.ID, first.Revision)
	w := h.call("search", request, 200)
	var result struct {
		Items []bookResult
		Next  string
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) < 2 || result.Next == "" {
		t.Fatal("缺少候选或游标")
	}
	h.call("search", fmt.Sprintf(`{"source_id":%q,"revision":%q,"query":"","cursor":%q}`, other.ID, other.Revision, result.Next), 409)
	h.call(result.Items[1].ID+"/download", fmt.Sprintf(`{"source_id":%q,"revision":%q,"dir":""}`, other.ID, other.Revision), 409)
	if h.downloads.Load() != 0 {
		t.Fatal("错误的来源消耗了下载次数")
	}
	if err := h.st.Update(func(s *store.State) { s.BookSources[1].Revision = store.NewID() }); err != nil {
		t.Fatal(err)
	}
	download := h.call(result.Items[1].ID+"/download", h.body(""), 200)
	var ready struct{ File string }
	if json.Unmarshal(download.Body.Bytes(), &ready) != nil || ready.File == "" {
		t.Fatal("切换另一个账号不应影响原有下载")
	}
	if err := h.st.Update(func(s *store.State) { s.BookSources[0].Revision = store.NewID() }); err != nil {
		t.Fatal(err)
	}
	h.call(ready.File+"/file", "", 409)
	if len(h.s.ready) != 0 || len(h.s.slots) != 0 {
		t.Fatal("失效的临时文件没有释放")
	}
}

// 使用真实的表单读取器、搜索及下载处理器，仅替换网络另一端。旧 Cookie 不能刷新新登录的文件。
func TestBookFormSearchSaveAndRenew(t *testing.T) {
	h := mockShelf(t)
	session, updated, token := rand.Text(), rand.Text(), rand.Text()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("reader")
		if err != nil || c.Value != session && c.Value != updated {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<a href="/account/logout">退出</a><form action="/find" method="get"><input name="q" type="search"></form>`)
		case "/find":
			if r.URL.Query().Get("q") != "星港" {
				t.Error("检索词不正确")
			}
			fmt.Fprintf(w, `<a download data-title="星港" data-format="txt" href="/file?ticket=%s">保存</a>`, token)
		case "/file":
			if r.URL.Query().Get("ticket") != token || c.Value != updated {
				t.Error("下载使用了错误凭据")
			}
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, bookSample)
		default:
			t.Error("额外的网站请求")
		}
	}))
	defer srv.Close()
	h.s.client = srv.Client()
	settings := newBookSettings(h.st, h.s.client)
	verifyNow(h.harness)
	input := map[string]string{"kind": "webform", "name": "图书站", "url": srv.URL + "/", "user": "", "password": "reader=" + session, "revision": ""}
	bookRequest(t, settings, "PUT", input, 200, "", session)
	first := h.st.Get().BookSources[1]
	search := func(source store.BookSource) string {
		raw := h.call("search", fmt.Sprintf(`{"source_id":%q,"revision":%q,"query":"星港","cursor":""}`, source.ID, source.Revision), 200).Body.String()
		var result struct{ Items []bookResult }
		if json.Unmarshal([]byte(raw), &result) != nil || len(result.Items) != 1 || result.Items[0].ID == "" || strings.Contains(raw, token) || strings.Contains(raw, session) || strings.Contains(raw, updated) || strings.Contains(raw, srv.URL) {
			t.Fatal("书目未正确签发下载编号或泄露凭据")
		}
		return result.Items[0].ID
	}
	download := func(source store.BookSource) string {
		return fmt.Sprintf(`{"source_id":%q,"revision":%q,"dir":""}`, source.ID, source.Revision)
	}
	h.call("search", fmt.Sprintf(`{"source_id":%q,"revision":%q,"query":"","cursor":""}`, first.ID, first.Revision), 422)
	id := search(first)
	input["source_id"], input["revision"], input["password"] = first.ID, first.Revision, "reader="+rand.Text()
	bookRequest(t, settings, "PUT", input, 422, "book_form_login", session)
	input["password"] = "reader=" + updated
	bookRequest(t, settings, "PUT", input, 200, "", session, updated)
	next := h.st.Get().BookSources[1]
	h.call(id+"/download", download(first), 409)
	h.call(id+"/download", download(next), 409)
	var ready struct{ File string }
	if json.Unmarshal(h.call(search(next)+"/download", download(next), 200).Body.Bytes(), &ready) != nil || ready.File == "" || h.call(ready.File+"/file", "", 200).Body.String() != bookSample {
		t.Fatal("重新登录后未能取走原书")
	}
}
