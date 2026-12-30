package publisher

import (
	"archive/zip"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"slices"
)

//go:embed assets/*.js
var extension embed.FS

// Extension 只向当前 Aleph 页注入消息桥。Chrome 的匹配模式不能指定端口，
// 因此内容脚本和后台脚本都还要核对含端口的完整来源。
func Extension(out io.Writer, site *url.URL) error {
	host := site.Hostname()
	if site.Scheme != "https" && site.Scheme != "http" || host == "" || site.User != nil {
		return errors.New("Aleph 地址有误")
	}
	base := site.Scheme + "://" + site.Host
	if (site.Port() == "443" && site.Scheme == "https") || (site.Port() == "80" && site.Scheme == "http") {
		base = site.Scheme + "://" + host
	}
	permissions := []string{}
	accounts := make(map[string]string, len(Sites))
	for id := range Sites {
		permissions = append(permissions, Origin(id)+"/*")
		accounts[id] = AccountPage(id)
	}
	slices.Sort(permissions)
	manifest, err := json.MarshalIndent(map[string]any{
		"manifest_version": 3, "version": "1.0.0", "name": "Aleph · 创作助手",
		"description": "核对并发布在这台 Aleph 上确认过的作品。仅操作支持的官方创作页。",
		"permissions": []string{"scripting", "storage"}, "host_permissions": permissions,
		"background": map[string]string{"service_worker": "worker.js"},
		"content_scripts": []any{map[string]any{"matches": []string{site.Scheme + "://" + host + "/*"},
			"js": []string{"config.js", "bridge.js"}, "run_at": "document_start"}},
	}, "", "  ")
	if err != nil {
		return err
	}
	config, err := json.Marshal(map[string]any{"site": base, "sites": Sites, "accounts": accounts, "ext": TypeExt})
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	for _, name := range []string{"manifest.json", "config.js", "driver.js", "worker.js", "bridge.js"} {
		var content []byte
		switch name {
		case "manifest.json":
			content = manifest
		case "config.js":
			content = append(append([]byte("globalThis.alephConfig = Object.freeze("), config...), []byte(");\n")...)
		default:
			content, err = extension.ReadFile("assets/" + name)
			if err != nil {
				return err
			}
		}
		w, e := zw.Create(name)
		if e != nil {
			return e
		}
		if _, e = w.Write(content); e != nil {
			return e
		}
	}
	return zw.Close()
}
