package hermes

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxAnswerLine 是单独问一句时，最终回答那一行最多多长：回答里可能带着转成 base64 的文件。
const maxAnswerLine = 32 << 20

// ErrNeedsApproval 表示单独问的那一句停下来等审批了。这种话没有页面能应答，所以直接放弃。
var ErrNeedsApproval = errors.New("Hermes 要先批准才肯做")

// Ask 在一个单独的会话里问一句，返回最终的回答，问完把那个会话删掉，不影响正在聊的会话。
//
// 走的是 POST /api/sessions/{id}/chat/stream，不是 /v1/runs：Hermes 只在这类接口的最终回答里
// 把 MEDIA:<图片路径> 换成图片内容（data: 地址），/v1/runs 不换。title 是那个临时会话的标题：
// 万一没删掉，在 Hermes 那边也认得出是什么。
func (c *Client) Ask(ctx context.Context, t Turn, title string) (string, error) {
	path := "/api/sessions/" + url.PathEscape(t.Session)
	if err := c.do(ctx, http.MethodPost, "/api/sessions", map[string]any{"id": t.Session, "title": title}, nil); err != nil {
		return "", err
	}
	defer func() {
		// 问完就删；ctx 可能已经结束，所以另给一点时间
		dc, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		c.do(dc, http.MethodDelete, path, nil, nil)
	}()
	body := map[string]any{"message": t.Text}
	if t.Model != "" {
		body["model"] = t.Model
	}
	if t.Provider != "" {
		body["provider"] = t.Provider
	}
	if t.Effort != "" {
		body["model_options"] = map[string]any{"reasoning_effort": t.Effort}
	}
	req, err := c.req(ctx, http.MethodPost, path+"/chat/stream", body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := c.sc.Do(req)
	if err != nil {
		return "", fmt.Errorf("连不上 Hermes：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", readErr(res)
	}
	rd := bufio.NewReaderSize(res.Body, 64<<10)
	event := ""
	for {
		line, err := readLine(rd, maxAnswerLine)
		if err != nil {
			return "", fmt.Errorf("Hermes 的回答没有说完：%w", err)
		}
		if name, ok := bytes.CutPrefix(line, []byte("event:")); ok {
			event = strings.TrimSpace(string(name))
			continue
		}
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		switch event {
		case "assistant.completed":
			var out struct {
				Content string `json:"content"`
			}
			if json.Unmarshal(data, &out) != nil {
				return "", errors.New("Hermes 的回应看不懂")
			}
			return out.Content, nil
		case "approval.request":
			var in struct {
				Run string `json:"run_id"`
			}
			if json.Unmarshal(data, &in) == nil && in.Run != "" {
				c.Stop(ctx, in.Run)
			}
			return "", ErrNeedsApproval
		case "error", "run.failed", "run.cancelled", "done":
			var out struct {
				Message string `json:"message"`
			}
			json.Unmarshal(data, &out)
			if out.Message == "" {
				out.Message = "Hermes 没能完成这一轮。"
			}
			return "", &Error{Status: http.StatusBadGateway, Message: out.Message}
		}
	}
}

// readLine 读一行（不带结尾的换行）。超过 limit 就报错，不会一直往内存里放。
func readLine(rd *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		part, err := rd.ReadSlice('\n')
		if len(out)+len(part) > limit {
			return nil, errors.New("内容太大了")
		}
		if err == nil && out == nil {
			return bytes.TrimRight(part, "\r\n"), nil
		}
		out = append(out, part...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return nil, err
		}
		return bytes.TrimRight(out, "\r\n"), nil
	}
}
