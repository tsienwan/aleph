package server

import (
	"context"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

const followGuide = "本轮涉及订阅。Aleph 按用户原话在会话内处理追更，请以卡片显示的结果为准，不要自行声称创建成功。仅需委派时由受托助手带本轮 reply_to 调用 find_resources，勿用 save_resource、定时任务或命令代替订阅。"

func (r cardRoute) addressedTo(t store.ResourceTarget) bool {
	if r.hostower {
		return t.Kind == "" && len(r.peers) == 1 && r.peers[0].Kind == "hermes" && t.Host == r.peers[0].Host && t.Instance == r.peers[0].Instance && t.Profile == r.peers[0].Profile
	}
	return t.Kind == pluginLink && t.Host == directLink && t.Profile == r.profile && t.Identity != ""
}

// 只在所有者消息被接收后执行。群聊、委派、排队出队及跨连接转换均不可免确认。
func (a *agentRes) beginFollow(r cardRoute, immediate bool) {
	if r.follow == nil || r.follow.delegated {
		return
	}
	st := a.st.Get()
	var own store.ResourceGrant
	for _, g := range st.AgentRes.Grants {
		if r.follow.grants[g.ID] == "" {
			continue
		}
		if r.addressedTo(g.Target) {
			if own.ID != "" {
				return
			}
			own = g
		}
	}
	if own.ID != "" {
		a.follows.scheduleProposal(r, own, immediate)
	}
}

// 工具只能回传经核实的当轮归属，不能创建、编辑订阅或读取列表。即便获准自动保存也只出草稿。
func (a *agentRes) delegatedFollow(code string, origin store.CardOrigin, g store.ResourceGrant) bool {
	a.routes.mu.Lock()
	r, ok := a.routes.active[code]
	a.routes.mu.Unlock()
	if !ok || r.follow == nil || r.origin != origin {
		return false
	}
	if !r.follow.delegated && r.addressedTo(g.Target) {
		return true
	}
	a.follows.scheduleProposal(r, g, false)
	return true
}

func (s *followService) scheduleProposal(r cardRoute, g store.ResourceGrant, immediate bool) {
	key := "chat:" + cardDigest(r.origin.Scope, r.origin.Turn, g.ID)
	if r.follow.grants[g.ID] == "" || !s.lock(key) {
		return
	}
	go func() {
		defer s.unlock(key)
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		s.prepare(ctx, r, g, immediate)
	}()
}

func (s *followService) prepare(ctx context.Context, r cardRoute, g store.ResourceGrant, immediate bool) {
	st := s.ar.st.Get()
	cmd := r.follow
	_, scope := s.scope(st, g.ID)
	if scope == "" || scope != cmd.grants[g.ID] || r.grants[g.ID] != g.Revision {
		return
	}
	for _, x := range s.proposalsFor(r.origin.Scope) {
		if x.Turn == r.origin.Turn && x.Rule.Grant == g.ID {
			return
		}
	}
	base := followProposal{Turn: r.origin.Turn, origin: r.origin.Scope, chat: r.chat, hosted: r.hostower, Scope: scope, Name: g.Name, Action: cmd.action, Expires: time.Now().Add(resourceTTL).Unix()}
	if !base.current(s.ar) || !s.verify(ctx, st, g) {
		return
	}

	var matching []store.ResourceFollow
	for _, f := range st.ResourceFollows {
		if f.Scope != scope || f.Grant != g.ID || !s.live(st, f) || cmd.season != 0 && f.Season != cmd.season {
			continue
		}
		// 可以按订阅名或改过的片名找回规则。编辑仍从整条原规则开始，不把片名反写成搜索词。
		if cmd.title != "" && !names.Same(cmd.title, f.Title) && !names.Same(cmd.title, f.SaveTitle) {
			continue
		}
		matching = append(matching, f)
	}
	if len(matching) > 0 {
		for _, f := range matching {
			p := base
			p.ID, p.Rev, p.Paused, p.Rule = f.ID, f.Rev, f.Paused, f.FollowRule
			p.RequestedAuto = cmd.auto
			for _, ep := range f.Done {
				p.Latest = max(p.Latest, ep)
			}
			for _, x := range f.Results {
				p.Latest = max(p.Latest, singleEpisode(followGuess(f.FollowRule, x.Title, nil)))
			}
			if p.Action == "create" || p.Action == "pause" && f.Paused || p.Action == "resume" && !f.Paused {
				p.Action = "status"
			}
			if p.Action == "edit" {
				if cmd.manual || cmd.auto {
					p.Rule.Auto = cmd.auto && g.Mode == "auto" && f.Kind == "series" && f.Season > 0
				}
				if cmd.quality != 0 && (f.Kind == "series" || f.Kind == "movie") {
					p.Rule.Quality = cmd.quality
				}
				if cmd.keyword != "" {
					p.Rule.Keyword = cmd.keyword
				}
				if cmd.interval != 0 {
					p.Rule.Interval = cmd.interval
				}
				if cmd.annual && f.Kind == "series" && f.Season == 1 {
					p.Rule.Continuous = true
				}
				if cmd.from != 0 && f.Kind == "series" {
					p.Rule.From = cmd.from
				}
				p.NeedsEpisode = p.Rule.Auto && p.Rule.From <= 0
				if cmd.folder != "" {
					p.Rule.Folder = followDestination(resourceDirs(st.Lumibox, g.Dirs), cmd.folder)
				}
			}
			s.addProposal(p)
		}
		return
	}
	if cmd.action != "create" || cmd.title == "" {
		return
	}
	p := base
	p.RequestedAuto = cmd.auto
	p.Rule = store.FollowRule{Title: cmd.title, Kind: "series", Grant: g.ID, Folder: followDestination(resourceDirs(st.Lumibox, g.Dirs), cmd.folder),
		Season: max(cmd.season, 1), Continuous: cmd.annual, From: cmd.from, Quality: cmd.quality, Keyword: cmd.keyword, Interval: cmd.interval, Auto: cmd.auto && g.Mode == "auto"}
	if p.Rule.Interval == 0 {
		p.Rule.Interval = 6
	}
	safe := s.nextEpisode(ctx, st, &p, cmd.season == 0)
	if !p.current(s.ar) || ctx.Err() != nil {
		return
	}
	// 重新核对来自所有者的预授权，自动操作只能新建，不能扩大已存在的规则。
	if permit := cmd.permits[g.ID]; immediate && !cmd.delegated && r.addressedTo(g.Target) && safe && cmd.explicit && permit != "" && p.Rule.Auto && p.Rule.Folder != "" && !p.NeedsEpisode &&
		s.verify(ctx, st, g) && p.current(s.ar) {
		p.Saved = s.updateRule("", "", followInput{FollowRule: p.Rule, Scope: scope}, permit) == nil
	}
	s.addProposal(p)
}

// 先用不带画质或字幕筛选的完整作品名确定起点。只追新集时不因低清版本或已有下载误补旧集。
func (s *followService) nextEpisode(ctx context.Context, st store.State, p *followProposal, checkSeasons bool) bool {
	f := store.ResourceFollow{FollowRule: p.Rule, Scope: p.Scope}
	f.From, f.Quality, f.Keyword = 0, 0, ""
	p.NeedsEpisode = p.Rule.From == 0
	query := f
	if checkSeasons {
		// 用户没说季号时也看其他季，避免自动选错季。
		query.Season = 0
	}
	hits, err := s.search(ctx, st, query)
	if err != nil {
		return false
	}
	safe := true
	for _, h := range hits {
		if h.guess.Season == nil || *h.guess.Season != f.Season {
			safe = false
			continue
		}
		if h.episode == 0 {
			// 单集和双集、合集混在一起时，已知的单集号可能落后于最新一集。
			safe = false
			continue
		}
		p.Latest = max(p.Latest, h.episode)
		if len(h.guess.Doubts) > 0 || !names.Same(h.guess.Titles[0], f.Title) || h.guess.Year != 0 && f.Year == 0 {
			safe = false
		}
	}
	safe = safe && p.Latest > 0 && s.live(s.ar.st.Get(), f)
	if safe {
		lb := st.Lumibox
		title, year := f.SaveWork()
		lib, err := s.ar.rs.a.checkLibrary(ctx, lumibox.New(lb.URL, lb.Token), lb.Connection, f.Folder, names.Target{Title: title, Year: year, Kind: names.Series, Season: &f.Season}, "", f.FolderStyle)
		if err != nil {
			safe = false
		} else {
			for _, ep := range slices.Concat(lib.Episodes, lib.Pending) {
				p.Latest = max(p.Latest, ep)
			}
		}
	}
	if safe && p.NeedsEpisode && p.Latest < 99999 {
		p.Rule.From = p.Latest + 1
		p.NeedsEpisode = false
	}
	return safe
}

func (s *followService) addProposal(p followProposal) {
	p.Card = store.NewID() + store.NewID()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	s.proposals = slices.DeleteFunc(s.proposals, func(v followProposal) bool { return v.Expires <= now })
	if len(s.proposals) >= 128 {
		s.proposals = slices.Delete(s.proposals, 0, 1)
	}
	s.proposals = append(s.proposals, p)
}
