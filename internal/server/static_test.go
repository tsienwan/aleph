package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticPrecompressed(t *testing.T) {
	root := fstest.MapFS{
		"index.html":       {Data: []byte("<html>plain</html>")},
		"index.html.gz":    {Data: []byte("GZ-INDEX")},
		"sw.js":            {Data: []byte("worker")},
		"assets.json":      {Data: []byte("[]")},
		"assets/app.js":    {Data: []byte("plain js")},
		"assets/app.js.br": {Data: []byte("BR-JS")},
		"assets/app.js.gz": {Data: []byte("GZ-JS")},
		"assets/f.woff2":   {Data: []byte("font")},
	}
	h := static(root, func(*http.Request) bool { return true })
	get := func(target, ae string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("Accept-Encoding", ae)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	cases := []struct{ target, ae, body, enc string }{
		{"/assets/app.js", "gzip, deflate, br", "BR-JS", "br"},
		{"/assets/app.js", "gzip", "GZ-JS", "gzip"},
		{"/assets/app.js", "br;q=0, gzip", "GZ-JS", "gzip"},
		{"/assets/app.js", "", "plain js", ""},
		{"/assets/app.js", "gzip;q=0", "plain js", ""},
		{"/assets/f.woff2", "br", "font", ""},
		{"/media", "gzip", "GZ-INDEX", "gzip"}, // 页面里的路由：发 index.html
		{"/media", "br", "<html>plain</html>", ""},
	}
	for _, c := range cases {
		rec := get(c.target, c.ae)
		if rec.Code != http.StatusOK || rec.Body.String() != c.body || rec.Header().Get("Content-Encoding") != c.enc {
			t.Errorf("%s（%q）：%d %q %q", c.target, c.ae, rec.Code, rec.Body, rec.Header().Get("Content-Encoding"))
		}
	}
	for _, target := range []string{"/", "/hosts", "/files?path=test", "/index.html", "/sw.js", "/assets.json"} {
		rec := get(target, "gzip")
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("前端入口 %s 不应由 HTTP 缓存复用：%d %v", target, rec.Code, rec.Header())
		}
	}
	// 旧版本的脚本已经不在了：要回 404，不能拿 index.html 顶替
	if rec := get("/assets/old.js", "br"); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "<html>") {
		t.Errorf("没有的脚本应该是 404：%d %q", rec.Code, rec.Body)
	}
	rec := get("/assets/app.js", "br")
	if rec.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || rec.Header().Get("Vary") != "Accept-Encoding" ||
		rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("压缩文件的响应头不对：%v", rec.Header())
	}
}
