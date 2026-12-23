// Package hostower 是 Aleph 访问 Hostower 用的客户端。它只用 Hostower 对外开放的三个入口：
//   - GET /metrics（指标令牌）：只读的主机状态。Hostower 不为每次抓取写审计，也没有路径能从这里触达主机，所以可以定时读。
//   - POST /mcp（MCP 令牌）：提交命令、查结果、取消自己提交的请求。每次调用 Hostower 都会写审计，
//     所以只在人点了按钮时才调用，不拿它轮询。
//   - /chatlink/v1（会话令牌）：看和发“Agent 协作”里的会话，见 chatlink.go。看会话不写审计，可以定时读；
//     发消息、取文件每次都写。
//
// 在 Hostower 看来，用 MCP 令牌和会话令牌提交的请求都是 AI 发起的（发起人是令牌的名字），不能批准任何请求；
// 要批准就去 Hostower 的网页上，Aleph 只给出链接。
package hostower

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

const (
	maxMetrics = 4 << 20 // /metrics 最多读多少字节
	maxRPC     = 2 << 20 // 一次 MCP 回应最多读多少字节
)

// Client 访问一个 Hostower。
type Client struct {
	base    string
	metrics string
	mcp     string
	chat    string
	hc      *http.Client
}

// New 返回一个客户端。base 必须已经整理过（见 lumibox.CleanURL）；令牌可以为空，为空时对应的功能报错。
func New(base, metricsToken, mcpToken, chatToken string) *Client {
	return &Client{base: base, metrics: metricsToken, mcp: mcpToken, chat: chatToken, hc: httpx.Client(40 * time.Second)}
}

// Error 是 Hostower 回的错误。
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrNoToken 表示需要的令牌没有填。
var ErrNoToken = errors.New("没有填这个功能需要的令牌")

// ---------- 主机状态（/metrics） ----------

// Disk 是一个挂载点的用量。
type Disk struct {
	Mount string  `json:"mount"`
	Used  float64 `json:"used"` // 百分比
	Size  float64 `json:"size"` // 字节
}

// Host 是一台主机最近一次采样的状态。Known 为 false 时只知道在不在线。
type Host struct {
	Name         string  `json:"name"`
	Up           bool    `json:"up"`
	Known        bool    `json:"known"`
	CPU          float64 `json:"cpu"`
	Mem          float64 `json:"mem"`
	Swap         float64 `json:"swap"`
	Load1        float64 `json:"load1"`
	Load5        float64 `json:"load5"`
	Load15       float64 `json:"load15"`
	Rx           float64 `json:"rx"`
	Tx           float64 `json:"tx"`
	Temp         float64 `json:"temp,omitempty"`
	Uptime       float64 `json:"uptime"`
	Procs        float64 `json:"procs"`
	NCPU         float64 `json:"ncpu"`
	MemTotal     float64 `json:"mem_total"`
	TrafficUsed  float64 `json:"traffic_used,omitempty"`
	TrafficLimit float64 `json:"traffic_limit,omitempty"`
	Disks        []Disk  `json:"disks"`
	Containers   int     `json:"containers"`
	OS           string  `json:"os,omitempty"` // 系统版本，比如 Ubuntu 24.04.1 LTS
	Kernel       string  `json:"kernel,omitempty"`
	Arch         string  `json:"arch,omitempty"`
}

// Metrics 读 /metrics，按主机名排好。
func (c *Client) Metrics(ctx context.Context) ([]Host, error) {
	if c.metrics == "" {
		return nil, ErrNoToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/metrics", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.metrics)
	res, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上 Hostower：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, statusError(res, "指标令牌无效，或者 Hostower 上已经停用了它")
	}
	return ParseMetrics(io.LimitReader(res.Body, maxMetrics))
}

func statusError(res *http.Response, unauthorized string) error {
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{res.StatusCode, unauthorized}
	case http.StatusTooManyRequests:
		return &Error{res.StatusCode, "访问 Hostower 太频繁了，等一分钟再试"}
	}
	return &Error{res.StatusCode, fmt.Sprintf("Hostower 回了 %d", res.StatusCode)}
}

// ParseMetrics 解析 Hostower 输出的 Prometheus 文本格式，只取认识的指标。
// 主机名、挂载点来自主机，是不可信内容：只按格式解析，原样当文字。
func ParseMetrics(r io.Reader) ([]Host, error) {
	hosts := map[string]*Host{}
	get := func(name string) *Host {
		h := hosts[name]
		if h == nil {
			h = &Host{Name: name, Disks: []Disk{}}
			hosts[name] = h
		}
		return h
	}
	disks := map[[2]string]*Disk{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		name, labels, value, ok := parseLine(line)
		if !ok || !strings.HasPrefix(name, "hostower_") {
			continue
		}
		host := labels["host"]
		if host == "" {
			continue
		}
		h := get(host)
		switch name {
		case "hostower_host_info":
			// 来自主机的文字，限长后原样当文字。
			h.OS, h.Kernel, h.Arch = clipLabel(labels["os"]), clipLabel(labels["kernel"]), clipLabel(labels["arch"])
		case "hostower_host_up":
			h.Up = value == 1
		case "hostower_host_cpu_percent":
			h.CPU, h.Known = value, true
		case "hostower_host_memory_percent":
			h.Mem = value
		case "hostower_host_swap_percent":
			h.Swap = value
		case "hostower_host_load1":
			h.Load1 = value
		case "hostower_host_load5":
			h.Load5 = value
		case "hostower_host_load15":
			h.Load15 = value
		case "hostower_host_network_receive_bytes_per_second":
			h.Rx = value
		case "hostower_host_network_transmit_bytes_per_second":
			h.Tx = value
		case "hostower_host_temperature_celsius":
			h.Temp = value
		case "hostower_host_uptime_seconds":
			h.Uptime = value
		case "hostower_host_processes":
			h.Procs = value
		case "hostower_host_cpu_count":
			h.NCPU = value
		case "hostower_host_memory_total_bytes":
			h.MemTotal = value
		case "hostower_host_traffic_used_bytes":
			h.TrafficUsed = value
		case "hostower_host_traffic_limit_bytes":
			h.TrafficLimit = value
		case "hostower_host_filesystem_used_percent", "hostower_host_filesystem_size_bytes":
			k := [2]string{host, labels["mount"]}
			d := disks[k]
			if d == nil {
				d = &Disk{Mount: labels["mount"]}
				disks[k] = d
			}
			if name == "hostower_host_filesystem_used_percent" {
				d.Used = value
			} else {
				d.Size = value
			}
		case "hostower_container_cpu_percent":
			h.Containers++
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for k, d := range disks {
		h := get(k[0])
		h.Disks = append(h.Disks, *d)
	}
	out := make([]Host, 0, len(hosts))
	for _, h := range hosts {
		sort.Slice(h.Disks, func(i, j int) bool { return h.Disks[i].Mount < h.Disks[j].Mount })
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// parseLine 解析一行 `名字{标签="值",…} 数值`。标签值里的 \\、\"、\n 按转义还原。
func parseLine(line string) (name string, labels map[string]string, value float64, ok bool) {
	labels = map[string]string{}
	i := strings.IndexAny(line, "{ ")
	if i <= 0 {
		return "", nil, 0, false
	}
	name, rest := line[:i], line[i:]
	if rest[0] == '{' {
		rest = rest[1:]
		for {
			rest = strings.TrimLeft(rest, ", ")
			if strings.HasPrefix(rest, "}") {
				rest = rest[1:]
				break
			}
			eq := strings.Index(rest, `="`)
			if eq <= 0 {
				return "", nil, 0, false
			}
			key := rest[:eq]
			rest = rest[eq+2:]
			var b strings.Builder
			closed := false
			for j := 0; j < len(rest); j++ {
				ch := rest[j]
				if ch == '\\' && j+1 < len(rest) {
					j++
					switch rest[j] {
					case 'n':
						b.WriteByte('\n')
					default:
						b.WriteByte(rest[j])
					}
					continue
				}
				if ch == '"' {
					rest = rest[j+1:]
					closed = true
					break
				}
				b.WriteByte(ch)
			}
			if !closed {
				return "", nil, 0, false
			}
			labels[key] = b.String()
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", nil, 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "", nil, 0, false
	}
	return name, labels, v, true
}

// ---------- 提交命令（/mcp） ----------

// Call 调用一个 MCP 工具，返回它的结构化结果。工具报错（isError）时返回 *Error，消息是 Hostower 给的原话。
func (c *Client) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	if c.mcp == "" {
		return nil, ErrNoToken
	}
	if args == nil {
		args = map[string]any{}
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/mcp", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.mcp)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	res, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上 Hostower：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, statusError(res, "MCP 令牌无效或已过期")
	}
	var out struct {
		Result *struct {
			IsError           bool                    `json:"isError"`
			Content           []struct{ Text string } `json:"content"`
			StructuredContent json.RawMessage         `json:"structuredContent"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxRPC)).Decode(&out); err != nil {
		return nil, errors.New("Hostower 的回应看不懂")
	}
	if out.Error != nil {
		return nil, &Error{http.StatusBadGateway, out.Error.Message}
	}
	if out.Result == nil {
		return nil, errors.New("Hostower 的回应看不懂")
	}
	if out.Result.IsError {
		msg := "Hostower 拒绝了这次操作"
		if len(out.Result.Content) > 0 && out.Result.Content[0].Text != "" {
			msg = out.Result.Content[0].Text
		}
		return nil, &Error{http.StatusBadRequest, msg}
	}
	if len(out.Result.StructuredContent) > 0 {
		return out.Result.StructuredContent, nil
	}
	if len(out.Result.Content) > 0 && json.Valid([]byte(out.Result.Content[0].Text)) {
		return json.RawMessage(out.Result.Content[0].Text), nil
	}
	return json.RawMessage("{}"), nil
}

// clipLabel 把主机报上来的文字限制在 80 个字以内。
func clipLabel(s string) string { return clip(s, 80) }

func clip(s string, n int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > n {
		return string(r[:n])
	}
	return strings.TrimSpace(s)
}
