package server

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 页面使用单独的审批编号。候选及其所用的索引只在内存里，重启后需重新选择。
type requestView struct {
	ID          string        `json:"id"`
	GrantID     string        `json:"grant_id"`
	Name        string        `json:"name"`
	Title       string        `json:"title"`
	Source      string        `json:"source"`
	Size        int64         `json:"size"`
	Dst         string        `json:"dst,omitempty"`
	Dirs        []string      `json:"dirs,omitempty"`
	Recommended string        `json:"recommended,omitempty"`
	Folder      string        `json:"folder"`
	Filename    string        `json:"filename"`
	Naming      *reviewNaming `json:"naming,omitempty"`
	Expires     int64         `json:"expires"`
	State       string        `json:"state"`
	Similar     bool          `json:"similar"`
	at          int64
}

type approval struct {
	requestView
	deal        deal
	followScope string // 仅供新订阅预选同一授权，换目录时不能绑定到新实例
	connection  string
	grant       store.ResourceGrant
	candidate   found
	fingerprint string
	card        *store.DownloadCard
}

// 只有待确认的请求能换目录。可选的是这一份授权的根目录，不是整理名字后的最终路径。
func (p approval) view() requestView {
	v := p.requestView
	if p.State == "pending" {
		v.Dst, v.Dirs = p.deal.dst, slices.Clone(v.Dirs)
	} else {
		v.Dirs = nil
		v.Recommended = ""
		v.Naming = nil
	}
	return v
}

// 新增、改选、拒绝只会影响相同来源和目录的提示。每次提示变化，旧页面都要重新核对。
func (s *agentRes) refreshSimilarLocked(now time.Time, fingerprints ...string) {
	for id, p := range s.approvals {
		if p.State != "pending" || p.fingerprint == "" || !slices.Contains(fingerprints, p.fingerprint) {
			continue
		}
		if similar := s.similarLocked(id, p.fingerprint, now); similar != p.Similar {
			p.ID, p.Similar = store.NewID()+store.NewID(), similar
			s.approvals[id] = p
		}
	}
}

func (s *agentRes) purgeLocked(now time.Time) {
	var expired []string
	for id, at := range s.sent {
		if now.Sub(at) >= agentWindow {
			expired = append(expired, s.fingerprints[id])
			s.releaseLocked(id)
		}
	}
	if len(s.approvals) == 0 {
		return
	}
	// 卡片与任务页都会轮询。一批请求只读一次设置，避免逐项复制阅读进度等无关数据。
	st := s.st.Get()
	active := st.AgentRes.Active()
	current := st.Lumibox
	for id, v := range s.approvals {
		if v.State == "submitting" {
			continue
		}
		f := v.candidate
		dirs := resourceDirs(current, v.grant.Dirs)
		if current.Connection != v.connection || len(dirs) == 0 || !f.agent || f.grant != v.GrantID || f.revision != v.grant.Revision || !f.validFor(st.Indexer, now) || !f.follow.active(st) ||
			!slices.ContainsFunc(active, func(g store.ResourceGrant) bool {
				return g.ID == v.GrantID && g.ID == v.grant.ID && g.Revision == v.grant.Revision && g.Hash != "" && g.Hash == v.grant.Hash &&
					g.Mode == v.grant.Mode && (g.Mode == "confirm" || g.Mode == "auto") &&
					slices.Equal(g.Dirs, v.grant.Dirs) && (slices.Contains(dirs, v.deal.dst) ||
					v.deal.dst == "" && len(g.Dirs) > 1)
			}) {
			s.endCardLocked(v, "expired")
			expired = append(expired, v.fingerprint)
			delete(s.approvals, id)
		} else if !slices.Equal(dirs, v.Dirs) {
			// 权限变化时，即使失去的只是未选目录，旧页面也不能沿用原来的审批编号。
			v.ID, v.Dirs = store.NewID()+store.NewID(), dirs
			if !slices.Contains(dirs, v.Recommended) {
				v.Recommended = ""
			}
			s.approvals[id] = v
		}
	}
	if len(expired) > 0 {
		s.refreshSimilarLocked(now, expired...)
	}
}

func (s *agentRes) enqueue(id string, g store.ResourceGrant, f found, d deal, naming *reviewNaming, connection, recommended string, card *store.DownloadCard) string {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	s.purgeLocked(time.Now())
	count := 0
	for _, p := range s.approvals {
		if p.GrantID == g.ID {
			count++
		}
	}
	if count >= agentPerHour || g.Limit > 0 && count >= g.Limit || len(s.approvals) >= 64 {
		return "等待确认的任务太多，请用户先在 Aleph 处理。"
	}
	conf := s.st.Lumibox()
	dirs := resourceDirs(conf, g.Dirs)
	if !s.rs.valid(f, time.Now()) || conf.Connection != connection || len(dirs) == 0 || d.dst != "" && !slices.Contains(dirs, d.dst) {
		return "候选已失效，请重新选择。"
	}
	if !slices.Contains(dirs, recommended) {
		recommended = ""
	}
	var followScope string
	if s.follows != nil && f.follow == nil && g.ID != "" {
		if grant, key := s.follows.scope(s.st.Get(), g.ID); grant.Revision == g.Revision && grant.Hash == g.Hash && grant.Target == g.Target {
			followScope = key
		}
	}
	v := requestView{ID: store.NewID() + store.NewID(), GrantID: g.ID, Name: g.Name, Title: tidy(f.Title, 300), Source: tidy(f.Source, 80), Size: f.Size,
		Recommended: recommended, Dirs: dirs,
		Folder: d.folder(), Filename: tidy(d.name, 300), Naming: naming.withSearch(f, followScope), Expires: f.exp.Unix(), State: "pending", at: time.Now().Unix()}
	where := "下载任务页"
	if card != nil {
		v.Title, v.Source = card.Title, card.Source
		where = "原会话或下载任务页"
	}
	// 没选目录时不作同目录去重。预览采用推荐目录时，按实际目录重新核对。
	fp := ""
	if d.dst != "" {
		fp = resourceFingerprint(connection, d.dst, f)
	}
	s.approvals[id] = approval{requestView: v, followScope: followScope, deal: d, connection: connection, grant: g, candidate: f, fingerprint: fp, card: card}
	s.refreshSimilarLocked(time.Now(), fp)
	delete(s.rs.m, id)
	if d.dst == "" {
		return "等待所有者在 Aleph 的" + where + "选择保存目录并确认，尚未提交给 Lumibox。请勿重复提交。"
	}
	return "等待所有者在 Aleph 的" + where + "确认，尚未提交给 Lumibox。请勿重复提交。"
}

func (s *agentRes) requestList() []requestView {
	s.rs.mu.Lock()
	s.purgeLocked(time.Now())
	out := make([]requestView, 0, len(s.approvals))
	for _, p := range s.approvals {
		out = append(out, p.view())
	}
	s.rs.mu.Unlock()
	if a := s.rs.a; a.news != nil {
		names := map[string]string{}
		for _, g := range s.st.AgentRes().Active() {
			names[g.ID] = g.Name
		}
		for key, d := range a.news.Deliveries() {
			if _, busy := a.delivering.Load(key); busy {
				continue
			}
			out = append(out, requestView{ID: deliveryID(key), GrantID: d.Owner.Grant, Name: names[d.Owner.Grant], Title: tidy(d.Title, 300),
				Folder: d.Folder, State: "uncertain", at: d.At})
		}
	}
	slices.SortFunc(out, func(a, b requestView) int { return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(a.ID, b.ID)) })
	return out
}

func (s *agentRes) inboxItem() (InboxItem, bool) {
	items := s.requestList()
	items = slices.DeleteFunc(items, func(v requestView) bool { return v.State == "submitting" })
	if len(items) == 0 {
		return InboxItem{}, false
	}
	return InboxItem{ID: "resources", Kind: "resource_request", Link: "/downloads?review=1", Title: items[0].Title, At: items[0].at, Count: len(items)}, true
}

func (s *agentRes) requests(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"items": s.requestList()})
}

// 只预览，不调用 reserve、fetch 或 hand。查目录和核对名字时不持锁，
// 写回前再核对审批编号，期间发生的确认、拒绝或改选都不能被覆盖。
func (s *agentRes) requestFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dst  string      `json:"dst"`
		Edit *reviewEdit `json:"edit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	result, p := s.pending(r.PathValue("id"), false)
	conf := s.st.Lumibox()
	if result == "" || conf.URL == "" || conf.Connection != p.connection {
		requestStale(w)
		return
	}
	if in.Dst == "" || cleanDir(in.Dst) != in.Dst || !slices.Contains(p.Dirs, in.Dst) || !resourceDirAllowed(conf, in.Dst) {
		writeErr(w, 400, "bad_path", "请选择这份授权允许的完整目录。")
		return
	}
	cl := lumibox.New(conf.URL, conf.Token)
	l, err := cl.Dir(r.Context(), in.Dst)
	if err != nil {
		fail(w, err)
		return
	}
	if !resourceWritable(l) {
		writeErr(w, 403, "lumibox_forbidden", "Lumibox 不允许写入这个目录。")
		return
	}
	d, naming, ok := s.reviewDeal(w, r.Context(), cl, p, in.Dst, l.Items, in.Edit)
	if !ok {
		return
	}
	if s.rs.a.renaming(d.folder()) {
		writeErr(w, 409, "rename_busy", errAgentRenaming.Error())
		return
	}
	v, ok := s.replaceFolder(r.Context(), result, p.ID, cl, d, naming)
	if !ok {
		requestStale(w)
		return
	}
	writeJSON(w, 200, v)
}

func (s *agentRes) replaceFolder(ctx context.Context, result, id string, cl *lumibox.Client, d deal, naming *reviewNaming) (requestView, bool) {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	now := time.Now()
	s.purgeLocked(now)
	p, ok := s.approvals[result]
	if !ok || p.ID != id || p.State != "pending" || ctx.Err() != nil ||
		!s.rs.a.currentConnection(cl, p.connection) || !resourceDirAllowed(s.st.Lumibox(), d.dst) || !slices.Contains(p.Dirs, d.dst) {
		return requestView{}, false
	}
	old := p.fingerprint
	p.fingerprint = resourceFingerprint(p.connection, d.dst, p.candidate)
	p.ID, p.deal = store.NewID()+store.NewID(), d
	p.Folder, p.Filename, p.Naming = d.folder(), tidy(d.name, 300), naming.withSearch(p.candidate, p.followScope)
	s.approvals[result] = p
	s.refreshSimilarLocked(now, old, p.fingerprint)
	return s.approvals[result].view(), true
}

func requestStale(w http.ResponseWriter) {
	writeErr(w, 409, "agent_request_stale", "这项请求已失效，请重新选择。")
}

func (s *agentRes) pending(id string, reject bool) (string, approval) {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	s.purgeLocked(time.Now())
	for result, p := range s.approvals {
		if p.ID == id && p.State == "pending" {
			if reject {
				s.endCardLocked(p, "rejected")
				delete(s.approvals, result)
				delete(s.rs.m, result)
				s.reofferLocked(p)
				s.refreshSimilarLocked(time.Now(), p.fingerprint)
			}
			return result, p
		}
	}
	return "", approval{}
}

func (s *agentRes) approve(w http.ResponseWriter, r *http.Request) {
	// 确认只能使用服务端保存的预览，不能趁提交顺便改目录、名字或来源。
	var in struct {
		Dst string `json:"dst"`
	}
	if r.ContentLength != 0 && !readJSON(w, r, &in) {
		return
	}
	result, p := s.pending(r.PathValue("id"), false)
	if result != "" && (in.Dst == "" || in.Dst == p.deal.dst) {
		if p.Naming != nil && p.Naming.Taken {
			writeErr(w, 409, "title_taken", "这个目录已被其他作品占用，请调整作品名、年份或目录。")
			return
		}
		if p.deal.dst == "" {
			writeErr(w, 400, "bad_path", "请先选择保存目录。")
			return
		}
		c := mcpCall{ctx: r.Context(), grant: p.grant, still: func() bool {
			now, ok := s.authenticate(p.grant.Hash)
			return ok && now.ID == p.GrantID && now.Revision == p.grant.Revision
		}}
		_, _, err := s.submit(c, result, p.deal.dst, &p)
		if err == nil {
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		approvalError(w, err)
		return
	}
	requestStale(w)
}

func approvalError(w http.ResponseWriter, err error) {
	switch err {
	case errAgentLimit:
		writeErr(w, http.StatusTooManyRequests, "agent_download_limit", err.Error())
		return
	case errAgentRenaming:
		writeErr(w, http.StatusConflict, "rename_busy", err.Error())
		return
	case errAgentFetch:
		writeErr(w, http.StatusBadGateway, "agent_fetch", err.Error())
		return
	}
	if errors.Is(err, errSilent) {
		writeErr(w, 409, "agent_uncertain", "暂时没有收到回执，请核对下载任务。")
		return
	}
	if !errors.Is(err, errDownloadStale) {
		handFail(w, err)
		return
	}
	requestStale(w)
}

func deliveryID(key string) string { return hashAgentKey("receipt/" + key)[:32] }

func (s *agentRes) reject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if result, _ := s.pending(id, true); result != "" {
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	a := s.rs.a
	if a.news != nil {
		s.resolving.Lock()
		defer s.resolving.Unlock()
		for key := range a.news.Deliveries() {
			if _, busy := a.delivering.Load(key); !busy && deliveryID(key) == id {
				if err := a.news.DismissDelivery(key); err != nil {
					writeErr(w, 500, "save_failed", "无法保存核对结果。")
					return
				}
				writeJSON(w, 200, map[string]bool{"ok": true})
				return
			}
		}
	}
	writeErr(w, 409, "agent_request_stale", "这项请求已失效。")
}

// 下载只查询，不重新发送。受管连接只继续已记录的授权收尾事务。
func (s *agentRes) reconcile(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		s.recoverDeliveries(ctx)
		s.recoverBoundLinks(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *agentRes) recoverDeliveries(ctx context.Context) {
	a := s.rs.a
	if a.news == nil {
		return
	}
	conf := s.st.Lumibox()
	if conf.URL == "" {
		return
	}
	pending := a.news.Deliveries()
	maps.DeleteFunc(s.nextReceipt, func(k string, _ time.Time) bool { _, ok := pending[k]; return !ok })
	now := time.Now()
	maps.DeleteFunc(pending, func(k string, d store.Delivery) bool {
		_, busy := a.delivering.Load(k)
		return busy || d.Connection != conf.Connection || now.Before(s.nextReceipt[k])
	})
	if len(pending) == 0 {
		return
	}
	cl := lumibox.New(conf.URL, conf.Token)
	info, err := cl.Token(ctx)
	if err != nil || info.OfflineReceipt < 1 {
		return
	}
	for key, d := range pending {
		if _, busy := a.delivering.Load(key); busy || conf.Connection != d.Connection || !a.currentConnection(cl, d.Connection) {
			continue
		}
		rec, err := cl.Receipt(ctx, key, d.Folder)
		var le *lumibox.Error
		gone := errors.As(err, &le) && le.Status == http.StatusGone && le.Code == "receipt_gone"
		if !gone && (err != nil || rec.Created <= 0) {
			// 404 也可能是提交尚未完成或目录权限改变，不能视为拒收或自动重发。
			if le != nil && le.Status == http.StatusNotFound && now.Sub(time.Unix(d.At, 0)) >= 5*time.Minute {
				s.nextReceipt[key] = now.Add(15 * time.Minute)
			}
			continue
		}
		s.resolving.Lock()
		a.linkMu.Lock()
		if a.currentConnection(cl, d.Connection) {
			if gone {
				// 任务记录已清理不代表文件或下载器任务已删除，不退回额度。
				_ = a.news.DismissDelivery(key)
			} else if err := a.news.FinishDelivery(key, rec.Task, rec.Created, true); err == nil {
				a.wake()
			}
		}
		a.linkMu.Unlock()
		s.resolving.Unlock()
	}
}
