// Package bookcatalog 解析 OPDS 1.x / 2.0 目录与官方书目接口。只有目录声明的同源文件可直接获取。
package bookcatalog

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tsienwan/aleph/internal/httpx"
)

var (
	errOrigin   = errors.New("请填写图书服务的 HTTPS 地址，不要带账号、参数或额外路径")
	label       = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	numericEnd  = regexp.MustCompile(`(^|\.)([0-9]+|0x[0-9a-f]*)$`)
	sourceHost  = regexp.MustCompile(`(^|\.)z-?lib(rary)?\.[a-z]{2,}$`)
	servicePath = regexp.MustCompile(`^[a-zA-Z0-9._~/-]*$`)
)

// NormalizeOrigin 允许粘贴服务首页或 OPDS 目录地址，统一保存为 HTTPS 源。
func NormalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" ||
		strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") {
		return "", errOrigin
	}
	switch u.Path {
	case "", "/", "/opds", "/opds/":
	default:
		return "", errOrigin
	}

	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Is6() != strings.HasPrefix(u.Host, "[") || ip.Is4In6() || ip.IsUnspecified() ||
			ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.Is6() && strings.Contains(host, ".") {
			return "", errOrigin
		}
		if ip.Is6() {
			host = "[" + ip.String() + "]"
		}
	} else {
		// 排除浏览器可能按简写或非十进制 IPv4 解释的地址，确保设置链接和后端连向同一主机。
		if len(host) > 253 || numericEnd.MatchString(host) {
			return "", errOrigin
		}
		for part := range strings.SplitSeq(host, ".") {
			if !label.MatchString(part) {
				return "", errOrigin
			}
		}
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return "", errOrigin
		}
		if port != 443 {
			host += ":" + strconv.FormatUint(port, 10)
		}
	}
	return "https://" + host, nil
}

// NormalizeService 允许另填完整 OPDS 入口。旧设置只保存源站，仍从 /opds/ 开始。
// 与通用凭据的 NormalizeOrigin 分开，避免把阅读器密码发往误填的图书网站。
func NormalizeService(raw string) (string, error) {
	return normalizeURL(raw, false)
}

// NormalizeWebsite 保留用户确认的路径。仅供浏览器导航，不接收凭据或拼接搜索词。
func NormalizeWebsite(raw string) (string, error) {
	return normalizeURL(raw, true)
}

func normalizeURL(raw string, website bool) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(raw, "?#%\\") ||
		len(raw) > 2048 || !servicePath.MatchString(u.Path) || strings.Contains(u.Path, "//") || !website && sourceHost.MatchString(strings.ToLower(u.Hostname())) {
		return "", errOrigin
	}
	origin, err := NormalizeOrigin("https://" + u.Host)
	if err != nil {
		return "", err
	}
	switch u.Path {
	case "", "/", "/opds", "/opds/":
		if !website {
			return origin, nil
		}
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return "", errOrigin
		}
	}
	return origin + u.Path, nil
}

// Provider 的链接只在后端传递。浏览器接收由调用方绑定到当前目录和账号的临时编号。
type Provider interface {
	Search(ctx context.Context, query, cursor string) (Page, error)
	Download(ctx context.Context, book Book) (io.ReadCloser, int64, error)
}

type Page struct {
	Books   []Book
	Folders []Folder
	Next    string `json:"-"`
}

// 只检查会交给浏览器的书目字段。目录可能返回原始请求头，或把参数回显进标题。
// 分页和下载网址仅作为服务端的内部引用，不参与展示。
func (p Page) echoes(values ...string) bool {
	contains := func(text string) bool {
		for _, value := range values {
			if value != "" && strings.Contains(text, value) {
				return true
			}
		}
		return false
	}
	for _, folder := range p.Folders {
		if contains(folder.Title) {
			return true
		}
	}
	for _, b := range p.Books {
		if contains(b.Title) || contains(b.Author) || contains(b.Translator) || contains(b.Language) ||
			contains(b.Identifier) || contains(b.InfoURL) || contains(b.PreviewURL) {
			return true
		}
	}
	return false
}

type Folder struct {
	Title string
	Href  string `json:"-"`
}

type Book struct {
	Title, Author, Year, Language, Format, Size         string
	Translator, Identifier, Access, InfoURL, PreviewURL string
	Bytes                                               int64
	Href                                                string `json:"-"`
	acquisition                                         string // 避免调用方把手填或改写的地址当成目录签发的获取链接。
	edition, listing                                    string
}

var (
	ErrLogin       = errors.New("图书目录拒绝了登录凭据")
	ErrAPIKey      = errors.New("请检查 Google Books API 密钥和权限。")
	ErrLimit       = errors.New("图书目录访问次数超限")
	ErrTarget      = errors.New("不允许访问这个图书地址")
	ErrContent     = errors.New("图书目录或文件格式不符")
	ErrUnavailable = errors.New("图书目录暂时不可用")
	ErrNoSearch    = errors.New("目录没有提供可用的搜索方式")
	errMissing     = errors.New("目录不存在")
)

const (
	probeTimeout = 15 * time.Second
	maxFeed      = 1 << 20
	maxDownload  = 512 << 20
)

type catalog struct {
	client         *http.Client
	root           *url.URL
	user, password string
}

func New(origin, user, password string) (Provider, error) {
	return NewWithClient(httpx.Client(10*time.Minute), origin, user, password)
}

func NewWithClient(client *http.Client, origin, user, password string) (Provider, error) {
	c, err := newCatalog(client, origin, user, password)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func newCatalog(client *http.Client, origin, user, password string) (*catalog, error) {
	base, err := NormalizeService(origin)
	if err != nil {
		return nil, ErrTarget
	}
	if user != "" || password != "" {
		if strings.TrimSpace(user) == "" || strings.Contains(user, ":") || strings.TrimSpace(password) == "" ||
			len(user) > 256 || len(password) > 1024 || strings.IndexFunc(user+password, unicode.IsControl) >= 0 {
			return nil, ErrLogin
		}
	}
	root, _ := url.Parse(base)
	if root.Path == "" {
		root.Path = "/opds/"
	}
	c := *client
	c.CheckRedirect, c.Jar = httpx.NoRedirect, nil
	return &catalog{client: &c, root: root, user: user, password: password}, nil
}

// Probe 仅验证入口，不主动搜索、翻页或获取书籍。
func Probe(ctx context.Context, origin, user, password string) string {
	return probe(ctx, httpx.Client(probeTimeout), origin, user, password)
}

func probe(ctx context.Context, client *http.Client, origin, user, password string) string {
	status := CheckOPDS(ctx, client, origin, user, password)
	if status == "browse" {
		return "ok"
	}
	return status
}

// CheckOPDS 根据根目录的声明判断能否搜索，不为探测能力额外发送请求。
func CheckOPDS(ctx context.Context, client *http.Client, origin, user, password string) string {
	c, err := newCatalog(client, origin, user, password)
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()
		var f *atomFeed
		f, err = c.feed(ctx, c.root)
		if err == nil && !c.hasSearch(f) {
			return "browse"
		}
	}
	switch err {
	case nil:
		return "ok"
	case ErrLogin:
		return "credentials"
	case errMissing:
		return "missing"
	default:
		return "unreachable"
	}
}

// 每一级相对引用均按声明它的文档解析。先核对协议、主机和端口，再附加凭据。
func (c *catalog) resolve(base *url.URL, ref string) (*url.URL, error) {
	if base == nil || ref == "" || len(ref) > 8192 || strings.ContainsAny(ref, "#\\") || strings.IndexFunc(ref, unicode.IsControl) >= 0 {
		return nil, ErrTarget
	}
	u, err := base.Parse(ref)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil ||
		!strings.EqualFold(u.Hostname(), c.root.Hostname()) || port(u) != port(c.root) {
		return nil, ErrTarget
	}
	u.Host = c.root.Host
	if len(u.String()) > 8192 {
		return nil, ErrTarget
	}
	return u, nil
}

func port(u *url.URL) string {
	if u.Port() == "" {
		return "443"
	}
	return u.Port()
}

func (c *catalog) get(ctx context.Context, u *url.URL, accept string) (*http.Response, error) {
	return c.getRange(ctx, u, accept, 0, "")
}

func (c *catalog) getRange(ctx context.Context, u *url.URL, accept string, start int64, etag string) (*http.Response, error) {
	if u == nil || u.Scheme != c.root.Scheme || u.Host != c.root.Host || u.User != nil {
		return nil, ErrTarget
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrTarget
	}
	if c.user != "" {
		req.SetBasicAuth(c.user, c.password)
	}
	req.Header.Set("Accept", accept)
	if accept == "*/*" {
		req.Header.Set("Accept-Encoding", "identity")
	}
	if start > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(start, 10)+"-")
		req.Header.Set("If-Range", etag)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnavailable
	}
	if start == 0 && resp.StatusCode == http.StatusOK || start > 0 && resp.StatusCode == http.StatusPartialContent {
		return resp, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrLogin
	case http.StatusNotFound:
		return nil, errMissing
	case http.StatusTooManyRequests:
		return nil, ErrLimit
	}
	if resp.StatusCode/100 == 3 {
		return nil, ErrTarget
	}
	return nil, ErrUnavailable
}
