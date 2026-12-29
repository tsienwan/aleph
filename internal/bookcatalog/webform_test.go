package bookcatalog

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	webSearchBox = `<form action="/find?lang=zh" method="get"><input type="search" name="q"></form>`
	webExit      = `<a href="/account/logout">退出</a>`
	webLoginBox  = `<form method="post" action="/login">
 <input type="hidden" name="csrf_token" value="%s">
 <input type="hidden" name="redirect" value="https://other.example.com/">
 <input name="email" type="email"><input name="password" type="password"></form>`
	webStaticCard = `<z-bookcard href="/book/41/sea" extension="AZW3" filesize="240 MB" year="2025" language="zh">
 <span slot="title">星港 &amp; 海风 卷41~卷48</span><a slot="author" href="/author/7">小舟</a></z-bookcard>`
)

func formProvider(t *testing.T, srv *httptest.Server, user, secret string) Provider {
	t.Helper()
	p, err := WebForm(srv.Client(), srv.URL+"/", user, secret)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// 两个账号共用同一个服务器和传输层。登录只允许向文档声明的同源表单提交，服务端令牌不能出现在结果里。
func TestWebFormAccountsAndStaticCards(t *testing.T) {
	userA, userB, secretA, secretB := rand.Text(), rand.Text(), rand.Text(), rand.Text()
	tokenA, tokenB, csrf, ticket := rand.Text(), rand.Text(), rand.Text(), rand.Text()
	var posts, downloads atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		if r.Header.Get("Authorization") != "" || strings.Contains(r.URL.String(), secretA) || strings.Contains(r.URL.String(), secretB) {
			t.Error("登录信息进入了非表单字段")
		}
		id := ""
		if c, err := r.Cookie("reader"); err == nil {
			switch c.Value {
			case tokenA:
				id = "甲"
			case tokenB:
				id = "乙"
			default:
				t.Error("串用了其他会话")
			}
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /":
			if id == "" {
				fmt.Fprint(w, webSearchBox+`<a href="/sign-in">登录</a>`)
			} else {
				fmt.Fprint(w, webExit+webSearchBox)
			}
		case "GET /sign-in":
			fmt.Fprintf(w, webLoginBox, csrf)
		case "POST /login":
			posts.Add(1)
			if r.Header.Get("Origin") != "https://"+r.Host || r.ParseForm() != nil || len(r.PostForm) != 3 || r.PostForm.Get("csrf_token") != csrf || r.PostForm.Has("redirect") {
				t.Error("表单来源或字段不符")
			}
			var token string
			switch {
			case r.PostForm.Get("email") == userA && r.PostForm.Get("password") == secretA:
				token = tokenA
			case r.PostForm.Get("email") == userB && r.PostForm.Get("password") == secretB:
				token = tokenB
			default:
				t.Error("错误账号提交")
				w.WriteHeader(403)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "reader", Value: token, Path: "/", Secure: true, HttpOnly: true})
			fmt.Fprint(w, webExit+webSearchBox)
		case "GET /find":
			if id == "" || r.URL.Query().Get("lang") != "zh" || r.URL.Query().Get("q") != "星港 & 海风" {
				t.Error("没有按已登录账号和实际搜索词检索")
			}
			fmt.Fprint(w, webExit+webStaticCard+`<a rel="next" href="/next?token=`+ticket+`">下一页</a>`)
		case "GET /next":
			if id == "" || r.URL.Query().Get("token") != ticket {
				t.Error("页面游标错误")
			}
			fmt.Fprint(w, webExit+`<book-card title="`+id+`" href="/book/49" extension="EPUB"></book-card>`)
		case "GET /book/41/sea":
			if id == "" {
				t.Error("读取详情时登录已丢失")
			}
			fmt.Fprint(w, webExit+`<a href="/acquire?key=`+ticket+`" class="primary dlButton" data-format="AZW3">AZW3, 240 MB</a>`)
		case "GET /acquire":
			if id == "" || r.URL.Query().Get("key") != ticket {
				t.Error("下载时登录或文件引用错误")
			}
			downloads.Add(1)
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, id)
		default:
			t.Error("存在未预期的站点请求")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct{ user, secret, id string }{{userA, secretA, "甲"}, {userB, secretB, "乙"}} {
		p := formProvider(t, srv, tc.user, tc.secret)
		page, err := p.Search(t.Context(), "星港 & 海风", "")
		if err != nil || len(page.Books) != 1 || page.Next == "" {
			t.Fatalf("静态卡搜索失败 %v", err)
		}
		b := page.Books[0]
		if b.Title != "星港 & 海风 卷41~卷48" || b.Author != "小舟" || b.Format != "azw3" || b.Year != "2025" || b.Size != "240 MB" || b.Language != "zh" || b.Href == "" {
			t.Fatal("卡片字段不完整")
		}
		raw, _ := json.Marshal(page)
		for _, private := range []string{userA, userB, secretA, secretB, tokenA, tokenB, csrf, ticket, srv.URL} {
			if strings.Contains(string(raw), private) {
				t.Fatal("序列化响应包含账号信息或私有地址")
			}
		}
		next, err := p.Search(t.Context(), "", page.Next)
		if err != nil || len(next.Books) != 1 || next.Books[0].Title != tc.id {
			t.Fatalf("翻页后未保持账号身份 %v", err)
		}
		// 网页请求结束后，下载会新建客户端，重新取得该账号的身份。
		other := formProvider(t, srv, tc.user, tc.secret)
		body, n, err := other.Download(t.Context(), b)
		if err != nil {
			t.Fatal(err)
		}
		raw, err = io.ReadAll(body)
		body.Close()
		if err != nil || string(raw) != tc.id || n != int64(len(raw)) {
			t.Fatal("未按原账号下载")
		}
		b.Href = srv.URL + "/different"
		if _, _, err := other.Download(t.Context(), b); !errors.Is(err, ErrTarget) {
			t.Fatal("接受了手填下载地址")
		}
	}
	if posts.Load() < 4 || downloads.Load() != 2 {
		t.Fatal("跳过认证或重复下载")
	}
}

func TestWebFormCheckIdentity(t *testing.T) {
	cookie := rand.Text()
	for _, tc := range []struct {
		name, markup string
		want         error
	}{
		{"退出链接", webExit, nil},
		{"图标链接标明退出", `<a href="/session/end" aria-label="Log out"><svg width="20" /></a>`, nil},
		{"图标按钮标明退出", `<form action="/account"><button aria-label="登出"><svg><use href="#out"/></svg></button></form>`, nil},
		{"图标按钮标题", `<form action="/account"><button title="Sign out"><svg/></button></form>`, nil},
		{"退出按钮含多层文字", `<form action="/account"><button><span>退出</span><b>登录</b></button></form>`, nil},
		{"退出说明按钮不算", `<form action="/account"><button><span>退出登录</span>帮助</button></form>`, ErrWebIdentity},
		{"登录历史不算登录入口", `<a href="/account/login-history">访问历史</a>`, ErrWebIdentity},
		{"站外登录不算本站登录入口", `<a href="https://other.example.com/login">登录</a>`, ErrWebIdentity},
		{"站外图标不算", `<a href="https://other.example.com/logout" aria-label="Log out"><svg/></a>`, ErrWebIdentity},
		{"禁用的图标按钮不算", `<form action="/account"><button disabled aria-label="登出"><svg/></button></form>`, ErrWebIdentity},
		{"明确的登出类", `<a class="profile logout" href="/account/exit">返回</a>`, nil},
		{"同源退出表单", `<form method="post" action="/account/logout"><button>离开</button></form>`, nil},
		{"退出按钮", `<form method="post" action="/account"><button>退出登录</button></form>`, nil},
		{"站外退出表单无效", `<form method="post" action="https://other.example.com/logout"><button>登出</button></form>`, ErrWebIdentity},
		{"书籍名字不是退出标记", `<z-bookcard><a slot="title" href="/book/61/sign-out">登出</a></z-bookcard>`, ErrWebIdentity},
		{"书籍地址不是退出标记", `<a href="/book/71/logout">退出登录</a>`, ErrWebIdentity},
		{"下载链接不是退出标记", `<a download href="/file/logout">登出</a>`, ErrWebIdentity},
		{"文章地址不是退出标记", `<a href="/articles/sign-out-of-app">操作指南</a>`, ErrWebIdentity},
		{"未登录", `<a href="/login">登录</a>`, ErrWebLogin},
		{"只有公共搜索", `<div>欢迎访客</div>`, ErrWebIdentity},
		{"过期后显示登录表单", fmt.Sprintf(webLoginBox, rand.Text()), ErrWebLogin},
		{"脚本里的标记不算", `<script>const x='<a href="/logout">退出</a>';</script>`, ErrWebIdentity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Cookie"); got != "reader="+cookie {
					t.Error("Cookie 不匹配")
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, tc.markup+webSearchBox)
			}))
			defer srv.Close()
			if err := CheckWebForm(t.Context(), srv.Client(), srv.URL+"/", "", "reader="+cookie); !errors.Is(err, tc.want) {
				t.Errorf("登录判断 %v，预期 %v", err, tc.want)
			}
		})
	}
	// 未登录访客也能拿到用于 CSRF 的匿名会话，只看 Set-Cookie 不能确认登录成功。
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.Method == "GET" {
			http.SetCookie(w, &http.Cookie{Name: "guest", Value: rand.Text(), Path: "/"})
			fmt.Fprintf(w, webLoginBox, rand.Text())
			return
		}
		fmt.Fprint(w, webSearchBox+`<a href="/login">登录</a>`)
	}))
	defer srv.Close()
	if err := CheckWebForm(t.Context(), srv.Client(), srv.URL+"/", rand.Text(), rand.Text()); !errors.Is(err, ErrWebLogin) {
		t.Errorf("匿名会话误认为登录成功 %v", err)
	}
}

func TestWebFormTargetAndChallenge(t *testing.T) {
	var visited atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visited.Add(1); w.WriteHeader(403) }))
	defer other.Close()
	for _, tc := range []struct {
		name, home string
		password   bool
		code       int
		want       error
	}{
		{"拒绝跨源登录", strings.Replace(fmt.Sprintf(webLoginBox, rand.Text()), "/login", other.URL+"/login", 1), true, 200, ErrTarget},
		{"拒绝跨源搜索", strings.Replace(webSearchBox, "/find", other.URL+"/find", 1), false, 200, ErrTarget},
		{"拒绝重复密码字段", strings.Replace(fmt.Sprintf(webLoginBox, rand.Text()), "</form>", `<input type="password" name="other"></form>`, 1), true, 200, ErrWebLoginForm},
		{"拒绝不明确的账号", strings.Replace(fmt.Sprintf(webLoginBox, rand.Text()), "</form>", `<input name="user"></form>`, 1), true, 200, ErrWebLoginForm},
		{"拒绝多个登录表单", strings.Repeat(fmt.Sprintf(webLoginBox, rand.Text()), 2), true, 200, ErrWebLoginForm},
		{"拒绝多个登录入口", `<a href="/a/login">登录</a><a href="/b/login">登录</a>`, true, 200, ErrWebLoginForm},
		{"拒绝多个搜索入口", webSearchBox + strings.Replace(webSearchBox, "/find", "/other", 1), false, 200, ErrWebForm},
		{"拒绝未提交账号就声称登录", webSearchBox + webExit, true, 200, ErrWebLoginForm},
		{"拒绝转向站外", "", false, 302, ErrWebRedirect},
		{"首页要求回到自身", "", false, 307, ErrWebLoop},
		{"参数变化不视为同页", "", false, 307, ErrWebRedirect},
		{"访问次数上限", "", false, 429, ErrLimit},
		{"免登录访问需要凭据", "", false, 401, ErrWebRequired},
		{"只有登录入口", `<a href="/login">登录</a>`, false, 200, ErrWebRequired},
		{"已提供凭据", "", true, 401, ErrWebLogin},
		{"拒绝访问", "", false, 403, ErrWebForbidden},
		{"验证页面", `<title>Just a moment...</title>` + webSearchBox, false, 200, ErrWebChallenge},
		{"验证响应头", "", false, 403, ErrWebChallenge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				if tc.code == 302 {
					w.Header().Set("Location", other.URL+"/next")
				}
				if tc.code == 307 {
					target := r.URL.RequestURI()
					if tc.want != ErrWebLoop {
						target += "?page=2"
					}
					w.Header().Set("Location", target)
				}
				if tc.code == 403 && tc.want == ErrWebChallenge {
					w.Header().Set("Cf-Mitigated", "challenge")
				}
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.home)
			}))
			defer srv.Close()
			user, pass := "", ""
			if tc.password {
				user, pass = rand.Text(), rand.Text()
			}
			p := formProvider(t, srv, user, pass)
			if _, err := p.Search(t.Context(), "小说", ""); !errors.Is(err, tc.want) {
				t.Errorf("实际 %v，期望 %v", err, tc.want)
			}
		})
	}
	if visited.Load() != 0 {
		t.Fatal("访问了外站")
	}
	if _, err := WebForm(other.Client(), other.URL, "", "cf_clearance="+rand.Text()); !errors.Is(err, ErrWebCookie) {
		t.Fatal("不允许提交浏览器验证令牌")
	}
}

func TestWebFormAmbiguousFilesAndReflections(t *testing.T) {
	var visited atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visited.Add(1) }))
	defer other.Close()
	cookie := rand.Text()
	for _, tc := range []struct {
		name, details string
		want          error
	}{
		{"两个不同文件", `<a download href="/first" data-format="azw3">下载</a><a download href="/second" data-format="azw3">下载</a>`, ErrWebDownload},
		{"没有选定的格式", `<a download href="/other" data-format="epub">下载</a>`, ErrWebDownload},
		{"其他格式的签名链接", `<a download href="/file.EPUB?name=.azw3">下载</a>`, ErrWebDownload},
		{"扩展名与声明矛盾", `<a download data-format="azw3" href="/other.epub">下载</a>`, ErrWebDownload},
		{"扩展名与类型矛盾", `<a download type="application/pdf" href="/other.azw3">下载</a>`, ErrWebDownload},
		{"只有站外文件", `<a download href="` + other.URL + `/only.azw3">下载</a>`, ErrWebDownload},
		{"只读预览", `<a href="/preview">试读</a>`, ErrWebDownload},
		{"验证码", `<form id="challenge-form"></form>`, ErrWebChallenge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/":
					fmt.Fprint(w, webSearchBox+webExit)
				case "/find":
					fmt.Fprint(w, webStaticCard+webExit)
				case "/book/41/sea":
					fmt.Fprint(w, tc.details+webExit)
				default:
					t.Error("未匹配到唯一版本就请求了文件")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			p := formProvider(t, srv, "", "reader="+cookie)
			page, err := p.Search(t.Context(), "星港", "")
			if err != nil || len(page.Books) != 1 {
				t.Fatalf("未读取卡片 %v", err)
			}
			if _, _, err := p.Download(t.Context(), page.Books[0]); !errors.Is(err, tc.want) {
				t.Errorf("实际 %v，期望 %v", err, tc.want)
			}
		})
	}
	if visited.Load() != 0 {
		t.Error("请求了站外文件")
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, webSearchBox+webExit)
		if r.URL.Path == "/find" {
			fmt.Fprint(w, strings.Replace(webStaticCard, "小舟", cookie, 1))
		}
	}))
	defer srv.Close()
	p := formProvider(t, srv, "", "reader="+cookie)
	if page, err := p.Search(t.Context(), "星港", ""); !errors.Is(err, ErrContent) || len(page.Books) != 0 {
		t.Fatal("结果中反射了登录凭据")
	}
}

func TestWebFormFileReturnsPage(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		signedIn     bool
		want         error
	}{
		{"需登录后取书", `<a href="/login">登录</a>`, false, ErrWebRequired},
		{"下载时登录失效", `<a href="/login">登录</a>`, true, ErrWebLogin},
		{"下载时需要验证", `<title>安全验证</title>`, true, ErrWebChallenge},
		{"登录后仍只返回说明", webExit + `<p>请在站内获取</p>`, true, ErrWebDownload},
		{"非文件页面", `<p>维护中</p>`, false, ErrWebDownload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cookie, marker string
			if tc.signedIn {
				cookie, marker = "reader="+rand.Text(), webExit
			}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=UTF-8")
				switch r.URL.Path {
				case "/":
					fmt.Fprint(w, webSearchBox+marker)
				case "/find":
					fmt.Fprint(w, marker+`<a download href="/sea.azw3">星港</a>`)
				case "/sea.azw3":
					fmt.Fprint(w, tc.markup)
				default:
					t.Error("文件响应中的链接不应被访问")
				}
			}))
			defer srv.Close()
			p := formProvider(t, srv, "", cookie)
			page, err := p.Search(t.Context(), "星港", "")
			if err != nil || len(page.Books) != 1 {
				t.Fatalf("无法获取候选书目 %v", err)
			}
			if body, _, err := p.Download(t.Context(), page.Books[0]); body != nil || !errors.Is(err, tc.want) {
				t.Fatalf("网页未按预期分类，实际 %v，期望 %v", err, tc.want)
			}
		})
	}
}

func TestWebFormCookieRotationAndPreferences(t *testing.T) {
	before, after, ticket := rand.Text(), rand.Text(), rand.Text()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		c := r.CookiesNamed("reader")
		if len(c) != 1 || c[0].Value != after && !(r.URL.Path == "/" && c[0].Value == before) {
			t.Error("请求使用了错误的会话或同名 Cookie 重复")
		}
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "reader", Value: after, Path: "/", Secure: true})
			http.SetCookie(w, &http.Cookie{Name: "theme", Value: "1", Path: "/", Secure: true})
			fmt.Fprint(w, webExit+webSearchBox)
		case "/find":
			fmt.Fprint(w, webExit+webStaticCard)
		case "/book/41/sea":
			fmt.Fprint(w, webExit+`<a download href="/wrong.epub">下载</a><a download href="/right.AZW3?key=`+ticket+`">下载</a>`)
		case "/right.AZW3":
			if r.URL.Query().Get("key") != ticket {
				t.Error("丢失文件签名")
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, "文件")
		default:
			t.Error("请求了错误格式的文件")
		}
	}))
	defer srv.Close()
	p := formProvider(t, srv, "", "reader="+before+"; lang=zh")
	page, err := p.Search(t.Context(), "星港", "")
	if err != nil || len(page.Books) != 1 {
		t.Fatalf("语言或主题导致书目不可用 %v", err)
	}
	body, _, err := p.Download(t.Context(), page.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	body.Close()
}

func TestWebFormSecretEcho(t *testing.T) {
	user, pass, csrf, session, tiny := rand.Text(), rand.Text()+" +", rand.Text(), rand.Text(), rand.Text()[:1]
	for _, value := range []string{user, pass, url.QueryEscape(pass), url.PathEscape(pass), csrf, session, tiny} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			switch r.URL.Path {
			case "/":
				fmt.Fprintf(w, webLoginBox, csrf)
			case "/login":
				http.SetCookie(w, &http.Cookie{Name: "reader", Value: session, Path: "/", Secure: true})
				http.SetCookie(w, &http.Cookie{Name: "token", Value: tiny, Path: "/", Secure: true})
				fmt.Fprint(w, webExit+webSearchBox)
			case "/find":
				fmt.Fprint(w, webExit+strings.Replace(webStaticCard, "小舟", "小舟"+value, 1))
			}
		}))
		p := formProvider(t, srv, user, pass)
		page, err := p.Search(t.Context(), "星港", "")
		srv.Close()
		if !errors.Is(err, ErrContent) || len(page.Books) != 0 {
			t.Fatal("结果包含凭据或令牌")
		}
	}
}
