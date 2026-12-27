package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 会话草稿只留在本机内存。位置码、工具输出和回复正文都不能充当所有者的确认。
type followProposal struct {
	Card          string           `json:"card"`
	Turn          string           `json:"turn"`
	Name          string           `json:"name"`
	Action        string           `json:"action"`
	Rule          store.FollowRule `json:"rule"`
	Scope         string           `json:"scope"`
	ID            string           `json:"id,omitempty"`
	Rev           string           `json:"rev,omitempty"`
	Paused        bool             `json:"paused,omitempty"`
	Latest        int              `json:"latest,omitempty"`
	NeedsEpisode  bool             `json:"needs_episode,omitempty"`
	RequestedAuto bool             `json:"requested_auto,omitempty"`
	Expires       int64            `json:"expires"`
	Saved         bool             `json:"saved,omitempty"`
	origin        string
	chat          string
	hosted        bool
	busy          bool
}

func chatPermit(st store.State, g store.ResourceGrant, scope string) string {
	if scope != "" && g.Mode == "auto" && g.ID != "" {
		for _, p := range st.ChatFollowPermits {
			if p.Grant == g.ID && p.Scope == scope {
				return p.ID
			}
		}
	}
	return ""
}

func (s *followService) permission(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Grant, Scope string
		Enabled      *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	st := s.ar.st.Get()
	g, key := s.scope(st, in.Grant)
	if in.Enabled == nil || in.Scope == "" || in.Grant == "" || *in.Enabled && (g.Mode != "auto" || key != in.Scope || !s.verify(r.Context(), st, g)) {
		followError(w, errFollowStale)
		return
	}
	err := s.ar.st.UpdateChecked(func(st *store.State) error {
		// 即便实例正在重新配对或网盘临时只读，也可以撤销此前看到的许可。
		// 旧页面不得撤销另一连接新建的许可。
		if *in.Enabled {
			if _, now := s.scope(*st, in.Grant); now != key {
				return errFollowStale
			}
		}
		st.ChatFollowPermits = slices.DeleteFunc(st.ChatFollowPermits, func(p store.ChatFollowPermit) bool {
			return p.Grant == in.Grant && (*in.Enabled || p.Scope == in.Scope)
		})
		if *in.Enabled {
			st.ChatFollowPermits = append(st.ChatFollowPermits, store.ChatFollowPermit{ID: store.NewID(), Grant: g.ID, Scope: key})
		}
		return nil
	})
	if err != nil {
		followError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *followService) proposalsFor(origin string) []followProposal {
	if s == nil || origin == "" {
		return nil
	}
	st := s.ar.st.Get()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []followProposal
	for _, p := range s.proposals {
		if p.origin != origin || p.Expires <= time.Now().Unix() {
			continue
		}
		if _, scope := s.scope(st, p.Rule.Grant); scope == "" || scope != p.Scope {
			continue
		}
		if p.ID != "" && !p.Saved {
			i := followAt(st, p.ID)
			if i < 0 || st.ResourceFollows[i].Rev != p.Rev || !s.live(st, st.ResourceFollows[i]) {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// 提交时再验证草稿对应会话和授权。允许调整筛选条件，禁止在确认时偷换助手或订阅。
func (s *followService) claimProposal(ctx context.Context, id, action string, in followInput) (followProposal, error) {
	var p followProposal
	s.mu.Lock()
	for i, v := range s.proposals {
		if v.Card != in.Proposal || v.Saved || v.busy || v.Expires <= time.Now().Unix() {
			continue
		}
		if v.ID != id || v.Rev != in.Rev || v.Action == "status" {
			break
		}
		if action == "" {
			if (v.Action != "create" && v.Action != "edit") || v.Scope != in.Scope || in.Grant != v.Rule.Grant || (v.NeedsEpisode || in.Auto) && in.Kind == "series" && in.From <= 0 {
				break
			}
		} else if v.Action != action {
			break
		}
		p = v
		s.proposals[i].busy = true
		break
	}
	s.mu.Unlock()
	if p.Card == "" {
		return p, errFollowStale
	}
	st := s.ar.st.Get()
	g, key := s.scope(st, p.Rule.Grant)
	if p.Scope == "" || key != p.Scope || !s.verify(ctx, st, g) || !p.current(s.ar) {
		s.finishProposal(p.Card, store.FollowRule{}, false)
		return p, errFollowStale
	}
	return p, nil
}

func (p followProposal) current(a *agentRes) bool {
	if p.origin == "" {
		return false
	}
	if p.hosted {
		return hostedScope(a.st.Watched(), p.chat) == p.origin
	}
	return a.localChatScope(p.chat) == p.origin
}

func (s *followService) finishProposal(card string, rule store.FollowRule, saved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.proposals {
		p := &s.proposals[i]
		if p.Card == card {
			p.busy = false
			if saved {
				p.Saved = true
				if p.Action == "create" || p.Action == "edit" {
					p.Rule = rule
				}
				if p.Action != "edit" {
					p.Paused = p.Action == "pause"
				}
				p.NeedsEpisode = false
			}
			return
		}
	}
}
