package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 经 Hostower 的会话也能连着发消息：上一条没答完时那边不收新的（409），Aleph 替它排着，隔几秒去看一次，答完了就照常发下一条。
// 用的还是同一个会话令牌、同一个接口，判级、审批、次数限制都由 Hostower 照旧管。
//   - 没有排着的就不多问一次：只有上一条真的没答完，才会开始隔几秒看一次（drain）。
//   - 上一条没做成、那边报错、令牌没了、会话删了，都停在那里写明原因，等你点“接着发”，不会一直重试。
//   - 排着的几条存在数据目录里（store.HostQueue）；Aleph 重启以后先停着，不知道你还要不要发。

// linkPoll 是一开始隔多久看一次，等久了会放慢。
var linkPoll = 4 * time.Second

const (
	linkMisses = 3   // 连着几次没读到会话就停住
	maxHeard   = 200 // 记住最近多少条已经收下的
)

// hostLine 是经 Hostower 的一个会话里排着的队伍。
type hostLine struct {
	base, id string
	// talk 保证页面看到的会话和队伍是同一刻的：往会话里发一条、改队伍时独占，读会话时共用。
	// 不这样的话，刚发出去的那一条可能会话里已经有了、队里也还在。
	talk sync.RWMutex
	poke chan struct{} // 刚看到它答完了，不用等到下一次

	// 下面几项由 ho.mu 护着。
	on   bool     // 有 drain 在等着发
	held *refusal // 为什么停着
	// 上一次发的时候没等到回应，不知道那边收下没有：记着发之前会话里有几条，接着发时先看看是不是已经在里面了。
	unsure string
	turns  int
}

// heardID 用来去重。只有明确收到单聊的发送回执时，才能把这条消息和回复对上。
type heardID struct {
	id, chat, scope string
	turn            linkReceipt
}

type linkReceipt struct {
	host, kind, profile, request string
	at                           time.Time
	text                         [sha256.Size]byte
}

// 只认同一个助手的单独回复。定时工作、主动消息和汇总不属于本人发出的回合。
func receiptOf(c *hostower.LinkChat, t hostower.LinkTurn) linkReceipt {
	if len(c.Peers) != 1 || !okPeer(c.Peers[0]) || t.Auto || t.Proactive || t.Summary || len(t.To) != 0 || t.At.IsZero() || len(t.Replies) != 1 {
		return linkReceipt{}
	}
	p, r := c.Peers[0], t.Replies[0]
	if r.Host != p.Host || r.Kind != p.Kind || r.Profile != p.Profile || !okLinkID(r.Request) ||
		(r.State != "pending" && r.State != "running" && r.State != "ok") {
		return linkReceipt{}
	}
	return linkReceipt{p.Host, p.Kind, p.Profile, r.Request, t.At.UTC(), sha256.Sum256([]byte(t.Text))}
}

// 同一个请求编号出现多次时，无法判断编号对应哪一条。
func requestTurns(c *hostower.LinkChat) map[string]int {
	turns := make(map[string]int)
	for i, t := range c.Turns {
		for _, r := range t.Replies {
			if _, seen := turns[r.Request]; seen {
				turns[r.Request] = -1
			} else {
				turns[r.Request] = i
			}
		}
	}
	return turns
}

// queueView 是页面看到的队伍。Held 是停着的原因：hold 开头的几个，或者一个错误代码，HeldText 是它的说明。
type queueView struct {
	Queue    []store.HostQueued `json:"queue,omitempty"`
	Held     string             `json:"held,omitempty"`
	HeldText string             `json:"held_text,omitempty"`
}

func (h *ho) line(base, id string) *hostLine {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := base + "\x00" + id
	ln := h.lines[k]
	if ln == nil {
		ln = &hostLine{base: base, id: id, poke: make(chan struct{}, 1)}
		h.lines[k] = ln
	}
	return ln
}

func (ln *hostLine) nudge() {
	select {
	case ln.poke <- struct{}{}:
	default:
	}
}

func (h *ho) waiting(ln *hostLine) []store.HostQueued {
	if h.queue == nil || ln.id == "" {
		return nil
	}
	return h.queue.List(ln.base, ln.id)
}

func (h *ho) queueOf(ln *hostLine) queueView {
	v := queueView{Queue: h.waiting(ln)}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case len(v.Queue) == 0 || ln.on:
	case ln.held == nil:
		v.Held = holdRestart
	default:
		v.Held, v.HeldText = ln.held.code, ln.held.text
	}
	return v
}

// idle 报告没有等着发的。停住的不算：升级以后照样停在那里。
func (h *ho) idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ln := range h.lines {
		if ln.on {
			return false
		}
	}
	return true
}

func (h *ho) hear(conf store.Hostower, id string, m hostower.LinkMessage, c *hostower.LinkChat, warn string) {
	chat := m.Chat
	if chat == "" && c != nil {
		chat = c.ID
	}
	x := heardID{id: id, chat: chat, scope: hostedScope(conf, chat)}
	// 只认发送接口返回的最后一轮。断线后按正文推测已送达的，只去重，不补回执。
	if c != nil && c.ID == chat && warn == "" && len(c.Turns) > 0 && len(m.To) == 0 {
		t := c.Turns[len(c.Turns)-1]
		if turn := receiptOf(c, t); turn.request != "" && t.Text == m.Text && requestTurns(c)[turn.request] >= 0 &&
			(m.Chat != "" || len(m.Agents) == 1 && m.Agents[0] == c.Peers[0].Key()) {
			x.turn = turn
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.heard = append(h.heard, x)
	if n := len(h.heard) - maxHeard; n > 0 {
		h.heard = slices.Delete(h.heard, 0, n)
	}
}

// 每次读会话都重新核对回执。只返回页面发过来的编号，不把回执本身交给页面。
func (h *ho) messageIDs(conf store.Hostower, c *hostower.LinkChat) map[string]string {
	scope := hostedScope(conf, c.ID)
	if scope == "" || len(c.Peers) != 1 {
		return nil
	}
	receipts := make(map[string]heardID)
	h.mu.Lock()
	for _, x := range h.heard {
		req := x.turn.request
		if x.scope != scope || req == "" {
			continue
		}
		if _, seen := receipts[req]; seen {
			x = heardID{} // 两条消息都声称对应同一个请求，哪一条都不认。
		}
		receipts[req] = x
	}
	h.mu.Unlock()
	if len(receipts) == 0 {
		return nil
	}
	turns := requestTurns(c)
	out := make(map[string]string)
	for req, x := range receipts {
		if i, ok := turns[req]; x.id != "" && ok && i >= 0 && receiptOf(c, c.Turns[i]) == x.turn {
			out[req] = x.id
		}
	}
	return out
}

// heardAt 是已经收下的这一条在哪个会话里，没收下过是空的。
func (h *ho) heardAt(ln *hostLine, conf store.Hostower, id string) string {
	if slices.ContainsFunc(h.waiting(ln), func(q store.HostQueued) bool { return q.ID == id }) {
		return ln.id
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, x := range h.heard {
		if x.id == id && (ln.id == "" || x.chat == ln.id) && x.scope == hostedScope(conf, x.chat) {
			return x.chat
		}
	}
	return ""
}

// linkQueue 把一条排进队里。now 是不用再等上一条，马上就试着发。调用方独占着 ln.talk。
func (h *ho) linkQueue(w http.ResponseWriter, ln *hostLine, q store.HostQueued, first, now bool) {
	if len(h.waiting(ln)) >= store.MaxQueued {
		writeErr(w, http.StatusConflict, "queue_full", "已经排了 10 条，等它答完几条再发。")
		return
	}
	if err := h.queue.Edit(ln.base, ln.id, func(l []store.HostQueued) []store.HostQueued {
		if first {
			return slices.Insert(l, 0, q)
		}
		return append(l, q)
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	h.start(ln, now)
	writeJSON(w, http.StatusOK, struct {
		Queued bool `json:"queued"`
		queueView
	}{true, h.queueOf(ln)})
}

// start 让队伍开始往下走，已经在走的不管。
func (h *ho) start(ln *hostLine, now bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ln.on {
		return
	}
	ln.on, ln.held = true, nil
	select {
	case <-ln.poke: // 以前留下的，不算
	default:
	}
	go h.drain(ln, now)
}

func (h *ho) stopLine(ln *hostLine, why *refusal) {
	h.mu.Lock()
	ln.on, ln.held = false, why
	h.mu.Unlock()
}

// drain 守着一个会话：上一条答完就发下一条，发完了、停住了就走。now 是不用先等。
func (h *ho) drain(ln *hostLine, now bool) {
	misses, again := 0, now // again 到真的读到一次会话为止：点了“接着发”，头一下没读到也还算数
	full := false           // 那边说这一分钟问得太多了
	for n := 0; ; n++ {
		if !now {
			pause := linkPoll
			switch {
			case full:
				pause *= 15 // 次数是按分钟算的，歇够一分钟再问；还照 4 秒一次地问，三次就白白停住了
			case n > 15:
				pause *= 3 // 等了一分多钟，多半要很久（或者在等你批准）
			}
			select {
			case <-ln.poke:
			case <-time.After(pause):
			}
		}
		now = false
		sent, miss, over := h.step(ln, again)
		full = miss != nil && miss.code == "hostower_too_many"
		switch {
		case over:
			return
		case sent:
			n, misses, again = -1, 0, false
		case miss == nil:
			misses, again = 0, false
		default:
			if misses++; misses >= linkMisses {
				ln.talk.Lock()
				h.stopLine(ln, miss)
				ln.talk.Unlock()
				return
			}
		}
	}
}

// step 看一次：上一条答完了就发排在最前面的。again 是你点了“接着发”，上一条做没做成就不管了。
// sent 是发出去了一条；miss 是这次没问到，等一会儿再试；over 是不用再等了（发完了，或者停住了）。
func (h *ho) step(ln *hostLine, again bool) (sent bool, miss *refusal, over bool) {
	stop := func(why *refusal) (bool, *refusal, bool) {
		h.stopLine(ln, why)
		return false, nil, true
	}
	conf := h.o.Store.Watched()
	if conf.URL != ln.base || conf.ChatToken == "" {
		return stop(&refusal{holdOff, ""})
	}
	c := hostower.New(conf.URL, "", conf.ChatToken)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	ln.talk.Lock()
	defer ln.talk.Unlock()
	if len(h.waiting(ln)) == 0 { // 都撤回了
		return stop(nil)
	}
	v, err := c.Chat(ctx, ln.id)
	if err != nil {
		status, why := linkWhy(err)
		if status == http.StatusTooManyRequests || status == http.StatusBadGateway && why.code != "hostower_unauthorized" && why.code != "hostower_no_link" {
			return false, &why, false
		}
		return stop(&why)
	}
	q := h.waiting(ln)[0]
	h.mu.Lock()
	unsure := ln.unsure == q.ID && len(v.Turns) > ln.turns && slices.ContainsFunc(v.Turns[ln.turns:], func(x hostower.LinkTurn) bool { // 中间可能插进来定时工作自己发的
		return !x.Auto && strings.TrimSpace(x.Text) == q.Text
	})
	h.mu.Unlock()
	m := hostower.LinkMessage{Chat: ln.id, To: q.To, Text: q.Text, Write: q.Write, Provider: q.Provider, Model: q.Model, Effort: q.Effort}
	if unsure { // 上一次其实发出去了
		h.hear(conf, q.ID, m, nil, "")
		return true, nil, h.sentOut(ln, q)
	}
	if v.Busy() {
		return false, nil, false
	}
	if !again && v.Stuck() {
		return stop(&refusal{holdFailed, ""})
	}
	h.mu.Lock()
	ln.unsure, ln.turns = q.ID, len(v.Turns)
	h.mu.Unlock()
	v, warn, err := h.sendLinked(ctx, c, conf, m, false)
	if err == nil {
		h.hear(conf, q.ID, m, v, warn)
		return true, nil, h.sentOut(ln, q)
	}
	if he := (*hostower.Error)(nil); errors.As(err, &he) && he.Status < 500 { // 那边说了没收。5xx 不算：可能是前面的代理等不及了，那边其实收下了
		h.mu.Lock()
		ln.unsure = ""
		h.mu.Unlock()
	}
	switch status, why := linkWhy(err); status {
	case http.StatusConflict: // 刚好有别的地方先发了一条
		return false, nil, false
	case http.StatusTooManyRequests:
		return false, &why, false
	default:
		return stop(&why)
	}
}

// sentOut 把发出去的那条从队里拿掉；后面没有了就收工，返回 true。
func (h *ho) sentOut(ln *hostLine, q store.HostQueued) bool {
	if err := h.queue.Edit(ln.base, ln.id, func(l []store.HostQueued) []store.HostQueued {
		return slices.DeleteFunc(l, func(x store.HostQueued) bool { return x.ID == q.ID })
	}); err != nil {
		log.Printf("记不下会话 %s 里发出去了一条：%v", ln.id, err)
		h.stopLine(ln, &refusal{holdFailed, ""}) // 再走下去会把它又发一遍
		return true
	}
	if len(h.waiting(ln)) > 0 {
		return false
	}
	h.stopLine(ln, nil)
	return true
}

// linkResume 让停住的队伍接着发。
func (h *ho) linkResume(w http.ResponseWriter, r *http.Request) {
	ln, ok := h.lineAt(w, r)
	if !ok {
		return
	}
	ln.talk.Lock()
	defer ln.talk.Unlock()
	if len(h.waiting(ln)) > 0 {
		h.start(ln, true)
	}
	writeJSON(w, http.StatusOK, h.queueOf(ln))
}

// linkWithdraw 撤回一条还没发的，把它原样还给页面，好放回输入框。
func (h *ho) linkWithdraw(w http.ResponseWriter, r *http.Request) {
	ln, ok := h.lineAt(w, r)
	if !ok {
		return
	}
	ln.talk.Lock()
	defer ln.talk.Unlock()
	reply := func(q store.HostQueued) {
		writeJSON(w, http.StatusOK, struct {
			queueView
			Item store.HostQueued `json:"item"`
		}{h.queueOf(ln), q})
	}
	key := ln.base + " " + ln.id + "/" + r.PathValue("q")
	h.mu.Lock()
	was, again := h.back.get(key)
	h.mu.Unlock()
	if again { // 上一次的回应没送到，见 lately
		reply(was)
		return
	}
	list := h.waiting(ln)
	i := slices.IndexFunc(list, func(q store.HostQueued) bool { return q.ID == r.PathValue("q") })
	if i < 0 {
		writeErr(w, http.StatusNotFound, "queue_gone", "这一条已经发出去了。")
		return
	}
	if err := h.queue.Edit(ln.base, ln.id, func(l []store.HostQueued) []store.HostQueued { return slices.Delete(l, i, i+1) }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	h.mu.Lock()
	h.back.add(key, list[i])
	h.mu.Unlock()
	reply(list[i])
}

func (h *ho) lineAt(w http.ResponseWriter, r *http.Request) (*hostLine, bool) {
	id, ok := linkID(w, r)
	if !ok {
		return nil, false
	}
	c, base := h.link(w)
	if c == nil {
		return nil, false
	}
	return h.line(base, id), true
}
