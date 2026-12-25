package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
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

var (
	errAgentLimit    = errors.New("本小时下载额度已用完，请稍后再确认。")
	errAgentRenaming = errors.New("目标文件夹正在改名，请稍后再确认。")
	errAgentFetch    = errors.New("暂时取不到资源，请稍后再确认。")
)

// 同一次搜索的编号只能交一次。另一次搜索命中相同来源时仅提醒，交由所有者判断。
func (s *agentRes) reserve(id string, now time.Time, g store.ResourceGrant, dst string, approval *approval) (found, bool, string, error) {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	no := func(msg string) (found, bool, string, error) { return found{}, false, msg, errDownloadStale }
	s.purgeLocked(now)
	pending, waiting := s.approvals[id]
	f, ok := s.rs.m[id]
	if approval != nil {
		if !waiting || pending.ID != approval.ID || pending.State != "pending" {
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
	for k, at := range s.sent {
		if now.Sub(at) >= agentWindow {
			s.releaseLocked(k)
		}
	}
	if _, ok := s.sent[id]; ok {
		return no("这一条已经交过了，不会重复下。进度用 list_downloads 看。")
	}
	owner := orElse(g.ID, "legacy")
	fp := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s", s.st.Lumibox().Connection, dst, f.SameResourceKey()))))
	count, first, personal, similar := 0, now, now, false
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
		similar = similar || s.fingerprints[k] == fp
	}
	for k, p := range s.approvals {
		if k != id && p.fingerprint == fp {
			similar = true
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
	stale := func() (string, bool, error) { return "设置刚刚改过，没有存。", true, errDownloadStale }
	if conf.URL == "" || g.Mode == "search" || !c.still() {
		return stale()
	}
	f, similar, msg, err := s.reserve(id, time.Now(), g, dst, approved)
	if err != nil {
		return msg, true, err
	}
	done := false
	defer func() {
		s.rs.mu.Lock()
		defer s.rs.mu.Unlock()
		if !done {
			s.releaseLocked(id)
		}
		if pending, exists := s.approvals[id]; approved != nil && exists && pending.ID == approved.ID {
			if done || errors.Is(result, errDownloadStale) {
				delete(s.approvals, id)
				delete(s.rs.m, id)
			} else {
				pending.State = "pending"
				s.approvals[id] = pending
				s.purgeLocked(time.Now())
			}
		}
	}()
	valid := func() bool {
		now := s.st.Lumibox()
		return c.still() && s.rs.valid(f, time.Now()) && slices.Contains(s.dirs(g), dst) &&
			now.Connection == conf.Connection && now.URL == conf.URL && now.Token == conf.Token
	}
	if !valid() {
		return stale()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), 90*time.Second)
	defer cancel()
	cl := lumibox.New(conf.URL, conf.Token)
	l, err := cl.Dir(ctx, dst)
	if err != nil {
		var e *lumibox.Error
		if errors.As(err, &e) && e.Status == 404 {
			return "找不到 " + dst + "，可能改了名或者移走了。请用户在 Aleph 的“" + agentResPath + "”里重新选。", true, err
		}
		return "没有存成：" + why(err), false, err
	}
	d, unavailable := s.dealFor(ctx, f, dst, l.Items)
	if !valid() {
		return stale()
	}
	if s.rs.a.renaming(d.folder()) {
		return "没有存成：" + tidy(d.folder(), 300) + " 正在改名，等一会儿再存。", true, errAgentRenaming
	}
	if approved != nil {
		if approved.connection != conf.Connection {
			return stale()
		}
		if !reflect.DeepEqual(approved.deal, d) {
			if unavailable {
				return errAgentFetch.Error(), false, errAgentFetch
			}
			return stale()
		}
	} else if g.Mode == "confirm" || similar {
		return s.enqueue(id, g, f, d, conf.Connection, similar), true, nil
	}
	s.rs.mu.Lock()
	owner := store.TaskOwner{Grant: s.owners[id], Fingerprint: s.fingerprints[id]}
	s.rs.mu.Unlock()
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
	return fmt.Sprintf("已经交给 Lumibox，存到 %s：%s\n进度用 list_downloads 看。", tidy(p.folder(), 300), orElse(tidy(f.Title, 200), "没有名字")), true, nil
}
