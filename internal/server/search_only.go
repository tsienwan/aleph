package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/store"
)

// 外部返回的名称也可能夹着下载地址或凭据。先清理整段再截短、缓存和制订命名计划。
func resourceText(text string, limit int, secrets ...string) string {
	for _, key := range secrets {
		if len(key) >= 8 {
			text = strings.ReplaceAll(text, key, "…")
		}
	}
	return tidy(text, limit)
}

// SearchOnly 给只装了 Prowlarr 的主机使用。独立进程只挂原有的资源入口，
// 没有网盘、可供保存的候选缓存、网页设置和其他 Agent 工具。
func SearchOnly(base, apiKey, agentKey string) (http.Handler, error) {
	base, err := indexer.CleanURL(base)
	if err != nil {
		return nil, err
	}
	if len(apiKey) < 8 || apiKey == agentKey || !regexp.MustCompile(`^aleph_res_[A-Za-z0-9_-]{43}$`).MatchString(agentKey) {
		return nil, errors.New("请配置单独的搜索凭据和助手密钥")
	}
	hash := hashAgentKey(agentKey)
	// 只读中继的旧版握手最多接受 10。它没有保存工具，不应跟随完整实例的下载额度变化。
	grant := store.ResourceGrant{ID: hashAgentKey("search/" + hash)[:16], Mode: "search", Limit: 10}
	client := indexer.New(base, apiKey, indexer.Prowlarr)
	var budget searchLimiter
	tool := findTool(func(c mcpCall) (string, bool) {
		return budget.findWith(c, indexer.Prowlarr, func(q string) ([]resourceView, error) {
			ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
			defer cancel()
			items, err := client.Search(ctx, q)
			if err != nil {
				return nil, errors.New("暂时无法连接资源搜索，请检查服务和凭据")
			}
			items = items[:min(len(items), agentShown)]
			out := make([]resourceView, 0, len(items))
			for _, it := range items {
				out = append(out, resourceView{ID: store.NewID(), Title: resourceText(it.Title, 300, apiKey, agentKey), Size: it.Size,
					Seeders: it.Seeders, Source: resourceText(it.Source, 60, apiKey, agentKey), At: it.At})
			}
			return out, nil
		}, nil)
	})
	mux := http.NewServeMux()
	mux.Handle("/agent-resources", &mcp{name: "aleph-resources", tools: []mcpTool{tool}, grant: func(got string) (store.ResourceGrant, bool) {
		return grant, subtle.ConstantTimeCompare([]byte(hash), []byte(got)) == 1
	}})
	return mux, nil
}
