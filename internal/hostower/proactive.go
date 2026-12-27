package hostower

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ProactiveAgents 只为指定主机和助手核对实例身份，普通列表不触发主机检查。
func (c *Client) ProactiveAgents(ctx context.Context, host, profile string) ([]ChatAgent, error) {
	var out struct {
		Agents []ChatAgent `json:"agents"`
	}
	q := url.Values{"bots": {"1"}, "proactive": {"1"}, "host": {host}, "profile": {profile}}
	err := c.link(ctx, http.MethodGet, "/agents", q, nil, &out)
	return out.Agents, err
}

type Suggestion struct {
	Chat  string `json:"chat"`
	Proof string `json:"proof"`
	Topic string `json:"topic"`
	Text  string `json:"text"`
}

// Suggest 只在目标主机读取最近单聊，不能由调用者传入提示词、模型、命令或聊天地址。
func (c *Client) Suggest(ctx context.Context, id, now string, topics []string) (Suggestion, error) {
	client := *c
	hc := *c.hc
	hc.Timeout = 58 * time.Second
	client.hc = &hc
	var out Suggestion
	err := client.link(ctx, http.MethodPost, "/proactive", nil, map[string]any{"proactive_id": id, "now": now, "topics": topics}, &out)
	return out, err
}

// Deliver 只能消费短期、一次性的提议，不能把别的文本插入会话。
func (c *Client) Deliver(ctx context.Context, id, proof string, until time.Time) (string, error) {
	var out struct {
		Chat string `json:"chat"`
	}
	err := c.link(ctx, http.MethodPost, "/proactive/send", nil, map[string]any{"proactive_id": id, "proof": proof, "until": until.UTC().Format(time.RFC3339Nano)}, &out)
	return out.Chat, err
}
