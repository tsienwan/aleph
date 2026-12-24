// Package brain 是小葵聊天用的“大脑”：直接访问一个大模型的 OpenAI 兼容接口（/chat/completions）。
//
// 和 Hermes、OpenClaw、Codex 那几条路完全分开：请求里没有任何工具，也不处理工具调用——字幕、小说这些
// 不可信的内容会交给它看，它最多说一句怪话，动不了任何东西。收到工具调用就当这一轮失败。
package brain

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

// Client 访问一个模型接口。
type Client struct {
	base  string
	key   string
	model string
	sc    *http.Client
}

// New 返回一个客户端。base 要先用 CleanURL 整理过。
func New(base, key, model string) *Client {
	return &Client{base: base, key: key, model: model, sc: httpx.Stream()}
}

// CleanURL 整理接口地址：要用 https，本机和内网地址可以用 http。保留路径（各家不一样，比如 /compatible-mode/v1、/api/paas/v4）；
// 没写路径时补上 /v1；把整个 /chat/completions 贴进来也认。
func CleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || strings.ContainsAny(u.Host, "{}") {
		return "", errors.New("地址格式不对，应该像 https://api.example.com/v1")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("地址里不要带账号、查询参数或 # 片段")
	}
	host := u.Hostname()
	private := host == "localhost"
	if ip := net.ParseIP(host); ip != nil {
		private = ip.IsLoopback() || ip.IsPrivate()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && private) {
		return "", errors.New("地址必须是 https（只有本机和内网地址可以用 http），否则密钥会在明文连接上发出去")
	}
	p := strings.TrimRight(u.EscapedPath(), "/")
	p = strings.TrimRight(strings.TrimSuffix(p, "/chat/completions"), "/")
	if p == "" {
		p = "/v1"
	}
	return u.Scheme + "://" + u.Host + p, nil
}

// Error 是模型接口回的错误；Status 是 0 表示连不上。
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Msg 是一条对话。Role 是 user 或 assistant。Image 是跟着这句话给它看的图（data: 地址），多数时候是空的。
type Msg struct {
	Role  string
	Text  string
	Image string
}

// imageTokens 是接口没报用量时，一张图按多少 token 估。
const imageTokens = 1500

// Usage 是这一轮用了多少 token。接口没报时按字数估。
type Usage struct{ In, Out int }

// Turns 把对话整理成接口要的样子：一问一答交替、从 user 开始（有的模型不按这个来就报错）；连着的同一方合成一条。
func Turns(msgs []Msg) []Msg {
	out := []Msg{}
	for _, m := range msgs {
		if m.Text == "" || (len(out) == 0 && m.Role != "user") {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == m.Role && m.Image == "" && out[n-1].Image == "" {
			out[n-1].Text += "\n" + m.Text
			continue
		}
		out = append(out, m)
	}
	return out
}

// Chat 说一轮：system 是人设和这一刻的情况，msgs 的最后一条是用户刚说的。边收边调用 fn，直到说完或 ctx 结束。
func (c *Client) Chat(ctx context.Context, system string, msgs []Msg, max int, fn func(string)) (Usage, error) {
	msgs = Turns(msgs)
	if len(msgs) == 0 || msgs[len(msgs)-1].Role != "user" {
		return Usage{}, errors.New("最后一条要是用户说的")
	}
	list := []any{map[string]any{"role": "system", "content": system}}
	in := len([]rune(system))
	for _, m := range msgs {
		in += len([]rune(m.Text))
		if m.Image != "" {
			list = append(list, map[string]any{"role": m.Role, "content": []any{
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": m.Image}},
				map[string]any{"type": "text", "text": m.Text},
			}})
			in += imageTokens
			continue
		}
		list = append(list, map[string]any{"role": m.Role, "content": m.Text})
	}
	body := map[string]any{"model": c.model, "stream": true, "max_tokens": max, "messages": list, "stream_options": map[string]any{"include_usage": true}}
	// 唠嗑不需要慢慢想：能关思考的把它关掉，第一个字来得快，也省钱
	host := ""
	if u, err := url.Parse(c.base); err == nil {
		host = u.Hostname()
	}
	if host == "api.openai.com" || strings.HasSuffix(host, ".api.openai.com") { // 后一种是分地区的地址
		newLimit(body)
		body["reasoning_effort"] = "none"
	} else if host == "api.deepseek.com" || strings.HasSuffix(host, "bigmodel.cn") {
		body["thinking"] = map[string]any{"type": "disabled"}
	} else if strings.HasPrefix(c.model, "qwen") && !strings.Contains(c.model, "character") {
		body["enable_thinking"] = false
	}
	res, err := c.post(ctx, body)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusBadRequest {
		// 有的接口不认这几个可选字段：去掉再试一次
		delete(body, "stream_options")
		delete(body, "enable_thinking")
		delete(body, "thinking")
		delete(body, "reasoning_effort")
		if strings.Contains(e.Message, "max_completion_tokens") {
			newLimit(body)
		}
		res, err = c.post(ctx, body)
	}
	if err != nil {
		return Usage{}, err
	}
	defer res.Body.Close()
	use := Usage{}
	out := 0
	done := func() Usage {
		if use.In == 0 {
			use.In = in
		}
		if use.Out == 0 {
			use.Out = out
		}
		return use
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			return done(), nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string          `json:"content"`
					ToolCalls json.RawMessage `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				In  int `json:"prompt_tokens"`
				Out int `json:"completion_tokens"`
			} `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(line), &chunk) != nil {
			continue
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return done(), &Error{Status: http.StatusBadGateway, Message: message([]byte(line), "模型没能说完这一句")}
		}
		if chunk.Usage != nil {
			use = Usage{In: chunk.Usage.In, Out: chunk.Usage.Out}
		}
		for _, ch := range chunk.Choices {
			if t := strings.TrimSpace(string(ch.Delta.ToolCalls)); t != "" && t != "null" && t != "[]" {
				return done(), &Error{Status: http.StatusBadGateway, Message: "这个接口想调用工具，不适合用来聊天，换一个纯模型的接口"}
			}
			if s := ch.Delta.Content; s != "" {
				out += len([]rune(s))
				fn(s)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return done(), err
	}
	return done(), nil
}

// newLimit 把字数上限换成 OpenAI 新的字段名：它的新模型不收 max_tokens。
func newLimit(body map[string]any) {
	if v, ok := body["max_tokens"]; ok {
		body["max_completion_tokens"] = v
		delete(body, "max_tokens")
	}
}

func (c *Client) post(ctx context.Context, body any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	// 等第一个字最多 15 秒（响应头在开始回答时就该到）
	head, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(15*time.Second, cancel)
	req, err := http.NewRequestWithContext(head, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.key)
	res, err := c.sc.Do(req)
	slow := !timer.Stop()
	if err != nil {
		cancel()
		if slow && ctx.Err() == nil {
			return nil, &Error{Message: "模型一直没有回应"}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Message: "连不上模型的接口：" + err.Error()}
	}
	res.Body = &body2{res.Body, cancel}
	if res.StatusCode/100 != 2 {
		defer res.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		e := &Error{Status: res.StatusCode}
		switch res.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			e.Message = "模型接口不认这个密钥"
		case http.StatusTooManyRequests:
			e.Message = "模型接口说请求太频繁，或者额度用完了"
		default:
			e.Message = message(raw, fmt.Sprintf("模型接口回了 %d", res.StatusCode))
		}
		return nil, e
	}
	return res, nil
}

// body2 读完关掉时一并结束那个带超时的 context。
type body2 struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *body2) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// message 从错误回应里取出说明，取不到时用 def。
func message(raw []byte, def string) string {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	json.Unmarshal(raw, &body)
	msg := body.Message
	var o struct {
		Message string `json:"message"`
	}
	var s string
	if json.Unmarshal(body.Error, &o) == nil && o.Message != "" {
		msg = o.Message
	} else if json.Unmarshal(body.Error, &s) == nil && s != "" {
		msg = s
	}
	if msg == "" {
		return def
	}
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300]) + "…"
	}
	return msg
}
