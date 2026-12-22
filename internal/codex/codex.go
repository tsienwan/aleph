// Package codex 和 Aleph 节点（cmd/aleph-node）说话：节点在装着 Codex 的机器上运行 `codex exec --json`，
// 把 Codex 的事件一行一行传回来。这里只管发消息、读事件，事件怎么显示由 server 决定。
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

// Client 是到一个节点的连接。
type Client struct {
	base, key string
	hc        *http.Client // 普通请求
	sc        *http.Client // 一轮回答（可能很久，靠 ctx 控制时长）
}

// Error 是节点回的错误；Status 是 0 表示连不上节点。
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// New 返回到 base（已经检查过的地址）的连接。
func New(base, key string) *Client {
	return &Client{base: base, key: key,
		hc: httpx.Client(20 * time.Second),
		sc: httpx.Stream(),
	}
}

func (c *Client) do(ctx context.Context, hc *http.Client, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, &Error{Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, &Error{Message: "连不上 Codex 节点：" + err.Error()}
	}
	if res.StatusCode/100 != 2 {
		defer res.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("节点返回 %d", res.StatusCode)
		}
		return nil, &Error{Status: res.StatusCode, Message: e.Error}
	}
	return res, nil
}

// Info 是节点的样子。
type Info struct {
	Agent   string `json:"agent"`
	Version string `json:"version"`
	Sandbox string `json:"sandbox"`
	Workdir string `json:"workdir"`
	Model   string `json:"model"`
}

// Info 读节点的样子，连接时用它确认地址和密钥对不对。
func (c *Client) Info(ctx context.Context) (Info, error) {
	var in Info
	res, err := c.do(ctx, c.hc, http.MethodGet, "/v1/info", nil)
	if err != nil {
		return in, err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&in); err != nil || in.Agent != "codex" {
		return in, &Error{Status: res.StatusCode, Message: "这个地址不是 Aleph 的 Codex 节点"}
	}
	return in, nil
}

// Image 是随消息发的图片（JSON 里 Data 是 base64）。
type Image struct {
	Type string `json:"type"`
	Data []byte `json:"data"`
}

// Turn 是一轮；Thread 为空时开新会话。Ephemeral 是一次性的问答：节点不存会话，沙箱固定只读。
type Turn struct {
	Thread    string  `json:"thread,omitempty"`
	Text      string  `json:"text"`
	Images    []Image `json:"images,omitempty"`
	Ephemeral bool    `json:"ephemeral,omitempty"`
}

// Event 是 Codex 的一条事件（codex exec --json 的一行）。
type Event struct {
	Type     string `json:"type"` // thread.started、turn.started、item.started、item.updated、item.completed、turn.completed、turn.failed、error
	ThreadID string `json:"thread_id"`
	Item     *Item  `json:"item"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"` // 顶层的 error 事件
}

// Item 是一件事：说的话、想的、跑的命令、改的文件、调的工具、搜的网页。
type Item struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // agent_message、reasoning、command_execution、file_change、mcp_tool_call、web_search、todo_list、error
	Text     string `json:"text"`
	Phase    string `json:"phase"` // agent_message：commentary（过程中的话）或 final_answer
	Command  string `json:"command"`
	Output   string `json:"aggregated_output"`
	ExitCode *int   `json:"exit_code"`
	Status   string `json:"status"`
	Changes  []struct {
		Path string `json:"path"`
		Kind string `json:"kind"`
	} `json:"changes"`
	Server string          `json:"server"`
	Tool   string          `json:"tool"`
	Args   json.RawMessage `json:"arguments"`
	Query  string          `json:"query"`
	Msg    string          `json:"message"`
}

// Run 跑一轮，每收到一条事件就调一次 fn；ctx 结束就断开，节点会停下 Codex。
func (c *Client) Run(ctx context.Context, t Turn, fn func(Event)) error {
	res, err := c.do(ctx, c.sc, http.MethodPost, "/v1/turns", t)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Type != "" {
			fn(e)
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ctx.Err()
		}
		return &Error{Message: "和 Codex 节点的连接断了：" + err.Error()}
	}
	return ctx.Err()
}
