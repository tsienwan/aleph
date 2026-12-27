package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 每次只处理一个订阅，不并发扫网盘。重启后只检查过期项，不补跑每一次错过的检查。
func (s *followService) loop(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		st := s.ar.st.Get()
		for _, f := range st.ResourceFollows {
			if ctx.Err() != nil {
				return
			}
			if !f.Paused && f.Next <= time.Now().Unix() && s.live(st, f) {
				s.run(ctx, f.ID)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-tick.C:
		}
	}
}

// 复用下载确认和助手机制时仍然绑定当时的订阅、连接、权限及版本。
type followToken struct {
	service                 *followService
	id, rev                 string
	result, fingerprint     string
	rule                    store.FollowRule // 本次搜索使用的不可变规则，编辑订阅后旧候选失效
	unfilteredYear, episode int
}

func (v *followToken) active(st store.State) bool {
	if v == nil {
		return true
	}
	n := followAt(st, v.id)
	if n < 0 {
		return false
	}
	f := st.ResourceFollows[n]
	if f.Paused || f.Rev != v.rev || f.FollowRule != v.rule || !v.service.live(st, f) {
		return false
	}
	// 授权追更可在写回搜索列表之前生成确认单。按指纹撤销已忽略的候选，不依赖本轮列表是否已写回。
	if f.Grant != "" {
		return !slices.Contains(f.Seen, v.fingerprint)
	}
	return slices.ContainsFunc(f.Results, func(m store.FollowResult) bool { return m.ID == v.result })
}

// 自动模式下，若最终命名计划与订阅不符，降为逐次确认。
func (v *followToken) accept(d deal, unavailable bool) bool {
	p := d.plan
	if unavailable || p == nil || p.Kind != "series" || p.Dst != v.rule.Folder || d.place == nil || d.place.Keep ||
		p.Season == nil || *p.Season != v.rule.Season || p.Episode == nil || *p.Episode != v.episode || p.EpisodeTo != nil || p.SeasonTo != nil || p.Point != 0 {
		return false
	}
	// 旧订阅和自定义命名都要核对原资源、匹配到的作品及实际目录的年份。
	if v.unfilteredYear != 0 && p.Year != 0 && v.unfilteredYear != p.Year {
		return false
	}
	if v.rule.SaveTitle == "" {
		if !names.Same(p.Title, v.rule.Title) || v.rule.Year != 0 && p.Year != v.rule.Year {
			return false
		}
	} else if p.Title != v.rule.SaveTitle || p.Year != v.rule.SaveYear {
		return false
	}
	if v.rule.FolderStyle != "" {
		return strings.EqualFold(p.Folder, (saveAs{FolderStyle: v.rule.FolderStyle}).standardFolder(names.Target{Kind: names.Series, Title: p.Title, Year: p.Year}))
	}
	_, y, _ := names.ReadFolder(p.Folder)
	return y == 0 || v.unfilteredYear == 0 || y == v.unfilteredYear
}

// 年番只有明确的单集编号才可按连续集数处理。普通订阅仍要求原始季号。
var annualEpisode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])ep\s*0*[1-9][0-9]{0,4}(?:$|[^a-z0-9])|第\s*0*[1-9][0-9]{0,4}\s*[话集話]`)

func followGuess(f store.FollowRule, title string, cats []int) names.Guess {
	g := names.Parse(title, cats)
	if f.Continuous && f.Season <= 1 && g.Season == nil && singleEpisode(g) > 0 && annualEpisode.MatchString(title) {
		g.Season = new(1)
	}
	return g
}

func followMatches(f store.FollowRule, g names.Guess, title string) bool {
	if string(g.Kind) != f.Kind || !slices.ContainsFunc(g.Titles, func(t string) bool { return names.Same(t, f.Title) }) {
		return false
	}
	if f.Year != 0 && g.Year != f.Year || f.Quality != 0 && (g.Doubt(names.DoubtQuality) || followQuality(g) < f.Quality) {
		return false
	}
	if f.Season > 0 && (g.Season == nil || *g.Season != f.Season) || f.From > 0 && (g.Episode == nil || *g.Episode < f.From) {
		return false
	}
	return f.Keyword == "" || strings.Contains(strings.ToLower(title), strings.ToLower(f.Keyword))
}

func singleEpisode(g names.Guess) int {
	if g.Kind == names.Series && g.Episode != nil && *g.Episode > 0 && g.Point == 0 && g.EpisodeTo == nil && g.SeasonTo == nil && !g.Pack && !g.Loose && !g.Doubt(names.DoubtEpisode) && !g.Doubt(names.DoubtSeason) {
		return *g.Episode
	}
	return 0
}

type followMatch struct {
	store.FollowResult
	data    found
	guess   names.Guess
	episode int
}

func (s *followService) search(ctx context.Context, st store.State, f store.ResourceFollow) ([]followMatch, error) {
	release := s.ar.searches.beginSearch(orElse(f.Grant, "follows"), time.Now())
	if release == nil {
		return nil, errAgentLimit
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	c := st.Indexer
	items, err := indexer.New(c.URL, c.Key, c.Kind).Search(ctx, f.Title)
	if err != nil {
		return nil, err
	}
	var matches []followMatch
	for _, it := range items {
		it.Title = resourceText(it.Title, 300, c.Key, st.Lumibox.Token)
		it.Source = resourceText(it.Source, 60, c.Key, st.Lumibox.Token)
		g := followGuess(f.FollowRule, it.Title, it.Cats)
		if !followMatches(f.FollowRule, g, it.Title) {
			continue
		}
		fp := cardDigest(f.Scope, it.SameResourceKey())
		if slices.Contains(f.Seen, fp) {
			continue
		}
		ep := singleEpisode(g)
		x := store.FollowResult{ID: store.NewID(), Fingerprint: fp, Title: it.Title, Size: it.Size, Source: it.Source, Seeders: it.Seeders}
		// 同版本换了做种数不会反复提醒；同一编号仍需逐项核对，不能只比较显示名。
		for _, old := range f.Results {
			if old.Fingerprint == fp && old.Title == it.Title && old.Source == it.Source && old.Size == it.Size {
				x.ID = old.ID
				break
			}
		}
		t := &followToken{service: s, id: f.ID, rev: f.Rev, rule: f.FollowRule, episode: ep, result: x.ID, fingerprint: fp}
		// 已设置搜索年份时，followMatches 已严格核对，用户可以指定另一资料年份。
		// 未限年份时，首季标题里出现的年份仍须和保存目标一致。
		if f.Year == 0 {
			t.unfilteredYear = g.Target().Year
		}
		matches = append(matches, followMatch{x, found{Item: it, exp: time.Now().Add(resourceTTL), from: c, follow: t}, g, ep})
	}
	return matches, nil
}

func (s *followService) run(parent context.Context, id string) {
	if !s.lock(id) {
		return
	}
	defer s.unlock(id)
	st := s.ar.st.Get()
	i := followAt(st, id)
	if i < 0 {
		return
	}
	f := st.ResourceFollows[i]
	if f.Paused || f.Next > time.Now().Unix() || !s.live(st, f) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	grant, _ := s.scope(st, f.Grant)
	status := "ok"
	var hits []followMatch
	switch {
	case !s.verify(ctx, st, grant):
		status = "unavailable"
	default:
		var err error
		hits, err = s.search(ctx, st, f)
		switch {
		case errors.Is(err, errAgentLimit):
			status = "limited"
		case err != nil:
			status = "failed"
		case len(hits) == 0:
			status = "empty"
		default:
			if !s.live(s.ar.st.Get(), f) {
				return
			}
			hits, status = s.filter(ctx, st, f, grant, hits)
		}
	}
	if parent.Err() != nil {
		return
	}
	// 写回前再次核对。即使用户在等待搜索时更改了连接，也不能把结果交给新实例。
	now := time.Now()
	var cache map[string]found
	err := s.ar.st.UpdateChecked(func(t *store.State) error {
		j := followAt(*t, id)
		if j < 0 {
			return errFollowStale
		}
		cur := &t.ResourceFollows[j]
		if cur.Rev != f.Rev || cur.Paused || !s.live(*t, *cur) {
			return errFollowStale
		}
		cur.Checked, cur.Next, cur.Status = now.Unix(), now.Add(time.Duration(cur.Interval)*time.Hour).Unix(), status
		// 避免同时启动时网盘还没准备好，一次临时故障就错过整天的更新。
		if status == "failed" || status == "unavailable" || status == "limited" {
			cur.Next = now.Add(time.Hour).Unix()
			if len(hits) == 0 {
				return nil
			}
		}
		cache = make(map[string]found)
		prev := cur.Results
		cur.Results = nil
		for _, m := range hits[:min(agentShown, len(hits))] {
			cache[m.ID] = m.data
			m.NewAt = now.Unix()
			if i := slices.IndexFunc(prev, func(x store.FollowResult) bool { return x.Fingerprint == m.Fingerprint }); i >= 0 {
				m.NewAt = prev[i].NewAt
			}
			cur.Results = append(cur.Results, m.FollowResult)
		}
		return nil
	})
	if err == nil && cache != nil {
		s.mu.Lock()
		s.cached[id] = cache
		s.mu.Unlock()
	}
}

func (s *followService) filter(ctx context.Context, st store.State, f store.ResourceFollow, grant store.ResourceGrant, hits []followMatch) ([]followMatch, string) {
	lb := st.Lumibox
	c := lumibox.New(lb.URL, lb.Token)
	// 索引仍用原名查询；查重按实际保存作品核对，避免改名后每一轮都当成新集。
	name, year := f.SaveWork()
	title := names.Target{Title: name, Kind: names.Kind(f.Kind), Year: year}
	if f.Season > 0 {
		title.Season = &f.Season
	}
	lib, err := s.ar.rs.a.checkLibrary(ctx, c, lb.Connection, f.Folder, title, "", f.FolderStyle)
	if err != nil {
		return nil, "unavailable"
	}
	count := map[int]int{}
	for _, m := range hits {
		count[m.episode]++
	}
	left := make([]followMatch, 0, len(hits))
	status := "ok"
	for _, m := range hits {
		ep := m.episode
		if ep > 0 && m.guess.Season != nil && lib.Season != nil && *m.guess.Season == *lib.Season &&
			(slices.Contains(lib.Episodes, ep) || slices.Contains(lib.Pending, ep)) {
			continue
		}
		if f.Kind == "movie" && lib.Exact() && f.Quality == 0 {
			continue
		}
		// 合集、模糊结果、多个版本或有同季整包正在下载，都只提醒。每轮最多自动送出一集。
		// 曾自动提交但库里已经找不到的集数仍可人工补选，不能阻塞下一集或自动重试。
		manual := slices.Contains(f.Done, ep) || slices.Contains(f.Review, ep)
		if f.Auto && status == "ok" && ep > 0 && count[ep] == 1 && !manual && !lib.Downloading && m.Seeders > 0 &&
			len(m.guess.Doubts) == 0 && m.guess.Season != nil && *m.guess.Season == f.Season && names.Same(m.guess.Titles[0], f.Title) {
			if !s.reserveEpisode(f, ep) {
				return nil, "unavailable"
			}
			queued, err := s.send(ctx, grant, f, m.data, false)
			switch {
			case errors.Is(err, errSilent) || errors.Is(err, errDownloadChanged):
				status = "uncertain"
				continue
			case err != nil:
				s.releaseEpisode(f, ep, false)
				if errors.Is(err, errAgentLimit) {
					status = "limited"
				} else {
					status = "failed"
				}
			case queued:
				s.releaseEpisode(f, ep, true)
				status = "review"
			default:
				status = "sent"
				continue
			}
		}
		left = append(left, m)
	}
	if status == "ok" && len(left) == 0 {
		status = "empty"
	}
	return left, status
}

// 投递前落盘，回执不明确时保留占位。网络中断或重启不能触发同一集再次自动下载。
func (s *followService) reserveEpisode(f store.ResourceFollow, ep int) bool {
	return s.ar.st.UpdateChecked(func(st *store.State) error {
		n := followAt(*st, f.ID)
		if n < 0 || !s.live(*st, f) {
			return errFollowStale
		}
		cur := &st.ResourceFollows[n]
		if cur.Rev != f.Rev || cur.Paused || slices.Contains(cur.Done, ep) || slices.Contains(cur.Review, ep) || len(cur.Done)+len(cur.Review) >= 4096 {
			return errFollowStale
		}
		cur.Done = append(cur.Done, ep)
		cur.Status = "uncertain"
		return nil
	}) == nil
}

func (s *followService) releaseEpisode(f store.ResourceFollow, ep int, review bool) {
	_ = s.ar.st.Update(func(st *store.State) {
		if i := followAt(*st, f.ID); i >= 0 && st.ResourceFollows[i].Rev == f.Rev {
			cur := &st.ResourceFollows[i]
			cur.Done = slices.DeleteFunc(cur.Done, func(n int) bool { return n == ep })
			if review {
				cur.Review = append(cur.Review, ep)
			}
		}
	})
}

// 只有点击才把这条结果放入网页或助手的短期候选池，定时扫描不会挤掉会话候选。
func (s *followService) offer(x found, g store.ResourceGrant) (string, error) {
	rs := s.ar.rs
	rs.mu.Lock()
	defer rs.mu.Unlock()
	now := time.Now()
	if !rs.valid(x, now) {
		return "", errFollowGone
	}
	if rs.m == nil {
		rs.m = map[string]found{}
	}
	n := 0
	for id, o := range rs.m {
		if now.After(o.exp) {
			delete(rs.m, id)
			continue
		}
		if o.follow != nil && o.follow.id == x.follow.id && o.follow.rev == x.follow.rev && o.SameResourceKey() == x.SameResourceKey() && o.Title == x.Title && o.grant == g.ID {
			return id, nil
		}
		if o.follow != nil {
			n++
		}
	}
	if n >= resourceMax {
		return "", errFollowBusy
	}
	x.agent, x.grant, x.revision = g.ID != "", g.ID, g.Revision
	id := store.NewID()
	rs.m[id] = x
	return id, nil
}

func (s *followService) send(ctx context.Context, g store.ResourceGrant, f store.ResourceFollow, x found, manual bool) (bool, error) {
	if g.ID == "" || g.ID != f.Grant || !manual && (!f.Auto || g.Mode != "auto") {
		return false, errFollowStale
	}
	id, err := s.offer(x, g)
	if err != nil {
		return false, err
	}
	call := mcpCall{ctx: ctx, grant: g, forceReview: manual, still: func() bool { return ctx.Err() == nil && x.follow.active(s.ar.st.Get()) }}
	_, _, err = s.ar.submit(call, id, f.Folder, nil)
	rs := s.ar.rs
	rs.mu.Lock()
	_, pending := s.ar.approvals[id]
	_, sent := s.ar.sent[id]
	delete(rs.m, id)
	rs.mu.Unlock()
	if err == nil && !pending && !sent {
		return false, errFollowBusy
	}
	return pending, err
}

func (s *followService) pick(w http.ResponseWriter, r *http.Request, st store.State, f store.ResourceFollow, result string) error {
	n := slices.IndexFunc(f.Results, func(x store.FollowResult) bool { return x.ID == result })
	if n < 0 || s.pendingResults()[result] {
		return errFollowGone
	}
	g, _ := s.scope(st, f.Grant)
	if !s.verify(r.Context(), st, g) {
		return errFollowStale
	}
	s.mu.Lock()
	x, ok := s.cached[f.ID][result]
	s.mu.Unlock()
	if !ok || !x.validFor(st.Indexer, time.Now()) {
		hits, err := s.search(r.Context(), st, f)
		if err != nil {
			return errFollowBusy
		}
		n := slices.IndexFunc(hits, func(m followMatch) bool { return m.ID == result })
		if n < 0 {
			return errFollowGone
		}
		x = hits[n].data
	}
	if x.follow == nil || x.follow.rev != f.Rev || !x.follow.active(s.ar.st.Get()) {
		return errFollowStale
	}
	if f.Grant == "" {
		id, err := s.offer(x, g)
		if err != nil {
			return err
		}
		item := resourceResult(id, x.Item, nil)
		item.Recommended = f.Folder
		writeJSON(w, 200, map[string]any{"item": item, "tidy": s.ar.rs.a.canPlace(r.Context())})
		return nil
	}
	pending, err := s.send(r.Context(), g, f, x, true)
	if err != nil {
		approvalError(w, err)
		return nil
	}
	if !pending {
		return errFollowGone
	}
	_ = s.ar.st.Update(func(t *store.State) {
		if j := followAt(*t, f.ID); j >= 0 && t.ResourceFollows[j].Rev == f.Rev {
			cur := &t.ResourceFollows[j]
			cur.Status = "review"
			for i, x := range cur.Results {
				if x.ID == result {
					cur.Results[i].NewAt = 0
				}
			}
			if ep := x.follow.episode; f.Auto && ep > 0 && !slices.Contains(cur.Review, ep) && len(cur.Review) < 4096 {
				cur.Review = append(cur.Review, ep)
			}
		}
	})
	writeJSON(w, 200, map[string]bool{"request": true})
	return nil
}
