package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

const booksPath = "/api/v1/settings/books"

func mockBookSources(a store.BookAccount) []store.BookSource {
	return []store.BookSource{{BookAccount: a, ID: store.NewID(), Kind: "opds", Name: "OPDS"}}
}

// 验证只走注入的探测函数。
func bookRequest(t *testing.T, b bookSettings, method string, in any, status int, code string, secrets ...string) {
	t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	path := booksPath
	if method == "POST" {
		path += "/check"
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler := map[string]http.HandlerFunc{"GET": b.get, "PUT": b.connect, "POST": b.check, "DELETE": b.disconnect}[method]
	handler(rec, req)
	for _, s := range secrets {
		if s != "" && bytes.Contains(rec.Body.Bytes(), []byte(s)) {
			t.Fatal("图书服务的凭据或第三方错误原文出现在响应中")
		}
	}
	if rec.Code != status {
		t.Fatalf("%s 得到 %d，期望 %d", method, rec.Code, status)
	}
	if status == http.StatusOK {
		a := b.st.Get().DefaultBookAccount()
		var got struct {
			URL, Revision string
			Sources       []map[string]any
		}
		if json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.URL != a.URL || got.Revision != a.Revision || len(got.Sources) != len(b.st.Get().BookSources) {
			t.Fatal("图书连接响应应兼容默认地址和配置编号，并列出来源")
		}
		return
	}
	var out struct{ Error struct{ Code string } }
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Error.Code != code {
		t.Fatalf("%s 没有得到预期错误 %s", method, code)
	}
}

func TestBookAccountSettings(t *testing.T) {
	h := newHarness(t)
	if err := h.st.Update(func(s *store.State) {
		s.Indexer = store.Indexer{URL: "https://index.example.com", Key: rand.Text()}
		s.AgentRes = store.AgentRes{Hash: rand.Text(), Mode: "search", PrimaryID: store.NewID()}
	}); err != nil {
		t.Fatal(err)
	}
	before := h.st.Get()
	user, password := rand.Text(), rand.Text()
	const origin = "https://books.example.com"
	calls := 0
	b := bookSettings{st: h.st, probe: func(_ context.Context, url, u, p string) string {
		calls++
		if url != origin || u != user || p != password {
			t.Fatal("没有使用指定的图书连接或阅读器凭据")
		}
		return "ok"
	}}
	bookRequest(t, b, "GET", nil, 200, "")
	in := store.BookAccount{URL: origin + "/opds/", User: user, Password: password}
	bookRequest(t, b, "PUT", in, 200, "", user, password)
	saved := h.st.Get().DefaultBookAccount()
	if saved.URL != origin || saved.User != user || saved.Password != password || saved.Revision == "" || calls != 1 {
		t.Fatal("连接应在验证成功后保存，并生成配置编号")
	}
	bookRequest(t, b, "GET", nil, 200, "", user, password)
	ref := map[string]string{"revision": saved.Revision}
	bookRequest(t, b, "POST", ref, 200, "", user, password)
	if calls != 2 || h.st.Get().DefaultBookAccount() != saved {
		t.Fatal("检查应只验证一次，不能改动已存连接")
	}
	bookRequest(t, b, "DELETE", ref, 200, "", user, password)
	bookRequest(t, b, "POST", ref, 409, "book_changed")
	after := h.st.Get()
	revision := after.DefaultBookAccount().Revision
	if revision == "" || revision == saved.Revision || after.DefaultBookAccount() != (store.BookAccount{Revision: revision}) {
		t.Fatal("断开后只能保留新生成的配置编号")
	}
	bookRequest(t, b, "GET", nil, 200, "", origin, user, password)
	for _, method := range []string{"POST", "DELETE"} {
		bookRequest(t, b, method, map[string]string{"revision": revision}, 409, "book_changed")
	}
	bookRequest(t, b, "PUT", in, 409, "book_changed")
	if calls != 2 || h.st.Get().DefaultBookAccount() != after.DefaultBookAccount() {
		t.Fatal("已断开的连接不能再检查、重复断开或沿用空编号")
	}
	if !reflect.DeepEqual(before.AgentRes, after.AgentRes) || before.Indexer != after.Indexer || before.ResourceEpoch != after.ResourceEpoch {
		t.Fatal("操作图书连接不应修改资源索引或助手授权")
	}
	in.Revision = revision
	bookRequest(t, b, "PUT", in, 200, "", user, password)
	if a := h.st.Get().DefaultBookAccount(); a.URL != origin || a.Revision == revision || calls != 3 {
		t.Fatal("使用断开后的最新编号应能重新连接")
	}
}

func TestBookAccountRejects(t *testing.T) {
	h := newHarness(t)
	old := store.BookAccount{URL: "https://books.example.com", User: rand.Text(), Password: rand.Text(), Revision: store.NewID()}
	if err := h.st.Update(func(s *store.State) { s.BookSources = mockBookSources(old) }); err != nil {
		t.Fatal(err)
	}
	next := store.BookAccount{URL: "https://other.example.com", User: rand.Text(), Password: rand.Text(), Revision: old.Revision}
	secrets := []string{old.User, old.Password, next.User, next.Password, rand.Text()}
	b := bookSettings{st: h.st, probe: func(context.Context, string, string, string) string {
		t.Fatal("未提供有效地址、新凭据或当前配置编号时不能发出验证请求")
		return ""
	}}
	for _, patch := range []func(*store.BookAccount){
		func(a *store.BookAccount) { a.User = "" },
		func(a *store.BookAccount) { a.Password = "" },
		func(a *store.BookAccount) { a.User += ":" },
		func(a *store.BookAccount) { a.Password += "\n" },
	} {
		in := next
		patch(&in)
		bookRequest(t, b, "PUT", in, 400, "book_reader", secrets...)
	}
	bad := next
	bad.URL = "https://" + old.User + ":" + old.Password + "@other.example.com"
	bookRequest(t, b, "PUT", bad, 400, "book_address", secrets...)
	bookRequest(t, b, "PUT", map[string]string{"url": next.URL, "user": next.User, "password": next.Password}, 409, "book_changed", secrets...)
	for _, method := range []string{"PUT", "POST", "DELETE"} {
		bookRequest(t, b, method, map[string]string{"revision": store.NewID()}, 409, "book_changed", secrets...)
	}
	for _, tc := range []struct {
		result string
		status int
		code   string
	}{
		{"credentials", 422, "book_reader"},
		{"missing", 422, "book_catalog"},
		{secrets[4] + " " + next.User + " " + next.Password, 502, "book_offline"},
	} {
		b.probe = func(_ context.Context, url, user, password string) string {
			if url != next.URL || user != next.User || password != next.Password {
				t.Fatal("向新地址发送了错误的凭据")
			}
			return tc.result
		}
		bookRequest(t, b, "PUT", next, tc.status, tc.code, secrets...)
		if h.st.Get().DefaultBookAccount() != old {
			t.Fatal("验证失败覆盖了原有的图书连接")
		}
	}
}

func TestBookAccountChangedDuringProbe(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct{ method, result string }{
		{"PUT", "ok"}, {"POST", "ok"}, {"PUT", "credentials"}, {"POST", "missing"}, {"POST", "unreachable"},
	} {
		old := store.BookAccount{URL: "https://books.example.com", User: rand.Text(), Password: rand.Text(), Revision: store.NewID()}
		if err := h.st.Update(func(s *store.State) { s.BookSources = mockBookSources(old) }); err != nil {
			t.Fatal(err)
		}
		// 另一台设备在验证期间先保存了新密码。旧请求的成功和失败都不能当作当前连接的状态。
		newer := old
		newer.Password, newer.Revision = rand.Text(), store.NewID()
		b := bookSettings{st: h.st, probe: func(context.Context, string, string, string) string {
			if err := h.st.Update(func(s *store.State) { s.BookSources = mockBookSources(newer) }); err != nil {
				t.Fatal(err)
			}
			return tc.result
		}}
		var in any = map[string]string{"revision": old.Revision}
		if tc.method == "PUT" {
			in = old
		}
		bookRequest(t, b, tc.method, in, 409, "book_changed", old.Password, newer.Password)
		if h.st.Get().DefaultBookAccount() != newer {
			t.Fatal("旧请求覆盖了已保存的新连接")
		}
	}
}

func TestBookAccountDisconnectedDuringFirstConnect(t *testing.T) {
	h := newHarness(t)
	first := store.BookAccount{URL: "https://books.example.com", User: rand.Text(), Password: rand.Text()}
	other := store.BookAccount{URL: "https://other.example.com", User: rand.Text(), Password: rand.Text()}
	fast := bookSettings{st: h.st, probe: func(context.Context, string, string, string) string { return "ok" }}
	var disconnected store.BookAccount
	slow := bookSettings{st: h.st, probe: func(context.Context, string, string, string) string {
		// 首次连接还在验证时，另一台设备先完成了连接又将其断开。
		bookRequest(t, fast, "PUT", other, 200, "", other.User, other.Password)
		ref := map[string]string{"revision": h.st.Get().DefaultBookAccount().Revision}
		bookRequest(t, fast, "DELETE", ref, 200, "", other.User, other.Password)
		disconnected = h.st.Get().DefaultBookAccount()
		return "ok"
	}}
	bookRequest(t, slow, "PUT", first, 409, "book_changed", first.User, first.Password)
	if disconnected.Revision == "" || disconnected.URL != "" || h.st.Get().DefaultBookAccount() != disconnected {
		t.Fatal("过期的首次连接请求不能重新启用已断开的连接")
	}
}

func TestBookAccountPublicCatalog(t *testing.T) {
	h := newHarness(t)
	const endpoint = "https://books.example.com/library/feed.xml"
	b := bookSettings{st: h.st, probe: func(_ context.Context, url, user, password string) string {
		if url != endpoint || user != "" || password != "" {
			t.Fatal("公开目录只能按指定路径匿名访问")
		}
		return "ok"
	}}
	bookRequest(t, b, "PUT", store.BookAccount{URL: endpoint}, 200, "")
	if got := h.st.Get().DefaultBookAccount(); got.URL != endpoint || got.User != "" || got.Password != "" || got.Revision == "" {
		t.Fatal("公开目录保存失败")
	}
}
