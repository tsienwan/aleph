package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

const (
	directLink    = "direct"
	pluginLink    = "plugin"
	dashboardLink = "dashboard"
)

var errResourceLink = errors.New("无法核对 Hermes 的连接或助手")

type linkBot struct {
	Target   store.ResourceTarget `json:"target"`
	Name     string               `json:"name"`
	Online   bool                 `json:"online"`
	Conflict bool                 `json:"conflict,omitempty"`
	Skill    string               `json:"skill,omitempty"`
	hermes.SkillVersions
	managed string
}
type linkGroup struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	URL     string    `json:"url"`
	Bots    []linkBot `json:"bots"`
	Problem string    `json:"problem,omitempty"`
}

// 只使用后端保存的地址。对话密钥只发给原来的网关，不尝试其他端口或控制台。
func (s *agentRes) connections(st store.State) []store.ResourceLink {
	var out []store.ResourceLink
	if st.Hermes.URL != "" && st.Hermes.Key != "" {
		l := store.ResourceLink{ID: directLink, Kind: pluginLink, URL: st.Hermes.URL, Key: st.Hermes.Key}
		if b := st.HermesBinding; b.ID != "" {
			l.Endpoint, l.PinnedInstance, l.PinnedBinding = b.Endpoint, b.Instance, b.ID
		} else if u := s.rs.a.o.PublicURL; u != nil {
			l.Endpoint = strings.TrimSuffix(u.String(), "/") + "/agent-resources"
		}
		out = append(out, l)
	}
	return append(out, st.ResourceLinks...)
}
func (s *agentRes) connection(st store.State, t store.ResourceTarget) (store.ResourceLink, bool) {
	for _, l := range s.connections(st) {
		if l.ID == t.Host && l.URL == t.URL && l.Kind == t.Kind && l.Endpoint == t.Endpoint && t.Endpoint != "" &&
			(l.PinnedInstance == "" || l.PinnedInstance == t.Instance) {
			return l, true
		}
	}
	return store.ResourceLink{}, false
}

func readLink(ctx context.Context, l store.ResourceLink, grants []store.ResourceGrant) linkGroup {
	g := linkGroup{ID: l.ID, Kind: l.Kind, URL: l.URL, Bots: []linkBot{}, Problem: "unavailable"}
	t := store.ResourceTarget{URL: l.URL, Host: l.ID, Kind: l.Kind, Endpoint: l.Endpoint}
	if l.Kind == dashboardLink {
		d := hermes.NewDashboard(l.URL, l.Key)
		instance, err := d.Instance(ctx)
		if err != nil {
			return g
		}
		ps, err := d.Profiles(ctx)
		if err != nil || len(ps) == 0 || len(ps) > 256 {
			return g
		}
		t.Instance = instance
		for _, p := range ps {
			t.Profile = p.Profile
			g.Bots = append(g.Bots, linkBot{Target: t, Name: p.Name, Online: true})
		}
	} else if l.Kind == pluginLink {
		d, err := hermes.New(l.URL, l.Key).LinkProfiles(ctx)
		if err != nil || l.PinnedBinding != d.Binding || l.PinnedInstance != "" && d.Instance != l.PinnedInstance {
			return g
		}
		if d.URL == "" || d.URL != l.Endpoint {
			g.Problem = "endpoint"
			return g
		}
		t.Instance = d.Instance
		for _, p := range d.Targets {
			t.Profile, t.Identity = p.Profile, p.Identity
			owned := slices.ContainsFunc(grants, func(x store.ResourceGrant) bool { return x.Target == t && x.ID == p.Grant })
			conflict := p.State != "empty" && !(p.State == "managed" && owned && p.URL == t.Endpoint)
			g.Bots = append(g.Bots, linkBot{Target: t, Name: p.Name, Online: p.Online, Conflict: conflict,
				Skill: p.Skill, SkillVersions: p.SkillVersions, managed: p.Grant})
		}
	} else {
		return g
	}
	g.Problem = ""
	return g
}
func (s *agentRes) links(w http.ResponseWriter, r *http.Request) {
	st := s.st.Get()
	links := s.connections(st)
	groups := make([]linkGroup, len(links))
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i, l := range links {
		wg.Go(func() {
			groups[i] = readLink(ctx, l, st.AgentRes.Active())
			for j, b := range groups[i].Bots {
				for _, op := range st.LinkPending {
					// 上次已撤销或未生效的配对会在再次授权时先恢复，实际写入前仍重新查冲突。
					if op.Target == b.Target && b.Online && b.Conflict && b.managed == op.Grant {
						groups[i].Bots[j].Conflict = false
						if b.Skill == "conflict" {
							// 配对恢复只适用于资源授权，不能因此放开技能冲突的移除操作。
							groups[i].Bots[j].SkillVersions = hermes.SkillVersions{}
						}
					}
				}
			}
		})
	}
	wg.Wait()
	if !slices.Equal(links, s.connections(s.st.Get())) {
		targetInvalid(w)
		return
	}
	base := ""
	if u := s.rs.a.o.PublicURL; u != nil {
		base = strings.TrimSuffix(u.String(), "/")
	}
	writeJSON(w, 200, map[string]any{"groups": groups, "base": base})
}

// 先重新读取身份、绑定和技能归属。前端的目标只能选中已有连接，不能提供新的访问地址。
func (s *agentRes) setResourceSkill(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target           store.ResourceTarget
		Action           string
		ExpectedVersion  *string `json:"expected_version"`
		InstalledVersion *string `json:"installed_version"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.linking.TryLock() {
		writeErr(w, 409, "link_busy", "正在配置 Hermes，请稍后再试。")
		return
	}
	defer s.linking.Unlock()
	t := in.Target
	st := s.st.Get()
	l, ok := s.connection(st, t)
	if !ok || l.Kind != pluginLink || t.Identity == "" || in.Action != "install" && in.Action != "remove" ||
		(in.ExpectedVersion == nil) != (in.InstalledVersion == nil) {
		targetInvalid(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	group := readLink(ctx, l, st.AgentRes.Active())
	i := slices.IndexFunc(group.Bots, func(b linkBot) bool {
		if b.Target != t || !b.Online || b.Conflict || b.Skill == "" {
			return false
		}
		// 冲突时仅可按用户刚看到的双版本移除。旧页面未传版本，不得代填。
		return b.Skill != "conflict" || in.Action == "remove" && in.ExpectedVersion != nil && b.RemovableConflict()
	})
	if i < 0 {
		targetInvalid(w)
		return
	}
	versions := group.Bots[i].SkillVersions
	// 页面给出了版本时，插件更新、回退或其他设备抢先安装都会使本次操作失效。
	// 旧页面没有传版本时，仍把刚读到的两项交给插件在写入时再次核对。
	if in.ExpectedVersion != nil && (*in.ExpectedVersion == "" || *in.ExpectedVersion != versions.SkillLatest || *in.InstalledVersion != versions.SkillVersion) {
		targetInvalid(w)
		return
	}
	if current, ok := s.connection(s.st.Get(), t); !ok || current != l {
		targetInvalid(w)
		return
	}
	result, err := hermes.New(l.URL, l.Key).SetResourceSkill(ctx, t.Instance, t.Profile, t.Identity, in.Action, versions)
	if current, ok := s.connection(s.st.Get(), t); err != nil || !ok || current != l {
		targetInvalid(w)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *agentRes) addLink(w http.ResponseWriter, r *http.Request) {
	var in struct{ Kind, URL, Key, Base string }
	if !readJSON(w, r, &in) {
		return
	}
	l := store.ResourceLink{ID: store.NewID(), Kind: in.Kind, Key: strings.TrimSpace(in.Key)}
	var err error
	switch l.Kind {
	case pluginLink:
		l.URL, err = hermes.CleanURL(in.URL)
	case dashboardLink:
		l.URL, err = hermes.CleanDashboardURL(in.URL)
	default:
		err = errResourceLink
	}
	base, e := hermes.CleanURL(in.Base)
	u, _ := url.Parse(base)
	if err != nil || e != nil || u == nil || u.Path != "" || base != strings.TrimRight(strings.TrimSpace(in.Base), "/") || l.Key == "" || len(l.Key) > 4096 || strings.ContainsAny(l.Key, "\r\n") {
		writeErr(w, 400, "bad_request", "请核对 Hermes 地址、密钥和 Aleph 地址。")
		return
	}
	l.Endpoint = base + "/agent-resources"
	st := s.st.Get()
	duplicate := func(st store.State) bool {
		return len(st.ResourceLinks) >= 12 || slices.ContainsFunc(s.connections(st), func(x store.ResourceLink) bool {
			return strings.EqualFold(x.URL, l.URL) || x.Key == l.Key
		})
	}
	if duplicate(st) {
		writeErr(w, 409, "link_in_use", "该地址已接入或已达到连接上限。")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if g := readLink(ctx, l, nil); g.Problem != "" {
		writeErr(w, 409, "link_failed", "请核对 Hermes 的接入方式、凭据和 Aleph 地址。")
		return
	}
	s.changeOrReply(w, func(st *store.State) (string, string) {
		if duplicate(*st) {
			return "link_in_use", "该地址已接入或已达到连接上限。"
		}
		// 凭据重置后只在同一地址复用本地编号。清理还必须由远端验证实例与助手身份。
		for _, op := range st.LinkPending {
			t := op.Target
			if t.Host != directLink && t.URL == l.URL && t.Endpoint == l.Endpoint && t.Kind == l.Kind {
				l.ID = t.Host
				break
			}
		}
		st.ResourceLinks = append(st.ResourceLinks, l)
		return "", ""
	})
}
func (s *agentRes) removeLink(w http.ResponseWriter, r *http.Request) {
	if !s.linking.TryLock() {
		writeErr(w, 409, "link_busy", "正在配置 Hermes，请稍后再试。")
		return
	}
	defer s.linking.Unlock()
	id := r.PathValue("id")
	s.changeOrReply(w, func(st *store.State) (string, string) {
		for _, x := range st.AgentRes.Active() {
			if x.Target.Kind != "" && x.Target.Host == id {
				return "link_in_use", "请先撤销此连接下的助手授权。"
			}
		}
		st.ResourceLinks = slices.DeleteFunc(st.ResourceLinks, func(l store.ResourceLink) bool { return l.ID == id })
		return "", ""
	})
}
func (s *agentRes) changeOrReply(w http.ResponseWriter, f func(*store.State) (string, string)) {
	if s.change(w, f) {
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

// 远端先核对工具和权限，再生效。探测期间的新密钥不能调用任何工具。
type linkProbe struct {
	grant  store.ResourceGrant
	listed atomic.Bool
}

func (s *agentRes) preview(hash string) *linkProbe {
	v, _ := s.staged.Load(hash)
	p, _ := v.(*linkProbe)
	return p
}

// 同一实例通过不同网关别名接入时仍只有一个授权。地址及连接编号仍参与写入校验。
func sameAssistant(a, b store.ResourceTarget) bool {
	return a == b || a.Kind != "" && a.Kind == b.Kind && a.Instance != "" && a.Instance == b.Instance && a.Profile == b.Profile
}

func operation(g store.ResourceGrant, action string) store.LinkOperation {
	return store.LinkOperation{Target: g.Target, Grant: g.ID, Mode: g.Mode, Hash: g.Hash, Action: action, Transaction: store.NewID() + store.NewID()}
}
func (op linkOperation) dashboard() hermes.ResourceLink {
	t := op.Target
	return hermes.ResourceLink{Instance: t.Instance, Profile: t.Profile, ID: op.Grant, Endpoint: t.Endpoint, Mode: op.Mode, Hash: op.Hash}
}

type linkOperation store.LinkOperation

func (op linkOperation) update(ctx context.Context, l store.ResourceLink, action, key string) (bool, error) {
	t := op.Target
	u := hermes.LinkUpdate{Version: 1, Bridge: t.Instance, Profile: t.Profile, Identity: t.Identity, URL: t.Endpoint, Grant: op.Grant, Mode: op.Mode, Key: key}
	if action != "disconnect" {
		u.Transaction = op.Transaction
	}
	return hermes.New(l.URL, l.Key).UpdateLink(ctx, action, u)
}

func (s *agentRes) prepare(ctx context.Context, l store.ResourceLink, op store.LinkOperation, old store.ResourceGrant, key string) (bool, error) {
	if l.Kind == dashboardLink {
		var previous *hermes.ResourceLink
		if old.ID != "" {
			p := linkOperation(operation(old, "")).dashboard()
			previous = &p
		}
		return true, hermes.NewDashboard(l.URL, l.Key).Prepare(ctx, linkOperation(op).dashboard(), key, previous)
	}
	return linkOperation(op).update(ctx, l, "connect", key)
}

// 一个助手的收尾失败不会拦住其他助手。下次同一助手授权前先重试，绝不将旧请求发到新地址。
func (s *agentRes) finishLink(ctx context.Context, op store.LinkOperation) bool {
	st := s.st.Get()
	l, ok := s.connection(st, op.Target)
	if !ok || !slices.Contains(st.LinkPending, op) {
		return false
	}
	var err error
	if l.Kind == dashboardLink {
		err = hermes.NewDashboard(l.URL, l.Key).Disconnect(ctx, linkOperation(op).dashboard())
	} else {
		_, err = linkOperation(op).update(ctx, l, op.Action, "")
	}
	if err != nil {
		return false
	}
	return s.st.Update(func(st *store.State) {
		st.LinkPending = slices.DeleteFunc(st.LinkPending, func(x store.LinkOperation) bool { return x == op })
	}) == nil
}
func (s *agentRes) finishTarget(ctx context.Context, t store.ResourceTarget) bool {
	for _, op := range s.st.Get().LinkPending {
		if op.Target == t && !s.finishLink(ctx, op) {
			return false
		}
	}
	return true
}

// 离线撤销后，部署工具必须等到原网关清理工具才能解除绑定。复用每分钟的核对，
// 在同一实例恢复后继续原来的事务，不要求用户重新授权一次。
func (s *agentRes) recoverBoundLinks(ctx context.Context) {
	if !s.linking.TryLock() {
		return
	}
	defer s.linking.Unlock()
	st := s.st.Get()
	if st.HermesBinding.ID == "" || len(st.LinkPending) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var bots []linkBot
	for _, op := range st.LinkPending {
		if op.Target.Host != directLink || op.Target.Kind != pluginLink {
			continue
		}
		l, ok := s.connection(st, op.Target)
		if !ok {
			continue
		}
		if bots == nil {
			g := readLink(ctx, l, nil)
			if g.Problem != "" {
				return
			}
			bots = g.Bots
		}
		if slices.ContainsFunc(bots, func(b linkBot) bool { return b.Online && b.Target == op.Target }) {
			s.finishLink(ctx, op)
		}
	}
}

// 交付前先记录回滚意图。只有本地授权已原子落盘，才改为提交插件事务或移除控制台的旧工具。
func completeLink(st *store.State, op store.LinkOperation, previous store.ResourceGrant) {
	i := slices.Index(st.LinkPending, op)
	if op.Target.Kind == pluginLink {
		st.LinkPending[i].Action = "finalize"
	} else if previous.ID != "" {
		st.LinkPending[i] = operation(previous, "disconnect")
	} else {
		st.LinkPending = slices.Delete(st.LinkPending, i, i+1)
	}
}
