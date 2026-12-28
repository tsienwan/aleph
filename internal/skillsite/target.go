package skillsite

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/httpx"
)

func pageURL(origin, path string) (string, error) {
	// 只接受凭据中已经规范化的 HTTPS 来源，不从路径或查询字符串推断站点。
	base, err := bookcatalog.NormalizeOrigin(origin)
	if err != nil || base != origin || len(path) > 2048 || !strings.HasPrefix(path, "/") ||
		strings.ContainsAny(path, "#\\ ") {
		return "", ErrTarget
	}
	u, err := url.Parse(base + path)
	if err != nil || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path+"/", "/../") ||
		strings.Contains(u.Path+"/", "/./") {
		return "", ErrTarget
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicIP(ip) {
			return "", ErrTarget
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return "", ErrTarget
	}
	decoded, err := url.PathUnescape(path)
	if err != nil || !utf8.ValidString(decoded) || strings.Contains(decoded, "\\") ||
		strings.IndexFunc(decoded, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) >= 0 {
		return "", ErrTarget
	}
	return u.String(), nil
}

// 除回环、私网、链路本地、组播外，还要排除 IANA 特殊用途网段、地址过渡机制和云平台保留地址。
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64}), 10),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{168, 63, 129, 16}), 32),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 0}), 24),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 31, 196}), 24),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 52, 193}), 24),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 88, 99}), 24),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 175, 48}), 24),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18}), 15),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{240}), 4),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2620:4f:8000::/48"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalV6 = netip.MustParsePrefix("2000::/3")

func publicIP(ip netip.Addr) bool {
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !globalV6.Contains(ip) {
		return false
	}
	for _, prefix := range special {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func newClient() *http.Client {
	// 在 DNS 解析后、实际发起每次 TCP 连接前检查最终地址，避免二次解析和代理改变目标。
	d := &net.Dialer{Timeout: 8 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		dst, err := netip.ParseAddrPort(address)
		if err != nil || !publicIP(dst.Addr()) {
			return ErrTarget
		}
		return nil
	}}
	c := httpx.Client(15 * time.Second)
	t := c.Transport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = d.DialContext
	t.MaxResponseHeaderBytes = 64 << 10
	c.Transport = t
	return c
}

// PublicClient 用于同样需要限制为公网的站点客户端，调用方仍须限定 HTTPS 来源。
func PublicClient() *http.Client { return newClient() }

// PageURL 校验已规范化的 HTTPS 来源和站内路径，不连接网站。
func PageURL(origin, path string) (string, error) { return pageURL(origin, path) }
