// Package openclaw 是 Aleph 访问 OpenClaw 网关的 OpenAI 兼容接口用的客户端。
//
// 只用两个接口：GET /v1/models 列出能对话的助手（openclaw/default、openclaw/<助手编号>），
// POST /v1/chat/completions（stream: true）发起一轮回答。网关默认不开这个接口，要在它的配置里
// 打开 gateway.http.endpoints.chatCompletions.enabled。同一个对话每次带同一个 user，网关就把几轮放进同一个会话，
// 所以每次只发这一轮的消息。网关令牌等于“能让 OpenClaw 做任何事”，只在 Aleph 的后端保存和使用。
package openclaw

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

// Client 访问一个 OpenClaw 网关。
type Client struct {
	base string
	key  string
	hc   *http.Client
	sc   *http.Client
}

// New 返回一个客户端。base 要先用 hermes.CleanURL 整理过（规则一样）。
func New(base, key string) *Client {
	return &Client{base: base, key: key,
		hc: httpx.Client(20 * time.Second),
		sc: httpx.Stream(),
	}
}

// Error 是网关回的错误；Status 是 0 表示连不上网关。
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func readErr(res *http.Response) error {
	var body struct {
		Error any `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	json.Unmarshal(b, &body)
	e := &Error{Status: res.StatusCode}
	switch v := body.Error.(type) {
	case string:
		e.Message = v
	case map[string]any:
		e.Message, _ = v["message"].(string)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized || (res.StatusCode == http.StatusForbidden && e.Message == ""):
		e.Message = "OpenClaw 不认这个网关令牌"
	case res.StatusCode == http.StatusNotFound:
		e.Message = "OpenClaw 没有打开对话接口（gateway.http.endpoints.chatCompletions.enabled）"
	case res.StatusCode == http.StatusTooManyRequests:
		e.Message = "OpenClaw 说请求太频繁了，等一会儿再试"
	case e.Message == "":
		e.Message = fmt.Sprintf("OpenClaw 回了 %d", res.StatusCode)
	}
	if r := []rune(e.Message); len(r) > 300 {
		e.Message = string(r[:300]) + "…"
	}
	return e
}

func (c *Client) req(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// Agents 列出能对话的助手，也用来确认地址和令牌能用。
func (c *Client) Agents(ctx context.Context) ([]string, error) {
	req, err := c.req(ctx, http.MethodGet, "/v1/models", nil)
	if err != nil {
		return nil, err
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return nil, &Error{Message: "连不上 OpenClaw：" + err.Error()}
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, readErr(res)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return nil, errors.New("OpenClaw 的回应看不懂")
	}
	ids := []string{}
	for _, m := range out.Data {
		if m.ID != "" && len(m.ID) <= 200 && len(ids) < 100 {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

// Image 是随消息发给助手看的一张图片。
type Image struct {
	Type string
	Data []byte
}

// Turn 是一轮要发的内容。
type Turn struct {
	Text   string
	Images []Image
	User   string // 同一个对话固定用同一个值，网关据此把几轮放进同一个会话
	Model  string // 哪个助手，比如 openclaw/default；为空时用默认助手
}

// Chat 发起一轮回答，边收边调用 fn：kind 是 text（回答）或 think（思考过程）。直到回答结束或 ctx 结束。
func (c *Client) Chat(ctx context.Context, t Turn, fn func(kind, s string)) error {
	var content any = t.Text
	if len(t.Images) > 0 {
		parts := []any{map[string]any{"type": "text", "text": t.Text}}
		for _, im := range t.Images {
			url := "data:" + im.Type + ";base64," + base64.StdEncoding.EncodeToString(im.Data)
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
		}
		content = parts
	}
	model := t.Model
	if model == "" {
		model = "openclaw/default"
	}
	body := map[string]any{"model": model, "user": t.User, "stream": true, "messages": []any{map[string]any{"role": "user", "content": content}}}
	req, err := c.req(ctx, http.MethodPost, "/v1/chat/completions", body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := c.sc.Do(req)
	if err != nil {
		return &Error{Message: "连不上 OpenClaw：" + err.Error()}
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return readErr(res)
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			return nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					Reasoning        string `json:"reasoning"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
			Error any `json:"error"`
		}
		if json.Unmarshal([]byte(line), &chunk) != nil {
			continue
		}
		if chunk.Error != nil {
			msg := "OpenClaw 没能完成这一轮"
			if m, ok := chunk.Error.(map[string]any); ok {
				if s, _ := m["message"].(string); s != "" {
					msg = s
				}
			}
			return errors.New(msg)
		}
		for _, ch := range chunk.Choices {
			if s := ch.Delta.ReasoningContent + ch.Delta.Reasoning; s != "" {
				fn("think", s)
			}
			if ch.Delta.Content != "" {
				fn("text", ch.Delta.Content)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return nil
}
