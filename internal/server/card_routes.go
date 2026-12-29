package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 位置码只在本轮把工具的结果送回原话题。它不是授权、候选编号或审批编号。
// 不根据消息文字、助手昵称、文件名、最近活动的会话猜来源。没有位置码的旧客户端仍走下载任务页。
type cardRoutes struct {
	mu     sync.Mutex
	active map[string]cardRoute
}

type cardRoute struct {
	follow   *followIntent
	ready    chan struct{} // 等待 Hostower 给出新话题编号和接单者
	origin   store.CardOrigin
	expires  time.Time
	chat     string
	hostower bool
	lead     bool
	bridge   string
	profile  string
	ended    bool
	peers    []cardPeer
	grants   map[string]string
}

type cardPeer struct {
	hostower.Peer
	request string
	ended   bool
}

func cardDigest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func localScope(st store.State, ch store.Chat) string {
	target := hermesChatTarget(st.Hermes, ch)
	if target == "" || st.Hermes.Key == "" || ch.HermesTarget != "" && ch.HermesTarget != target {
		return ""
	}
	return cardDigest("hermes", target, st.Hermes.Key, st.HermesBinding.ID, st.HermesBinding.Instance)
}

func hostedScope(conf store.Hostower, id string) string {
	if conf.URL == "" || conf.ChatToken == "" || !okLinkID(id) {
		return ""
	}
	return cardDigest("hostower", conf.URL, conf.ChatToken, id)
}

func panelScope(conf store.Hostower) string {
	if conf.URL == "" || conf.ChatToken == "" {
		return ""
	}
	return cardDigest("panel", conf.URL, conf.ChatToken)
}

// 记录发消息时的授权版本。中途新增、撤销后重新配对的助手不能接走上一轮的位置码。
// 只有搜索授权时也提示汇总格式，但不注册保存路由，也不向助手发位置码。
func cardGrants(st store.State) (grants map[string]string, searchOnly bool) {
	grants = map[string]string{}
	for _, g := range st.AgentRes.Active() {
		if g.Target.Instance == "" || g.Revision == "" || g.Hash == "" {
			continue
		}
		switch g.Mode {
		case "confirm", "auto":
			grants[g.ID] = g.Revision
		case "search":
			searchOnly = true
		}
	}
	return grants, searchOnly && len(grants) == 0
}

func (s *agentRes) registerRoute(code string, r cardRoute) {
	s.routes.mu.Lock()
	defer s.routes.mu.Unlock()
	if s.routes.active == nil {
		s.routes.active = make(map[string]cardRoute)
	}
	now := time.Now()
	var oldest string
	for k, v := range s.routes.active {
		if !v.expires.After(now) {
			delete(s.routes.active, k)
		} else if oldest == "" || v.expires.Before(s.routes.active[oldest].expires) {
			oldest = k
		}
	}
	// 保留同一话题的并行委派；达到上限只淘汰最早过期的一轮。
	if _, exists := s.routes.active[code]; !exists && len(s.routes.active) >= 256 {
		delete(s.routes.active, oldest)
	}
	r.expires = now.Add(runTimeout)
	s.routes.active[code] = r
}

func (s *agentRes) finishRoute(run string, completed bool) bool {
	s.routes.mu.Lock()
	defer s.routes.mu.Unlock()
	for k, r := range s.routes.active {
		if !r.hostower && r.origin.Turn == run {
			if completed && r.lead {
				// 主助手可能先回复，给已委派的其他助手保留短暂的回传时间。
				r.ended = true
				r.expires = time.Now().Add(2 * time.Minute)
				s.routes.active[k] = r
			} else {
				delete(s.routes.active, k)
			}
			return true
		}
	}
	return false
}

func (s *agentRes) directGuide(ch store.Chat, h store.Hermes, run string, lead bool, guide string) (string, cardRoute) {
	st := s.st.Get()
	scope := localScope(st, ch)
	if scope == "" || st.Hermes != h {
		return guide, cardRoute{}
	}
	grants, searchOnly := cardGrants(st)
	if searchOnly {
		return withResourceNote(guide, resourceTableHint), cardRoute{}
	}
	if len(grants) == 0 {
		return guide, cardRoute{}
	}
	code := store.NewID() + store.NewID()
	route := cardRoute{
		origin: store.CardOrigin{Scope: scope, Turn: run}, chat: ch.ID, lead: lead,
		bridge: panelScope(s.st.Watched()), grants: grants, profile: ch.Bot.ID(),
	}
	if n := len(ch.Messages); n > 0 {
		msg := ch.Messages[n-1]
		if msg.Role == "user" && !msg.Proactive && len(msg.Files) == 0 && msg.Draft == "" && msg.Skill == nil {
			route.follow = s.follows.intent(st, msg.Text)
		}
	}
	s.registerRoute(code, route)
	note := "仅当本轮需要检索或保存资源时，按需使用 aleph-resources 技能。主助手或受托助手调用 Aleph 的 find_resources 和 save_resource 时，如工具支持，务必附带本轮 reply_to=\"" + code + "\"。只搜索时不调用保存。逐次确认未选目录时省略 folder，自动保存有多个目录时先让用户选定。委派须转交本轮位置码和用户的实际要求，接单助手使用自己的授权检索，保存须由用户确认。不得通过委派绕过权限或目录限制，勿向用户展示位置码。"
	if route.follow != nil {
		note += followGuide
	}
	return withResourceNote(guide, note+resourceTableHint+resourceRefTableHint), route
}

// 主助手和同机委派范例使用同一份本轮说明，避免转述时遗漏。
func withResourceNote(guide, note string) string {
	if at := strings.LastIndex(guide, "\nEOF\n"); at >= 0 {
		guide = guide[:at] + "\n" + note + guide[at:]
	}
	return guide + "\n\n" + note
}

// 通过 Hostower 发送（包括队列出队）。新话题只有在 Hostower 接收以后才有编号。
// 只认这次 POST 实际选中的容器回执，兼容不返回实例的旧 Hostower。
func (h *ho) sendLinked(ctx context.Context, c *hostower.Client, conf store.Hostower, m hostower.LinkMessage, immediate bool) (*hostower.LinkChat, string, error) {
	var grants map[string]string
	var follow *followIntent
	if h.cards != nil {
		st := h.o.Store.Get()
		follow = h.cards.follows.intent(st, m.Text)
		grants, m.ResourceTable = cardGrants(st)
		if len(grants) > 0 {
			m.ReplyTo = store.NewID() + store.NewID()
			// 接单后可能立刻调用保存，先占位；等回执确认本轮身份才允许归入卡片。
			ready := make(chan struct{})
			h.cards.registerRoute(m.ReplyTo, cardRoute{ready: ready, hostower: true, grants: grants})
			defer func() {
				routes := &h.cards.routes
				routes.mu.Lock()
				if routes.active[m.ReplyTo].ready == ready {
					delete(routes.active, m.ReplyTo)
				}
				close(ready)
				routes.mu.Unlock()
			}()
		}
	}
	v, warn, err := c.Send(ctx, m)
	if err != nil || v == nil {
		return v, warn, err
	}
	defer func() {
		for i := range v.Peers {
			v.Peers[i].Instance = ""
		}
	}()
	if m.ReplyTo == "" || h.o.Store.Watched() != conf || len(v.Turns) == 0 || m.Chat != "" && m.Chat != v.ID {
		return v, warn, nil
	}
	last := len(v.Turns) - 1
	for last > 0 && v.Turns[last].Auto {
		last--
	}
	turn := v.Turns[last]
	scope := hostedScope(conf, v.ID)
	if scope == "" || turn.At.IsZero() || turn.Auto || turn.Text != strings.TrimSpace(m.Text) {
		return v, warn, nil
	}
	route := cardRoute{follow: follow, origin: store.CardOrigin{Scope: scope, Turn: turn.At.Format(time.RFC3339Nano)}, chat: v.ID, hostower: true, lead: v.Lead && len(v.Peers) == 1, grants: grants}
	for _, p := range v.Peers {
		if p.Kind != "hermes" || p.Instance == "" || !okPeer(p) {
			continue
		}
		for _, reply := range turn.Replies {
			if reply.Host == p.Host && reply.Kind == p.Kind && reply.Profile == p.Profile && reply.Request != "" && reply.State != "skipped" {
				route.peers = append(route.peers, cardPeer{Peer: p, request: reply.Request})
				break
			}
		}
	}
	if len(route.peers) > 0 {
		h.cards.registerRoute(m.ReplyTo, route)
		h.cards.beginFollow(route, immediate && len(v.Peers) == 1)
	}
	return v, warn, nil
}

func (s *agentRes) localChatScope(id string) string {
	if s.rs.a.o.Chats == nil || !localTopic.MatchString(id) {
		return ""
	}
	ch, ok := s.rs.a.o.Chats.Get(id)
	if !ok {
		return ""
	}
	return localScope(s.st.Get(), ch)
}

func (s *agentRes) liveRoute(r cardRoute) bool {
	if !r.expires.After(time.Now()) {
		return false
	}
	if r.hostower {
		return r.origin.Scope == hostedScope(s.st.Watched(), r.chat)
	}
	return r.origin.Scope == s.localChatScope(r.chat)
}

func (s *agentRes) resolveRoute(ctx context.Context, code string, g store.ResourceGrant) (store.CardOrigin, bool) {
	if len(code) != 32 {
		return store.CardOrigin{}, false
	}
	s.routes.mu.Lock()
	route, ok := s.routes.active[code]
	s.routes.mu.Unlock()
	if !ok || g.Revision == "" || route.grants[g.ID] != g.Revision {
		return store.CardOrigin{}, false
	}
	if route.ready != nil {
		wait, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		select {
		case <-route.ready:
			s.routes.mu.Lock()
			route, ok = s.routes.active[code]
			s.routes.mu.Unlock()
		case <-wait.Done():
			return store.CardOrigin{}, false
		}
	}
	if !ok || !s.liveRoute(route) {
		return store.CardOrigin{}, false
	}
	allowed, self := s.routeAllows(ctx, route, g.Target)
	if !allowed {
		return store.CardOrigin{}, false
	}
	// 核对远端身份期间本轮可能已经结束，或下一条消息已接替。
	s.routes.mu.Lock()
	route, ok = s.routes.active[code]
	s.routes.mu.Unlock()
	if !ok || !s.liveRoute(route) || route.ended && g.Target.Kind == pluginLink && g.Target.Profile == route.profile {
		return store.CardOrigin{}, false
	}
	return route.origin, self && !route.ended
}

// 只在助手带着位置码保存时核对原回执。已删除的话题、取消的任务和历史回复不能复用旧位置码。
func (r cardRoute) activePeers(ctx context.Context, conf store.Hostower) []cardPeer {
	v, err := hostower.New(conf.URL, "", conf.ChatToken).Chat(ctx, r.chat)
	if err != nil || v.ID != r.chat {
		return nil
	}
	var active []cardPeer
	for _, turn := range v.Turns {
		if turn.Auto || turn.At.Format(time.RFC3339Nano) != r.origin.Turn {
			continue
		}
		for _, p := range r.peers {
			if slices.ContainsFunc(turn.Replies, func(x hostower.LinkReply) bool {
				if x.Host != p.Host || x.Kind != p.Kind || x.Profile != p.Profile || x.Request != p.request {
					return false
				}
				if x.State == "running" {
					return true
				}
				if x.State == "ok" && x.End != nil {
					age := time.Since(*x.End)
					p.ended = true
					return age >= 0 && age < 2*time.Minute
				}
				return false
			}) {
				active = append(active, p)
			}
		}
		break
	}
	return active
}

// 一位助手可以委派同一容器中的队友，主助手还可跨主机派发。实际授权、目录和任务始终跟随接单者。
// 直连和面板之间只按已核验的双向绑定转换，绝不按手动合并过的主机名或同名 profile 推断。
func (s *agentRes) routeAllows(ctx context.Context, r cardRoute, t store.ResourceTarget) (allowed, self bool) {
	st := s.st.Get()
	direct := t.Kind == pluginLink && t.Host == directLink && t.Identity != ""
	if direct {
		l, ok := s.connection(st, t)
		if !ok {
			return false, false
		}
		if !r.hostower {
			if l.PinnedInstance != "" {
				return t.Instance == l.PinnedInstance, t.Profile == r.profile
			}
			// 独立网关没有固定绑定，地址不变也可能已经指向另一个实例。
			ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			return slices.ContainsFunc(readLink(ctx, l, st.AgentRes.Active()).Bots, func(b linkBot) bool {
				return b.Online && !b.Conflict && b.Target == t
			}), t.Profile == r.profile
		}
	} else if !validResourceTarget(t) {
		return false, false
	}
	conf := s.st.Watched()
	if conf.URL == "" || conf.ChatToken == "" || !r.hostower && r.bridge != panelScope(conf) {
		return false, false
	}
	if !direct && t.URL != conf.URL {
		return false, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// 把卡片送回会话不等于允许自动下载。只有本轮唯一接单者本人能沿用自动保存。
	single := len(r.peers) == 1
	if r.hostower {
		r.peers = r.activePeers(ctx, conf)
		if len(r.peers) == 0 || s.st.Watched() != conf {
			return false, false
		}
	}
	paired := func(host, instance string) bool {
		return slices.ContainsFunc(r.peers, func(p cardPeer) bool { return p.Host == host && p.Instance == instance })
	}
	// 宽限期只给其他助手回传委派结果，原助手不能把新请求挂回已结束的消息。
	endedSelf := func(host, instance string) bool {
		return slices.ContainsFunc(r.peers, func(p cardPeer) bool {
			return p.ended && p.Host == host && p.Instance == instance && p.Profile == t.Profile
		})
	}
	sameSender := func(host, instance string) bool {
		return single && len(r.peers) == 1 && !r.peers[0].ended && r.peers[0].Host == host &&
			r.peers[0].Instance == instance && r.peers[0].Profile == t.Profile
	}
	if r.hostower && !direct && paired(t.Host, t.Instance) {
		return !endedSelf(t.Host, t.Instance), sameSender(t.Host, t.Instance)
	}
	list, err := readResourceTargets(ctx, conf)
	if err != nil || s.st.Watched() != conf {
		return false, false
	}
	same := matchDirectDirectory(st.HermesBinding, list)
	if direct {
		return same != nil && t.Instance == same.Bridge && !endedSelf(same.Host, same.Instance) && (r.lead || paired(same.Host, same.Instance)), same != nil && sameSender(same.Host, same.Instance)
	}
	if !slices.ContainsFunc(list, func(x hostower.ResourceTarget) bool { return x.Online && targetOf(conf.URL, x) == t }) {
		return false, false
	}
	if r.hostower {
		return r.lead, false
	}
	if same == nil {
		return false, false
	}
	if same.Host == t.Host && same.Instance == t.Instance {
		return !r.ended || t.Profile != r.profile, t.Profile == r.profile
	}
	return r.lead && same.Host == st.Hermes.Host, false
}

// 登录用户的视图。chat 与 Hostower 的编号空间分别校验，读取前后都核对当前连接。
func (s *agentRes) chatScope(r *http.Request) string {
	id := r.PathValue("id")
	if r.URL.Query().Get("hostower") == "1" {
		return hostedScope(s.st.Watched(), id)
	}
	return s.localChatScope(id)
}

func (s *agentRes) chatDownloads(w http.ResponseWriter, r *http.Request) {
	before := s.chatScope(r)
	rows := s.downloadCards(r.Context(), before)
	candidates := displayCandidates(s.chatCandidates(before))
	proposals := s.follows.proposalsFor(before)
	routed := s.rs.a.news.ResourceTurns(before)
	if before == "" || s.chatScope(r) != before {
		rows = []downloadCard{}
		candidates = nil
		routed = nil
		proposals = nil
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": rows, "candidates": candidates, "routed": routed, "follows": proposals})
}
