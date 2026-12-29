package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

func (s *agentRes) dirs(g store.ResourceGrant) []string {
	if g.ID == "" {
		return s.st.AgentRes().Dirs
	}
	for _, current := range s.st.AgentRes().Active() {
		if current.ID == g.ID && current.Revision == g.Revision {
			return current.Dirs
		}
	}
	return nil
}

// 令牌可以在不换连接的情况下变成只读或缩小范围。旧令牌没限定目录时沿用助手的授权。
func resourceDirAllowed(conf store.Lumibox, dst string) bool {
	return !conf.ReadOnly && inDriveScope(conf, dst) && !hiddenPath(conf, dst)
}

func inDriveScope(conf store.Lumibox, dst string) bool {
	return dst != "" && (len(conf.Scopes) == 0 || slices.ContainsFunc(conf.Scopes, func(scope string) bool {
		return scope != "" && within(dst, scope)
	}))
}

// 列表只过滤本地已知的限制，不逐一请求远端；改选和提交时再查目标目录的实际权限。
func resourceDirs(conf store.Lumibox, dirs []string) []string {
	if conf.ReadOnly {
		return nil
	}
	if len(conf.Hidden) == 0 && (len(conf.Scopes) == 0 || slices.Contains(conf.Scopes, "/")) {
		return dirs
	}
	denied := func(d string) bool { return !resourceDirAllowed(conf, d) }
	if slices.ContainsFunc(dirs, denied) {
		return slices.DeleteFunc(slices.Clone(dirs), denied)
	}
	return dirs
}

func resourceWritable(l lumibox.Listing) bool {
	// 兼容只提供 write 的服务；返回权限明细时还须允许离线下载。
	return l.Vault == nil && l.Write && (l.Perms == nil || slices.Contains(l.Perms, "offline"))
}

var (
	errAgentLimit    = errors.New("本小时下载额度已用完，请稍后再确认。")
	errAgentRenaming = errors.New("目标文件夹正在改名，请稍后再确认。")
	errAgentFetch    = errors.New("暂时取不到资源，请稍后再确认。")
)

func resourceFingerprint(connection, dst string, f found) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s", connection, dst, f.SameResourceKey()))))
}

// 换目录时不预占额度，也不清理别的任务。与真正提交共用相同的范围和时限。
func (s *agentRes) similarLocked(id, fp string, now time.Time) bool {
	for k, at := range s.sent {
		if k != id && now.Sub(at) < agentWindow && s.fingerprints[k] == fp {
			return true
		}
	}
	for k, p := range s.approvals {
		if k != id && p.fingerprint == fp {
			return true
		}
	}
	return false
}

// 同一次搜索的编号只能交一次。另一次搜索命中相同来源时仅提醒，交由所有者判断。
func (s *agentRes) reserve(id string, now time.Time, g store.ResourceGrant, dst string, approval *approval) (found, bool, string, error) {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	no := func(msg string) (found, bool, string, error) { return found{}, false, msg, errDownloadStale }
	s.purgeLocked(now)
	pending, waiting := s.approvals[id]
	f, ok := s.rs.m[id]
	if approval != nil {
		if !waiting || pending.ID != approval.ID || pending.State != "pending" || pending.deal.dst != dst ||
			pending.connection != s.st.Lumibox().Connection {
			return no("请求已失效。")
		}
		// 等待确认的候选有自己的短期快照，不受后续搜索缓存淘汰影响。
		f, ok = pending.candidate, true
	} else if waiting {
		return no("此项正在等待用户在 Aleph 确认，请勿重复提交。")
	}
	if !ok || !f.agent || f.grant != g.ID || f.revision != g.Revision || !s.rs.valid(f, now) {
		return no("没有这个编号，或者过期了。只收 find_resources 一小时内给过的编号，不收网址和磁力链；重新搜一次再存。")
	}
	if _, ok := s.sent[id]; ok {
		return no("这一条已经交过了，不会重复下。进度用 list_downloads 看。")
	}
	owner := orElse(g.ID, "legacy")
	fp := resourceFingerprint(s.st.Lumibox().Connection, dst, f)
	similar := dst != "" && s.similarLocked(id, fp, now)
	if approval != nil && similar != pending.Similar {
		// 其他相似任务可能刚提交或过期。重新提示，等所有者看过再确认。
		s.refreshSimilarLocked(now, fp)
		return no("有相似任务，请重新确认。")
	}
	count, first, personal := 0, now, now
	for k, at := range s.sent {
		if at.Before(first) {
			first = at
		}
		if s.owners[k] == owner {
			count++
			if at.Before(personal) {
				personal = at
			}
		}
	}
	limit := agentPerHour
	if g.Limit > 0 && count >= g.Limit {
		limit, first = g.Limit, personal
	}
	if len(s.sent) >= agentPerHour || g.Limit > 0 && count >= g.Limit {
		wait := int(first.Add(agentWindow).Sub(now)/time.Minute) + 1
		return found{}, false, fmt.Sprintf("一小时最多存 %d 次，已经用完了。约 %d 分钟后能再用，别反复试。", limit, wait), errAgentLimit
	}
	if approval != nil {
		pending.State = "submitting"
		s.approvals[id] = pending
	}
	s.sent[id], s.owners[id], s.fingerprints[id] = now, owner, fp
	return f, similar, "", nil
}

func (s *agentRes) releaseLocked(id string) {
	delete(s.sent, id)
	delete(s.owners, id)
	delete(s.fingerprints, id)
}

// submit 复用同一套选择、命名和投递检查。请求确认时不去下载种子。
func (s *agentRes) submit(c mcpCall, id, dst string, approved *approval) (text string, ok bool, result error) {
	conf := s.st.Lumibox()
	g := c.grant
	review := g.Mode == "confirm" || c.forceReview
	choose := dst == "" && approved == nil && review && len(g.Dirs) > 1
	stale := func() (string, bool, error) { return "设置刚刚改过，没有存。", true, errDownloadStale }
	if conf.URL == "" || g.Mode == "search" || dst == "" && !choose || !c.still() {
		return stale()
	}
	denied := func() (string, bool, error) {
		return "Lumibox 不允许写入这个目录。", true, &lumibox.Error{Status: http.StatusForbidden}
	}
	if choose && len(resourceDirs(conf, g.Dirs)) == 0 || !choose && !resourceDirAllowed(conf, dst) {
		return denied()
	}
	f, similar, msg, err := s.reserve(id, time.Now(), g, dst, approved)
	if err != nil {
		return msg, true, err
	}
	done := false
	defer func() {
		s.rs.mu.Lock()
		defer s.rs.mu.Unlock()
		fp := s.fingerprints[id]
		if !done {
			s.releaseLocked(id)
		}
		if pending, exists := s.approvals[id]; approved != nil && exists && pending.ID == approved.ID {
			if done || errors.Is(result, errDownloadStale) {
				if !done {
					s.endCardLocked(pending, "expired")
				}
				delete(s.approvals, id)
				delete(s.rs.m, id)
			} else {
				pending.State = "pending"
				s.approvals[id] = pending
				s.purgeLocked(time.Now())
			}
		}
		if !done && fp != "" {
			// 取种或提交失败时，其他会话可能已经看到这次临时占位的重复提醒。
			s.refreshSimilarLocked(time.Now(), fp)
		}
	}()
	// 只对待确认请求计算一次，保留最初的建议。无推荐时只排队，绝不拿第一项替代选择。
	recommended := ""
	if approved == nil && (review || similar) {
		kind := saveKind(names.Parse(f.Title, f.Cats), f.Title, f.Cats)
		recommended = safeRecommendation(kind, g, s.st.Get())
		if choose {
			dst = recommended
		}
	}
	valid := func() bool {
		now := s.st.Lumibox()
		dirs := s.dirs(g)
		if !c.still() || !s.rs.valid(f, time.Now()) || now.Connection != conf.Connection || now.URL != conf.URL || now.Token != conf.Token {
			return false
		}
		if choose && dst == "" {
			return slices.Equal(dirs, g.Dirs) && len(resourceDirs(now, dirs)) > 0
		}
		return slices.Contains(dirs, dst) && resourceDirAllowed(now, dst)
	}
	if !valid() {
		return stale()
	}
	// 改目录和最终审批会轮换请求编号；卡片始终属于创建请求时的那一轮。
	var card *store.DownloadCard
	if approved != nil {
		card = approved.card
	} else if c.origin.Scope != "" && c.origin.Turn != "" {
		card = &store.DownloadCard{CardOrigin: c.origin, ID: store.NewID() + store.NewID(), Revision: g.Revision, At: time.Now().UnixMicro(),
			Title: resourceText(f.Title, 300, f.from.Key, conf.Token), Source: resourceText(f.Source, 80, f.from.Key, conf.Token), Size: f.Size}
	}
	// 推荐仅用于预览。原本没有推荐，或推荐目录已不可用，仍可由所有者在页面上选其他目录。
	waitForChoice := func() (string, bool, error) {
		return s.enqueue(id, g, f, deal{}, nil, conf.Connection, "", card), true, nil
	}
	if dst == "" {
		return waitForChoice()
	}
	label := func(folder string) string {
		if len(displayFolders([]string{folder}, f.from.Key, conf.Token)) == 0 {
			return "所选目录"
		}
		return folder
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), 90*time.Second)
	defer cancel()
	cl := lumibox.New(conf.URL, conf.Token)
	l, err := cl.Dir(ctx, dst)
	if !valid() {
		return stale()
	}
	if err != nil {
		var e *lumibox.Error
		if errors.As(err, &e) {
			if choose && (e.Status == http.StatusNotFound || e.Status == http.StatusForbidden) {
				return waitForChoice()
			}
			if e.Status == http.StatusNotFound {
				return "找不到 " + label(dst) + "，可能改了名或者移走了。请用户在 Aleph 的“" + agentResPath + "”里重新选。", true, err
			}
		}
		return "没有存成：" + why(err), false, err
	}
	if !resourceWritable(l) {
		if choose {
			return waitForChoice()
		}
		return denied()
	}
	l.Items = s.rs.a.filterEntries(conf, dst, l.Items)
	var d deal
	var preview *reviewNaming
	var unavailable bool
	if approved != nil && approved.Naming != nil && approved.Naming.Edited {
		// 最终只重算所有者看过的存法，不能用新搜索到的作品替换它。
		info, err := cl.Token(ctx)
		if err != nil {
			return errAgentFetch.Error(), false, errAgentFetch
		}
		naming := *approved.Naming
		var fits bool
		d, fits = s.rs.a.editedDeal(ctx, cl, f, dst, l.Items, &naming)
		if info.OfflinePlace < 1 || !fits {
			return stale()
		}
	} else {
		d, preview, unavailable = s.dealFor(ctx, cl, f, dst, l.Items)
	}
	if !valid() {
		return stale()
	}
	if s.rs.a.renaming(d.folder()) {
		return "没有存成：" + label(d.folder()) + " 正在改名，等一会儿再存。", true, errAgentRenaming
	}
	if approved != nil {
		if approved.connection != conf.Connection || preview != nil && preview.Taken || approved.Naming != nil && approved.Naming.Taken {
			return stale()
		}
		if !reflect.DeepEqual(approved.deal, d) {
			if unavailable {
				return errAgentFetch.Error(), false, errAgentFetch
			}
			return stale()
		}
	} else if review || similar || f.follow != nil && !f.follow.accept(d, unavailable) {
		return s.enqueue(id, g, f, d, preview, conf.Connection, recommended, card), true, nil
	}
	s.rs.mu.Lock()
	owner := store.TaskOwner{Grant: s.owners[id], Fingerprint: s.fingerprints[id]}
	s.rs.mu.Unlock()
	if card != nil {
		saved := *card
		saved.Folder, saved.Filename = d.folder(), resourceText(d.name, 300, f.from.Key, conf.Token)
		owner.Card = &saved
	}
	p := parcel{title: f.Title, agent: true, deal: d, owner: owner, valid: valid}
	if err := f.fetch(ctx, &p); err != nil {
		return "没有存成：" + why(err), true, errAgentFetch
	}
	if !valid() {
		return stale()
	}
	if s.rs.a.renaming(p.folder()) {
		return errAgentRenaming.Error(), true, errAgentRenaming
	}
	// 搜索、审批和取种期间，远端实例也可能下线或换绑。
	if f.follow != nil && (!f.follow.service.verify(ctx, s.st.Get(), g) || !valid()) {
		return stale()
	}
	if _, err := s.rs.a.hand(ctx, cl, conf.Connection, p); err != nil {
		done = errors.Is(err, errDownloadChanged) || errors.Is(err, errSilent)
		if errors.Is(err, errDownloadChanged) {
			return "Lumibox 已收下下载，但连接刚刚改变。请到原来的网盘核对，不要重复提交。", false, err
		}
		if done {
			return "Lumibox 没有回话，不知道收下了没有。算作交过了，别再存这一条；请用户到 Aleph 的“下载任务”里看看。", false, errSilent
		}
		return "没有存成：" + why(err), false, err
	}
	done = true
	return fmt.Sprintf("已经交给 Lumibox，存到 %s：%s\n进度用 list_downloads 看。", label(p.folder()), orElse(resourceText(f.Title, 200, f.from.Key, conf.Token), "没有名字")), true, nil
}
