// Package bookcatalog 分别校验图书网站和自建服务地址，并检查 zlib Web 图书目录。
package bookcatalog

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

var (
	errOrigin  = errors.New("请填写图书服务的 HTTPS 地址，不要带账号、参数或额外路径")
	label      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	numericEnd = regexp.MustCompile(`(^|\.)([0-9]+|0x[0-9a-f]*)$`)
	sourceHost = regexp.MustCompile(`(^|\.)z-?lib(rary)?\.[a-z]{2,}$`)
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

// NormalizeService 防止把来源站误填成自建目录，向其发送阅读器密码。
// 网站 Cookie 的来源地址独立校验，不受此处的目录类型限制。
func NormalizeService(raw string) (string, error) {
	origin, err := NormalizeOrigin(raw)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(origin)
	if sourceHost.MatchString(u.Hostname()) {
		return "", errOrigin
	}
	return origin, nil
}

// NormalizeSource 只接受所有者填写的来源站首页，不从自建服务地址推断登录站点。
// 域名格式无法证明网站身份。连接时还要检查解析结果并验证 HTTPS 证书。
func NormalizeSource(raw string) (string, error) {
	origin, err := NormalizeOrigin(raw)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(strings.TrimSpace(raw))
	host := strings.TrimPrefix(origin, "https://")
	// 非默认端口会保留在 host 中，无法通过整个域名的匹配。
	if u.Path != "" && u.Path != "/" || !sourceHost.MatchString(host) {
		return "", errOrigin
	}
	switch host[strings.LastIndexByte(host, '.')+1:] {
	case "local", "localhost", "internal", "lan", "invalid", "onion", "arpa", "test":
		return "", errOrigin
	}
	return origin, nil
}

const (
	probeTimeout = 15 * time.Second
	maxFeed      = 1 << 20
)

// Probe 检查 OPDS 凭据和上游会话。目录首页由本地生成，账号推荐页才会查询上游。
// 不执行搜索，不读取收藏和下载历史，不使用响应提供的链接。
func Probe(ctx context.Context, origin, user, password string) string {
	return probe(ctx, httpx.Client(probeTimeout), origin, user, password)
}

func probe(ctx context.Context, client *http.Client, origin, user, password string) string {
	base, err := NormalizeService(origin)
	if err != nil {
		return "unreachable"
	}
	if strings.TrimSpace(user) == "" || strings.ContainsAny(user, ":\r\n") || password == "" {
		return "credentials"
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	for _, path := range []string{"/opds/", "/opds/recommended"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return "unreachable"
		}
		req.SetBasicAuth(user, password)
		resp, err := client.Do(req)
		if err != nil {
			return "unreachable"
		}
		status := checkResponse(resp, path == "/opds/")
		resp.Body.Close()
		if status != "ok" {
			return status
		}
	}
	return "ok"
}

func checkResponse(resp *http.Response, root bool) string {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "credentials"
	case http.StatusNotFound:
		return "missing"
	case http.StatusOK, http.StatusServiceUnavailable:
	default:
		return "unreachable"
	}
	media, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return "unreachable"
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		// zlib Web v0.0.19 的两条明确提示。反向代理也会返回 503，不能据此清除绑定。
		if root || media != "text/plain" {
			return "unreachable"
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 513))
		if err != nil || len(body) > 512 {
			return "unreachable"
		}
		const hint = " Run `zlib login` on the machine serving this catalog."
		switch strings.TrimSpace(string(body)) {
		case "not logged in." + hint, "the saved session expired or was revoked." + hint:
			return "login"
		}
		return "unreachable"
	}

	kind, id := "acquisition", "urn:zlib:opds:recommended"
	if root {
		kind, id = "navigation", "urn:zlib:opds:root"
	}
	if media != "application/atom+xml" || params["profile"] != "opds-catalog" || params["kind"] != kind {
		return "unreachable"
	}
	var feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		ID      string   `xml:"http://www.w3.org/2005/Atom id"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if err != nil || len(body) > maxFeed || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		return "unreachable"
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	if d.Decode(&feed) != nil || feed.ID != id || len(bytes.TrimSpace(body[d.InputOffset():])) != 0 {
		return "unreachable"
	}
	return "ok"
}
