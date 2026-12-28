package skillsite

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func TestPageURL(t *testing.T) {
	const origin = "https://books.example.com:8443"
	for _, path := range []string{"/", "/书/索引", "/find?a=1&b=two%20words"} {
		if target, err := pageURL(origin, path); err != nil || !strings.HasPrefix(target, origin+"/") {
			t.Errorf("合法地址解析失败 %q", path)
		}
	}
	for _, invalid := range []string{"", "http://example.com", "https://example.com/opds", "https://user@example.com",
		"https://example.com#other", "https://example.com/?a=1", "https://localhost", "https://test.local",
		"https://127.0.0.1", "https://[::1]", "https://192.0.2.1", "https://[::ffff:127.0.0.1]", "https://0177.1"} {
		if _, err := pageURL(invalid, "/"); err != ErrTarget {
			t.Errorf("接受了不允许的来源 %q", invalid)
		}
	}
	for _, path := range []string{"", "relative", "https://example.com", "//example.com", "/%2fexample.com", "/#frag",
		"/\\example.com", "/%5cexample.com", "/\r\n", "/?x=%0a", "/?q=%ff", "/%2e%2e/place", "/./foo", "/a/..",
		"/bad%zz", "/one two", "/" + strings.Repeat("x", 2048)} {
		if _, err := pageURL(origin, path); err != ErrTarget {
			t.Errorf("接受了非法路径 %.36q", path)
		}
	}
}

func TestPublicDial(t *testing.T) {
	for _, raw := range []string{"0.0.0.1", "127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254",
		"224.0.0.1", "203.0.113.2", "198.51.100.3", "::", "::1", "fe80::1", "fc00::1", "ff02::1",
		"::ffff:127.0.0.1", "2001:db8::1", "64:ff9b::1", "2001::1", "2002::1", "3fff::1"} {
		if publicIP(netip.MustParseAddr(raw)) {
			t.Errorf("特殊地址放行 %s", raw)
		}
	}
	for _, p := range special {
		if publicIP(p.Addr()) {
			t.Errorf("特殊地址放行 %s", p)
		}
	}
	c := newClient()
	defer c.CloseIdleConnections()
	tr := c.Transport.(*http.Transport)
	if tr.Proxy != nil || c.Jar != nil || c.Timeout == 0 || tr.MaxResponseHeaderBytes == 0 ||
		c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("直连、无跳转和限时限制失效")
	}
	// 真正对本地测试服务拨号，必须在请求抵达该端口之前拒绝。
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("不该请求回环服务") }))
	defer srv.Close()
	conn, err := tr.DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if conn != nil {
		conn.Close()
		t.Fatal("绕过回环校验")
	}
	if !errors.Is(err, ErrTarget) {
		t.Fatal("未识别网络限制", err)
	}
}

// 仅替换测试连接的拨号地址和根证书，保留正式请求的来源、SNI、超时和重定向策略。
func fakeSite(t *testing.T, handler http.HandlerFunc) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	c := newClient()
	t.Cleanup(c.CloseIdleConnections)
	tr := c.Transport.(*http.Transport)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "example.com:443" {
			t.Error("尝试访问其他来源")
			return nil, ErrTarget
		}
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return c
}

func TestRead(t *testing.T) {
	secret, rotated := rand.Text(), rand.Text()
	cookie := "session=" + secret + "; reader=" + rand.Text()
	const origin = "https://example.com"
	var requests atomic.Int32
	client := fakeSite(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Host != "example.com" || r.TLS.ServerName != "example.com" || r.Method != "GET" ||
			r.Header.Get("Cookie") != cookie || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
			t.Error("来源、方法或请求头异常")
		}
		w.Header().Set("Set-Cookie", "temp="+rotated)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/article":
			if r.URL.Query().Get("q") != "a b" {
				t.Error("查询参数丢失")
			}
			w.Write([]byte("<h1>标题</h1><script>alert(1)</script><p>内容 &amp; 注释</p>"))
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte(strings.Repeat("书", 5000)))
		case "/bad":
			w.Write([]byte{0xff})
		case "/large":
			w.Write([]byte(strings.Repeat("x", 1<<20+1)))
		case "/data":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("text"))
		case "/markup":
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("<html><script>alert(1)</script></html>"))
		case "/challenge":
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(403)
		case "/denied":
			w.WriteHeader(403)
		case "/server":
			w.WriteHeader(500)
		case "/login":
			w.WriteHeader(401)
		case "/redirect":
			http.Redirect(w, r, "https://else.example.com/", 302)
		case "/local-redirect":
			http.Redirect(w, r, "/article", 307)
		case "/echo":
			w.Write([]byte("<p>" + secret + "</p>"))
		case "/rotated":
			w.Write([]byte("<p>" + rotated + "</p>"))
		case "/cross":
			w.Write([]byte(strings.Repeat("a", 3990) + secret))
		}
	})
	for path, want := range map[string]error{
		"/article?q=a%20b": nil, "/text": nil, "/large": ErrContent, "/bad": ErrContent, "/data": ErrContent,
		"/challenge": ErrChallenge, "/denied": ErrLogin, "/login": ErrLogin, "/server": ErrUnavailable,
		"/redirect": ErrUnavailable, "/local-redirect": ErrUnavailable, "/echo": ErrContent, "/cross": ErrContent,
		"/rotated": ErrContent, "/markup": ErrContent,
	} {
		before := requests.Load()
		text, err := read(t.Context(), client, origin, path, cookie)
		if requests.Load() != before+1 || err != want || err != nil && text != "" {
			t.Errorf("%s 预期 %v，得到 %v，正文长度 %d", path, want, err, len(text))
		}
		if strings.HasPrefix(path, "/article") && text != "标题\n内容 & 注释" {
			t.Error("未得到预期的纯文本")
		}
		if path == "/text" && (utf8.RuneCountInString(text) != 4000 || !strings.HasSuffix(text, "…")) {
			t.Error("截断未按字符计算")
		}
	}
	before := requests.Load()
	for _, raw := range []string{"", "a=", "s=" + secret + "\r\n", "cf_clearance=" + secret, cookie + "; " + cookie} {
		if text, err := read(t.Context(), client, origin, "/", raw); text != "" || err != ErrLogin {
			t.Error("无效 Cookie 未拦截")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if text, err := read(ctx, client, origin, "/", cookie); text != "" || err != ErrUnavailable {
		t.Error("取消请求未终止")
	}
	if requests.Load() != before {
		t.Error("无效请求不应发出")
	}
}
