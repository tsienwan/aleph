package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// 看网页的效果：永远隔离着，默认不连外面，只有自己的页面能把它放进框里。
func TestPage(t *testing.T) {
	h := newHarness(t)
	const src = "<!doctype html><html><head><title>x</title></head><body><script>localStorage.a=1</script></body></html>"
	body, _ := json.Marshal(map[string]string{"html": src})
	rec := h.do("POST", "/api/v1/chats/pages", string(body))
	var out struct{ ID string }
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusOK || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(out.ID) {
		t.Fatalf("没收下：%d %s", rec.Code, rec.Body)
	}
	at := "/api/v1/chats/pages/" + out.ID

	rec = h.do("GET", at+"?page=1", "")
	hd := rec.Header()
	csp := hd.Get("Content-Security-Policy")
	if rec.Code != http.StatusOK || hd.Get("Content-Type") != "text/html; charset=utf-8" || hd.Get("X-Frame-Options") != "SAMEORIGIN" || hd.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatalf("网页的响应不对：%d %v", rec.Code, hd)
	}
	if !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "allow-top-navigation") || strings.Contains(csp, "https:") ||
		!strings.Contains(csp, "connect-src 'none'") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("隔离不对：%s", csp)
	}
	if got := rec.Body.String(); !strings.HasPrefix(got, "<!doctype html><html><head><script>") || !strings.HasSuffix(got, strings.TrimPrefix(src, "<!doctype html><html><head>")) {
		t.Fatalf("内容不对：%s", got)
	}

	csp = h.do("GET", at+"?page=1&net=1", "").Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'unsafe-inline' 'unsafe-eval' data: blob: https:") || !strings.Contains(csp, "connect-src 'none'") || strings.Contains(csp, "allow-same-origin") {
		t.Fatalf("加载外部内容时的策略不对：%s", csp)
	}

	rec = h.do("GET", at+"?net=1&page=tab", "")
	if csp = rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-src 'self'") || rec.Header().Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(rec.Body.String(), `src="`+at+`?net=1&amp;page=1"`) || strings.Contains(rec.Body.String(), "localStorage") {
		t.Fatalf("空壳页不对：%s\n%s", csp, rec.Body)
	}

	// 不带 page 就是下载，不会被当成网页打开
	if rec = h.do("GET", at, ""); rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") || rec.Body.String() != src {
		t.Fatalf("下载不对：%v", rec.Header())
	}
	for _, x := range []string{`{"html":"  "}`, `{"html":"` + strings.Repeat("a", maxPageHTML+1) + `"}`, `x`} {
		if rec = h.do("POST", "/api/v1/chats/pages", x); rec.Code != http.StatusBadRequest {
			t.Fatalf("空的、太长的不该收：%d", rec.Code)
		}
	}
	if rec = h.do("GET", "/api/v1/chats/pages/none?page=1", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "page_gone") {
		t.Fatalf("没有的该说过期：%d %s", rec.Code, rec.Body)
	}
	h.cookie = nil
	if rec = h.do("GET", at+"?page=1", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("没登录不能看：%d", rec.Code)
	}
}

func TestWithShim(t *testing.T) {
	for in, want := range map[string]string{
		"<!DOCTYPE html>\n<html lang=\"zh\">\n<HEAD data-x>a": "<!DOCTYPE html>\n<html lang=\"zh\">\n<HEAD data-x>|a",
		"<html><header>a":     "<html>|<header>a",
		"<!doctype html><p>a": "<!doctype html>|<p>a",
		"<svg></svg>":         "|<svg></svg>",
	} {
		if got := string(withShim([]byte(in))); got != strings.Replace(want, "|", pageShim, 1) {
			t.Errorf("%q 插错了地方：%s", in, got)
		}
	}
}
