// Package skillsite 只在用户确认后读取已绑定网站的一页正文，不提供浏览器会话或下载能力。
package skillsite

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrTarget      = errors.New("不允许访问该网站或路径")
	ErrLogin       = errors.New("网站拒绝访问，请检查登录状态和 Cookie")
	ErrChallenge   = errors.New("网站需要浏览器验证，请前往原站查看")
	ErrContent     = errors.New("无法安全读取该页正文")
	ErrUnavailable = errors.New("暂时无法读取该网站")
)

const maxCookie = 4096

// ParseCookie 在保存和使用时执行同一套校验，不接收响应属性和浏览器验证令牌。
func ParseCookie(raw string) ([]*http.Cookie, error) {
	if len(raw) > maxCookie || strings.ContainsAny(raw, "\r\n\t") {
		return nil, ErrLogin
	}
	cookies, err := http.ParseCookie(raw)
	if err != nil || len(cookies) == 0 {
		return nil, ErrLogin
	}
	seen := make(map[string]bool, len(cookies))
	for _, c := range cookies {
		if seen[c.Name] || c.Value == "" || strings.ContainsAny(c.Value, " ,") {
			return nil, ErrLogin
		}
		name := strings.ToLower(c.Name)
		switch name {
		case "path", "domain", "expires", "max-age", "secure", "httponly", "samesite", "partitioned", "priority",
			"cf_clearance", "__cf_bm", "__cfseq", "__cfwaitingroom", "_cfuvid", "__cfruid", "cf-turnstile-response":
			return nil, ErrLogin
		}
		if strings.HasPrefix(name, "$") || strings.HasPrefix(name, "cf_chl_") {
			return nil, ErrLogin
		}
		seen[c.Name] = true
	}
	return cookies, nil
}

// Read 每次只访问该来源，不跨请求复用连接、接收新 Cookie 或跟随页面跳转。
func Read(ctx context.Context, origin, path, cookie string) (string, error) {
	client := newClient()
	defer client.CloseIdleConnections()
	return read(ctx, client, origin, path, cookie)
}

func read(ctx context.Context, client *http.Client, origin, path, cookie string) (string, error) {
	target, err := pageURL(origin, path)
	if err != nil {
		return "", err
	}
	cookies, err := ParseCookie(cookie)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", ErrTarget
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "text/html, text/plain")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrTarget) {
			return "", ErrTarget
		}
		return "", ErrUnavailable
	}
	defer resp.Body.Close()
	if strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge") {
		return "", ErrChallenge
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, 419:
		return "", ErrLogin
	case http.StatusOK:
	default:
		return "", ErrUnavailable
	}

	media, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || (media != "text/html" && media != "text/plain") ||
		(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		return "", ErrContent
	}
	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return "", ErrUnavailable
	}
	encoding := resp.Header.Get("Content-Encoding")
	if len(body) > maxBody || !utf8.Valid(body) || encoding != "" && !strings.EqualFold(encoding, "identity") {
		return "", ErrContent
	}
	text := strings.TrimPrefix(string(body), "\uFEFF")
	if media == "text/html" {
		text, err = htmlText(text)
		if err != nil {
			return "", err
		}
	} else if strings.ContainsRune(text, 0) || strings.HasPrefix(http.DetectContentType(body), "text/html") {
		return "", ErrContent
	}
	return preview(text, append(cookies, resp.Cookies()...))
}

// 连同截断边界之后可能剩余的 Cookie 一起检查，避免泄露半截凭据。
func preview(text string, cookies []*http.Cookie) (string, error) {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n', r == '\t':
			return r
		case unicode.IsControl(r), unicode.In(r, unicode.Cf):
			return -1
		}
		return r
	}, text))
	if text == "" {
		return "", ErrContent
	}
	const limit = 4000
	inspect := text[:min(len(text), limit*utf8.UTFMax+maxCookie*3)]
	for _, c := range cookies {
		if c.Value == "" {
			continue
		}
		if len(c.Value) > maxCookie {
			return "", ErrContent
		}
		value, _ := url.PathUnescape(c.Value)
		if strings.Contains(inspect, c.Value) || strings.Contains(inspect, url.QueryEscape(c.Value)) ||
			(value != "" && strings.Contains(inspect, value)) {
			return "", ErrContent
		}
	}
	if utf8.RuneCountInString(inspect) > limit {
		text = string([]rune(inspect)[:limit-1]) + "…"
	}
	return text, nil
}
