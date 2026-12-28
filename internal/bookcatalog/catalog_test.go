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

func TestNormalizeService(t *testing.T) {
	for raw, want := range map[string]string{
		" HTTPS://Books.Example.com:443/ ":                    "https://books.example.com",
		"https://books.example.com/opds/":                     "https://books.example.com",
		"https://books.example.com:8443/lib/OPDS/v1.2/~main/": "https://books.example.com:8443/lib/OPDS/v1.2/~main/",
	} {
		if got, err := NormalizeService(raw); err != nil || got != want {
			t.Fatalf("不能规范化目录 %q", raw)
		}
	}
	for _, raw := range []string{
		"http://books.example.com", "https://books.example.com/./x", "https://books.example.com/../",
		"https://books.example.com//catalog", "https://books.example.com/lib%2Fopds",
		"https://books.example.com/books?q=1", "https://books.example.com/books#", "https://me@books.example.com/api",
		"https://books.example.com/a:b", "https://books.example.com/abc+def", "https://books.example.com/a b",
		"https://books.example.com/" + strings.Repeat("x", 2048),
	} {
		if got, err := NormalizeService(raw); err == nil || got != "" {
			t.Fatalf("不应接受目录 %q", raw)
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
	feedStart = `<feed xmlns="http://www.w3.org/2005/Atom"><id>urn:example:books</id>`
	rootFeed  = feedStart + `<link rel="search" type="application/atom+xml" href="find?q={searchTerms}"/></feed>`
)

func TestProbe(t *testing.T) {
	user, pass := rand.Text(), rand.Text()
	for _, tc := range []struct {
		name              string
		code              int
		media, body, want string
	}{
		{"导航入口", 200, rootType, rootFeed, "ok"},
		{"空目录", 200, booksType, feedStart + "</feed>", "ok"},
		{"省略响应头标记", 200, atomType, feedStart + `<link rel="self" type="application/atom+xml;profile=opds-catalog" href="/opds/"/></feed>`, "ok"},
		{"普通订阅源", 200, atomType, rootFeed, "unreachable"},
		{"没有目录编号", 200, rootType, `<feed xmlns="http://www.w3.org/2005/Atom"/>`, "unreachable"},
		{"口令错误", 401, "", "", "credentials"},
		{"没有权限", 403, "", "", "credentials"},
		{"没有目录", 404, "", "", "missing"},
		{"重定向", 302, "", "", "unreachable"},
		{"上游异常", 503, "text/plain", "unavailable", "unreachable"},
		{"验证页面", 200, "text/html", "<html/>", "unreachable"},
		{"未知目录", 200, rootType, "<feed/>", "unreachable"},
		{"截断", 200, rootType, strings.TrimSuffix(rootFeed, "</feed>"), "unreachable"},
		{"额外前缀", 200, rootType, "error" + rootFeed, "unreachable"},
		{"额外正文", 200, rootType, rootFeed + "<html/>", "unreachable"},
		{"超出上限", 200, rootType, rootFeed + strings.Repeat(" ", maxFeed), "unreachable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotUser, gotPass, ok := r.BasicAuth()
				if !ok || gotUser != user || gotPass != pass {
					t.Error("Basic 凭据不符")
				}
				if calls.Add(1) > 1 || r.Method != http.MethodGet || r.RequestURI != "/opds/" {
					t.Error("探测发出了非预期请求")
					w.WriteHeader(400)
					return
				}
				if tc.code == 302 {
					w.Header().Set("Location", "/elsewhere")
				}
				w.Header().Set("Content-Type", tc.media)
				w.WriteHeader(tc.code)
				w.(http.Flusher).Flush()
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			if got := probe(t.Context(), srv.Client(), srv.URL+"/opds/", user, pass); got != tc.want || calls.Load() != 1 {
				t.Errorf("状态 %s，请求 %d 次，期望 %s、1 次", got, calls.Load(), tc.want)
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
		Probe(t.Context(), srv.URL+"/api/../", user, pass) != "unreachable" ||
		Probe(t.Context(), srv.URL, user+":", pass) != "credentials" ||
		Probe(t.Context(), srv.URL, user, "") != "credentials" {
		t.Error("地址、凭据或上下文无效时应提前退出")
	}
}
