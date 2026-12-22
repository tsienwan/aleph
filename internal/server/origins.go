package server

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"unicode"
)

// 备用地址：同一个 Aleph 可以从几个地址打开，比如一个直连、一个经另一台机器中转。
// 只有启动时登记过的地址才算本站，来源校验本身不变。它们必须是对外地址的域名或它的子域名：
// Passkey 都认对外地址的域名（RP ID），录一次在每个地址上都能用，也不会把不相干的网站当成本站。

// maxAltURLs 是备用地址的上限。
const maxAltURLs = 10

// ParsePublicURL 解析 -public-url；留空时返回 nil。
func ParsePublicURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := parseSite(raw)
	if err != nil {
		return nil, errors.New("-public-url 要写成 https://aleph.example.com 这样，不带路径")
	}
	return u, nil
}

// ParseAltURLs 解析 -alt-urls（空格或逗号分隔），去掉重复的和对外地址本身。
func ParseAltURLs(public *url.URL, raw string) ([]*url.URL, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' || unicode.IsSpace(r) })
	if len(fields) == 0 {
		return nil, nil
	}
	if public == nil {
		return nil, errors.New("用 -alt-urls 之前要先用 -public-url 给出对外地址")
	}
	base := public.Hostname()
	if net.ParseIP(base) != nil {
		return nil, errors.New("对外地址是 IP 时不能用 -alt-urls：先给对外地址配一个域名")
	}
	seen := map[string]bool{public.Host: true}
	var out []*url.URL
	for _, f := range fields {
		u, err := parseSite(f)
		if err != nil {
			return nil, fmt.Errorf("备用地址 %s 不对：只写 https://域名，可以带端口，不要带路径", f)
		}
		host := u.Hostname()
		if u.Scheme != "https" && !strings.HasSuffix(host, ".localhost") {
			return nil, fmt.Errorf("备用地址 %s 要用 https://", f)
		}
		if host != base && !strings.HasSuffix(host, "."+base) {
			return nil, fmt.Errorf("备用地址 %s 要是 %s 的子域名（比如 cn.%s），这样 Passkey 在每个地址上都能用", f, base, base)
		}
		if !seen[u.Host] {
			seen[u.Host] = true
			out = append(out, u)
		}
	}
	if len(out) > maxAltURLs {
		return nil, fmt.Errorf("备用地址最多 %d 个", maxAltURLs)
	}
	return out, nil
}

// parseSite 解析一个“协议://域名[:端口]”，规整成浏览器 Host 头的写法：小写，去掉默认端口。
func parseSite(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if (scheme != "https" && scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("地址不对")
	}
	if (scheme == "https" && u.Port() == "443") || (scheme == "http" && u.Port() == "80") {
		host = host[:strings.LastIndex(host, ":")]
	}
	return &url.URL{Scheme: scheme, Host: host}, nil
}

// site 返回 Host 头对应的那个公开地址（对外地址或备用地址）；都不是时返回 nil。
func (o Options) site(host string) *url.URL {
	if o.PublicURL != nil && strings.EqualFold(host, o.PublicURL.Host) {
		return o.PublicURL
	}
	for _, u := range o.AltURLs {
		if strings.EqualFold(host, u.Host) {
			return u
		}
	}
	return nil
}
