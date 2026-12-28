package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// Hostower 里“助手”的会话（新建和修改智能体、找内容和资料库在 hostbots.go）：在 Aleph 的会话页里看、接着说。会话只存在 Hostower，这里每次现取，不留副本；
// 落盘的只有还没发出去、排着队的几条（hostqueue.go）。
//   - 用的是单独的会话令牌，令牌只在后端。从这里发出去的消息，Hostower 按 AI 发起处理，照常判级；
//     要批准时只能去 Hostower 的网页上，这里只给链接（用保存的地址拼，不用回应里带的）。
//   - 主机收起来、部署时禁用了主机时，这里一次都不去问 Hostower。
//   - 回复里提到的文件由后端转发，按内容认类型，响应头和聊天附件一样；Hostower 每读一次都写审计，所以取来以后先放在内存里一小会儿。

const (
	maxLinkText   = 4000 // Hostower 一条消息最长多少字
	maxLinkAgents = 20
	maxLinkHost   = 256
	linkFileTTL   = 10 * time.Minute
	maxLinkFiles  = 64 << 20 // 内存里最多放多少字节的文件
)

// link 返回会话接口用的客户端和 Hostower 的地址；没连、没填会话令牌、主机收起来时写好错误，返回 nil。
func (h *ho) link(w http.ResponseWriter) (*hostower.Client, string) {
	c, ok := h.linkConfig(w)
	if !ok {
		return nil, ""
	}
	return hostower.New(c.URL, "", c.ChatToken), c.URL
}

func (h *ho) linkConfig(w http.ResponseWriter) (store.Hostower, bool) {
	if h.locked(w) {
		return store.Hostower{}, false
	}
	c := h.o.Store.Watched()
	switch {
	case c.URL == "":
		writeErr(w, http.StatusConflict, "hostower_not_connected", "还没有连接 Hostower。")
	case c.ChatToken == "":
		writeErr(w, http.StatusConflict, "hostower_no_token", "还没有填这个功能需要的 Hostower 令牌。")
	default:
		return c, true
	}
	return store.Hostower{}, false
}

// linkFail 把会话接口的错误变成接口错误。
func linkFail(w http.ResponseWriter, err error) {
	status, why := linkWhy(err)
	writeErr(w, status, why.code, why.text)
}

// linkWhy 说明会话接口的错误：Hostower 说得出原因的（找不到、还没答完、不让这么做）各有各的代码，别的和 hoWhy 一样。
func linkWhy(err error) (int, refusal) {
	var he *hostower.Error
	if !errors.As(err, &he) || errors.Is(err, hostower.ErrNoLink) {
		return hoWhy(err)
	}
	switch he.Status {
	case http.StatusBadRequest, http.StatusForbidden:
		return he.Status, refusal{"hostower_refused", "Hostower：" + he.Message}
	case http.StatusNotFound:
		return http.StatusNotFound, refusal{"hostower_gone", "Hostower 里已经没有它了。"}
	case http.StatusConflict:
		return http.StatusConflict, refusal{"hostower_chat_busy", "上一条还没答完，等它结束再发。"}
	case http.StatusRequestEntityTooLarge:
		return http.StatusRequestEntityTooLarge, refusal{"hostower_file_too_large", "文件超过 20 MB，到主机上取。"}
	case http.StatusTooManyRequests:
		return http.StatusTooManyRequests, refusal{"hostower_too_many", "问 Hostower 太频繁了，等一分钟再试。"}
	}
	return hoWhy(err)
}

func chatURL(base, id string) string {
	if !okLinkID(id) {
		return ""
	}
	return base + "/agents?chat=" + id
}

// okLinkID 判断 Hostower 的会话编号能不能放进地址里。
func okLinkID(id string) bool {
	return id != "" && len(id) <= 128 && strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_") == ""
}

func linkID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !okLinkID(id) {
		writeErr(w, http.StatusBadRequest, "bad_id", "会话编号不对。")
		return "", false
	}
	return id, true
}

func okPeer(p hostower.Peer) bool {
	return p.Host != "" && p.Kind != "" && len(p.Host) <= maxLinkHost && len(p.Kind) <= 64 && (p.Profile == "" || store.OkProfile(p.Profile))
}

func peerOf(q url.Values) hostower.Peer {
	return hostower.Peer{Host: q.Get("host"), Kind: q.Get("kind"), Profile: q.Get("profile")}
}

type linkWait struct {
	hostower.LinkWait
	ApproveURL string `json:"approve_url,omitempty"`
}

// linkView 是给页面的一个会话：等批准的请求带上去批准的地址，会话带上在 Hostower 里打开的地址和排着队的几条。
type linkView struct {
	*hostower.LinkChat
	Waits      []linkWait        `json:"waiting"`
	URL        string            `json:"url,omitempty"`
	MessageIDs map[string]string `json:"message_ids,omitempty"`
	queueView
}

// linkViewOf 的调用方要拿着这个会话的 talk（见 hostLine）：读到的会话和队伍才对得上。
func (h *ho) linkViewOf(conf store.Hostower, id string, c *hostower.LinkChat) linkView {
	base := conf.URL
	v := linkView{LinkChat: c, Waits: []linkWait{}, URL: chatURL(base, c.ID), queueView: h.queueOf(h.line(base, c.ID))}
	if (id == "" || c.ID == id) && h.o.Store.Watched() == conf {
		v.MessageIDs = h.messageIDs(conf, c)
	}
	for _, x := range c.Waits {
		v.Waits = append(v.Waits, linkWait{x, approveURL(base, x.ID)})
	}
	return v
}

func (h *ho) linkAgents(w http.ResponseWriter, r *http.Request) {
	c, base := h.link(w)
	if c == nil {
		return
	}
	list, can, err := c.ChatAgents(r.Context())
	if err != nil {
		linkFail(w, err)
		return
	}
	h.team.set(base, list)
	type agent struct {
		hostower.ChatAgent
		Own bool   `json:"own"`           // 和直接连在 Aleph 上的是同一个；智能体是它就在直接连着的那个 Hermes 里，能直接和它说话
		URL string `json:"url,omitempty"` // 智能体在 Hostower 里的设定页：删在那里，旧一点的 Hostower 改也在那里
		// LeadURL 打开 Hostower 里指定主 Agent 的弹窗、选好这个智能体；这里不能指定。已经是主 Agent 的、那边的版本还不支持的没有。
		LeadURL string `json:"lead_url,omitempty"`
	}
	hosts, out := h.o.Store.AgentHosts(), make([]agent, len(list))
	for i, a := range list {
		a.ProactiveID = "" // 只在服务器核对投递目标时使用
		out[i] = agent{ChatAgent: a, Own: a.Host != "" && hosts[a.Kind] == a.Host}
		if a.Profile != "" {
			out[i].URL = base + "/agents?view=bot&id=" + url.QueryEscape(a.Host+"/"+a.Profile)
			if !a.Lead && can.LeadSet != nil {
				out[i].LeadURL = base + "/agents?view=team&lead=" + url.QueryEscape(a.Host+"/"+a.Kind+"/"+a.Profile)
			}
		}
	}
	v := map[string]any{"agents": out, "names": can.Names, "edit_bots": can.EditBots}
	if can.LeadSet != nil {
		v["lead_set"] = *can.LeadSet
	}
	if slices.ContainsFunc(list, func(a hostower.ChatAgent) bool { return a.Kind == "hermes" && a.Container }) {
		// new_bots：能直接在这里建；旧一点的 Hostower 不行，只能打开它的新建页
		v["new_bots"], v["new_bot"] = can.NewBots, base+"/agents?view=bot"
	}
	writeJSON(w, http.StatusOK, v)
}

// linkMerge 把直接连在 Aleph 上的 Agent 和 Hostower 里的同一个合并，或者分开。只改 Aleph 怎么列，不碰 Hostower。
func (h *ho) linkMerge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		hostower.Peer
		On bool `json:"on"`
	}
	if h.locked(w) || !readJSON(w, r, &in) {
		return
	}
	if !okPeer(in.Peer) || in.Profile != "" {
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
		return
	}
	host := in.Host
	if !in.On {
		host = ""
	}
	switch ok, err := h.o.Store.SetAgentHost(in.Kind, host); {
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
	case !ok:
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

func (h *ho) linkModels(w http.ResponseWriter, r *http.Request) {
	p := peerOf(r.URL.Query())
	if !okPeer(p) {
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
		return
	}
	conf, ok := h.linkConfig(w)
	if !ok {
		return
	}
	c := hostower.New(conf.URL, "", conf.ChatToken)
	m, err := c.ChatModels(r.Context(), p)
	if err != nil {
		linkFail(w, err)
		return
	}
	if p.Kind == "hermes" && m.Caps == nil {
		h.completeModels(r.Context(), conf, p, m)
	}
	if conf != h.o.Store.Watched() {
		targetInvalid(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, m)
}

func (h *ho) linkChats(w http.ResponseWriter, r *http.Request) {
	c, base := h.link(w)
	if c == nil {
		return
	}
	list, groups, err := c.Chats(r.Context())
	if err != nil {
		linkFail(w, err)
		return
	}
	type brief struct {
		hostower.LinkBrief
		URL string `json:"url,omitempty"`
	}
	out := make([]brief, len(list))
	for i, b := range list {
		out[i] = brief{b, chatURL(base, b.ID)}
	}
	writeBig(w, r, map[string]any{"chats": out, "groups": groups})
}

const (
	maxLinkTitle = 80 // 会话名最长多少个字
	maxLinkGroup = 40 // 群名最长多少个字
)

// linkTitle 给存在 Hostower 的会话改名，那边看到的也是新名字。
func (h *ho) linkTitle(w http.ResponseWriter, r *http.Request) {
	id, ok := linkID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title string `json:"title"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Title = strings.Join(strings.Fields(in.Title), " ")
	if n := utf8.RuneCountInString(in.Title); n == 0 || n > maxLinkTitle {
		writeErr(w, http.StatusBadRequest, "bad_title", "标题不能为空，最长 80 个字。")
		return
	}
	c, _ := h.link(w)
	if c == nil {
		return
	}
	title, err := c.Retitle(r.Context(), id, in.Title)
	if err != nil {
		linkFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"title": title})
}

// linkGroup 给几个助手的群起名或改名，名字存在 Hostower；空的是回到写成员的名字。
func (h *ho) linkGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Peers []hostower.Peer `json:"peers"`
		Name  string          `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if utf8.RuneCountInString(in.Name) > maxLinkGroup {
		writeErr(w, http.StatusBadRequest, "bad_group_name", "群名最长 40 个字。")
		return
	}
	if len(in.Peers) < 2 || len(in.Peers) > maxLinkAgents || slices.ContainsFunc(in.Peers, func(p hostower.Peer) bool { return !okPeer(p) }) {
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
		return
	}
	c, _ := h.link(w)
	if c == nil {
		return
	}
	name, err := c.NameGroup(r.Context(), in.Peers, in.Name)
	if err != nil {
		linkFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name})
}

func (h *ho) linkChat(w http.ResponseWriter, r *http.Request) {
	id, ok := linkID(w, r)
	if !ok {
		return
	}
	conf, ok := h.linkConfig(w)
	if !ok {
		return
	}
	c := hostower.New(conf.URL, "", conf.ChatToken)
	ln := h.line(conf.URL, id)
	ln.talk.RLock()
	v, err := c.Chat(r.Context(), id)
	if err != nil {
		ln.talk.RUnlock()
		linkFail(w, err)
		return
	}
	view := h.linkViewOf(conf, id, v)
	ln.talk.RUnlock()
	if !v.Busy() {
		ln.nudge()
	}
	writeBig(w, r, map[string]any{"chat": view}) // 没答完时页面每隔几秒就读一次整段
}

// linkSend 发一条消息，没有会话编号时新开一个。上一条还没答完时替它排着，返回里的 queued 是 true，只带队伍、不带会话。
func (h *ho) linkSend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID       string          `json:"id"` // 页面给这一条起的编号；没收到回应再发一次时用同一个，不会发成两条
		Chat     string          `json:"chat"`
		Agents   []hostower.Peer `json:"agents"`
		To       []hostower.Peer `json:"to"` // 群聊里只要哪几个回答
		Text     string          `json:"text"`
		Write    bool            `json:"write"`
		Provider string          `json:"provider"`
		Model    string          `json:"model"`
		Effort   string          `json:"effort"`
		First    bool            `json:"first"` // 要排队的话排在最前面，见 chat.send
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.ID == "" {
		in.ID = randomID("m_")
	} else if !msgIDRe.MatchString(in.ID) {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求内容不是合法的 JSON。")
		return
	}
	if n := utf8.RuneCountInString(in.Text); n == 0 || n > maxLinkText {
		writeErr(w, http.StatusBadRequest, "bad_message", "消息不能为空，也不能太长。")
		return
	}
	if max(len(in.Provider), len(in.Model), len(in.Effort)) > 200 {
		writeErr(w, http.StatusBadRequest, "bad_model", "选的模型或思考强度不对。")
		return
	}
	m := hostower.LinkMessage{Chat: in.Chat, Text: in.Text, Write: in.Write, Provider: in.Provider, Model: in.Model, Effort: in.Effort}
	if in.Chat != "" {
		if !okLinkID(in.Chat) {
			writeErr(w, http.StatusBadRequest, "bad_id", "会话编号不对。")
			return
		}
	} else {
		for _, p := range in.Agents {
			if !okPeer(p) {
				m.Agents = nil
				break
			}
			m.Agents = append(m.Agents, p.Key())
		}
		if len(m.Agents) == 0 || len(m.Agents) > maxLinkAgents {
			writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
			return
		}
	}
	for _, p := range in.To {
		if !okPeer(p) || len(in.To) > maxLinkAgents {
			writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
			return
		}
		m.To = append(m.To, p.Key())
	}
	conf, ok := h.linkConfig(w)
	if !ok {
		return
	}
	c, base := hostower.New(conf.URL, "", conf.ChatToken), conf.URL
	// 页面断开了也要等到结果：消息这时候多半已经发出去了。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 40*time.Second)
	defer cancel()
	ln := h.line(base, in.Chat)
	ln.talk.Lock()
	defer ln.talk.Unlock()
	if id := h.heardAt(ln, conf, in.ID); id != "" { // 上一次已经收下了，只是回应没送到
		v, err := c.Chat(ctx, id)
		if err != nil {
			linkFail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"chat": h.linkViewOf(conf, id, v)})
		return
	}
	q := store.HostQueued{ID: in.ID, Text: m.Text, Write: m.Write, Provider: m.Provider, Model: m.Model, Effort: m.Effort, To: m.To, At: time.Now().Unix()}
	if len(h.waiting(ln)) > 0 { // 前面还有排着的：接在后面，停着的也跟着接着发
		h.linkQueue(w, ln, q, in.First, true)
		return
	}
	v, warn, err := h.sendLinked(ctx, c, conf, m, true)
	if err != nil {
		if status, _ := linkWhy(err); status == http.StatusConflict && in.Chat != "" && h.queue != nil {
			h.linkQueue(w, ln, q, false, false)
			return
		}
		linkFail(w, err)
		return
	}
	h.hear(conf, in.ID, m, v, warn)
	out := map[string]any{"chat": h.linkViewOf(conf, in.Chat, v)}
	if warn != "" {
		out["warning"] = "Hostower：" + warn
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *ho) linkStop(w http.ResponseWriter, r *http.Request) {
	id, ok := linkID(w, r)
	if !ok {
		return
	}
	conf, ok := h.linkConfig(w)
	if !ok {
		return
	}
	c := hostower.New(conf.URL, "", conf.ChatToken)
	ln := h.line(conf.URL, id)
	ln.talk.RLock()
	defer ln.talk.RUnlock()
	v, err := c.Stop(r.Context(), id)
	if err != nil {
		linkFail(w, err)
		return
	}
	if !v.Busy() {
		ln.nudge()
	}
	writeJSON(w, http.StatusOK, map[string]any{"chat": h.linkViewOf(conf, id, v)})
}

// ---------- 文件 ----------

type linkFile struct {
	key, name, typ string
	data           []byte
	at             time.Time
}

// linkFiles 是刚从 Hostower 取来的文件（chat.pages 用它放正在预览的网页代码），只在内存里，linkFileTTL 以后丢掉。
// 看一个文件浏览器会来问好几次（先问类型，再取内容；放视频时一段一段地取），不能每次都让 Hostower 到主机上重读一遍。
type linkFiles struct {
	mu   sync.Mutex
	list []*linkFile // 旧的在前
}

func (c *linkFiles) get(key string) *linkFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range c.list {
		if f.key == key && time.Since(f.at) < linkFileTTL {
			return f
		}
	}
	return nil
}

func (c *linkFiles) put(f *linkFile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	total := len(f.data)
	keep := []*linkFile{f}
	for i := len(c.list) - 1; i >= 0; i-- { // 从新的开始留，放不下的旧的丢掉
		x := c.list[i]
		if total += len(x.data); x.key == f.key || total > maxLinkFiles || time.Since(x.at) >= linkFileTTL {
			total -= len(x.data)
			continue
		}
		keep = append([]*linkFile{x}, keep...)
	}
	c.list = keep
	time.AfterFunc(linkFileTTL, func() { c.drop(f) })
}

func (c *linkFiles) drop(f *linkFile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, x := range c.list {
		if x == f {
			c.list = append(c.list[:i:i], c.list[i+1:]...)
			return
		}
	}
}

func (c *linkFiles) clear() {
	c.mu.Lock()
	c.list = nil
	c.mu.Unlock()
}

// linkFile 发出回复里提到的一个文件。带 info=1 时只回它叫什么、多大、是什么类型，页面据此决定怎么显示。
func (h *ho) linkFile(w http.ResponseWriter, r *http.Request) {
	id, ok := linkID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p, at := peerOf(q), q.Get("path")
	turn, err := strconv.Atoi(q.Get("turn"))
	if err != nil || turn < 0 || !okPeer(p) || at == "" || len(at) > 1024 {
		writeErr(w, http.StatusBadRequest, "bad_file", "文件的位置不对。")
		return
	}
	c, base := h.link(w)
	if c == nil {
		return
	}
	key := strings.Join([]string{base, id, strconv.Itoa(turn), p.Host, p.Kind, p.Profile, at}, "\x00")
	f := h.files.get(key)
	if f == nil {
		h.mu.Lock()
		gen := h.gen
		h.mu.Unlock()
		data, err := c.ChatFile(r.Context(), id, turn, p, at)
		if err != nil {
			linkFail(w, err)
			return
		}
		name := path.Base(at)
		f = &linkFile{key: key, name: name, typ: fileType(name, data), data: data, at: time.Now()}
		h.mu.Lock()
		if gen == h.gen { // 取的时候换了连接就不留
			h.files.put(f)
		}
		h.mu.Unlock()
	}
	if q.Get("info") == "1" {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"name": f.name, "size": len(f.data), "type": f.typ})
		return
	}
	if f.typ == "text/html" && q.Has("page") {
		servePage(w, r, f.name, f.data)
		return
	}
	fileHeaders(w.Header(), f.name, f.typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.data))
}
