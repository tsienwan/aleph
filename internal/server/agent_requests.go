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
	ID       string `json:"id"`
	GrantID  string `json:"grant_id"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Source   string `json:"source"`
	Size     int64  `json:"size"`
	Folder   string `json:"folder"`
	Filename string `json:"filename"`
	Expires  int64  `json:"expires"`
	State    string `json:"state"`
	Similar  bool   `json:"similar"`
	at       int64
}

type approval struct {
	requestView
	deal        deal
	connection  string
	grant       store.ResourceGrant
	candidate   found
	fingerprint string
}

func (s *agentRes) purgeLocked(now time.Time) {
	active := s.st.AgentRes().Active()
	current := s.st.Lumibox().Connection
	for id, v := range s.approvals {
		if v.State == "submitting" {
			continue
		}
		if current != v.connection || !s.rs.valid(v.candidate, now) ||
			!slices.ContainsFunc(active, func(g store.ResourceGrant) bool {
				return g.ID == v.GrantID && g.Revision == v.grant.Revision && slices.Contains(g.Dirs, v.deal.dst)
			}) {
			delete(s.approvals, id)
		}
	}
}

func (s *agentRes) enqueue(id string, g store.ResourceGrant, f found, d deal, connection string, similar bool) string {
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
	if !s.rs.valid(f, time.Now()) {
		return "候选已失效，请重新选择。"
	}
	v := requestView{ID: store.NewID() + store.NewID(), GrantID: g.ID, Name: g.Name, Title: tidy(f.Title, 300), Source: tidy(f.Source, 80), Size: f.Size,
		Folder: d.folder(), Filename: tidy(d.name, 300), Expires: f.exp.Unix(), State: "pending", Similar: similar, at: time.Now().Unix()}
	fp := s.fingerprints[id]
	for key, old := range s.approvals {
		if old.fingerprint == fp {
			old.Similar, v.Similar = true, true
			s.approvals[key] = old
		}
	}
	s.approvals[id] = approval{requestView: v, deal: d, connection: connection, grant: g, candidate: f, fingerprint: fp}
	delete(s.rs.m, id)
	return "等待所有者在 Aleph 的下载任务页确认，尚未提交给 Lumibox。请勿重复提交。"
}

func (s *agentRes) requestList() []requestView {
	s.rs.mu.Lock()
	s.purgeLocked(time.Now())
	out := make([]requestView, 0, len(s.approvals))
	for _, p := range s.approvals {
		out = append(out, p.requestView)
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

func (s *agentRes) pending(id string, reject bool) (string, approval) {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	s.purgeLocked(time.Now())
	for result, p := range s.approvals {
		if p.ID == id && p.State == "pending" {
			if reject {
				delete(s.approvals, result)
				delete(s.rs.m, result)
			}
			return result, p
		}
	}
	return "", approval{}
}

func (s *agentRes) approve(w http.ResponseWriter, r *http.Request) {
	result, p := s.pending(r.PathValue("id"), false)
	if result != "" {
		c := mcpCall{ctx: r.Context(), grant: p.grant, still: func() bool {
			now, ok := s.authenticate(p.grant.Hash)
			return ok && now.ID == p.GrantID && now.Revision == p.grant.Revision
		}}
		_, _, err := s.submit(c, result, p.deal.dst, &p)
		if err == nil {
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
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
	}
	writeErr(w, 409, "agent_request_stale", "这项请求已失效，请重新选择。")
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

// 只查询，不重新发送。旧版、已换账号、暂时离线都保留给所有者核对。
func (s *agentRes) reconcile(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		s.recoverDeliveries(ctx)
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
