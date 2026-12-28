package booksite

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/skillsite"
)

// 只把两个示例域名接到本地 TLS 服务器，保留真实证书检查、请求头和跳转策略。
func siteHTTP(t *testing.T, handler http.HandlerFunc) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	c := skillsite.PublicClient()
	t.Cleanup(c.CloseIdleConnections)
	tr := c.Transport.(*http.Transport)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "example.com:443" && addr != "cdn.example.com:443" {
			t.Error("请求了未预期的网站")
			return nil, ErrTarget
		}
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return c
}

func TestLoginSearchDownload(t *testing.T) {
	s := session{"12345", rand.Text()}
	pass, ticket := rand.Text(), rand.Text()
	const query = "星海 第2部 卷9～16"
	api := siteHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.Header.Get("Source") != "android" || r.UserAgent() != "Aleph" {
			t.Error("客户端或来源不对")
		}
		if r.URL.Path == loginPath {
			if r.Method != "POST" || r.PostFormValue("email") != "reader@example.com" || r.PostFormValue("password") != pass ||
				r.Header.Get("Cookie") != "" || r.Header.Get("Remix-Userkey") != "" {
				t.Error("登录凭据不符")
			}
			fmt.Fprintf(w, `{"success":1,"user":{"id":12345,"remix_userkey":%q}}`, s.key)
			return
		}
		if r.Header.Get("Cookie") != s.header() || r.Header.Get("Remix-Userkey") != s.key || r.Header.Get("Remix-Userid") != s.id {
			t.Error("图书登录状态不符")
		}
		switch r.URL.Path {
		case profilePath:
			io.WriteString(w, `{"success":1,"user":{"id":"12345"}}`)
		case "/eapi/book/search":
			if r.Method != "POST" || r.PostFormValue("message") != query || r.PostFormValue("limit") != "20" {
				t.Error("查书条件错误")
			}
			switch r.PostFormValue("page") {
			case "1":
				fmt.Fprintf(w, `{"success":1,"books":[{"id":15,"hash":"first","title":%q,"author":"甲 &amp; 乙","language":"中文","year":2020,"extension":"azw3","filesizeString":"220 MB"},{"id":"16","hash":"comic","title":"星海 17","extension":"cbz","filesize":"1572864"}],"pagination":{"current":1,"total_pages":2}}`, query)
			case "2":
				io.WriteString(w, `{"success":1,"books":[{"id":17,"hash":"last","title":"星海 18","extension":"epub"}],"pagination":{"current":2,"total_pages":2}}`)
			case "3":
				io.WriteString(w, `{"success":1,"books":[],"pagination":{"current":3,"total_pages":2}}`)
			default:
				t.Error("未预期的页码")
			}
		case "/eapi/book/16/comic/file":
			fmt.Fprintf(w, `{"success":1,"file":{"downloadLink":"https://cdn.example.com/books/volume.cbz?ticket=%s"}}`, ticket)
		case "/eapi/book/15/first/file":
			io.WriteString(w, `{"success":1,"downloadLink":"/book.azw3"}`)
		default:
			t.Error("未预期的站内地址")
		}
	})
	c := client{api, "https://example.com", s}
	ctx := t.Context()
	raw, err := c.login(ctx, "reader@example.com", pass)
	if err != nil || raw != s.header() || strings.Contains(raw, pass) {
		t.Fatal("登录失败或保留了密码")
	}
	if err := c.check(ctx); err != nil {
		t.Fatal(err)
	}
	books, more, err := c.search(ctx, query, 1)
	if err != nil || len(books) != 2 || !more || books[0].Title != query || books[0].Format != "AZW3" || books[0].Year != "2020" ||
		books[0].Author != "甲 & 乙" || books[1].Format != "CBZ" || books[1].Size != "1.5 MB" {
		t.Fatal("书目、卷号、格式或页码不符")
	}
	data, _ := json.Marshal(books)
	if strings.Contains(string(data), s.key) || strings.Contains(string(data), "first") {
		t.Fatal("外泄会话或下载标识")
	}
	for page := 2; page <= 3; page++ {
		list, more, err := c.search(ctx, query, page)
		if err != nil || more || len(list) != 3-page {
			t.Fatal("未正确处理尾页和空结果")
		}
	}
	files := siteHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Referer") != "" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("Remix-Userkey") != "" || r.Header.Get("Remix-Userid") != "" {
			t.Error("文件请求附带多余凭据")
		}
		switch r.Host {
		case "example.com":
			if r.Header.Get("Cookie") != s.header() || r.URL.Path != "/book.azw3" {
				t.Error("同源文件请求错误")
			}
		case "cdn.example.com":
			if r.Header.Get("Cookie") != "" || r.URL.Query().Get("ticket") != ticket {
				t.Error("外部直链携带了登录 Cookie 或丢失签名")
			}
			w.(http.Flusher).Flush()
		default:
			t.Error("未预期的文件站点")
		}
		io.WriteString(w, "test")
	})
	for i, b := range books {
		body, n, err := c.download(ctx, files, b)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(body)
		body.Close()
		if err != nil || string(data) != "test" || n != []int64{4, -1}[i] {
			t.Fatal("文件流或长度错误")
		}
	}
	c.key = rand.Text()
	if _, _, err := c.download(ctx, files, books[0]); err != ErrTarget {
		t.Fatal("旧会话候选仍能下载")
	}
}

func TestRejectUnsafeResponses(t *testing.T) {
	s := session{"456", rand.Text()}
	for _, tc := range []struct {
		status int
		data   string
		want   error
	}{
		{200, `{"success":1,"books":[{"id":1,"hash":"foo","title":"` + s.key + `"}]}`, ErrContent},
		{200, `{"success":1,"books":[],"pagination":{"current":2}}`, ErrContent},
		{400, `{"success":0,"error":"Daily download limit reached"}`, ErrLimit},
		{400, `{"success":0,"error":"Invalid credentials"}`, ErrLogin},
		{200, "<html>error</html>", ErrContent},
		{302, "", ErrTarget}, {403, "", ErrChallenge}, {401, "", ErrLogin}, {429, "", ErrLimit}, {502, s.key, ErrUnavailable},
	} {
		api := siteHTTP(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/eapi/book/search" {
				t.Error("跟随了重定向")
			}
			if tc.status == 302 {
				w.Header().Set("Location", "/next")
			}
			if tc.status == 403 {
				w.Header().Set("Cf-Mitigated", "challenge")
			}
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.data)
		})
		c := client{api, "https://example.com", s}
		if list, more, err := c.search(t.Context(), "书", 1); list != nil || more || err != tc.want {
			t.Errorf("状态 %d 未给出预期错误", tc.status)
		}
	}
}

func TestSessionAndFileLimits(t *testing.T) {
	s := session{"456", rand.Text()}
	if raw, err := NormalizeCookie("lang=zh; " + s.header()); err != nil || raw != s.header() {
		t.Fatal("没有去掉无关项")
	}
	for _, value := range []string{"", "sid=" + rand.Text(), s.header() + "; cf_clearance=" + rand.Text(), s.header() + "; " + s.header()} {
		if _, err := NormalizeCookie(value); err != ErrLogin {
			t.Error("接受了无效会话")
		}
	}
	c := client{origin: "https://example.com", session: s}
	for _, link := range []string{"", "//cdn.example.com/book", "http://example.com/book", "https://127.0.0.1/book",
		"https://[::1]/file", "https://other.example.com:8443/file", "https://user@example.com/book",
		"/%2Fexample.com", "https://cdn.example.com/" + url.QueryEscape(s.key), "/a#frag", "/../file", "/b?key=%0a"} {
		if _, err := c.fileURL(link); err != ErrTarget {
			t.Error("不安全的下载地址未拒绝")
		}
	}
	for _, text := range []string{strings.Repeat("a", 50), strings.Repeat("a", 7) + s.key} {
		r := &fileStream{buf: bufio.NewReaderSize(strings.NewReader(text), 64<<10), key: []byte(s.key), left: 48}
		if _, err := r.Read(make([]byte, 8)); err != ErrContent && strings.Contains(text, s.key) {
			t.Error("跨块回显未识别")
		}
		if _, err := io.ReadAll(r); err != ErrContent {
			t.Error("未拒绝超限或回显文件")
		}
	}
}

func TestBookPagination(t *testing.T) {
	const row = `{"id":11,"hash":"test","title":"月光列车","extension":"azw3"}`
	api := siteHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.PostFormValue("page") {
		case "1":
			io.WriteString(w, `{"success":1,"books":[`+strings.Repeat(row+",", 19)+row+`]}`)
		case "2":
			io.WriteString(w, `{"success":1,"books":[`+row+`],"pagination":{"current":"2","total_pages":"2"}}`)
		case "3":
			io.WriteString(w, `{"success":1,"books":[`+row+`],"pagination":{"current":"1","total_pages":"2"}}`)
		}
	})
	c := client{api, "https://example.com", session{"12345", rand.Text()}}
	for page := 1; page <= 3; page++ {
		books, more, err := c.search(t.Context(), "月光列车", page)
		if page == 3 {
			if err != ErrContent {
				t.Fatal("错页未拦截")
			}
		} else if err != nil || len(books) == 0 || more != (page == 1) {
			t.Fatalf("第 %d 页，下一页状态 %v，错误 %v", page, more, err)
		}
	}
}
