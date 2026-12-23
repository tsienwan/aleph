package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// Hostower 的对接：主机状态、派任务和连接设置在这里，会话在 hostchats.go。
// Aleph 在 Hostower 眼里是一个 AI 助手（用 MCP 令牌），不是人：
// 它能看主机、提交命令、查自己提交的请求、取消还没批准的请求，但不能批准任何请求。
// L1、L2 要到 Hostower 的网页上批准（L3 要所有者当场验证），所以这里只给出“去 Hostower 批准”的链接，
// 回到 Aleph 时再查一次结果。主机状态走只读的指标令牌，不经过 MCP，所以可以定时刷新。

const (
	hostsTTL     = 10 * time.Second
	maxCommand   = 8 << 10
	maxIntent    = 500
	maxTaskHosts = 20
	maxWait      = 20 // 查结果时最多等多少秒
)

type ho struct {
	o       Options
	reading sync.Mutex // 同一时间只去 Hostower 读一次；拿着它的时候才联网，mu 只护着下面几项，不会等网络
	mu      sync.Mutex
	at      time.Time
	gen     int // 换一次连接设置加一：换之前发出去的请求，回来的结果不要
	// 最近一次读到的主机状态，hostsTTL 内直接复用，免得每个打开的页面都去抓一次。
	hosts []hostower.Host
	files linkFiles // 会话里刚取来的文件，见 hostchats.go
	team  team      // 直接连着的 Hermes 里有哪些智能体，见 hostbots.go
}

func newHO(o Options) *ho { return &ho{o: o} }

func (h *ho) client() (*hostower.Client, store.Hostower) {
	c := h.o.Store.Hostower()
	return hostower.New(c.URL, c.MetricsToken, c.MCPToken, c.ChatToken), c
}

func (h *ho) reset() {
	h.mu.Lock()
	h.hosts, h.at = nil, time.Time{}
	h.gen++
	h.mu.Unlock()
	h.files.clear()
	h.team.set("", nil)
}

func (h *ho) demo() bool {
	return h.o.Demo && h.o.Store.Hostower().URL == "" && !h.o.Store.HostsDisabled()
}

// hoFail 把 Hostower 的错误变成接口错误。消息是 Hostower 给的原话或我们自己写的说明，按纯文本显示。
func hoFail(w http.ResponseWriter, err error) {
	var he *hostower.Error
	switch {
	case errors.Is(err, hostower.ErrNoToken):
		writeErr(w, http.StatusConflict, "hostower_no_token", "还没有填这个功能需要的 Hostower 令牌。")
	case errors.Is(err, hostower.ErrNoLink):
		writeErr(w, http.StatusBadGateway, "hostower_no_link", hostower.ErrNoLink.Message+"。")
	case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden):
		writeErr(w, http.StatusBadGateway, "hostower_unauthorized", "Hostower："+he.Message)
	case errors.As(err, &he):
		writeErr(w, http.StatusBadGateway, "hostower_error", "Hostower："+he.Message)
	default:
		writeErr(w, http.StatusBadGateway, "hostower_unreachable", err.Error())
	}
}

// ---------- 设置 ----------

func hostowerView(c store.Hostower) map[string]any {
	return map[string]any{"hostower": map[string]any{
		"connected": c.URL != "",
		"url":       c.URL,
		"metrics":   c.MetricsToken != "",
		"mcp":       c.MCPToken != "",
		"chats":     c.ChatToken != "",
	}}
}

func (h *ho) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, hostowerView(h.o.Store.Hostower()))
}

// locked 在部署时禁用了主机（-no-hosts）时拒绝，返回 true。
func (h *ho) locked(w http.ResponseWriter) bool {
	if !h.o.Store.HostsDisabled() {
		return false
	}
	writeErr(w, http.StatusForbidden, "hosts_disabled", "这个 Aleph 在部署时禁用了主机，不能连接 Hostower。")
	return true
}

// connect 保存地址和令牌。三个令牌至少填一个；保存前分别试一次，不对就不保存。
// 留空表示沿用已保存的那个，但地址变了就必须重填，免得改个地址就把令牌发到别处去。
func (h *ho) connect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL          string `json:"url"`
		MetricsToken string `json:"metrics_token"`
		MCPToken     string `json:"mcp_token"`
		ChatToken    string `json:"chat_token"`
		Clear        string `json:"clear"` // "metrics"、"mcp" 或 "chat"：去掉其中一个令牌
	}
	if h.locked(w) || !readJSON(w, r, &in) {
		return
	}
	base, err := lumibox.CleanURL(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_url", strings.Replace(err.Error(), "files.example.com", "hostower.example.com", 1))
		return
	}
	cur := h.o.Store.Hostower()
	next := store.Hostower{URL: base, MetricsToken: strings.TrimSpace(in.MetricsToken), MCPToken: strings.TrimSpace(in.MCPToken), ChatToken: strings.TrimSpace(in.ChatToken)}
	if cur.URL == base {
		if next.MetricsToken == "" && in.Clear != "metrics" {
			next.MetricsToken = cur.MetricsToken
		}
		if next.MCPToken == "" && in.Clear != "mcp" {
			next.MCPToken = cur.MCPToken
		}
		if next.ChatToken == "" && in.Clear != "chat" {
			next.ChatToken = cur.ChatToken
		}
	}
	if next.MetricsToken == "" && next.MCPToken == "" && next.ChatToken == "" {
		writeErr(w, http.StatusBadRequest, "hostower_token_required", "至少填一个令牌：指标令牌看主机状态，MCP 令牌派任务，会话令牌接会话。")
		return
	}
	if max(len(next.MetricsToken), len(next.MCPToken), len(next.ChatToken)) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_token", "令牌太长了。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	c := hostower.New(base, next.MetricsToken, next.MCPToken, next.ChatToken)
	if next.MetricsToken != "" && next.MetricsToken != cur.MetricsToken {
		if _, err := c.Metrics(ctx); err != nil {
			hoFail(w, err)
			return
		}
	}
	if next.MCPToken != "" && next.MCPToken != cur.MCPToken {
		// list_requests 是只读的，用它确认令牌能用（Hostower 会把这次调用记进审计）。
		if _, err := c.Call(ctx, "list_requests", map[string]any{"limit": 1}); err != nil {
			hoFail(w, err)
			return
		}
	}
	if next.ChatToken != "" && next.ChatToken != cur.ChatToken {
		if _, _, err := c.Chats(ctx); err != nil {
			hoFail(w, err)
			return
		}
	}
	if err := h.o.Store.Update(func(s *store.State) { s.Hostower, s.Hosts = next, true }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	h.reset()
	writeJSON(w, http.StatusOK, hostowerView(next))
}

// show 设显不显示主机。收起来时连接还留着，只是不再去读状态、不告警、不提醒审批；再打开就和原来一样。
func (h *ho) show(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if h.locked(w) || !readJSON(w, r, &in) {
		return
	}
	if err := h.o.Store.Update(func(s *store.State) { s.Hosts = in.On }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"on": in.On})
}

func (h *ho) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := h.o.Store.SetHostower(store.Hostower{}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	h.reset()
	writeJSON(w, http.StatusOK, hostowerView(store.Hostower{}))
}

// ---------- 主机状态 ----------

func (h *ho) list(w http.ResponseWriter, r *http.Request) {
	if h.demo() {
		writeJSON(w, http.StatusOK, map[string]any{"hosts": demoHosts(), "at": time.Now().Unix(), "can_dispatch": true, "demo": true})
		return
	}
	_, conf := h.client()
	if conf.URL == "" {
		writeErr(w, http.StatusConflict, "hostower_not_connected", "还没有连接 Hostower。")
		return
	}
	out := map[string]any{"can_dispatch": conf.MCPToken != "", "url": conf.URL}
	if conf.MetricsToken == "" {
		out["hosts"], out["at"] = []hostower.Host{}, 0
		out["no_metrics"] = true
		writeJSON(w, http.StatusOK, out)
		return
	}
	hosts, at, err := h.metrics(r.Context())
	if err != nil {
		hoFail(w, err)
		return
	}
	out["hosts"], out["at"] = hosts, at.Unix()
	writeJSON(w, http.StatusOK, out)
}

// metrics 读各台主机的状态，hostsTTL 内直接用上一次的。
func (h *ho) metrics(ctx context.Context) ([]hostower.Host, time.Time, error) {
	h.reading.Lock()
	defer h.reading.Unlock()
	h.mu.Lock()
	hosts, at, gen := h.hosts, h.at, h.gen
	h.mu.Unlock()
	if hosts != nil && time.Since(at) <= hostsTTL {
		return hosts, at, nil
	}
	c, _ := h.client()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	hosts, err := c.Metrics(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	at = time.Now()
	h.mu.Lock()
	if gen == h.gen {
		h.hosts, h.at = hosts, at
	}
	h.mu.Unlock()
	return hosts, at, nil
}

// ---------- 派任务 ----------

// Target 是一个请求在一台主机上的情况。
type Target struct {
	Host      string   `json:"host"`
	Command   string   `json:"command"`
	Level     string   `json:"level"`
	State     string   `json:"state"`
	Reasons   []string `json:"reasons,omitempty"`
	ExitCode  *int     `json:"exitCode,omitempty"`
	Error     string   `json:"error,omitempty"`
	Output    string   `json:"output,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

// HostTask 是 Aleph 提交到 Hostower 的一个请求。字段名跟 Hostower 回的一样，只留认识的。
type HostTask struct {
	ID         string   `json:"id"`
	State      string   `json:"state"`
	Level      string   `json:"level"`
	Intent     string   `json:"intent"`
	CreatedAt  string   `json:"createdAt"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
	ApprovedBy string   `json:"approvedBy,omitempty"`
	DeniedBy   string   `json:"deniedBy,omitempty"`
	DenyReason string   `json:"denyReason,omitempty"`
	Targets    []Target `json:"targets"`
	ApproveURL string   `json:"approve_url,omitempty"`
}

// approveURL 是在 Hostower 网页上看这个请求的地址。用我们自己保存的地址拼，不用回应里带的，
// 这样链接只会指向用户填写的那个 Hostower。
func approveURL(base, id string) string {
	if base == "" || id == "" || strings.ContainsAny(id, "/?#\\") {
		return ""
	}
	return base + "/requests/" + url.PathEscape(id)
}

func (h *ho) call(w http.ResponseWriter, r *http.Request, tool string, args any, out any) bool {
	c, conf := h.client()
	if conf.URL == "" {
		writeErr(w, http.StatusConflict, "hostower_not_connected", "还没有连接 Hostower。")
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), (maxWait+15)*time.Second)
	defer cancel()
	raw, err := c.Call(ctx, tool, args)
	if err != nil {
		hoFail(w, err)
		return false
	}
	if err := json.Unmarshal(raw, out); err != nil {
		writeErr(w, http.StatusBadGateway, "hostower_error", "Hostower 的回应看不懂。")
		return false
	}
	return true
}

func (h *ho) finish(t *HostTask) {
	if t.Targets == nil {
		t.Targets = []Target{}
	}
	t.ApproveURL = approveURL(h.o.Store.Hostower().URL, t.ID)
}

type taskInput struct {
	Hosts   []string `json:"hosts"`
	Command string   `json:"command"`
	Intent  string   `json:"intent"`
}

func (in *taskInput) check(w http.ResponseWriter, needIntent bool) bool {
	in.Command, in.Intent = strings.TrimSpace(in.Command), strings.TrimSpace(in.Intent)
	switch {
	case len(in.Hosts) == 0:
		writeErr(w, http.StatusBadRequest, "bad_hosts", "请选择目标主机。")
	case len(in.Hosts) > maxTaskHosts:
		writeErr(w, http.StatusBadRequest, "bad_hosts", "一次选的主机太多了。")
	case in.Command == "" || len(in.Command) > maxCommand:
		writeErr(w, http.StatusBadRequest, "bad_command", "命令不能为空，也不能太长。")
	case needIntent && (in.Intent == "" || len([]rune(in.Intent)) > maxIntent):
		writeErr(w, http.StatusBadRequest, "bad_intent", "写一句为什么要执行（批准的人会看到），不超过 500 字。")
	default:
		return true
	}
	return false
}

// classify 预估等级：不提交、不碰主机。
func (h *ho) classify(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if !readJSON(w, r, &in) || !in.check(w, false) {
		return
	}
	if h.demo() {
		writeJSON(w, http.StatusOK, demoClassify(in.Hosts, in.Command))
		return
	}
	var out struct {
		Level   string   `json:"level"`
		Meaning string   `json:"meaning"`
		Targets []Target `json:"targets"`
	}
	if h.call(w, r, "classify_command", map[string]any{"hosts": in.Hosts, "command": in.Command}, &out) {
		writeJSON(w, http.StatusOK, out)
	}
}

func (h *ho) submit(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if !readJSON(w, r, &in) || !in.check(w, true) {
		return
	}
	if h.demo() {
		writeErr(w, http.StatusConflict, "hostower_not_connected", "演示模式不会真的派任务：先在设置里连接 Hostower。")
		return
	}
	var t HostTask
	if h.call(w, r, "submit_command", map[string]any{"hosts": in.Hosts, "command": in.Command, "intent": in.Intent}, &t) {
		h.finish(&t)
		writeJSON(w, http.StatusOK, map[string]any{"task": t})
	}
}

// tasks 列出用这个令牌提交过的请求。每次调用 Hostower 都会写一条审计，所以前端只在打开页面和人点刷新时调用。
func (h *ho) tasks(w http.ResponseWriter, r *http.Request) {
	if h.demo() {
		writeJSON(w, http.StatusOK, map[string]any{"tasks": demoTasks()})
		return
	}
	var out struct {
		Requests []HostTask `json:"requests"`
	}
	if h.call(w, r, "list_requests", map[string]any{"limit": 20}, &out) {
		for i := range out.Requests {
			h.finish(&out.Requests[i])
		}
		if out.Requests == nil {
			out.Requests = []HostTask{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"tasks": out.Requests})
	}
}

func taskID(r *http.Request) string {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 || strings.ContainsAny(id, "/?#\\ ") {
		return ""
	}
	return id
}

func (h *ho) task(w http.ResponseWriter, r *http.Request) {
	id := taskID(r)
	if id == "" {
		writeErr(w, http.StatusBadRequest, "bad_id", "请求编号不对。")
		return
	}
	if h.demo() {
		for _, t := range demoTasks() {
			if t.ID == id {
				writeJSON(w, http.StatusOK, map[string]any{"task": t})
				return
			}
		}
		writeErr(w, http.StatusNotFound, "task_not_found", "没有这个请求。")
		return
	}
	wait := 0
	if r.URL.Query().Get("wait") == "1" {
		wait = maxWait
	}
	var t HostTask
	if h.call(w, r, "get_request", map[string]any{"id": id, "wait_seconds": wait}, &t) {
		h.finish(&t)
		writeJSON(w, http.StatusOK, map[string]any{"task": t})
	}
}

func (h *ho) cancel(w http.ResponseWriter, r *http.Request) {
	id := taskID(r)
	if id == "" {
		writeErr(w, http.StatusBadRequest, "bad_id", "请求编号不对。")
		return
	}
	var t HostTask
	if h.call(w, r, "cancel_request", map[string]any{"id": id}, &t) {
		h.finish(&t)
		writeJSON(w, http.StatusOK, map[string]any{"task": t})
	}
}
