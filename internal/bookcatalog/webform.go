package bookcatalog

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/httpx"
)

var (
	ErrWebForm      = errors.New("没有找到可用的网页搜索表单")
	ErrWebCookie    = errors.New("网站 Cookie 格式不正确")
	ErrWebLoginForm = errors.New("无法确定可用的登录表单")
	ErrWebRequired  = errors.New("网站要求登录")
	ErrWebLogin     = errors.New("请到原站登录并更新凭据")
	ErrWebIdentity  = errors.New("网页中没有可识别的登录标志")
	ErrWebRedirect  = errors.New("网站要求跳转")
	ErrWebLoop      = errors.New("网站要求返回同一页")
	ErrWebForbidden = errors.New("网站拒绝访问")
	ErrWebConnect   = errors.New("无法连接网站")
	ErrWebMissing   = errors.New("网站未找到请求的页面或文件")
	ErrWebResponse  = errors.New("网站未返回可用的内容")
	ErrWebChallenge = errors.New("需要在原站完成验证")
	ErrWebDownload  = errors.New("该版本需要在原站获取")
)

// 仅按网页明确声明的表单和同源链接访问。不猜接口，不执行脚本，不使用浏览器验证令牌。
// 每次连接都有独立的临时会话，网站下发的 Cookie 不写回设置，更不在同域的另一个账号复用。
type formSite struct {
	catalog
	secrets       map[string]struct{}
	authenticated bool
}

var webLocale = regexp.MustCompile(`(?i)^[a-z]{2}([-_][a-z]{2})?$`)

// 只豁免名称和值都明确的偏好。即使会话标识恰好是 “1” 或 “zh”，也必须拦截其回显。
func (s *formSite) rememberCookie(cookie *http.Cookie) error {
	v := cookie.Value
	switch strings.ToLower(cookie.Name) {
	case "lang", "language", "locale":
		if webLocale.MatchString(v) {
			return nil
		}
	case "theme", "dark_mode":
		switch v {
		case "light", "dark", "system", "auto", "true", "false", "0", "1":
			return nil
		}
	case "consent", "cookie_consent":
		switch v {
		case "yes", "no", "true", "false", "0", "1":
			return nil
		}
	}
	return s.remember(v)
}

func (s *formSite) remember(secret string) error {
	for _, value := range []string{clean(secret), url.QueryEscape(secret), url.PathEscape(secret)} {
		if value != "" {
			s.secrets[value] = struct{}{}
		}
	}
	if len(s.secrets) > 384 {
		return ErrContent
	}
	return nil
}

// 网页专用地址也只留在服务端。网站如果把已知凭据回显到路径或查询参数，就不保存、不访问。
func (s *formSite) containsSecret(value string) bool {
	for secret := range s.secrets {
		if strings.Contains(value, secret) {
			return true
		}
	}
	return false
}

func (s *formSite) privateLink(u *url.URL) bool {
	query, err := url.QueryUnescape(u.RawQuery)
	return err != nil || s.containsSecret(u.RequestURI()) || s.containsSecret(u.Path) || s.containsSecret(query)
}

func (s *formSite) webLink(base *url.URL, ref string) (*url.URL, error) {
	u, err := s.resolve(base, ref)
	if err == nil && s.privateLink(u) {
		return nil, ErrContent
	}
	return u, err
}

func WebForm(c *http.Client, address, user, secret string) (Provider, error) {
	clean, err := NormalizeWebsite(address)
	if c == nil || err != nil {
		return nil, ErrTarget
	}
	root, _ := url.Parse(clean)
	client := *c
	client.Jar, _ = cookiejar.New(nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	site := &formSite{catalog: catalog{client: &client, root: root, user: user, password: secret}, secrets: make(map[string]struct{})}
	if user != "" {
		if secret == "" {
			return nil, ErrWebLogin
		}
		site.remember(user)
		site.remember(secret)
	} else if secret != "" {
		cookies, err := httpx.ParseCookie(secret)
		if err != nil {
			return nil, ErrWebCookie
		}
		for _, cookie := range cookies {
			if err := site.rememberCookie(cookie); err != nil {
				return nil, err
			}
			cookie.Path, cookie.Secure = "/", true
		}
		// 后续同名会话可被站点刷新或撤销，不再手工附加旧值。
		client.Jar.SetCookies(root, cookies)
	}
	return site, nil
}

func CheckWebForm(ctx context.Context, c *http.Client, address, user, secret string) error {
	p, err := WebForm(c, address, user, secret)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	_, err = p.(*formSite).home(ctx)
	return err
}

// 免登录时没有发送凭据，不能提示用户更新已经失效的凭据。
func (s *formSite) loginError() error {
	if s.password == "" {
		return ErrWebRequired
	}
	return ErrWebLogin
}

func (s *formSite) request(ctx context.Context, u *url.URL, post url.Values) (*http.Response, error) {
	if u == nil || u.Scheme != "https" || u.Host != s.root.Host || u.User != nil {
		return nil, ErrTarget
	}
	method := http.MethodGet
	var body io.Reader
	if post != nil {
		method = http.MethodPost
		body = strings.NewReader(post.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, ErrTarget
	}
	if post != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://"+u.Host)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, ErrWebConnect
	}
	// 302、401 等响应也会写入会话。即使本次失败也要拦截后续页面回显的值。
	for _, cookie := range resp.Cookies() {
		if err := s.rememberCookie(cookie); err != nil {
			resp.Body.Close()
			return nil, err
		}
	}
	switch {
	case strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge"):
		err = ErrWebChallenge
	case post != nil && (resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusSeeOther):
		// 登录成功常返回 302/303。不跟随跳转或重新提交表单，只回配置的首页核实会话。
		resp.Body.Close()
		if len(resp.Header.Values("Location")) != 1 {
			return nil, ErrTarget
		}
		if _, err := s.webLink(u, resp.Header.Get("Location")); err != nil {
			return nil, err
		}
		return s.request(ctx, s.root, nil)
	case resp.StatusCode == 429:
		err = ErrLimit
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == 419:
		err = s.loginError()
	case resp.StatusCode == http.StatusForbidden:
		err = ErrWebForbidden
	case resp.StatusCode == http.StatusNotFound:
		err = ErrWebMissing
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		err = ErrWebRedirect
		// 首页自跳转也可能来自网站的访问验证，不能据此判定凭据失效，也不重放请求。
		if post == nil && len(resp.Header.Values("Location")) == 1 {
			if to, e := s.webLink(u, resp.Header.Get("Location")); e == nil && to.RequestURI() == u.RequestURI() {
				err = ErrWebLoop
			}
		}
	case resp.StatusCode != 200:
		err = ErrWebResponse
	}
	if err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

func (s *formSite) page(ctx context.Context, u *url.URL, post url.Values) (*webPage, error) {
	res, err := s.request(ctx, u, post)
	if err != nil {
		return nil, err
	}
	return readWebPage(res, u)
}

func readWebPage(res *http.Response, u *url.URL) (*webPage, error) {
	defer res.Body.Close()
	typ, params, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if typ != "text/html" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return nil, ErrWebResponse
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFeed+1))
	if err != nil || len(data) == 0 || len(data) > maxFeed || !utf8.Valid(data) {
		return nil, ErrWebResponse
	}
	if res.Request != nil && res.Request.URL != nil {
		u = res.Request.URL
	}
	return parseWebPage(string(data), u)
}

func (s *formSite) home(ctx context.Context) (*webPage, error) {
	page, err := s.page(ctx, s.root, nil)
	if err != nil {
		return nil, err
	}
	if s.user != "" && (!s.authenticated || !page.signedIn) {
		s.authenticated = false
		if page.login == nil && page.signIn != "" {
			target, err := s.webLink(s.root, page.signIn)
			if err != nil {
				return nil, err
			}
			page, err = s.page(ctx, target, nil)
			if err != nil {
				return nil, err
			}
		}
		login := page.login
		if login == nil {
			return nil, ErrWebLoginForm
		}
		fields := login.fields
		for _, values := range fields {
			for _, value := range values {
				if err := s.remember(value); err != nil {
					return nil, err
				}
			}
		}
		target, err := s.webLink(page.base, login.action)
		if err != nil {
			return nil, err
		}
		fields.Set(login.user, s.user)
		fields.Set(login.pass, s.password)
		page, err = s.page(ctx, target, fields)
		if err != nil {
			return nil, err
		}
		if page.login != nil && !page.signedIn {
			return nil, ErrWebLogin
		}
		if len(s.client.Jar.Cookies(s.root)) == 0 {
			return nil, ErrWebIdentity
		}
		if page.search == nil {
			page, err = s.page(ctx, s.root, nil)
			if err != nil {
				return nil, err
			}
		}
	}
	if !page.signedIn {
		if page.hasLogin && (s.password != "" || page.search == nil) {
			return nil, s.loginError()
		}
		// 公共搜索框和匿名会话都不能证明凭据有效，也不能说明凭据已经失效。
		if s.password != "" {
			return nil, ErrWebIdentity
		}
	}
	if page.search == nil {
		return nil, ErrWebForm
	}
	if _, err := s.webLink(page.base, page.search.action); err != nil {
		return nil, err
	}
	s.authenticated = page.signedIn
	return page, nil
}

func (s *formSite) Search(ctx context.Context, query, cursor string) (Page, error) {
	var empty Page
	p, err := s.home(ctx)
	if err != nil {
		return empty, err
	}
	var target *url.URL
	if cursor != "" {
		target, err = s.webLink(s.root, cursor)
	} else {
		if strings.TrimSpace(query) == "" {
			return empty, ErrNoSearch
		}
		form := p.search
		target, err = s.webLink(p.base, form.action)
		if err == nil {
			q := target.Query()
			for key, values := range form.fields {
				for _, v := range values {
					if s.containsSecret(v) {
						return empty, ErrContent
					}
				}
				q[key] = values
			}
			q.Set(form.query, query)
			target.RawQuery = q.Encode()
			if len(target.String()) > 8192 {
				return empty, ErrWebForm
			}
		}
	}
	if err != nil {
		return empty, err
	}
	p, err = s.page(ctx, target, nil)
	if err != nil {
		return empty, err
	}
	if p.hasLogin && !p.signedIn && (s.password != "" || p.search == nil && len(p.books) == 0) {
		return empty, s.loginError()
	}
	return s.results(p)
}

func (s *formSite) Download(ctx context.Context, b Book) (io.ReadCloser, int64, error) {
	if b.Href == "" || b.acquisition != b.Href || b.Format == "" || b.edition != b.Format || strings.TrimPrefix(b.listing, "detail|") != s.root.String() {
		return nil, 0, ErrTarget
	}
	if s.password != "" {
		if _, err := s.home(ctx); err != nil {
			return nil, 0, err
		}
	}
	u, err := s.webLink(s.root, b.Href)
	if err != nil {
		return nil, 0, err
	}
	if strings.HasPrefix(b.listing, "detail|") {
		p, err := s.page(ctx, u, nil)
		if err != nil {
			return nil, 0, err
		}
		if !p.signedIn && p.hasLogin && (s.password != "" || len(p.books) == 0) {
			return nil, 0, s.loginError()
		}
		var link *url.URL
		for _, a := range p.books {
			if !a.direct || a.format != "" && a.format != b.Format {
				continue
			}
			candidate, err := s.resolve(u, a.href)
			if err != nil {
				continue
			}
			if s.privateLink(candidate) {
				return nil, 0, ErrContent
			}
			if link != nil && candidate.String() != link.String() {
				return nil, 0, ErrWebDownload
			}
			link = candidate
		}
		if link == nil {
			return nil, 0, ErrWebDownload
		}
		u = link
	}
	resp, err := s.request(ctx, u, nil)
	if err != nil {
		return nil, 0, err
	}
	typ := resp.Header.Get("Content-Type")
	if mediaType(typ) == "text/html" {
		// 额度说明、验证页和登录页都可能返回 200。只在明确显示登录入口时提示更新凭据。
		page, err := readWebPage(resp, u)
		if err != nil {
			return nil, 0, err
		}
		if page.hasLogin && !page.signedIn {
			return nil, 0, s.loginError()
		}
		return nil, 0, ErrWebDownload
	}
	if resp.ContentLength == 0 || typ != "" && bookFormat(typ, "book."+b.Format) != b.Format {
		resp.Body.Close()
		return nil, 0, ErrWebDownload
	}
	return resp.Body, resp.ContentLength, nil
}
