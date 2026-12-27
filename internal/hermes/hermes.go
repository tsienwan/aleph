// Package hermes 是 Aleph 访问 Hermes Agent 接口服务（API server）用的客户端。
//
// 只用这几个接口：POST /v1/runs 发起一轮回答，GET /v1/runs/{id}/events 读它的事件流（SSE），
// GET /v1/runs/{id} 查状态，POST /v1/runs/{id}/approval 应答 Hermes 自己的危险操作审批，
// POST /v1/runs/{id}/clarify 回答它问你的问题，POST /v1/runs/{id}/steer 中途补一句，POST /v1/runs/{id}/stop 停下，
// POST /v1/runs/{id}/resolve-unknown、/cancel 收拾它重启时没答完的（见 Release）；
// 另外用 /api/sessions 在单独的会话里问一句（见 ask.go）、读一轮回答在会话里记成什么样（见 lines.go），或按用户确认删除对应会话。
// 接口密钥等于“能让 Hermes 执行命令”，所以只在 Aleph 的后端保存和使用，浏览器拿不到。
package hermes

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

// Client 访问一个 Hermes。
type Client struct {
	base string
	key  string
	hc   *http.Client // 普通请求，有超时
	sc   *http.Client // 事件流，没有总超时（靠 context 结束）
}

// New 返回一个客户端。base 必须已经用 CleanURL 整理过。
func New(base, key string) *Client { return NewBot(base, key, "") }

// NewBot 是和 Hermes 里的一个智能体说话：接口一样，地址里多一段它的编号。profile 为空就是 Hermes 自己。
func NewBot(base, key, profile string) *Client {
	if profile != "" {
		base += "/p/" + url.PathEscape(profile)
	}
	c := &Client{base: base, key: key,
		hc: httpx.Client(20 * time.Second),
		sc: httpx.Stream(),
	}
	// 受管容器里的 HTTP 只允许直连内网。Docker 可能自动注入 HTTP_PROXY，
	// 不能把网关密钥和对话内容交给该代理。HTTPS 和独立安装保留原来的网络设置。
	if os.Getenv("ALEPH_MANAGED_BY") == "hostower" && strings.HasPrefix(base, "http://") {
		httpx.Direct(c.hc, c.sc)
	}
	return c
}

// CleanURL 整理接口地址。要用 https；本机回环和内网地址（比如 WireGuard 隧道里的地址）可以用 http。
// 结尾的 /v1 会去掉，填 https://hermes.example.com 和 https://hermes.example.com/v1 是一样的。
func CleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("地址格式不对，应该像 https://hermes.example.com")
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
	p = strings.TrimSuffix(p, "/v1")
	return u.Scheme + "://" + u.Host + p, nil
}

// Error 是 Hermes 回的错误。
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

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

// readErr 把非 2xx 的回应变成 *Error。Hermes 的错误体通常是 {"error":{"message","code"}}。
func readErr(res *http.Response) error {
	var body struct {
		Error any    `json:"error"`
		Code  string `json:"code"` // error 是一句话时，代码在外面
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	json.Unmarshal(b, &body)
	e := &Error{Status: res.StatusCode}
	switch v := body.Error.(type) {
	case string:
		e.Message, e.Code = v, body.Code
	case map[string]any:
		e.Message, _ = v["message"].(string)
		e.Code, _ = v["code"].(string)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		e.Message = "Hermes 不认这个接口密钥"
	case res.StatusCode == http.StatusTooManyRequests:
		e.Message = "Hermes 同时在跑的回答太多了，等一会儿再试"
	case e.Message == "":
		e.Message = fmt.Sprintf("Hermes 回了 %d", res.StatusCode)
	}
	if r := []rune(e.Message); len(r) > 300 {
		e.Message = string(r[:300]) + "…"
	}
	return e
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	req, err := c.req(ctx, method, path, body)
	if err != nil {
		return err
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("连不上 Hermes：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return readErr(res)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); err != nil {
		return errors.New("Hermes 的回应看不懂")
	}
	return nil
}

// VerifySession 要在原实例和 profile 里读到同一根会话，不能用同名助手的其他会话代替。
func (c *Client) VerifySession(ctx context.Context, id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return errors.New("无效的 Hermes 会话编号")
	}
	path := "/api/sessions/" + url.PathEscape(id)
	var detail struct {
		Object  string `json:"object"`
		Session struct {
			ID     string `json:"id"`
			Child  bool   `json:"is_internal_child"`
			Parent string `json:"parent_session_id"`
			Root   string `json:"_lineage_root_id"`
		} `json:"session"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &detail); err != nil {
		return err
	}
	s := detail.Session
	if detail.Object != "hermes.session" || s.ID != id || s.Child || s.Parent != "" || s.Root != "" && s.Root != id {
		return errors.New("没有核对到 Hermes 原会话")
	}
	return nil
}

// DeleteSession 按会话根编号删除，压缩产生的分支由 Hermes 一并清理。只认它明确说这个
// 会话已不存在；普通 404 也可能是智能体不存在、转发地址配错或接口不支持。
func (c *Client) DeleteSession(ctx context.Context, id string, verifyFirst bool) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return errors.New("无效的 Hermes 会话编号")
	}
	path := "/api/sessions/" + url.PathEscape(id)
	if verifyFirst {
		if err := c.VerifySession(ctx, id); err != nil {
			return err
		}
	}
	var result struct {
		Object  string `json:"object"`
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}
	err := c.do(ctx, http.MethodDelete, path, nil, &result)
	if err != nil {
		var he *Error
		if errors.As(err, &he) && he.Status == http.StatusNotFound && he.Code == "session_not_found" {
			return nil
		}
		return err
	}
	if result.Object != "hermes.session.deleted" || result.ID != id || !result.Deleted {
		return errors.New("Hermes 没有确认删除会话")
	}
	return nil
}

// Check 确认地址和密钥能用：读一次 /v1/models（OpenAI 兼容的模型列表），没有这个接口就试 /health。
func (c *Client) Check(ctx context.Context) error {
	err := c.do(ctx, http.MethodGet, "/v1/models", nil, nil)
	var he *Error
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		return c.do(ctx, http.MethodGet, "/health", nil, nil)
	}
	return err
}

// Image 是随消息发给模型看的一张图片。
type Image struct {
	Type string // image/png 这类
	Data []byte
}

// Turn 是一轮要发的内容。
type Turn struct {
	Text     string
	Images   []Image
	Session  string // Hermes 那边的会话编号：同一个编号的几轮共用上下文
	Provider string // 为空时用 Hermes 的默认
	Model    string
	Effort   string // 思考强度，为空时用默认
	Guide    string // 只对这一轮有效的说明，不进会话记录
}

// Start 发起一轮回答。key 是幂等键：同一个键重发不会开第二轮。
// 有图片时按 OpenAI 的格式把文字和图片放进一条用户消息里（图片用 data: 地址）。
func (c *Client) Start(ctx context.Context, t Turn, key string) (string, error) {
	body := map[string]any{"session_id": t.Session}
	if len(t.Images) == 0 {
		body["input"] = t.Text
	} else {
		parts := []any{map[string]any{"type": "text", "text": t.Text}}
		for _, im := range t.Images {
			url := "data:" + im.Type + ";base64," + base64.StdEncoding.EncodeToString(im.Data)
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
		}
		body["input"] = []any{map[string]any{"role": "user", "content": parts}}
	}
	if t.Guide != "" {
		body["instructions"] = t.Guide
	}
	if t.Model != "" {
		body["model"] = t.Model
	}
	if t.Provider != "" {
		body["provider"] = t.Provider
	}
	if t.Effort != "" {
		body["model_options"] = map[string]any{"reasoning_effort": t.Effort}
	}
	req, err := c.req(ctx, http.MethodPost, "/v1/runs", body)
	if err != nil {
		return "", err
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("连不上 Hermes：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return "", readErr(res)
	}
	var out struct {
		RunID string `json:"run_id"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out) != nil || out.RunID == "" {
		return "", errors.New("Hermes 的回应看不懂")
	}
	return out.RunID, nil
}

// Event 是事件流里的一条。Raw 是整条原文，Type 是其中的 event 字段。
type Event struct {
	Type string
	Raw  map[string]any
}

// Str 取一个字符串字段。
func (e Event) Str(k string) string {
	s, _ := e.Raw[k].(string)
	return s
}

// Events 读一轮回答的事件流，每条事件调一次 fn，直到流结束或 ctx 结束。
// Hermes 的事件流只能读一次，所以只由 Aleph 的后端读，再转给页面。
func (c *Client) Events(ctx context.Context, runID string, fn func(Event)) error {
	req, err := c.req(ctx, http.MethodGet, "/v1/runs/"+url.PathEscape(runID)+"/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := c.sc.Do(req)
	if err != nil {
		return fmt.Errorf("连不上 Hermes：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return readErr(res)
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var data strings.Builder
	flush := func() {
		if data.Len() == 0 {
			return
		}
		var raw map[string]any
		if json.Unmarshal([]byte(data.String()), &raw) == nil {
			typ, _ := raw["event"].(string)
			fn(Event{Type: typ, Raw: raw})
		}
		data.Reset()
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	flush()
	return sc.Err()
}

// Status 是一轮回答的状态。
type Status struct {
	Status  string `json:"status"`
	Output  string `json:"output"`
	Error   string `json:"error"`
	Pending string `json:"pending_steer"` // 中途补的话里，没来得及告诉它的

	Session string  `json:"session_id"` // 记在哪个会话里；太长压缩过以后，和发起时给的不一样
	Created float64 `json:"created_at"` // 什么时候收下的，按 Hermes 的钟，秒

	Admission  string `json:"admission_id"` // 下面两个是 Release 要原样带回去的
	Generation int64  `json:"execution_generation"`
}

// Get 查一轮回答的状态（事件流断了以后用它收尾）。
func (c *Client) Get(ctx context.Context, runID string) (Status, error) {
	var s Status
	err := c.do(ctx, http.MethodGet, "/v1/runs/"+url.PathEscape(runID), nil, &s)
	return s, err
}

// Unknown 是 Hermes 重启时还没答完的一轮的状态：它不知道做到了哪，也不会接着做。
// Blocked 是同一个会话里再发起的那一轮收到的错误：前面有这样一轮，它不往下走。
const (
	Unknown = "unknown"
	Blocked = "unknown_execution"
)

// Release 告诉 Hermes 不等这一轮了，同一个会话里后面的才能接着走。st 是刚查到的状态，要是 Unknown。
func (c *Client) Release(ctx context.Context, runID string, st Status) error {
	body := map[string]any{"admission_id": st.Admission, "execution_generation": st.Generation}
	return c.do(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/resolve-unknown", body, nil)
}

// Cancel 撤回还排着、没开始的一轮。
func (c *Client) Cancel(ctx context.Context, runID string) error {
	return c.do(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/cancel", nil, nil)
}

// Prompt 说明应答的是哪一次审批或提问，两个值都来自 Hermes 的事件。
type Prompt struct {
	ID         string // 这一次审批的编号
	Generation int64  // 这是第几轮执行；0 表示 Hermes 没给
}

// PromptOf 从 approval.request、clarify.request 事件里取出编号。
func PromptOf(e Event) Prompt {
	p := Prompt{ID: e.Str("prompt_id")}
	if p.ID == "" {
		p.ID = e.Str("request_id")
	}
	if n, ok := e.Raw["execution_generation"].(float64); ok {
		p.Generation = int64(n)
	}
	return p
}

// Approve 应答 Hermes 正在等的审批。choice 用 once（允许这一次）、session（这个会话里同一类都允许）或 deny（拒绝）；
// Hermes 还有个 always（以后都允许），Aleph 不用：那等于替你改了 Hermes 的设置。
// Hermes 的事件里给了编号和轮次时必须原样带回去，少一个、多一个它都不认；没给的就不带。
func (c *Client) Approve(ctx context.Context, runID string, p Prompt, choice string) error {
	body := map[string]any{"choice": choice}
	if p.ID != "" {
		body["request_id"] = p.ID
	}
	if p.Generation != 0 {
		body["execution_generation"] = p.Generation
	}
	return c.do(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/approval", body, nil)
}

// Clarify 回答 Hermes 问你的一个问题（clarify.request 事件）。答案是一段文字，选了哪一项就把那一项原样发回去。
func (c *Client) Clarify(ctx context.Context, runID string, p Prompt, answer string) error {
	body := map[string]any{"request_id": p.ID, "execution_generation": p.Generation, "answer": answer}
	return c.do(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/clarify", body, nil)
}

// ErrNoSteer 表示这个 Hermes 还没有“中途补一句”的接口。
var ErrNoSteer = errors.New("这个版本的 Hermes 不支持中途补一句")

// Steer 在它回答到一半时补一句话，它做完手上这一步就会看到。收下了不等于一定来得及看：
// 没来得及的，会在这一轮的结束事件和状态里用 pending_steer 还回来，好几句用换行连在一起。
// 它在等你同意、正在停下，或者已经答完时不收（409）；答完有一阵了是 404，带着 run_not_found。
func (c *Client) Steer(ctx context.Context, runID, text string) error {
	err := c.do(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/steer", map[string]any{"input": text}, nil)
	var he *Error
	if errors.As(err, &he) && (he.Status == http.StatusMethodNotAllowed || he.Status == http.StatusNotFound && he.Code == "") {
		return ErrNoSteer // 旧版本没有这个地址，回的 404 不带代码
	}
	return err
}

// Stop 让一轮回答停下。
func (c *Client) Stop(ctx context.Context, runID string) error {
	return c.do(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/stop", nil, nil)
}

// Provider 是 Hermes 能用的一家模型服务和它的模型。
type Provider struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Models []string `json:"models"`
	// Current 是 Hermes 现在默认用的那家；Own 是用户在 Hermes 里自己配的：填了密钥的服务、自己加的接口、本机跑的模型。
	Current bool `json:"current,omitempty"`
	Own     bool `json:"-"`
	Hidden  bool `json:"hidden,omitempty"` // 选模型时不列
}

// Mark 标出选模型时不列的服务，返回新的一份。Hermes 会把机器上碰巧找到登录信息的服务也报上来，
// 所以没设过（set 里没有）的只列正在用的和用户自己配的。
// 正在用的总是列；认不出哪家正在用时，没设过的全列。
func Mark(list []Provider, set map[string]bool) []Provider {
	out := slices.Clone(list)
	known := slices.ContainsFunc(out, func(p Provider) bool { return p.Current })
	for i := range out {
		p := &out[i]
		show, ok := set[p.ID]
		if !ok {
			show = p.Own || !known
		}
		p.Hidden = !p.Current && !show
	}
	return out
}

// Models 读 Hermes 能用的模型（GET /api/model/options）。这个接口的格式没有正式说明，所以宽松地读：
// 认得出的服务和模型就列出来，认不出就返回空，页面只显示“默认模型”。
// 没登录的服务（authenticated 为 false）和这个账号用不了的模型（unavailable_models）不列；正在用的那家排最前。
func (c *Client) Models(ctx context.Context) ([]Provider, error) {
	var raw any
	if err := c.do(ctx, http.MethodGet, "/api/model/options", nil, &raw); err != nil {
		return nil, err
	}
	return parseProviders(raw), nil
}

func strOf(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func parseProviders(raw any) []Provider {
	var list []any
	current := ""
	switch v := raw.(type) {
	case []any:
		list = v
	case map[string]any:
		current = strOf(v, "provider")
		for _, k := range []string{"providers", "options", "data"} {
			if l, ok := v[k].([]any); ok {
				list = l
				break
			}
		}
	}
	out := []Provider{}
	first := -1
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if on, ok := m["authenticated"].(bool); ok && !on {
			continue
		}
		locked := map[string]bool{}
		if l, ok := m["unavailable_models"].([]any); ok {
			for _, y := range l {
				if id, ok := y.(string); ok {
					locked[strings.TrimSpace(id)] = true
				}
			}
		}
		p := Provider{ID: strOf(m, "slug", "id", "provider", "name")}
		p.Name = strOf(m, "label", "name", "display_name", "title")
		if p.Name == "" {
			p.Name = p.ID
		}
		models, _ := m["models"].([]any)
		for _, y := range models {
			id := ""
			switch v := y.(type) {
			case string:
				id = strings.TrimSpace(v)
			case map[string]any:
				id = strOf(v, "id", "model", "name", "slug")
			}
			if id != "" && !locked[id] && len(id) <= 200 && len(p.Models) < 100 {
				p.Models = append(p.Models, id)
			}
		}
		if p.ID != "" && len(p.ID) <= 100 && len(p.Models) > 0 && len(out) < 50 {
			own, _ := m["is_user_defined"].(bool)
			// source 说这一家是怎么找到的：built-in 是填了密钥的服务；账号登录和别的工具留下的登录是 hermes 或 canonical，
			// 分不出是不是用户自己登录的，不算。
			src := strOf(m, "source")
			p.Own = own || src == "built-in" || src == "local-runtime"
			on, _ := m["is_current"].(bool)
			p.Current = on || (current != "" && strings.EqualFold(p.ID, current))
			out = append(out, p)
			if p.Current && first < 0 {
				first = len(out) - 1
			}
		}
	}
	if first > 0 {
		p := out[first]
		copy(out[1:first+1], out[:first])
		out[0] = p
	}
	return out
}
