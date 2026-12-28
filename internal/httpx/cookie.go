package httpx

import (
	"errors"
	"net/http"
	"strings"
)

var errCookie = errors.New("请检查网站 Cookie")

const MaxCookie = 4096

// ParseCookie 在保存和使用时执行同一套校验，不接收响应属性和浏览器验证令牌。
func ParseCookie(raw string) ([]*http.Cookie, error) {
	if len(raw) > MaxCookie || strings.ContainsAny(raw, "\r\n\t") {
		return nil, errCookie
	}
	cookies, err := http.ParseCookie(raw)
	if err != nil || len(cookies) == 0 {
		return nil, errCookie
	}
	seen := make(map[string]bool, len(cookies))
	for _, c := range cookies {
		if seen[c.Name] || c.Value == "" || strings.ContainsAny(c.Value, " ,") {
			return nil, errCookie
		}
		name := strings.ToLower(c.Name)
		switch name {
		case "path", "domain", "expires", "max-age", "secure", "httponly", "samesite", "partitioned", "priority",
			"cf_clearance", "__cf_bm", "__cfseq", "__cfwaitingroom", "_cfuvid", "__cfruid", "cf-turnstile-response":
			return nil, errCookie
		}
		if strings.HasPrefix(name, "$") || strings.HasPrefix(name, "cf_chl_") {
			return nil, errCookie
		}
		seen[c.Name] = true
	}
	return cookies, nil
}
