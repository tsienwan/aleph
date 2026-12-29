package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/codex"
	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/openclaw"
	"github.com/tsienwan/aleph/internal/store"
)

// 和 Agent 聊天。接 Hermes 和 OpenClaw 两种；会话、消息、工具进度、审批这几样按“任何 Agent 都有”来设计，
// 接别的 Agent 时只换掉和它说话的那一层（OpenClaw 不报工具进度，也没有审批）。
//
// 一轮回答的事件流只能读一次，所以由 Aleph 的后端读：边读边记下文字、工具进度和审批，
// 页面用自己的事件流（/chats/runs/{id}/stream）订阅这份状态。手机切到后台再回来，重新订阅就能接上；
// 回答结束后整轮记进聊天记录。它还在回答时发来的消息排队，见 queue.go。

const (
	maxRuns        = 4                // Aleph 同时让 Agent 跑的回答数
	runTimeout     = 30 * time.Minute // 一轮回答最长多久
	reachTimeout   = time.Minute      // 回答到一半连不上 Hermes 了，最多等它多久；它重启一次要半分钟上下
	runKeep        = 10 * time.Minute // 回答结束后状态在内存里留多久（给晚到的订阅者）
	maxInput       = 16 << 10         // 一条消息最多多少字节
	maxToolText    = 500              // 工具的预览和结果最多留多少字
	maxApprovalCmd = 64 << 10         // 要你同意的内容最多显示多少字；再长就只能拒绝
	maxQuestion    = 2000             // 它问你的话最多显示多少字
	maxAnswer      = 4 << 10          // 回答 Agent 的问题最多写多少字节
	maxChoice      = 1000             // 一个选项最长多少字节
	maxChoices     = 20
	maxThink       = 20000       // 思考过程最多留多少字
	maxInlineImg   = 6 << 20     // 一条消息里直接发给模型的图片一共多大；再多的改成发链接
	modelsTTL      = time.Minute // 模型列表缓存多久；Hermes 刚启动时会先把没核对完的模型标成用不了，别记太久
)

// efforts 是能选的思考强度，按 Hermes 认的写法。空的表示用默认。
var efforts = []string{"none", "low", "medium", "high", "xhigh", "max"}

// Approval 是 Agent 正在等的审批：它想做一件危险的事，问你行不行。内容来自 Agent，按纯文本显示。
type Approval struct {
	ID          string `json:"id,omitempty"` // Hermes 给这一次审批的编号；页面应答时带回来，免得批到别的事上
	Command     string `json:"command,omitempty"`
	Description string `json:"description,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Session     bool   `json:"session,omitempty"` // Hermes 让不让选“这次对话里这类都允许”
	Hidden      int    `json:"hidden,omitempty"`  // 太长、没给你看的有多少字

	prompt hermes.Prompt
}

// show 返回给你看的部分，放不下的记进 Hidden。同意的是整条，所以不能只剪短、不说后面还有。
func (a *Approval) show(s string) string {
	r := []rune(s)
	if len(r) <= maxApprovalCmd {
		return s
	}
	a.Hidden += len(r) - maxApprovalCmd
	return string(r[:maxApprovalCmd]) + "…"
}

// Question 是 Agent 做到一半问你的一个问题。Choices 是它给的选项，可能没有；也可以不选，自己写。
type Question struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Choices []string `json:"choices"`
	Multi   bool     `json:"multi,omitempty"` // 可以选好几项

	prompt hermes.Prompt
}

// RunView 是一轮回答当前的样子，页面拿它整个重画。
type RunView struct {
	ID       string          `json:"id"`
	Chat     string          `json:"chat"`
	State    string          `json:"state"` // running、completed、failed、cancelled
	Text     string          `json:"text"`
	Think    string          `json:"think,omitempty"`
	Tools    []store.ToolUse `json:"tools"`
	Approval *Approval       `json:"approval,omitempty"`
	Question *Question       `json:"question,omitempty"`
	Error    string          `json:"error,omitempty"`
	Stopping bool            `json:"stopping,omitempty"`
	Elapsed  int64           `json:"elapsed,omitempty"` // 到发出这一条时用了多少毫秒，页面从收到那一刻接着数，不用管两边的钟准不准
	Thought  int64           `json:"thought,omitempty"` // 其中想了多少毫秒，结束时才有

	made    []store.Made // 这一轮交给你的文件，结束时才定
	final   string       // Hermes 给的定稿，只有最后那一段；结束时才有
	pending string       // “现在就说”的话里没来得及告诉它的，结束时 Hermes 还回来

	queue []Approval // 排在 Approval 后面的：Agent 同时做几件事时会一起来问，一件一件给你看
	asks  []Question // 排在 Question 后面的
}

// ask 记下一次审批；前面还有没应答的就排队。
func (v *RunView) ask(a Approval) {
	if v.Approval == nil {
		v.Approval = &a
		return
	}
	if a.ID != "" && (v.Approval.ID == a.ID || slices.ContainsFunc(v.queue, func(x Approval) bool { return x.ID == a.ID })) {
		return
	}
	v.queue = append(slices.Clone(v.queue), a)
}

// wonder 记下一个问题；前面还有没回答的就排队。
func (v *RunView) wonder(q Question) {
	if v.Question == nil {
		v.Question = &q
		return
	}
	if v.Question.ID == q.ID || slices.ContainsFunc(v.asks, func(x Question) bool { return x.ID == q.ID }) {
		return
	}
	v.asks = append(slices.Clone(v.asks), q)
}

// answered 去掉已经有答案的问题，换下一个上来。
func (v *RunView) answered(id string) {
	v.asks = slices.DeleteFunc(slices.Clone(v.asks), func(x Question) bool { return x.ID == id })
	if v.Question != nil && v.Question.ID == id {
		v.Question = nil
		if len(v.asks) > 0 {
			next := v.asks[0]
			v.Question, v.asks = &next, v.asks[1:]
		}
	}
}

// settle 去掉已经有结果的审批，换下一件上来；没有编号时全部去掉（这一轮结束时问题也一起去掉）。
func (v *RunView) settle(id string) {
	if id == "" {
		v.Approval, v.queue = nil, nil
		if v.State != "running" {
			v.Question, v.asks = nil, nil
		}
		return
	}
	v.queue = slices.DeleteFunc(slices.Clone(v.queue), func(x Approval) bool { return x.ID == id })
	if v.Approval != nil && v.Approval.ID == id {
		v.Approval = nil
		if len(v.queue) > 0 {
			next := v.queue[0]
			v.Approval, v.queue = &next, v.queue[1:]
		}
	}
}

type run struct {
	mu      sync.Mutex
	view    RunView
	changed chan struct{} // 每次变化就关掉换一个新的，订阅者靠它醒来
	clock   clock
	remote  string          // Hermes 那边的编号；刚开始、它还没回应时是空的
	bot     *store.Bot      // 这一轮是 Hermes 里的哪个智能体在答；为空就是 Hermes 自己
	ctx     context.Context // OpenClaw、Codex 的这一轮用的，停下就是取消它
	cancel  func()
	started time.Time
	adrift  bool // 不知道 Hermes 那边怎么结束的

	productionTarget string // 制作会话的所有轮次都要核实原助手
	making           bool   // 仅首轮使用制作说明，不影响后来用户主动聊天或确认发布

	tell    sync.Mutex     // “现在就说”正在问 Hermes 时拿着，这一轮要等它问完才收尾
	settled chan struct{}  // 记进会话、下一条也接上以后关掉
	batches int            // 做完过几批工具
	spoke   bool           // 这一轮里试过“现在就说”
	toldAt  map[string]int // “现在就说”的几条各是在做完几批工具以后说的，见 toldNow
}

// where 是这一轮在 Hermes 那边的编号。
func (r *run) where() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.remote
}

// finish 记下 Hermes 给的定稿。定稿只有最后那一段：中途没说过话时直接换上；说过的话，前面可能还有一段答完了的，
// 先照原样留着，记进会话时再分开（见 unfold）。调用方在 update 里。
func (r *run) finish(v *RunView, out string) {
	if v.final = out; out != "" && !r.spoke {
		v.Text = out
	}
}

// fail 让这一轮按没做成结束；是你让它停的就算停下了。
func (r *run) fail(why string) {
	r.update(func(v *RunView) {
		if v.State, v.Error = "failed", why; v.Stopping {
			v.State, v.Error = "cancelled", ""
		}
	})
}

func (r *run) snapshot() (RunView, chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.view
	v.Tools = append([]store.ToolUse{}, v.Tools...)
	if v.Approval != nil {
		a := *v.Approval
		v.Approval = &a
	}
	if v.Question != nil {
		q := *v.Question
		v.Question = &q
	}
	return v, r.changed
}

func (r *run) update(fn func(*RunView)) {
	r.mu.Lock()
	was := paceOf(&r.view)
	fn(&r.view)
	is := paceOf(&r.view)
	r.clock.tick(was, is, time.Now())
	if was.using && !is.using && !is.over {
		r.batches++
	}
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
}

// timed 给要送出去的样子写上用时。
func (r *run) timed(v *RunView) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v.Elapsed = r.clock.elapsed(time.Now()).Milliseconds()
	if v.State != "running" {
		v.Thought = r.clock.thought.Milliseconds()
	}
}

func (r *run) done() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.view.State != "running"
}

type chat struct {
	drive        *lb // 用户选中的创作素材沿用文件页的会话和网盘权限
	cards        *agentRes
	leadNote     func(*store.Bot) string
	o            Options
	att          *attachments
	publications map[string]*publication // 由 draftMu 保护，键为稿件编号
	browserMu    sync.Mutex              // 只串行登录、断开和投稿占位，不在持有 draftMu 时等待浏览器
	draftMu      sync.Mutex              // 保存、编辑和确认作品要串行，读完请求再锁；先于 mu
	mu           sync.Mutex
	runs         map[string]*run   // 按 Aleph 的回答编号
	busy         map[string]string // 正在回答的会话和它的回答编号
	held         map[string]string // 队伍停着的会话和原因，见 queue.go
	deleting     map[string]bool   // 等 Hermes 确认删除时，只占住当前话题

	telling map[string]bool      // 正在问 Hermes 收不收的那几条
	back    lately[store.Queued] // 刚撤回的几条，按“会话/编号”

	fetching map[madeKey]bool // 正在从 Hermes 取的文件
	grab     sync.Mutex       // 取文件一批一批来，免得几批大文件一起占内存

	models map[string]modelCache // 模型列表的缓存，按地址和智能体分开

	pages linkFiles // 回答里的网页代码，正在预览的，见 page.go

	onDone func(ch store.Chat, v RunView, took time.Duration) // 一轮回答结束后（推送通知用）

	// team 是要告诉 Hermes 的队友名单和主 Agent 该怎么派任务，见 hostbots.go；测试里可以没有
	team func(me *store.Bot, chat string) string
}

type modelCache struct {
	list []hermes.Provider
	at   time.Time
}

func newChat(o Options) *chat {
	c := &chat{o: o, models: map[string]modelCache{}, runs: map[string]*run{}, busy: map[string]string{}, held: map[string]string{}, telling: map[string]bool{}, fetching: map[madeKey]bool{}, deleting: map[string]bool{}}
	if o.Chats != nil {
		c.foldTold()
		c.att = newAttachments(o.Chats.Dir())
		used := o.Chats.Files()
		go func() {
			undoFiles(o.Store, used)
			c.att.sweep(used)
		}()
		if o.Drafts == nil {
			d, err := store.OpenDrafts(o.Chats.Dir())
			if err != nil {
				log.Printf("打开草稿：%v", err) // 草稿功能用不了，别的照常
			}
			c.o.Drafts = d
		}
	}
	return c
}

func randomID(prefix string) string {
	b := make([]byte, 12)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (c *chat) client() (*hermes.Client, bool) { return c.clientOf(nil) }

// clientOf 是和 Hermes 里的这个智能体说话用的；b 为空就是 Hermes 自己。
func (c *chat) clientOf(b *store.Bot) (*hermes.Client, bool) {
	h := c.o.Store.Hermes()
	return hermes.NewBot(h.URL, h.Key, b.ID()), h.URL != ""
}

// botFail 和 chatFail 一样，只是智能体没建好、已经删掉这两种另外说清楚该怎么办。
func botFail(w http.ResponseWriter, b *store.Bot, err error) {
	var he *hermes.Error
	switch {
	case b == nil || !errors.As(err, &he):
	case he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden:
		writeErr(w, http.StatusBadGateway, "bot_unauthorized", "Hermes 还不让直接和这个智能体说话。到 Hostower 里打开它的设定，再存一次。")
		return
	case he.Status == http.StatusNotFound && he.Code == "profile_unknown":
		writeErr(w, http.StatusBadGateway, "bot_gone", "Hermes 里已经没有这个智能体了。")
		return
	}
	chatFail(w, err)
}

func (c *chat) claw() (*openclaw.Client, bool) {
	h := c.o.Store.OpenClaw()
	return openclaw.New(h.URL, h.Key), h.URL != ""
}

// ---------- OpenClaw 的设置 ----------

func clawView(h store.AgentConn) map[string]any {
	return map[string]any{"openclaw": map[string]any{"connected": h.URL != "", "url": h.URL}}
}

func (c *chat) getClaw(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, clawView(c.o.Store.OpenClaw()))
}

func (c *chat) connectClaw(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL  string `json:"url"`
		Key  string `json:"key"`
		Host string `json:"host"` // 用 Hostower 一键开启时，它在哪台主机上
	}
	if !readJSON(w, r, &in) {
		return
	}
	base, err := hermes.CleanURL(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "hermes_bad_url", strings.ReplaceAll(err.Error(), "hermes.example.com", "openclaw.example.com"))
		return
	}
	cur := c.o.Store.OpenClaw()
	key := strings.TrimSpace(in.Key)
	if key == "" {
		if cur.URL != base {
			writeErr(w, http.StatusBadRequest, "openclaw_key_required", "地址变了，需要重新填写网关令牌。")
			return
		}
		key = cur.Key
	}
	if len(key) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_token", "令牌太长了。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := openclaw.New(base, key).Agents(ctx); err != nil {
		chatFail(w, err)
		return
	}
	next := store.AgentConn{URL: base, Key: key, Host: c.hostOf(in.Host)}
	if err := c.o.Store.SetOpenClaw(next); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, clawView(next))
}

func (c *chat) disconnectClaw(w http.ResponseWriter, r *http.Request) {
	if err := c.o.Store.SetOpenClaw(store.AgentConn{}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, clawView(store.AgentConn{}))
}

// hostOf 是要记下来的主机名；部署时禁用了主机的不记。
func (c *chat) hostOf(host string) string {
	if c.o.Store.HostsDisabled() || len(host) > maxLinkHost {
		return ""
	}
	return host
}

func chatFail(w http.ResponseWriter, err error) {
	var he *hermes.Error
	var oe *openclaw.Error
	var ce *codex.Error
	switch {
	case errors.As(err, &ce) && ce.Status == 0:
		writeErr(w, http.StatusBadGateway, "codex_unreachable", ce.Message)
	case errors.As(err, &ce) && (ce.Status == http.StatusUnauthorized || ce.Status == http.StatusForbidden):
		writeErr(w, http.StatusBadGateway, "codex_unauthorized", "节点的访问密钥不对。")
	case errors.As(err, &ce):
		writeErr(w, http.StatusBadGateway, "codex_error", "Codex 节点："+ce.Message)
	case errors.As(err, &oe) && oe.Status == 0:
		writeErr(w, http.StatusBadGateway, "openclaw_unreachable", oe.Message)
	case errors.As(err, &oe) && (oe.Status == http.StatusUnauthorized || oe.Status == http.StatusForbidden):
		writeErr(w, http.StatusBadGateway, "openclaw_unauthorized", oe.Message+"。")
	case errors.As(err, &oe) && oe.Status == http.StatusNotFound:
		writeErr(w, http.StatusBadGateway, "openclaw_no_chat", oe.Message+"。")
	case errors.As(err, &oe):
		writeErr(w, http.StatusBadGateway, "openclaw_error", "OpenClaw："+oe.Message)
	case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden):
		writeErr(w, http.StatusBadGateway, "hermes_unauthorized", he.Message+"。")
	case errors.As(err, &he) && he.Status == http.StatusTooManyRequests:
		writeErr(w, http.StatusServiceUnavailable, "hermes_busy", he.Message+"。")
	case errors.As(err, &he):
		writeErr(w, http.StatusBadGateway, "hermes_error", "Hermes："+he.Message)
	default:
		writeErr(w, http.StatusBadGateway, "hermes_unreachable", err.Error())
	}
}

// ---------- 设置 ----------

func hermesView(h store.Hermes) map[string]any {
	return map[string]any{"hermes": map[string]any{"connected": h.URL != "", "url": h.URL}}
}

func (c *chat) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, hermesView(c.o.Store.Hermes()))
}

func (c *chat) connect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL  string `json:"url"`
		Key  string `json:"key"`
		Host string `json:"host"` // 用 Hostower 一键开启时，它在哪台主机上
	}
	if !readJSON(w, r, &in) {
		return
	}
	base, err := hermes.CleanURL(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "hermes_bad_url", err.Error())
		return
	}
	cur := c.o.Store.Hermes()
	key := strings.TrimSpace(in.Key)
	if key == "" {
		if cur.URL != base {
			writeErr(w, http.StatusBadRequest, "hermes_key_required", "地址变了，需要重新填写接口密钥。")
			return
		}
		key = cur.Key
	}
	if len(key) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_token", "令牌太长了。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := hermes.New(base, key).Check(ctx); err != nil {
		chatFail(w, err)
		return
	}
	next := store.Hermes{URL: base, Key: key, Host: c.hostOf(in.Host)}
	if err := c.o.Store.SetHermes(next); err != nil {
		if err == store.ErrHermesInUse {
			writeErr(w, http.StatusConflict, "hermes_binding_in_use", err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hermesView(next))
}

// disconnect 删掉密钥。聊天记录留着，重新连上还能看；Hermes 那边的会话不动。
func (c *chat) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := c.o.Store.SetHermes(store.Hermes{}); err != nil {
		if err == store.ErrHermesInUse {
			writeErr(w, http.StatusConflict, "hermes_binding_in_use", err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hermesView(store.Hermes{}))
}

// ---------- 会话 ----------

type chatSummary struct {
	ID      string `json:"id"`
	Agent   string `json:"agent"`
	Title   string `json:"title"`
	TitleBy string `json:"title_by,omitempty"`
	Updated int64  `json:"updated"`
	Running bool   `json:"running"`
	Last    string `json:"last,omitempty"` // 最后一句
	Bad     bool   `json:"bad,omitempty"`  // 最后一条没成功

	Bot *store.Bot `json:"bot,omitempty"`
}

// chatLine 是列表里放的最后一句：压成一行，去掉 Markdown 的记号。
func chatLine(m store.Message) string {
	s := m.Text
	if s == "" && len(m.Made) > 0 {
		s = m.Made[0].Name
	}
	if s == "" && len(m.Files) > 0 {
		s = m.Files[0].Name
	}
	if r := []rune(s); len(r) > 2000 {
		s = string(r[:2000])
	}
	s = strings.NewReplacer("**", "", "`", "", "#", "", "|", " ").Replace(s)
	return clip(strings.Join(strings.Fields(s), " "), 120)
}

func (c *chat) list(w http.ResponseWriter, r *http.Request) {
	writeBig(w, r, map[string]any{"chats": c.summaries()})
}

func (c *chat) get(w http.ResponseWriter, r *http.Request) {
	c.writeView(w, r, r.PathValue("id"))
}

func (c *chat) remove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c.mu.Lock()
	ch, ok := c.o.Chats.Get(id)
	if !ok {
		c.mu.Unlock()
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	if c.blockDeleting(w, id) {
		c.mu.Unlock()
		return
	}
	if _, running := c.busy[id]; running {
		c.mu.Unlock()
		if len(ch.Waiting()) > 0 { // 只停下的话，下一条又开始了
			writeErr(w, http.StatusConflict, "chat_queued", "它还在回答，后面也还排着消息。先撤回排着的，再停下，就能删了。")
			return
		}
		writeErr(w, http.StatusConflict, "chat_running", "这个会话还在回答，先停下再删。")
		return
	}
	// 原来的页面承诺只删除本地记录。只有明确确认同步删除的请求才触达 Hermes。
	if r.URL.Query().Has("hermes") && !c.removeHermes(w, r, ch) {
		c.mu.Unlock()
		return
	}
	err := c.o.Chats.DeleteSame(ch)
	if err == nil {
		delete(c.held, id)
	}
	c.mu.Unlock()
	if errors.Is(err, store.ErrNoChat) {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "本地记录删除失败，请重试。")
		return
	}
	// 附件跟着会话一起删（别的会话还在用的除外），排着队没发的也一样。
	used := c.o.Chats.Files()
	drop := func(files []store.Attachment) {
		for _, f := range files {
			if !used[f.ID] {
				c.att.remove(f.ID)
			}
		}
	}
	for _, q := range ch.Queue {
		drop(q.Files)
	}
	for _, m := range ch.Messages {
		drop(m.Files)
		for _, f := range m.Made {
			if f.File != nil && !used[f.File.ID] {
				c.att.remove(f.File.ID)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// send 发一条消息：没有会话编号时新建一个会话。立即返回这一轮的编号，回答从事件流里来。
// 它还在回答、或者前面还有排着的，就排到队尾，返回里的 queued 是 true，run 是正在回答的那一轮。
func (c *chat) send(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID    string          `json:"id"` // 页面给这一条起的编号；没收到回应再发一次时用同一个，不会发成两条
		Chat  string          `json:"chat"`
		Agent string          `json:"agent"` // 新对话用哪个 Agent：hermes（默认）、openclaw 或 codex
		Bot   *store.Bot      `json:"bot"`   // 新对话和 Hermes 里的哪个智能体聊；不给就是 Hermes 自己
		Text  string          `json:"text"`
		Files []string        `json:"files"`
		Model store.Pick      `json:"model"`
		Draft string          `json:"draft"`
		Skill *store.SkillRef `json:"skill"`
		First bool            `json:"first"` // 要排队的话排在最前面：没做成的那条“再试一次”，不用等到后面那些发完
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if (in.Text == "" && len(in.Files) == 0) || len(in.Text) > maxInput {
		writeErr(w, http.StatusBadRequest, "bad_message", "消息不能为空，也不能太长。")
		return
	}
	if in.ID == "" {
		in.ID = randomID("m_")
	} else if !msgIDRe.MatchString(in.ID) {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求内容不是合法的 JSON。")
		return
	}
	if in.Chat != "" {
		ch, ok := c.o.Chats.Get(in.Chat)
		if !ok {
			writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
			return
		}
		in.Agent, in.Bot = ch.Agent, ch.Bot
	}
	if in.Agent == "" {
		in.Agent = "hermes"
	}
	if in.Agent != "hermes" && in.Agent != "openclaw" && in.Agent != "codex" || in.Bot != nil && (in.Agent != "hermes" || !in.Bot.Ok()) {
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
		return
	}
	if in.Agent == "openclaw" {
		in.Model.Provider, in.Model.Effort = "", "" // OpenClaw 只能选助手
		if in.Model.Model != "" && !strings.HasPrefix(in.Model.Model, "openclaw") && !strings.HasPrefix(in.Model.Model, "agent:") {
			writeErr(w, http.StatusBadRequest, "bad_model", "选的模型或思考强度不对。")
			return
		}
	}
	if in.Agent == "codex" {
		in.Model = store.Pick{} // Codex 的模型在节点上定
	}
	if !validPick(in.Model) {
		writeErr(w, http.StatusBadRequest, "bad_model", "选的模型或思考强度不对。")
		return
	}
	if in.Draft != "" && !validPlatform(in.Draft) {
		writeErr(w, http.StatusBadRequest, "bad_platform", "不认识这个平台。")
		return
	}
	guide, err := c.chatSkill(in.Skill, in.Draft)
	if err != nil {
		switch err {
		case errSkillChanged:
			writeErr(w, http.StatusConflict, "custom_skill_changed", err.Error())
		case errSkillStorage:
			writeErr(w, http.StatusServiceUnavailable, "custom_skill_unavailable", err.Error())
		default:
			writeErr(w, http.StatusBadRequest, "custom_skill_fields", errSkillFields.Error())
		}
		return
	}
	turn, files, ok := c.attach(w, in.Text, in.Files)
	if !ok {
		return
	}
	if guide != "" {
		turn.Text += "\n\n" + guide
	}
	if code, text := c.offline(in.Agent); code != "" {
		writeErr(w, http.StatusConflict, code, text)
		return
	}
	now := time.Now().Unix()
	q := store.Queued{ID: in.ID, Text: in.Text, Files: files, Draft: in.Draft, Skill: in.Skill, Model: in.Model, At: now}
	reply := func(chat, run string, queued bool) {
		writeJSON(w, http.StatusOK, map[string]any{"chat": chat, "run": run, "queued": queued, "rev": c.o.Chats.Rev()})
	}

	c.mu.Lock()
	if id := c.o.Chats.Heard(in.ID); id != "" { // 上一次已经收下了，只是回应没送到
		run := c.busy[id]
		c.mu.Unlock()
		reply(id, run, false)
		return
	}
	var ch store.Chat
	if in.Chat != "" {
		if c.blockDeleting(w, in.Chat) {
			c.mu.Unlock()
			return
		}
		if ch, ok = c.o.Chats.Get(in.Chat); !ok {
			c.mu.Unlock()
			writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
			return
		}
		if c.changedHermes(ch) {
			c.mu.Unlock()
			chatTargetChanged(w)
			return
		}
		if wait := len(ch.Waiting()); wait > 0 || c.busy[ch.ID] != "" {
			if wait >= store.MaxQueued {
				c.mu.Unlock()
				writeErr(w, http.StatusConflict, "queue_full", "已经排了 10 条，等它答完几条再发。")
				return
			}
			start, err := c.enqueue(ch.ID, q, in.First)
			run := c.busy[ch.ID]
			c.mu.Unlock()
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
				return
			}
			go start()
			reply(ch.ID, run, true)
			return
		}
	} else {
		id := randomID("c_")
		title := in.Text
		if title == "" && len(files) > 0 {
			title = files[0].Name
		}
		ch = store.Chat{ID: id, Agent: in.Agent, Bot: in.Bot, Session: "aleph-" + id, Title: clip(strings.Join(strings.Fields(title), " "), 40), Created: now}
		if ch.Agent == "hermes" {
			ch.HermesTarget = hermesChatTarget(c.o.Store.Hermes(), ch)
		}
	}
	ch.Model = in.Model
	runID, ok := c.startTurn(w, ch, q.Said(now), turn)
	if ok {
		reply(ch.ID, runID, false)
	}
}

// startTurn 把一条用户消息记进会话，再交给会话的 Agent 开始回答。turn 是真正发给 Agent 的内容，
// 可以比记下的那条多一段给 Agent 的说明。会话不能正在回答。出错时已经写好了响应，返回 false。
// 调用方拿着 c.mu，这里放掉它。
func (c *chat) startTurn(w http.ResponseWriter, ch store.Chat, msg store.Message, turn hermes.Turn) (string, bool) {
	if c.active() >= maxRuns {
		c.mu.Unlock()
		writeErr(w, http.StatusServiceUnavailable, "hermes_busy", "同时在回答的太多了，等一会儿再试。")
		return "", false
	}
	ch.Messages = append(ch.Messages, msg)
	ch.Updated = msg.At
	if err := c.o.Chats.Put(ch); err != nil {
		c.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return "", false
	}
	ru := c.enter(ch)
	c.mu.Unlock()
	if err := c.launch(ru, ch, turn, true); err != nil {
		if errors.Is(err, errProductionTarget) {
			targetInvalid(w)
		} else {
			botFail(w, ch.Bot, err)
		}
		return "", false
	}
	return ru.view.ID, true
}

// enter 占住会话，登记新的一轮。调用方拿着 c.mu。
func (c *chat) enter(ch store.Chat) *run {
	now := time.Now()
	ru := &run{view: RunView{ID: randomID("r_"), Chat: ch.ID, State: "running", Tools: []store.ToolUse{}},
		productionTarget: ch.ProductionTarget, making: ch.ProductionTarget != "" && len(ch.Messages) == 1,
		changed: make(chan struct{}), settled: make(chan struct{}), bot: ch.Bot, started: now, clock: startClock(now)}
	if ch.Agent != "hermes" {
		ru.ctx, ru.cancel = context.WithTimeout(context.Background(), runTimeout)
	}
	c.runs[ru.view.ID], c.busy[ch.ID] = ru, ru.view.ID
	return ru
}

// launch 把登记好的一轮交给会话的 Agent。Hermes 没收下时这一轮按没做成收尾，并返回原因；别的 Agent 的错误都在回答里。
// 不跟着页面的请求取消：请求断了，Hermes 那边可能已经开始答了。
func (c *chat) launch(ru *run, ch store.Chat, turn hermes.Turn, immediate bool) error {
	turn.Session, turn.Provider, turn.Model, turn.Effort = ch.Session, ch.Model.Provider, ch.Model.Model, ch.Model.Effort
	var h store.AgentConn
	if ch.ProductionTarget != "" {
		var ok bool
		h, ok = c.productionConn(context.Background(), ch.Agent, ch.Bot.ID(), ch.ProductionTarget)
		if !ok {
			if ru.cancel != nil {
				ru.cancel()
			}
			ru.fail(errProductionTarget.Error())
			c.wrapUp(ru)
			return errProductionTarget
		}
	}
	switch ch.Agent {
	case "openclaw":
		if ch.ProductionTarget == "" {
			h = c.o.Store.OpenClaw()
		}
		cl := openclaw.New(h.URL, h.Key)
		go c.followClaw(ru.ctx, cl, ru, turn, ch.Session)
		return nil
	case "codex":
		if ch.ProductionTarget == "" {
			h = c.o.Store.Codex()
		}
		cl := codex.New(h.URL, h.Key)
		go c.followCodex(ru.ctx, cl, ru, turn, ch)
		return nil
	}
	if !ru.making {
		turn.Guide = madeGuide
		if c.team != nil {
			turn.Guide += c.team(ch.Bot, ch.ID)
		}
	}
	// 连接和引用权限必须来自同一个快照，不能把上一台 Hermes 的主动消息发给新实例。
	if ch.ProductionTarget == "" {
		h = c.o.Store.Hermes()
		if n := len(ch.Messages); n > 1 && ch.Messages[n-2].Proactive {
			st := c.o.Store.Get()
			h = st.Hermes
			c.quoteContact(st, ch, &turn)
		}
	}
	if ch.HermesTarget != "" && ch.HermesTarget != hermesChatTarget(h, ch) {
		err := errors.New("这个话题使用的是另一台 Hermes。请连回原来的实例，或者新建话题。")
		ru.fail(err.Error())
		c.wrapUp(ru)
		return err
	}
	var route cardRoute
	if !ru.making && c.cards != nil {
		lead := c.leadNote != nil && c.leadNote(ch.Bot) != ""
		turn.Guide, route = c.cards.directGuide(ch, h, ru.view.ID, lead, turn.Guide)
	}
	cl := hermes.NewBot(h.URL, h.Key, ch.Bot.ID())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if ch.Remote != "" { // 上一轮没等到结果：它重启过的话，不说一声，这一条会一直被挡着
		if st, err := cl.Get(ctx, ch.Remote); err == nil && st.Status == hermes.Unknown {
			if err := cl.Release(ctx, ch.Remote, st); err != nil {
				log.Printf("会话 %s 的上一轮收拾不了：%v", ch.ID, err)
			}
		}
	}
	remote, err := cl.Start(ctx, turn, ru.view.ID)
	if err != nil {
		why := err.Error()
		if errors.As(err, new(*url.Error)) { // 原文是英文的，还带着地址，记进日志就行
			log.Printf("会话 %s 交不给 Hermes：%v", ch.ID, err)
			why = "连不上 Hermes，它可能没开着，或者正在重启。"
		}
		ru.fail(why)
		c.wrapUp(ru)
		return err
	}
	if _, err := c.o.Chats.Edit(ch.ID, func(ch *store.Chat) error { ch.Remote = remote; return nil }); err != nil {
		log.Printf("记不下会话 %s：%v", ch.ID, err)
	}
	ru.mu.Lock()
	ru.remote = remote
	stop := ru.view.Stopping
	ru.mu.Unlock()
	if !stop && route.follow != nil {
		c.cards.beginFollow(route, immediate)
	}
	if stop { // 还没等到它回应，你就点了停下
		if err := cl.Stop(ctx, remote); err != nil {
			log.Printf("停不下会话 %s 的这一轮：%v", ch.ID, err)
			ru.update(func(v *RunView) { v.Stopping = false }) // 好让你再点一次
		}
	}
	go c.follow(cl, ru)
	return nil
}

// follow 读 Hermes 的事件流，直到这一轮结束；流断了就改成查状态收尾。
func (c *chat) follow(cl *hermes.Client, ru *run) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	remote := ru.where()
	events, enough := context.WithCancel(ctx)
	defer enough()
	blocked := false
	err := cl.Events(events, remote, func(e hermes.Event) {
		if e.Type == "run.failed" && e.Str("error") == hermes.Blocked {
			blocked = true
			enough()
			return
		}
		if apply(ru, e); ru.done() {
			enough() // 说完了就不等它断开，排着的下一条马上能接上
		}
	})
	if blocked {
		// 它说没做成，其实还排着，哪天通了会自己跑起来：撤回来，免得你重发以后又冒出一遍
		if err := cl.Cancel(ctx, remote); err != nil {
			log.Printf("撤不回被挡住的一轮：%v", err)
		}
		ru.fail("Hermes 重启过，这个话题里有一条它不知道做完了没有，后面的都被挡住了。请开一个新话题。")
	}
	reached, lost := time.Now(), false // 上一次连得上是什么时候；它是不是重启过
	for !ru.done() && ctx.Err() == nil {
		// 事件流断了（或者一开始就没连上）：每两秒查一次状态。
		st, gerr := cl.Get(ctx, remote)
		var he *hermes.Error
		if gerr == nil {
			reached = time.Now()
		}
		if gerr == nil && st.Status == hermes.Unknown && !lost {
			lost = true
			if gerr = cl.Release(ctx, remote, st); gerr == nil {
				continue // 再看一眼：它找得回结果的话，这时已经有了
			}
		}
		switch {
		case lost && (gerr != nil || st.Status == "cancelled" || st.Status == hermes.Unknown):
			ru.adrift = st.Status != "cancelled"
			ru.fail("Hermes 重启了，这一条没答完。")
		case gerr == nil && (st.Status == "completed" || st.Status == "failed" || st.Status == "cancelled" || st.Status == "interrupted"):
			ru.update(func(v *RunView) {
				v.State, v.pending = st.Status, st.Pending
				if v.State == "interrupted" {
					v.State = "failed"
				}
				ru.finish(v, st.Output)
				if st.Error != "" {
					v.Error = clip(st.Error, 500)
				}
			})
		case errors.As(gerr, &he) && he.Status < 500, time.Since(reached) > reachTimeout:
			why := "和 Hermes 的连接断了，不知道这一条答完了没有。"
			if errors.As(err, &he) || errors.As(gerr, &he) { // 它自己说了为什么
				why = he.Message
			}
			ru.adrift = true
			ru.fail(why)
		default:
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
	if !ru.done() {
		ru.adrift = true
		ru.update(func(v *RunView) { v.State, v.Error = "failed", "回答太久了，Aleph 不再等它。" })
	}
	c.wrapUp(ru)
}

// wrapUp 把结束的一轮记进聊天记录，排着的下一条接着开始；过一阵再从内存里删掉这一轮。
func (c *chat) wrapUp(ru *run) {
	ru.tell.Lock()
	v, _ := ru.snapshot()
	ru.timed(&v)
	at, fresh := time.Now().Unix(), true
	var queue []store.Queued
	if ch, ok := c.o.Chats.Get(v.Chat); ok {
		queue = ch.Queue
		for _, m := range ch.Messages {
			if m.Role == "assistant" {
				at, fresh = max(at, m.At+1), false // 交出来的文件靠时间认是哪条回答的，同一秒里答完两条也不能一样
			}
		}
	}
	lines := c.recall(ru)
	legs := unfold(lines, queue, v)
	if lines == nil && ru.apart(queue) {
		legs[0].Text = v.Text // 不知道前面那一段到哪为止：连着留在一起，也别弄丢
	}
	var take []func()
	for i := range legs {
		l := &legs[i]
		x := RunView{Chat: v.Chat, State: l.State, Text: l.Text, Tools: l.Tools}
		l.At = at + int64(i)
		if !ru.making {
			take = append(take, c.collect(&x, l.At))
		}
		l.Text, l.Made = x.Text, x.made
	}
	last := &legs[len(legs)-1]
	if ru.making || c.cards != nil && c.cards.finishRoute(v.ID, v.State == "completed") {
		last.Run = v.ID
	}
	v.Text, v.Tools, v.made = last.Text, last.Tools, last.Made
	if last.Think = v.Think; v.Think != "" {
		last.Thought = v.Thought
	}
	c.mu.Lock()
	next := c.advance(v.Chat, func(ch *store.Chat) string {
		queue := slices.DeleteFunc(slices.Clone(ch.Queue), func(q store.Queued) bool {
			return slices.ContainsFunc(legs, func(l leg) bool { return l.has(q.ID) })
		})
		if v.State != "completed" && v.pending == "" {
			queue = ru.unheard(queue, lines != nil)
		}
		said, rest := told(queue, v.pending)
		last.asks = append(last.asks, said...)
		for i, l := range legs {
			for _, q := range l.asks {
				if i > 0 {
					q.At = max(q.At, legs[i-1].At)
				}
				ch.Messages = append(ch.Messages, q.Said(q.At))
			}
			ch.Messages = append(ch.Messages, l.Message)
		}
		ch.Queue, ch.Updated = rest, last.At
		if ch.Remote == ru.remote && !ru.adrift {
			ch.Remote = ""
		}
		if v.State == "failed" {
			return holdFailed
		}
		return ""
	})
	others := c.wake()
	c.mu.Unlock()
	ru.tell.Unlock()
	close(ru.settled)
	for _, fn := range take {
		fn()
	}
	if fresh {
		c.maybeTitle(v.Chat, v)
	}
	go next()
	others()
	if c.onDone != nil {
		if ch, ok := c.o.Chats.Get(v.Chat); ok {
			go c.onDone(ch, v, time.Since(ru.started))
		}
	}
	time.AfterFunc(runKeep, func() {
		c.mu.Lock()
		delete(c.runs, v.ID)
		c.mu.Unlock()
	})
}

// followClaw 跑 OpenClaw 的一轮：边收边记，连接断开就是结束。OpenClaw 的对话接口不报工具进度，也没有审批。
func (c *chat) followClaw(ctx context.Context, cl *openclaw.Client, ru *run, t hermes.Turn, session string) {
	turn := openclaw.Turn{Text: t.Text, User: session, Model: t.Model}
	for _, im := range t.Images {
		turn.Images = append(turn.Images, openclaw.Image{Type: im.Type, Data: im.Data})
	}
	err := cl.Chat(ctx, turn, func(kind, s string) {
		if kind == "think" {
			apply(ru, hermes.Event{Type: "reasoning.delta", Raw: map[string]any{"delta": s}})
		} else {
			apply(ru, hermes.Event{Type: "message.delta", Raw: map[string]any{"delta": s}})
		}
	})
	stopped := ru.isStopping()
	ru.update(func(v *RunView) {
		switch {
		case stopped:
			v.State = "cancelled"
		case err != nil && ctx.Err() == context.DeadlineExceeded:
			v.State, v.Error = "failed", "回答太久了，Aleph 不再等它。"
		case err != nil:
			v.State, v.Error = "failed", clip(err.Error(), 500)
		default:
			v.State = "completed"
		}
		for i := range v.Tools {
			v.Tools[i].Done = true
		}
	})
	ru.cancel()
	c.wrapUp(ru)
}

func (r *run) isStopping() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.view.Stopping
}

// apply 把一条事件记进这一轮的状态。不认识的事件忽略。
func apply(ru *run, e hermes.Event) {
	ru.update(func(v *RunView) {
		switch e.Type {
		case "message.delta":
			v.Text += e.Str("delta")
		case "reasoning.delta", "reasoning.available":
			// 思考过程：有的模型一点点给，有的整段给。
			s := firstOf(e, "delta", "text")
			if e.Type == "reasoning.available" && v.Think != "" && s != "" {
				s = "\n\n" + s
			}
			v.Think = clip(v.Think+s, maxThink)
		case "message.interim":
			if already, _ := e.Raw["already_streamed"].(bool); !already && e.Str("text") != "" {
				v.Text += e.Str("text") + "\n\n"
			}
		case "tool.started":
			v.Tools = append(v.Tools, store.ToolUse{ID: e.Str("tool_call_id"), Tool: clip(e.Str("tool"), 80), Preview: clip(e.Str("preview"), maxToolText)})
		case "tool.completed":
			id := e.Str("tool_call_id")
			for i := len(v.Tools) - 1; i >= 0; i-- {
				t := &v.Tools[i]
				if (id != "" && t.ID == id) || (id == "" && !t.Done && t.Tool == e.Str("tool")) {
					t.Done = true
					t.Error, _ = e.Raw["error"].(bool)
					t.Duration, _ = e.Raw["duration"].(float64)
					t.Result = clip(e.Str("preview"), maxToolText)
					break
				}
			}
		case "approval.request":
			p := hermes.PromptOf(e)
			a := Approval{ID: p.ID, prompt: p}
			a.Command, a.Description = a.show(e.Str("command")), a.show(firstOf(e, "description", "reason", "title"))
			if a.Command == "" && a.Description == "" {
				rest := map[string]any{}
				for k, x := range e.Raw {
					if k != "event" && k != "run_id" && k != "timestamp" && k != "choices" {
						rest[k] = x
					}
				}
				b, _ := json.MarshalIndent(rest, "", "  ")
				a.Detail = a.show(string(b))
			}
			if l, ok := e.Raw["choices"].([]any); ok {
				a.Session = slices.Contains(l, any("session"))
			}
			v.ask(a)
		case "approval.responded", "approval.settled":
			v.settle(hermes.PromptOf(e).ID)
		case "clarify.request":
			p := hermes.PromptOf(e)
			if p.ID == "" {
				break
			}
			q := Question{ID: p.ID, prompt: p, Text: clip(e.Str("question"), maxQuestion), Choices: []string{}}
			q.Multi, _ = e.Raw["multi_select"].(bool)
			list, _ := e.Raw["choices"].([]any)
			for _, x := range list {
				if s, ok := x.(string); ok && s != "" && len(s) <= maxChoice && len(q.Choices) < maxChoices {
					q.Choices = append(q.Choices, s) // 选了要原样发回去，所以太长的不截断，直接不列（可以自己写）
				}
			}
			v.wonder(q)
		case "clarify.responded", "clarify.settled":
			v.answered(hermes.PromptOf(e).ID)
		case "run.completed":
			ru.finish(v, e.Str("output"))
			v.State, v.pending = "completed", e.Str("pending_steer")
			v.settle("")
		case "run.failed", "run.interrupted":
			v.State, v.pending = "failed", e.Str("pending_steer")
			v.settle("")
			v.Error = clip(e.Str("error"), 500)
			if v.Error == "" {
				v.Error = "Hermes 没能完成这一轮。"
			}
		case "run.cancelled":
			v.State, v.pending = "cancelled", e.Str("pending_steer")
			v.settle("")
		}
		// 没收尾的工具在这一轮结束时一律算结束。
		if v.State != "running" {
			for i := range v.Tools {
				v.Tools[i].Done = true
			}
		}
	})
}

func firstOf(e hermes.Event, keys ...string) string {
	for _, k := range keys {
		if s := e.Str(k); s != "" {
			return s
		}
	}
	return ""
}

func (c *chat) runOf(w http.ResponseWriter, r *http.Request) *run {
	c.mu.Lock()
	ru := c.runs[r.PathValue("id")]
	c.mu.Unlock()
	if ru == nil {
		writeErr(w, http.StatusNotFound, "run_not_found", "这一轮回答已经结束了。")
	}
	return ru
}

// stream 把一轮回答的状态推给页面：先推一次当前的样子，之后每次变化再推（最快每 120 毫秒一次），结束后关掉。
// 页面带着 delta=1 来，说明它会拼：中间只发新增的（见 runData）。没带的是升级以后还没刷新的旧页面，照旧每次发整份，
// 否则它看不懂，会一直停在“正在回答…”。
func (c *chat) stream(w http.ResponseWriter, r *http.Request) {
	ru := c.runOf(w, r)
	if ru == nil {
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "no_stream", "不支持事件流。")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	delta := r.URL.Query().Get("delta") == "1"
	var sent *RunView // 这条连接上一次发的；每条新连接都从整份开始，断开时漏掉的字才补得回来
	for {
		v, changed := ru.snapshot()
		ru.timed(&v)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", runData(sent, v)); err != nil {
			return
		}
		if delta {
			sent = &v
		}
		fl.Flush()
		if v.State != "running" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ping.C: // 没有新的也发一次：页面好知道这条连接还活着
		case <-changed:
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(120 * time.Millisecond):
		}
	}
}

// runData 是要推给页面的一条。old 是这条连接上一次发的，有它就只发新增的，免得回答越长、每次重发得越多：
// add 里是文字和思考接着上一次多出来的那一截，run 里是其余的样子，工具没变时是 null。
// 没有 old、这一轮结束了、或者文字不是接着往下写的（换成了定稿），就发整份。
func runData(old *RunView, v RunView) []byte {
	if old == nil || v.State != "running" || !strings.HasPrefix(v.Text, old.Text) || !strings.HasPrefix(v.Think, old.Think) {
		b, _ := json.Marshal(v)
		return b
	}
	add := map[string]string{"text": v.Text[len(old.Text):], "think": v.Think[len(old.Think):]}
	v.Text, v.Think = "", ""
	if slices.Equal(old.Tools, v.Tools) {
		v.Tools = nil
	}
	b, _ := json.Marshal(map[string]any{"add": add, "run": v})
	return b
}

// answer 把你对 Agent 那个问题的回答交回去，它接着这一轮往下做。
func (c *chat) answer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     string `json:"id"` // 页面上看到的是哪一个问题
		Answer string `json:"answer"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Answer = strings.TrimSpace(in.Answer)
	if in.Answer == "" || len(in.Answer) > maxAnswer {
		writeErr(w, http.StatusBadRequest, "bad_message", "消息不能为空，也不能太长。")
		return
	}
	ru := c.runOf(w, r)
	if ru == nil {
		return
	}
	v, _ := ru.snapshot()
	if ru.cancel != nil || v.Question == nil || v.Question.ID != in.ID {
		writeErr(w, http.StatusConflict, "no_question", "这个问题已经不用回答了。")
		return
	}
	cl := c.runClient(w, r, ru)
	if cl == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := cl.Clarify(ctx, ru.where(), v.Question.prompt, in.Answer); err != nil {
		var he *hermes.Error
		switch {
		case errors.As(err, &he) && he.Status == http.StatusConflict:
			ru.update(func(v *RunView) { v.answered(in.ID) })
			writeErr(w, http.StatusConflict, "no_question", "这个问题已经不用回答了。")
		case errors.As(err, &he) && (he.Status == http.StatusBadRequest || he.Status == http.StatusNotFound):
			writeErr(w, http.StatusBadGateway, "approval_refused", "Hermes 没接受这次应答，可能是它的版本和 Aleph 合不上。可以先点停止，再重新发一次。")
		default:
			botFail(w, ru.bot, err)
		}
		return
	}
	ru.update(func(v *RunView) { v.answered(in.ID) })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (c *chat) approve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Choice string `json:"choice"`
		ID     string `json:"id"` // 页面上看到的是哪一次
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Choice != "once" && in.Choice != "session" && in.Choice != "deny" {
		writeErr(w, http.StatusBadRequest, "bad_choice", "只能选“允许这一次”“这次对话都允许”或“拒绝”。")
		return
	}
	ru := c.runOf(w, r)
	if ru == nil {
		return
	}
	if ru.cancel != nil {
		writeErr(w, http.StatusConflict, "no_approval", "这一轮没有在等审批。")
		return
	}
	cl := c.runClient(w, r, ru)
	if cl == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	v, _ := ru.snapshot()
	if v.Approval == nil || v.Approval.ID != in.ID {
		// 已经应答过，或者页面上看到的和现在等的不是同一件
		writeErr(w, http.StatusConflict, "no_approval", "这一轮没有在等审批。")
		return
	}
	if in.Choice != "deny" && v.Approval.Hidden > 0 {
		writeErr(w, http.StatusBadRequest, "approval_too_long", "内容太长，这里显示不全，只能拒绝。")
		return
	}
	if in.Choice == "session" && !v.Approval.Session {
		writeErr(w, http.StatusBadRequest, "bad_choice", "这件事只能一次一次地允许。")
		return
	}
	if err := cl.Approve(ctx, ru.where(), v.Approval.prompt, in.Choice); err != nil {
		var he *hermes.Error
		switch {
		case errors.As(err, &he) && he.Status == http.StatusConflict:
			// Hermes 已经不等了：别处应答过，或者等太久过期了
			ru.update(func(v *RunView) { v.settle(in.ID) })
			writeErr(w, http.StatusConflict, "approval_gone", "这件事 Hermes 已经不等了：可能在别处应答过，或者等太久过期了。")
		case errors.As(err, &he) && he.Status == http.StatusBadRequest:
			writeErr(w, http.StatusBadGateway, "approval_refused", "Hermes 没接受这次应答，可能是它的版本和 Aleph 合不上。可以先点停止，再重新发一次。")
		default:
			botFail(w, ru.bot, err)
		}
		return
	}
	ru.update(func(v *RunView) { v.settle(in.ID) })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// stop 停下正在回答的这一条；后面排着的照常接着发。
func (c *chat) stop(w http.ResponseWriter, r *http.Request) {
	ru := c.runOf(w, r)
	if ru == nil {
		return
	}
	remote := ""
	ru.update(func(v *RunView) {
		if remote = ru.remote; remote == "" {
			v.Stopping = true // Hermes 还没回应的，等它回应了再停（见 launch）
		}
	})
	if ru.cancel != nil {
		ru.cancel()
	}
	if remote == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	cl := c.runClient(w, r, ru)
	if cl == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := cl.Stop(ctx, remote); err != nil {
		botFail(w, ru.bot, err)
		return
	}
	ru.update(func(v *RunView) { v.Stopping = true })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func validPick(p store.Pick) bool {
	ok := func(s string, n int) bool {
		if len(s) > n {
			return false
		}
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				return false
			}
		}
		return true
	}
	if p.Effort != "" && !slices.Contains(efforts, p.Effort) {
		return false
	}
	return ok(p.Provider, 100) && ok(p.Model, 200)
}

// attach 和 turnOf 一样，出错时写好响应、返回 false。
func (c *chat) attach(w http.ResponseWriter, text string, ids []string) (hermes.Turn, []store.Attachment, bool) {
	turn, files, bad := c.turnOf(text, ids)
	if bad != nil {
		writeErr(w, http.StatusBadRequest, bad.code, bad.text)
	}
	return turn, files, bad == nil
}

type refusal struct{ code, text string }

// turnOf 把一条消息和它带的附件整理成发给 Agent 的样子：图片直接放进消息里给模型看（一共不超过 6 MB），
// 别的文件（和放不下的图片）给 Agent 一个有时限的下载链接，这需要 Aleph 有对外地址。
func (c *chat) turnOf(text string, ids []string) (hermes.Turn, []store.Attachment, *refusal) {
	turn := hermes.Turn{Text: text}
	if len(ids) == 0 {
		return turn, nil, nil
	}
	if len(ids) > maxAttachments {
		return turn, nil, &refusal{"too_many_files", "一条消息最多带 10 个文件。"}
	}
	gone := &refusal{"file_not_found", "这个附件已经不在了。"}
	var files, links []store.Attachment
	inline := 0
	for _, id := range ids {
		m, ok := c.att.meta(id)
		if !ok {
			return turn, nil, gone
		}
		files = append(files, m)
		if inlineImages[m.Type] && inline+int(m.Size) <= maxInlineImg {
			b, err := os.ReadFile(c.att.path(id))
			if err != nil {
				return turn, nil, gone
			}
			inline += len(b)
			turn.Images = append(turn.Images, hermes.Image{Type: m.Type, Data: b})
			continue
		}
		links = append(links, m)
	}
	if len(links) > 0 {
		if c.o.PublicURL == nil {
			return turn, nil, &refusal{"files_need_public_url", "图片以外的文件要让 Agent 自己下载，需要 Aleph 有对外地址（启动时用 -public-url 给出）。"}
		}
		turn.Text += attachText(c.o.PublicURL.String(), c.att, links)
	}
	if strings.TrimSpace(turn.Text) == "" {
		turn.Text = "请看附件。"
	}
	return turn, files, nil
}

// modelList 返回能选的模型和思考强度。读不到模型列表时只返回思考强度，页面只显示“默认模型”。
func (c *chat) modelList(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("agent") == "codex" {
		// Codex 的模型在节点上定，这里没有可选的
		writeJSON(w, http.StatusOK, map[string]any{"providers": []hermes.Provider{}, "efforts": []string{}})
		return
	}
	if r.URL.Query().Get("agent") == "openclaw" {
		oc, ok := c.claw()
		if !ok {
			writeErr(w, http.StatusConflict, "openclaw_not_connected", "还没有连接 OpenClaw。")
			return
		}
		// OpenClaw 的“模型”其实是它的助手：openclaw/default、openclaw/<助手编号>。
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		ids, err := oc.Agents(ctx)
		cancel()
		list := []hermes.Provider{}
		var agents []string
		for _, id := range ids {
			if id != "openclaw" && id != "openclaw/default" {
				agents = append(agents, id)
			}
		}
		if err == nil && len(agents) > 0 {
			list = append(list, hermes.Provider{ID: "openclaw", Name: "OpenClaw", Models: agents})
		}
		writeJSON(w, http.StatusOK, map[string]any{"providers": list, "efforts": []string{}})
		return
	}
	var bot *store.Bot
	if p := r.URL.Query().Get("bot"); p != "" {
		if bot = (&store.Bot{Profile: p}); !store.OkProfile(p) {
			writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
			return
		}
	}
	cfg := c.o.Store.Hermes()
	if cfg.URL == "" {
		writeErr(w, http.StatusConflict, "hermes_not_connected", "还没有连接 Hermes。")
		return
	}
	key := cardDigest("models", cfg.URL, cfg.Key, bot.ID())
	c.mu.Lock()
	kept := c.models[key]
	c.mu.Unlock()
	fresh, list := time.Since(kept.at) < modelsTTL, kept.list
	if !fresh || r.URL.Query().Get("refresh") == "1" {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		got, err := hermes.NewBot(cfg.URL, cfg.Key, bot.ID()).Models(ctx)
		cancel()
		// 网关启动时可能还没有清单。失败和空结果都不要挡住下一次重读。
		list = []hermes.Provider{}
		if err == nil && len(got) > 0 && c.o.Store.Hermes() == cfg {
			list = got
			c.mu.Lock()
			maps.DeleteFunc(c.models, func(_ string, x modelCache) bool { return time.Since(x.at) >= modelsTTL })
			c.models[key] = modelCache{got, time.Now()}
			c.mu.Unlock()
		}
	}
	out := hermes.Mark(list, c.o.Store.HermesProviders())
	if c.o.Store.Hermes() != cfg {
		targetInvalid(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"providers": out, "efforts": efforts})
}

// setProvider 设定选模型时列不列 Hermes 的某一家服务。只影响菜单里显示什么，不改 Hermes。
func (c *chat) setProvider(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   string `json:"id"`
		Show bool   `json:"show"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	set := c.o.Store.HermesProviders()
	if _, ok := set[in.ID]; in.ID == "" || len(in.ID) > 100 || (!ok && len(set) >= 200) {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求内容不是合法的 JSON。")
		return
	}
	if err := c.o.Store.SetHermesProvider(in.ID, in.Show); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
