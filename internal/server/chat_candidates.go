package server

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 检索回执和原始候选共用同一份缓存。页面用独立的随机编号，没有助手编号、
// 位置码或下载链接。选中后仍须经过原授权的待确认流程。
type candidateRoute struct {
	origin     store.CardOrigin
	connection string
	card       string
	ref        string // 助手和页面都可见，只供本轮表格定位，不是点选或保存编号
	rank       int
}

func (s *agentRes) bindCandidates(origin store.CardOrigin, g store.ResourceGrant, items []resourceView, st store.State) {
	if origin.Scope == "" || origin.Turn == "" || (g.Mode != "confirm" && g.Mode != "auto") {
		return
	}
	// 服务重启后候选即失效，只留下本轮走过助手确认流程的标记。
	if err := s.rs.a.news.RememberResourceTurn(origin); err != nil {
		return
	}
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	for i, item := range items {
		f, ok := s.rs.m[item.ID]
		if ok && f.agent && f.grant == g.ID && f.revision == g.Revision && f.validFor(st.Indexer, time.Now()) {
			f.chat = &candidateRoute{origin: origin, connection: st.Lumibox.Connection, card: store.NewID() + store.NewID(), ref: "R" + store.NewID(), rank: i}
			s.rs.m[item.ID] = f
			items[i].ref = f.chat.ref
		}
	}
}

const ownerReviewPrefix = "review/"

// 仅拒绝已核验的会话请求时，允许所有者重新点选原结果。保留最初的时限和授权，
// 不复用任何审批编号、助手编号或上一次的点选编号。调用方持有 rs.mu。
func (s *agentRes) reofferLocked(p approval) {
	f := p.candidate
	if p.card == nil || f.chat == nil || p.card.CardOrigin != f.chat.origin || p.connection != f.chat.connection ||
		f.follow != nil || !f.agent || f.grant != p.grant.ID || f.revision != p.grant.Revision || !s.rs.valid(f, time.Now()) {
		return
	}
	route := *f.chat
	route.card = store.NewID() + store.NewID()
	f.chat = &route
	// 内部编号不发到页面，save_resource 也不接受这个命名空间。
	s.rs.m[ownerReviewPrefix+store.NewID()+store.NewID()] = f
}

type chatCandidate struct {
	Card    string   `json:"card"`
	Ref     string   `json:"ref,omitempty"`
	Aliases []string `json:"aliases,omitempty"`
	Turn    string   `json:"turn"`
	Name    string   `json:"name"`
	Title   string   `json:"title"`
	Source  string   `json:"source"`
	Size    int64    `json:"size"`
	Seeders int      `json:"seeders"`
	Expires int64    `json:"expires"`
	Review  string   `json:"review,omitempty"`

	result string
	found  found
	grant  store.ResourceGrant
}

// 只返回当前会话还可选择或待确认的候选。每次读取和点选都重查授权、连接和索引。
// 同一轮可有多位助手、多个搜索批次，不按名字合并。
func (s *agentRes) chatCandidates(scope string) []chatCandidate {
	if scope == "" {
		return nil
	}
	st := s.st.Get()
	lb := st.Lumibox
	grants := map[string]store.ResourceGrant{}
	for _, g := range st.AgentRes.Active() {
		if g.Target.Instance != "" && g.Hash != "" && g.Revision != "" && (g.Mode == "confirm" || g.Mode == "auto") && len(resourceDirs(lb, g.Dirs)) > 0 {
			grants[g.ID] = g
		}
	}
	if len(grants) == 0 {
		return nil
	}
	var out []chatCandidate
	s.rs.mu.Lock()
	now := time.Now()
	s.purgeLocked(now)
	add := func(id string, f found, review string) {
		c := f.chat
		if c == nil || c.origin.Scope != scope || c.connection != lb.Connection || !f.agent || !f.validFor(st.Indexer, now) {
			return
		}
		g, ok := grants[f.grant]
		if !ok || g.Revision != f.revision || review == "" && !s.sent[id].IsZero() {
			return
		}
		out = append(out, chatCandidate{Card: c.card, Ref: c.ref, Turn: c.origin.Turn, Review: review, Name: g.Name, Title: f.Title,
			Source: f.Source, Size: f.Size, Seeders: f.Seeders, Expires: f.exp.Unix(), result: id, found: f, grant: g})
	}
	for id, f := range s.rs.m {
		add(id, f, "")
	}
	// 进入审批后原候选已从缓存移除。不能把其他轮次的保存请求挂回本轮。
	for id, p := range s.approvals {
		if c := p.candidate.chat; p.State == "pending" && c != nil && p.card != nil && p.card.CardOrigin == c.origin && p.connection == c.connection {
			add(id, p.candidate, p.card.ID)
		}
	}
	s.rs.mu.Unlock()
	slices.SortFunc(out, func(a, b chatCandidate) int {
		return cmp.Or(b.found.exp.Compare(a.found.exp), cmp.Compare(a.found.chat.rank, b.found.chat.rank), cmp.Compare(a.Card, b.Card))
	})
	return out[:min(len(out), 200)]
}

// 同一轮用不同关键词可能搜到同一条。仅合并供页面展示的回执，不改变点选和助手可用的原编号。
// 索引可能给同名同大小的不同版本，必须核实下载地址也完全相同，不能只看标题或做种数。
func displayCandidates(rows []chatCandidate) []chatCandidate {
	if len(rows) < 2 {
		return rows
	}
	type identity struct {
		origin                      store.CardOrigin
		target                      store.ResourceTarget
		grant, revision, connection string
		title, source, link         string
		size                        int64
	}
	first := make(map[identity]int)
	out := make([]chatCandidate, 0, len(rows))
	for _, row := range rows {
		f := row.found
		if f.chat == nil || strings.TrimSpace(f.Link) == "" || row.Title == "" || row.Source == "" || row.Size <= 0 {
			out = append(out, row)
			continue
		}
		key := identity{f.chat.origin, row.grant.Target, f.grant, f.revision, f.chat.connection, row.Title, row.Source, f.Link, row.Size}
		if i, ok := first[key]; ok {
			// 已有审批优先于普通候选，多张审批必须分别保留。折叠的行标仍指向同一条原始结果。
			if row.Review == "" || out[i].Review == "" {
				if row.Review != "" {
					out[i], row = row, out[i]
				}
				if row.Ref != "" {
					out[i].Aliases = append(out[i].Aliases, row.Ref)
				}
				out[i].Aliases = append(out[i].Aliases, row.Aliases...)
				continue
			}
		}
		first[key] = len(out)
		out = append(out, row)
	}
	return out
}

// 不接受助手消息、索引编号、目录或链接。即使原助手可以自动保存，页面点选也只产生待确认请求。
func (s *agentRes) pickCandidate(w http.ResponseWriter, r *http.Request) {
	var in struct{ Turn, Card string }
	if !readJSON(w, r, &in) {
		return
	}
	scope := s.chatScope(r)
	for _, row := range s.chatCandidates(scope) {
		if row.Card != in.Card || row.Turn != in.Turn {
			continue
		}
		if row.Review != "" {
			if s.chatScope(r) != scope {
				requestStale(w)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"card": row.Review})
			return
		}
		f, g := row.found, row.grant
		dst := ""
		if len(g.Dirs) == 1 {
			dst = g.Dirs[0]
		}
		call := mcpCall{ctx: r.Context(), grant: g, origin: f.chat.origin, forceReview: true, still: func() bool {
			now, ok := s.authenticate(g.Hash)
			return ok && now.ID == g.ID && now.Revision == g.Revision && now.Target == g.Target &&
				s.chatScope(r) == scope && s.st.Lumibox().Connection == f.chat.connection
		}}
		_, _, err := s.submit(call, row.result, dst, nil)
		if err != nil {
			approvalError(w, err)
			return
		}
		s.rs.mu.Lock()
		p := s.approvals[row.result]
		s.rs.mu.Unlock()
		if p.card == nil || p.card.CardOrigin != f.chat.origin || !call.still() {
			requestStale(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"card": p.card.ID})
		return
	}
	writeErr(w, http.StatusGone, "resource_gone", "这条结果过期了，重新搜一次。")
}

// 媒体库信息仅按登录用户主动查看的本轮候选查询，不随聊天轮询或发给助手。
func (s *agentRes) candidateLibrary(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Turn  string
		Cards []string
	}
	if !readJSON(w, r, &in) {
		return
	}
	scope := s.chatScope(r)
	var items []resourceView
	if len(in.Cards) <= 200 {
		for _, row := range s.chatCandidates(scope) {
			if row.Turn == in.Turn && slices.Contains(in.Cards, row.Card) {
				items = append(items, resourceResult(row.Card, row.found.Item, nil))
			}
		}
	}
	if len(items) == 0 {
		requestStale(w)
		return
	}
	status := s.rs.a.resourceLibrary(r.Context(), items)
	// 查库期间可能已经撤权、断开或提交。只保留仍在本轮可选的记录。
	current := s.chatCandidates(scope)
	for id := range status {
		if !slices.ContainsFunc(current, func(row chatCandidate) bool { return row.Turn == in.Turn && row.Card == id }) {
			delete(status, id)
		}
	}
	if scope != s.chatScope(r) {
		requestStale(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, status)
}
