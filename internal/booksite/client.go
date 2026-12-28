// Package booksite 只按用户指定的 HTTPS 来源访问图书站的移动 EAPI，不切换站点。
package booksite

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/skillsite"
)

var (
	ErrLogin       = skillsite.ErrLogin
	ErrChallenge   = skillsite.ErrChallenge
	ErrUnavailable = skillsite.ErrUnavailable
	ErrContent     = skillsite.ErrContent
	ErrTarget      = skillsite.ErrTarget
	ErrLimit       = errors.New("已达到图书站的访问或下载上限")
	number         = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
)

type session struct{ id, key string }

func (s session) header() string {
	return "remix_userid=" + s.id + "; remix_userkey=" + s.key
}

func parseSession(raw string) (session, error) {
	var s session
	all, err := skillsite.ParseCookie(raw)
	if err != nil {
		return s, ErrLogin
	}
	for _, c := range all {
		switch c.Name {
		case "remix_userid":
			s.id = c.Value
		case "remix_userkey":
			s.key = c.Value
		}
	}
	if !number.MatchString(s.id) || s.key == "" || len(s.key) > 1024 {
		return session{}, ErrLogin
	}
	return s, nil
}

// NormalizeCookie 丢弃与登录无关的 Cookie，其他网站和模型都不接收这份会话。
func NormalizeCookie(raw string) (string, error) {
	s, err := parseSession(raw)
	if err != nil {
		return "", err
	}
	return s.header(), nil
}

type client struct {
	http   *http.Client
	origin string
	session
}

func connect(origin, cookie string) (*client, error) {
	base, err := bookcatalog.NormalizeSource(origin)
	if err != nil || base != origin {
		return nil, ErrTarget
	}
	s, err := parseSession(cookie)
	if err != nil {
		return nil, err
	}
	return &client{skillsite.PublicClient(), origin, s}, nil
}

type envelope struct {
	Success int
	Error   string
	User    struct {
		ID        json.Number
		Key       string `json:"remix_userkey"`
		Alternate string `json:"remix_user_key"`
	}
	Books      []entry
	Pagination struct {
		Current    json.Number
		TotalPages json.Number `json:"total_pages"`
	}
	File         struct{ DownloadLink string }
	DownloadLink string
}

// 响应、下载地址和网络错误都可能包含凭据。对调用方只返回固定错误。
func request(c *http.Client, req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", "Aleph")
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(err, ErrTarget) {
			return nil, ErrTarget
		}
		return nil, ErrUnavailable
	}
	switch {
	case strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge"):
		err = ErrChallenge
	case resp.StatusCode == 429:
		err = ErrLimit
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		err = ErrLogin
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		err = ErrTarget
	case resp.StatusCode == 200 || resp.StatusCode == 400:
		return resp, nil
	default:
		err = ErrUnavailable
	}
	resp.Body.Close()
	return nil, err
}

const loginPath = "/eapi/user/login"

func (c *client) api(ctx context.Context, path string, form url.Values) (envelope, error) {
	var empty envelope
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method, body = http.MethodPost, strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, body)
	if err != nil {
		return empty, ErrTarget
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	// 移动 EAPI 使用 source 选择接口，实际客户端仍以 Aleph 标识。
	req.Header.Set("Source", "android")
	if path != loginPath {
		req.Header.Set("Cookie", c.header())
		req.Header.Set("Remix-Userid", c.id)
		req.Header.Set("Remix-Userkey", c.key)
	}
	resp, err := request(c.http, req)
	if err != nil {
		return empty, err
	}
	defer resp.Body.Close()
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return empty, ErrUnavailable
	}
	var reply envelope
	if len(data) > limit || !utf8.Valid(data) || json.Unmarshal(data, &reply) != nil {
		return empty, ErrContent
	}
	if reply.Success != 1 || resp.StatusCode != http.StatusOK {
		msg := strings.ToLower(reply.Error)
		switch {
		case strings.Contains(msg, "captcha"), strings.Contains(msg, "challenge"):
			return empty, ErrChallenge
		case strings.Contains(msg, "limit"), strings.Contains(msg, "quota"):
			return empty, ErrLimit
		case path == loginPath, path == profilePath, strings.Contains(msg, "login"),
			strings.Contains(msg, "credentials"), strings.Contains(msg, "authorization"):
			return empty, ErrLogin
		default:
			return empty, ErrUnavailable
		}
	}
	return reply, nil
}

func Login(ctx context.Context, origin, user, password string) (string, error) {
	base, err := bookcatalog.NormalizeSource(origin)
	if err != nil || base != origin {
		return "", ErrTarget
	}
	c := client{http: skillsite.PublicClient(), origin: origin}
	defer c.http.CloseIdleConnections()
	return c.login(ctx, user, password)
}

func (c *client) login(ctx context.Context, user, password string) (string, error) {
	user = strings.TrimSpace(user)
	if user == "" || len(user) > 256 || strings.TrimSpace(password) == "" || len(password) > 1024 ||
		strings.IndexFunc(user+password, unicode.IsControl) >= 0 {
		return "", ErrLogin
	}
	result, err := c.api(ctx, loginPath, url.Values{"email": {user}, "password": {password}})
	if err != nil {
		return "", err
	}
	s := session{result.User.ID.String(), result.User.Key}
	if s.key == "" {
		s.key = result.User.Alternate
	}
	normalized, err := parseSession(s.header())
	if err != nil || normalized != s || s.key == password || s.key == user {
		return "", ErrLogin
	}
	return s.header(), nil
}

const profilePath = "/eapi/user/profile"

func Check(ctx context.Context, origin, cookie string) error {
	c, err := connect(origin, cookie)
	if err != nil {
		return err
	}
	defer c.http.CloseIdleConnections()
	return c.check(ctx)
}

func (c *client) check(ctx context.Context) error {
	result, err := c.api(ctx, profilePath, nil)
	if err != nil {
		return err
	}
	if result.User.ID.String() != c.id {
		return ErrLogin
	}
	return nil
}
