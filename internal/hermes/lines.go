package hermes

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Line 是 Hermes 会话记录里的一条。
type Line struct {
	Role  string  // user、assistant 或 tool
	Text  string  // tool 的不给
	Mid   bool    // 中途补的一句，它做完一批工具时看到的
	Calls bool    // assistant 的这一条是去用工具，还没说完
	At    float64 // 什么时候记下的，按 Hermes 的钟，秒
}

// 中途补的话记进会话时，Hermes 前后各加一行说明。
const midOpen, midClose = "[OUT-OF-BAND USER MESSAGE", "[/OUT-OF-BAND USER MESSAGE]"

// Lines 读一轮回答在 Hermes 的会话里记下的几条，从你说的那句开始。
// 中途补的话它看到了没有、是在哪一步看到的，事件里不说，只有这里写着。
func (c *Client) Lines(ctx context.Context, runID string) ([]Line, error) {
	st, err := c.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	if st.Session == "" || st.Created == 0 {
		return nil, errors.New("Hermes 没说这一轮记在哪个会话里")
	}
	out, err := c.sessionLines(ctx, st.Session, st.Created, 500)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 || out[0].Role != "user" || out[0].Mid {
		return nil, errors.New("Hermes 的会话里找不到这一轮") // 太长、中途压缩过的会话开头可能已经不在了
	}
	return out, nil
}

type Exchange struct{ User, Answer string }

// RecentExchanges 从最近的完整问答往前读，不跨过中途插话、缺失或未结束的轮次。
// 原文只在本地比较，不把待核对的内容发给远端。
func (c *Client) RecentExchanges(ctx context.Context, session string) []Exchange {
	if c.VerifySession(ctx, session) != nil {
		return nil
	}
	lines, err := c.sessionLines(ctx, session, 0, 64)
	if err != nil {
		return nil
	}
	var out []Exchange
	for i := len(lines) - 1; i >= 1; i-- {
		last := lines[i]
		if last.Role != "assistant" || last.Calls || last.Text == "" {
			break
		}
		i--
		for i >= 0 && (lines[i].Role == "tool" || lines[i].Role == "assistant" && lines[i].Calls) {
			i--
		}
		if i < 0 || lines[i].Role != "user" || lines[i].Mid || lines[i].Text == "" {
			break
		}
		out = append(out, Exchange{User: lines[i].Text, Answer: last.Text})
	}
	return out
}

func (c *Client) sessionLines(ctx context.Context, session string, since float64, limit int) ([]Line, error) {
	var body struct {
		Data []struct {
			Role    string  `json:"role"`
			Content any     `json:"content"`
			Kind    string  `json:"display_kind"`
			Calls   []any   `json:"tool_calls"`
			At      float64 `json:"timestamp"`
		} `json:"data"`
	}
	// 工具的输出用不着，又可能很大，只要一个字
	path := "/api/sessions/" + url.PathEscape(session) + "/messages?order=latest&limit=" + strconv.Itoa(limit) + "&tool_preview_chars=1"
	if err := c.do(ctx, http.MethodGet, path, nil, &body); err != nil {
		return nil, err
	}
	var out []Line
	for _, m := range body.Data {
		if m.At < since || m.Role != "user" && m.Role != "assistant" && m.Role != "tool" {
			continue
		}
		l := Line{Role: m.Role, Calls: len(m.Calls) > 0, At: m.At}
		if m.Role != "tool" {
			l.Text = strings.TrimSpace(textOf(m.Content))
		}
		if m.Role == "user" && (m.Kind == "steer" || strings.HasPrefix(l.Text, midOpen)) {
			l.Mid = true
			if strings.HasPrefix(l.Text, midOpen) {
				_, l.Text, _ = strings.Cut(l.Text, "\n")
			}
			l.Text = strings.TrimSpace(strings.TrimSuffix(l.Text, midClose))
		}
		out = append(out, l)
	}
	return out, nil
}

// textOf 取一条消息里的文字；带图片的是一段一段的。
func textOf(x any) string {
	if s, ok := x.(string); ok {
		return s
	}
	var out []string
	list, _ := x.([]any)
	for _, p := range list {
		if m, ok := p.(map[string]any); ok {
			if s, ok := m["text"].(string); ok {
				out = append(out, s)
			}
		}
	}
	return strings.Join(out, "\n")
}
