// Package httpx 是访问 Hermes、OpenClaw、Hostower 和 Codex 节点共用的 HTTP 设置：
// 连接、握手、等响应头都有上限，连接池共用；不跟随跳转（令牌只发给填写的那个地址）。
package httpx

import (
	"net"
	"net/http"
	"time"
)

// transport 是共用的连接池。等响应头最多 60 秒：事件流（回答、Codex 的事件）的响应头在开始回答前就该到，
// 普通请求另外还有 Client 的总超时。
var transport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConnsPerHost:   8,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   8 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
}

var direct = func() *http.Transport {
	t := transport.Clone()
	t.Proxy = nil
	return t
}()

// Direct 为新建的客户端选择独立的直连池，保留所有超时和重定向限制。
func Direct(clients ...*http.Client) {
	for _, c := range clients {
		c.Transport = direct
	}
}

// NoRedirect 不跟随跳转，把跳转的响应原样交回。
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Client 返回一个普通请求用的客户端：整个请求最多 timeout。
func Client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: NoRedirect}
}

// Stream 返回一个事件流用的客户端：没有总超时（靠 context 结束），但连接、握手、等响应头有上限。
func Stream() *http.Client {
	return &http.Client{Transport: transport, CheckRedirect: NoRedirect}
}
