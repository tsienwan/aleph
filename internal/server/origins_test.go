package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func TestParseAltURLs(t *testing.T) {
	public, err := ParsePublicURL("https://Aleph.example.com:443/")
	if err != nil || public.String() != "https://aleph.example.com" {
		t.Fatalf("对外地址应该规整成小写、去掉默认端口：%v %v", public, err)
	}
	// 去重、规整，对外地址本身不算备用地址。
	got, err := ParseAltURLs(public, "https://cn.aleph.example.com, https://CN.aleph.example.com:443/ https://aleph.example.com https://aleph.example.com:8443")
	if err != nil || fmt.Sprint(got) != "[https://cn.aleph.example.com https://aleph.example.com:8443]" {
		t.Fatalf("解析不对：%v %v", got, err)
	}
	if got, err := ParseAltURLs(nil, "  "); err != nil || got != nil {
		t.Fatalf("留空应该什么都没有：%v %v", got, err)
	}
	for _, bad := range []string{
		"http://cn.aleph.example.com",        // 要 https
		"https://other.example.com",          // 不是子域名
		"https://notaleph.example.com",       // 只是后缀像
		"https://aleph.example.com.evil.com", // 前缀像
		"https://cn.aleph.example.com/path",  // 带路径
		"https://u:p@cn.aleph.example.com",   // 带账号
		"https://cn.aleph.example.com?x=1",
		"cn.aleph.example.com",
		"ftp://cn.aleph.example.com",
	} {
		if got, err := ParseAltURLs(public, bad); err == nil {
			t.Errorf("%s 应该被拒绝，得到 %v", bad, got)
		}
	}
	if _, err := ParseAltURLs(nil, "https://cn.aleph.example.com"); err == nil {
		t.Error("没给对外地址时不能只给备用地址")
	}
	ip, _ := ParsePublicURL("https://192.0.2.1")
	if _, err := ParseAltURLs(ip, "https://192.0.2.1:8443"); err == nil {
		t.Error("对外地址是 IP 时不能用备用地址")
	}
	var many []string
	for i := range maxAltURLs + 1 {
		many = append(many, fmt.Sprintf("https://a%d.aleph.example.com", i))
	}
	if _, err := ParseAltURLs(public, strings.Join(many, " ")); err == nil {
		t.Error("太多备用地址应该被拒绝")
	}
	for _, bad := range []string{"https://aleph.example.com/x", "aleph.example.com", "https://", "https://:443"} {
		if u, err := ParsePublicURL(bad); err == nil {
			t.Errorf("对外地址 %s 应该被拒绝，得到 %v", bad, u)
		}
	}
}

// TestAltURLs 检查备用地址算本站、别的地址照样拒绝，写请求的来源要和正在用的地址一致，Passkey 都认对外地址的域名。
func TestAltURLs(t *testing.T) {
	public, _ := url.Parse("https://aleph.example.com")
	alt, err := ParseAltURLs(public, "https://cn.aleph.example.com")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.Open(t.TempDir(), "")
	o := Options{Version: "test", Store: st, PublicURL: public, AltURLs: alt}
	h := New(o)
	do := func(method, host, origin string) *httptest.ResponseRecorder {
		path := "/api/v1/boot"
		if method == "POST" {
			path = "/api/v1/auth/logout"
		}
		req := httptest.NewRequest(method, "http://"+host+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for host, ok := range map[string]bool{
		"aleph.example.com": true, "cn.aleph.example.com": true, "CN.aleph.example.com": true, "127.0.0.1:8660": true,
		"us.aleph.example.com": false, "cn.aleph.example.com:8443": false, "example.com": false,
	} {
		rec := do("GET", host, "")
		if (rec.Code != http.StatusForbidden) != ok {
			t.Errorf("用 %s 访问，能不能打开应该是 %v，得到 %d", host, ok, rec.Code)
		}
		if hsts := rec.Header().Get("Strict-Transport-Security") != ""; hsts != (ok && host != "127.0.0.1:8660") {
			t.Errorf("用 %s 访问时 HSTS 不对：%v", host, hsts)
		}
	}
	for _, c := range []struct {
		host, origin string
		ok           bool
	}{
		{"cn.aleph.example.com", "https://cn.aleph.example.com", true},
		{"cn.aleph.example.com", "http://cn.aleph.example.com", false},
		{"cn.aleph.example.com", "https://aleph.example.com", false}, // 两个地址之间也不能互相写
		{"aleph.example.com", "https://cn.aleph.example.com", false},
		{"cn.aleph.example.com", "", false},
	} {
		if rec := do("POST", c.host, c.origin); (rec.Code != http.StatusForbidden) != c.ok {
			t.Errorf("来源 %q 写到 %s，允许应该是 %v，得到 %d", c.origin, c.host, c.ok, rec.Code)
		}
	}

	a := &authn{o: o}
	for host, want := range map[string][2]string{
		"aleph.example.com":    {"https://aleph.example.com", "aleph.example.com"},
		"cn.aleph.example.com": {"https://cn.aleph.example.com", "aleph.example.com"},
		"localhost:8660":       {"http://localhost:8660", "localhost"},
	} {
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		if c := a.expect(req, nil); c.Origin != want[0] || c.RPID != want[1] {
			t.Errorf("用 %s 访问时 Passkey 认的来源和站点不对：%s %s", host, c.Origin, c.RPID)
		}
		if a.https(req) != strings.HasPrefix(want[0], "https") {
			t.Errorf("用 %s 访问时 Cookie 的 Secure 不对", host)
		}
	}
}
