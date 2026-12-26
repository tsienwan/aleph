package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// Hostower 的对接：主机状态和连接设置在这里，会话在 hostchats.go。
// 要在主机上做事，就在会话里跟助手说：Hostower 按 AI 发起处理，照常判级、审批，Aleph 不能批准任何请求，
// 只给出去 Hostower 批准的链接。主机状态走只读的指标令牌，不写审计，所以可以定时刷新。

// hostsTTL 比页面刷新的间隔（5 秒，和 Hostower 采样的节奏一样）短一点，每次刷新都能拿到新的；
// 不管开着几个页面，一分钟最多去读 15 次，在 Hostower 的限速（一分钟 30 次）以内。
const hostsTTL = 4 * time.Second

type ho struct {
	cards   *agentRes
	o       Options
	reading sync.Mutex // 同一时间只去 Hostower 读一次；拿着它的时候才联网，mu 只护着下面几项，不会等网络
	mu      sync.Mutex
	at      time.Time
	gen     int // 换一次连接设置加一：换之前发出去的请求，回来的结果不要
	// 最近一次读到的主机状态，hostsTTL 内直接复用，免得每个打开的页面都去抓一次。
	hosts []hostower.Host
	files linkFiles // 会话里刚取来的文件，见 hostchats.go
	team  team      // 直接连着的 Hermes 里有哪些智能体，见 hostbots.go

	// 经 Hostower 的会话里排着的消息，见 hostqueue.go。
	queue *store.HostQueue
	lines map[string]*hostLine
	heard []heardID
	back  lately[store.HostQueued] // 刚撤回的几条
}

func newHO(o Options) *ho {
	h := &ho{o: o, lines: map[string]*hostLine{}}
	if o.Chats != nil {
		q, err := store.OpenHostQueue(o.Chats.Dir())
		if err != nil {
			log.Printf("打开排队的消息：%v", err) // 排不了队，上一条没答完时就和以前一样说一声
		} else {
			h.queue = q
		}
	}
	return h
}

func (h *ho) client() (*hostower.Client, store.Hostower) {
	c := h.o.Store.Hostower()
	return hostower.New(c.URL, c.MetricsToken, c.ChatToken), c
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

// hoFail 把 Hostower 的错误变成接口错误。
func hoFail(w http.ResponseWriter, err error) {
	status, why := hoWhy(err)
	writeErr(w, status, why.code, why.text)
}

// hoWhy 说明 Hostower 的错误。消息是 Hostower 给的原话或我们自己写的说明，按纯文本显示。
func hoWhy(err error) (int, refusal) {
	var he *hostower.Error
	switch {
	case errors.Is(err, hostower.ErrNoToken):
		return http.StatusConflict, refusal{"hostower_no_token", "还没有填这个功能需要的 Hostower 令牌。"}
	case errors.Is(err, hostower.ErrNoLink):
		return http.StatusBadGateway, refusal{"hostower_no_link", hostower.ErrNoLink.Message + "。"}
	case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden):
		return http.StatusBadGateway, refusal{"hostower_unauthorized", "Hostower：" + he.Message}
	case errors.As(err, &he):
		return http.StatusBadGateway, refusal{"hostower_error", "Hostower：" + he.Message}
	default:
		return http.StatusBadGateway, refusal{"hostower_unreachable", err.Error()}
	}
}

// ---------- 设置 ----------

func hostowerView(c store.Hostower) map[string]any {
	return map[string]any{"hostower": map[string]any{
		"connected": c.URL != "",
		"url":       c.URL,
		"metrics":   c.MetricsToken != "",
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

// connect 保存地址和令牌。两个令牌至少填一个；保存前分别试一次，不对就不保存。
// 留空表示沿用已保存的那个，但地址变了就必须重填，免得改个地址就把令牌发到别处去。
func (h *ho) connect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL          string `json:"url"`
		MetricsToken string `json:"metrics_token"`
		ChatToken    string `json:"chat_token"`
		Clear        string `json:"clear"` // "metrics" 或 "chat"：去掉其中一个令牌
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
	next := store.Hostower{URL: base, MetricsToken: strings.TrimSpace(in.MetricsToken), ChatToken: strings.TrimSpace(in.ChatToken)}
	if cur.URL == base {
		if next.MetricsToken == "" && in.Clear != "metrics" {
			next.MetricsToken = cur.MetricsToken
		}
		if next.ChatToken == "" && in.Clear != "chat" {
			next.ChatToken = cur.ChatToken
		}
	}
	if next.MetricsToken == "" && next.ChatToken == "" {
		writeErr(w, http.StatusBadRequest, "hostower_token_required", "至少填一个令牌：指标令牌看主机状态，会话令牌接会话。")
		return
	}
	if max(len(next.MetricsToken), len(next.ChatToken)) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_token", "令牌太长了。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	c := hostower.New(base, next.MetricsToken, next.ChatToken)
	if next.MetricsToken != "" && next.MetricsToken != cur.MetricsToken {
		if _, err := c.Metrics(ctx); err != nil {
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
		writeJSON(w, http.StatusOK, map[string]any{"hosts": demoHosts(), "at": time.Now().Unix(), "demo": true})
		return
	}
	_, conf := h.client()
	if conf.URL == "" {
		writeErr(w, http.StatusConflict, "hostower_not_connected", "还没有连接 Hostower。")
		return
	}
	out := map[string]any{"url": conf.URL}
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

// approveURL 是在 Hostower 网页上看这个请求的地址。用我们自己保存的地址拼，不用回应里带的，
// 这样链接只会指向用户填写的那个 Hostower。
func approveURL(base, id string) string {
	if base == "" || id == "" || strings.ContainsAny(id, "/?#\\") {
		return ""
	}
	return base + "/requests/" + url.PathEscape(id)
}
