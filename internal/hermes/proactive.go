package hermes

import (
	"context"
	"net/http"
	"time"
)

type Excerpt struct {
	Role string `json:"role"`
	Text string `json:"text"`
	At   string `json:"at"`
}

type CheckIn struct {
	Version  int       `json:"version"`
	Instance string    `json:"instance"`
	Identity string    `json:"identity"`
	Profile  string    `json:"profile"`
	URL      string    `json:"url"`
	Now      string    `json:"now"`
	Topics   []string  `json:"topics"`
	History  []Excerpt `json:"history"`
}

// CheckIn 只使用带身份校验的纯推理接口。普通对话接口可能执行工具，不能回退到它。
func (c *Client) CheckIn(ctx context.Context, in CheckIn) (string, string, error) {
	if !linkID.MatchString(in.Instance) || !linkID.MatchString(in.Identity) {
		return "", "", errLink
	}
	var out struct {
		Version  int     `json:"version"`
		Instance string  `json:"instance"`
		Identity string  `json:"identity"`
		Profile  *string `json:"profile"`
		Text     string  `json:"text"`
		Topic    string  `json:"topic"`
	}
	client := *c
	hc := *c.hc
	hc.Timeout = 58 * time.Second
	client.hc = &hc
	if err := client.do(ctx, http.MethodPost, "/plugins/aleph-link/proactive", in, &out); err != nil ||
		out.Version != 1 || out.Instance != in.Instance || out.Identity != in.Identity || out.Profile == nil || *out.Profile != in.Profile {
		return "", "", errLink
	}
	return out.Text, out.Topic, nil
}
