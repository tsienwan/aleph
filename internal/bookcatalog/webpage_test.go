package bookcatalog

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// 登录响应只允许程序再次读取配置的主页。302/303 的目标、303 之外的重定向都不能拿到密码。
func TestWebFormLoginRedirect(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		location string
		want     error
	}{
		{"登录后返回", 302, "/dashboard", nil},
		{"登录后另见", 303, "/dashboard", nil},
		{"外站", 302, "https://other.example.com/home", ErrTarget},
		{"拒绝重发密码", 307, "/dashboard", ErrWebRedirect},
		{"无目标", 303, "", ErrTarget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user, pass, cookie := rand.Text(), rand.Text(), rand.Text()
			var visits atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				switch r.Method + " " + r.URL.Path {
				case "GET /":
					if visits.Add(1) == 1 {
						fmt.Fprintf(w, webLoginBox, rand.Text())
						return
					}
					c, err := r.Cookie("reader")
					if err != nil || c.Value != cookie || r.ContentLength > 0 {
						t.Error("没有用新会话回首页")
					}
					fmt.Fprint(w, webSearchBox+webExit)
				case "POST /login":
					if r.PostFormValue("email") != user || r.PostFormValue("password") != pass {
						t.Error("表单提交错误")
					}
					http.SetCookie(w, &http.Cookie{Name: "reader", Value: cookie, Path: "/", Secure: true})
					if tc.location != "" {
						w.Header().Set("Location", tc.location)
					}
					w.WriteHeader(tc.status)
				default:
					t.Error("跟随了网页跳转")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			if err := CheckWebForm(t.Context(), srv.Client(), srv.URL, user, pass); !errors.Is(err, tc.want) {
				t.Fatalf("期望 %v，得到 %v", tc.want, err)
			}
		})
	}
}

func TestWebFormPublicSearch(t *testing.T) {
	hidden := rand.Text()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script>let a = '<a '+x; if (a <b && c <d) {}</script>`+
				`<style>b::before{content:'<a class'}</style>`+
				`<div x="a" x="b"></div><aside data-large="`+strings.Repeat("x", 32769)+`"></aside>`+
				`<form action="/find"><input name="q"><input type="hidden" name="scope" value="books">`+
				`<input type="hidden" name="csrf_token" value="`+hidden+`"></form>`)
		case "/find":
			q := r.URL.Query()
			if q.Get("scope") != "books" || len(q) != 2 || strings.Contains(r.URL.RawQuery, hidden) {
				t.Error("漏传搜索范围，或把敏感字段提交给了搜索框")
			}
			fmt.Fprint(w, webSearchBox+`<a href="/login">登录</a><a href="/account/sign-in">登入</a>`)
			if q.Get("q") == "星港" {
				fmt.Fprint(w, `<book-card href="/book/2" extension="txt"><span slot="title">星港</span><span slot="author"></span>无关文字</book-card>`)
			}
		case "/book/2":
			fmt.Fprintf(w, webLoginBox, hidden)
			fmt.Fprint(w, `<a download href="/file.txt">下载</a>`)
		case "/file.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "正文")
		default:
			t.Error("访问未声明的端点")
		}
	}))
	defer srv.Close()
	provider := formProvider(t, srv, "", "")
	empty, err := provider.Search(t.Context(), "无结果", "")
	if err != nil || len(empty.Books) != 0 {
		t.Fatalf("公共搜索无结果时返回了错误 %v", err)
	}
	page, err := provider.Search(t.Context(), "星港", "")
	if err != nil || len(page.Books) != 1 || page.Books[0].Author != "" {
		t.Fatalf("识别公开书卡失败 %v", err)
	}
	body, _, err := provider.Download(t.Context(), page.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	body.Close()
}

func TestWebPageResponsiveSearch(t *testing.T) {
	root, _ := url.Parse("https://books.example.com/home")
	for _, tc := range []struct {
		name, other string
		ok          bool
	}{
		{"同一入口", strings.Replace(webSearchBox, "/find", "https://books.example.com/find", 1), true},
		{"相对路径", strings.Replace(webSearchBox, "/find", "./find", 1), true},
		{"查询参数不同", strings.Replace(webSearchBox, "lang=zh", "lang=en", 1), false},
		{"隐藏选项不同", strings.Replace(webSearchBox, "</form>", `<input type="hidden" name="scope" value="books"></form>`, 1), false},
		{"字段不同", strings.Replace(webSearchBox, `name="q"`, `name="query"`, 1), false},
		{"站外地址", strings.Replace(webSearchBox, "/find", "https://other.example.com/find", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := parseWebPage(webSearchBox+tc.other, root)
			if err != nil || (p.search != nil) != tc.ok {
				t.Fatalf("重复搜索框判断错误 %v", err)
			}
		})
	}
}

func TestWebPageHighlightedCard(t *testing.T) {
	p, err := WebForm(&http.Client{}, "https://books.example.com", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s := p.(*formSite)
	html := `<z-bookcard href="/book/41" extension=" .AZW3 ">
		<span slot="title">星<span><mark>港</mark></span>与海风 <span>卷 41</span></span>不计入标题
		<a slot="author" href="/author/7"><mark>小</mark>舟</a>
	</z-bookcard><book-card href="/book/42" title="第二册" extension="epub"><span slot="title">其他文字</span></book-card>`
	page, err := parseWebPage(html, s.root)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.results(page)
	if err != nil || len(result.Books) != 2 {
		t.Fatalf("书卡解析失败 %v", err)
	}
	first := result.Books[0]
	if first.Title != "星港与海风 卷 41" || first.Author != "小舟" || first.Format != "azw3" || first.Href == "" ||
		result.Books[1].Title != "第二册" || result.Books[1].Author != "" {
		t.Fatal("书卡标题、作者、格式或下一册受到高亮标记影响")
	}
}

func TestWebFormRejectedCookieLinks(t *testing.T) {
	secret := rand.Text() + "+"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "reader", Value: secret, Path: "/", Secure: true})
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	site := formProvider(t, srv, "", "").(*formSite)
	_, err := site.home(t.Context())
	if !errors.Is(err, ErrWebForbidden) {
		t.Fatal("未正确识别网站拒绝访问")
	}
	for _, html := range []string{
		webStaticCard + `<a rel="next" href="/next?session=` + url.QueryEscape(secret) + `">更多</a>`,
		strings.Replace(webStaticCard, "/41/sea", "/41/"+url.PathEscape(secret), 1),
	} {
		page, err := parseWebPage(html, site.root)
		if err != nil {
			t.Fatal(err)
		}
		result, err := site.results(page)
		if !errors.Is(err, ErrContent) || result.Next != "" || len(result.Books) != 0 {
			t.Fatal("结果链接反射了会话值")
		}
	}
}
