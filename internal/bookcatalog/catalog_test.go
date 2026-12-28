package bookcatalog

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

func TestSourceIsNotReaderService(t *testing.T) {
	for _, raw := range []string{"https://z-library.example/", "https://www.z-lib.example:8443/opds", "https://ZLibrary.example"} {
		if _, err := NormalizeOrigin(raw); err != nil {
			t.Fatal("网站地址应能独立用于 Cookie")
		}
		if _, err := NormalizeService(raw); err == nil {
			t.Fatal("不能把阅读器登录信息发给来源站")
		}
	}
	if got, err := NormalizeService("https://zlib.example.com/opds"); err != nil || got != "https://zlib.example.com" {
		t.Fatal("自建服务子域应能正常连接")
	}
}

func TestNormalizeSource(t *testing.T) {
	for raw, want := range map[string]string{
		" HTTPS://Z-Library.Example:443/ ": "https://z-library.example",
		"https://www.z-lib.example":        "https://www.z-lib.example",
		"https://zlib.example/":            "https://zlib.example",
	} {
		if origin, err := NormalizeSource(raw); err != nil || origin != want {
			t.Fatalf("不能规范化来源站 %q", raw)
		}
	}
	for _, raw := range []string{
		"https://books.example.com", "https://z-library.example.com", "https://notzlib.example",
		"http://zlib.example", "https://zlib.example:8443", "https://zlib.example/opds",
		"https://zlib.example/?q=1", "https://zlib.example/#", "https://me@zlib.example",
		"https://127.0.0.1", "https://zlib.local", "https://www.zlib.localhost", "https://z-lib.internal",
	} {
		if got, err := NormalizeSource(raw); err == nil || got != "" {
			t.Fatalf("不应接受来源站 %q", raw)
		}
	}
}

func TestNormalizeOrigin(t *testing.T) {
	for in, want := range map[string]string{
		" HTTPS://Books.Example.com:443/opds/ ": "https://books.example.com",
		"https://books.example.com/":            "https://books.example.com",
		"https://books.example.com:9443/opds":   "https://books.example.com:9443",
		"https://192.0.2.1":                     "https://192.0.2.1",
		"https://[2001:db8::1]:8080/":           "https://[2001:db8::1]:8080",
	} {
		got, err := NormalizeOrigin(in)
		if err != nil || got != want {
			t.Errorf("整理 %q 得到 %q，期望 %q，错误 %v", in, got, want, err)
		}
	}
	for _, in := range []string{
		"", "example.com", "http://localhost", "//example.com", "https:example.com",
		"https://", "https://:8080", "https://example.com:", "https://example.com:65536",
		"https://example.com:0", "https://[example.com]", "https://a..example.com",
		"https://192.0.2.01", "https://0xc0000201", "https://[192.0.2.1]",
		"https://[::]", "https://[::ffff:192.0.2.1]", "https://[ff02::1]", "https://[fe80::1]",
		"https://@example.com/", "https://user@example.com", "https://example.com?",
		"https://example.com/#", "https://example.com/opds/?q=1", "https://example.com/opds/#test",
		"https://example.com//opds/", "https://example.com/opds/../", "https://example.com/opds%2F",
		"https://example.com/opds/download", "https://example.com\\@other.example.com",
	} {
		if got, err := NormalizeOrigin(in); err == nil || got != "" {
			t.Errorf("应拒绝地址 %q", in)
		}
	}
}

const (
	rootType  = "application/atom+xml;profile=opds-catalog;kind=navigation; charset=utf-8"
	booksType = "application/atom+xml;profile=opds-catalog;kind=acquisition; charset=utf-8"
	rootFeed  = `<?xml version="1.0" encoding="UTF-8"?>
		<feed xmlns="http://www.w3.org/2005/Atom"><id>urn:zlib:opds:root</id>
		<link href="/opds/download" /></feed>`
	booksFeed = `<feed xmlns="http://www.w3.org/2005/Atom"><id>urn:zlib:opds:recommended</id></feed>`
	loginHint = " Run `zlib login` on the machine serving this catalog.\n"
)

func TestProbe(t *testing.T) {
	user, pass := rand.Text(), rand.Text()
	for _, tc := range []struct {
		name              string
		request           int32
		code              int
		media, body, want string
	}{
		{"空推荐列表", 2, 200, booksType, booksFeed, "ok"},
		{"目录口令错误", 1, 401, "", "", "credentials"},
		{"目录已关闭", 1, 404, "", "", "missing"},
		{"中途撤销口令", 2, 401, "", "", "credentials"},
		{"目录重定向", 1, 302, "", "", "unreachable"},
		{"推荐重定向", 2, 307, "", "", "unreachable"},
		{"目录未查上游", 1, 503, "text/plain", "not logged in." + loginHint, "unreachable"},
		{"来源未登录", 2, 503, "text/plain", "not logged in." + loginHint, "login"},
		{"会话已失效", 2, 503, "text/plain; charset=utf-8", "the saved session expired or was revoked." + loginHint, "login"},
		{"代理错误", 2, 503, "text/plain", "Service Unavailable", "unreachable"},
		{"模糊提示", 2, 503, "text/plain", "not logged in.", "unreachable"},
		{"超长错误", 2, 503, "text/plain", "not logged in." + loginHint + strings.Repeat(" ", 512), "unreachable"},
		{"上游异常", 2, 502, "text/plain", "not logged in." + loginHint, "unreachable"},
		{"验证页面", 1, 200, "text/html", "<html/>", "unreachable"},
		{"未知目录", 1, 200, rootType, "<feed/>", "unreachable"},
		{"重复返回首页", 2, 200, booksType, rootFeed, "unreachable"},
		{"书目截断", 2, 200, booksType, strings.TrimSuffix(booksFeed, "</feed>"), "unreachable"},
		{"额外前缀", 2, 200, booksType, "error" + booksFeed, "unreachable"},
		{"额外正文", 2, 200, booksType, booksFeed + "<html/>", "unreachable"},
		{"超出上限", 2, 200, booksType, booksFeed + strings.Repeat(" ", maxFeed), "unreachable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				gotUser, gotPass, ok := r.BasicAuth()
				if !ok || gotUser != user || gotPass != pass {
					t.Error("Basic 凭据不符")
				}
				if r.Method != http.MethodGet || n > tc.request ||
					n == 1 && r.RequestURI != "/opds/" || n == 2 && r.RequestURI != "/opds/recommended" {
					t.Error("探测发出了非预期请求")
					w.WriteHeader(400)
					return
				}
				if n < tc.request {
					w.Header().Set("Content-Type", rootType)
					io.WriteString(w, rootFeed)
					return
				}
				if tc.code == 302 || tc.code == 307 {
					w.Header().Set("Location", "/opds/download")
				}
				w.Header().Set("Content-Type", tc.media)
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client := httpx.Client(2 * time.Second)
			client.Transport = srv.Client().Transport
			if got := probe(t.Context(), client, srv.URL+"/opds/", user, pass); got != tc.want || calls.Load() != tc.request {
				t.Errorf("状态 %s，请求 %d 次，期望 %s、%d 次", got, calls.Load(), tc.want, tc.request)
			}
		})
	}
}

func TestProbeCanceledDuringRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", rootType)
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	client := httpx.Client(2 * time.Second)
	client.Transport = srv.Client().Transport
	if got := probe(ctx, client, srv.URL, rand.Text(), rand.Text()); got != "unreachable" {
		t.Errorf("检查中断后状态应未知，得到 %s", got)
	}
}

func TestProbeNoRequest(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("不应发出请求")
	}))
	defer srv.Close()
	user, pass := rand.Text(), rand.Text()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if Probe(ctx, srv.URL, user, pass) != "unreachable" ||
		Probe(t.Context(), srv.URL+"/api/", user, pass) != "unreachable" ||
		Probe(t.Context(), srv.URL, user+":", pass) != "credentials" ||
		Probe(t.Context(), srv.URL, user, "") != "credentials" {
		t.Error("地址、凭据或上下文无效时应提前退出")
	}
}
