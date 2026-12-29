package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

const maxFollows = 32

// 订阅由本机定时检查，不把资源网站的结果、网盘清单或授权密钥交给模型。
type followService struct {
	ar        *agentRes
	mu        sync.Mutex
	busy      map[string]bool
	cached    map[string]map[string]found
	wake      chan struct{}
	proposals []followProposal
}

func newFollows(ar *agentRes) *followService {
	return &followService{ar: ar, busy: make(map[string]bool), cached: make(map[string]map[string]found), wake: make(chan struct{}, 1)}
}

var (
	errFollowInvalid = errors.New("请检查订阅名称、筛选条件、助手和目录。")
	errFollowStale   = errors.New("订阅、连接或授权已变化，请刷新后重新核对。")
	errFollowBusy    = errors.New("正在处理或检查过于频繁，请稍后再试。")
	errFollowGone    = errors.New("这条结果已失效，请重新检查订阅。")
)

func followError(w http.ResponseWriter, e error) {
	switch e {
	case errFollowInvalid:
		writeErr(w, 400, "resource_follow_invalid", e.Error())
	case errFollowStale:
		writeErr(w, 409, "resource_follow_stale", e.Error())
	case errFollowBusy:
		writeErr(w, 409, "resource_follow_busy", e.Error())
	case errFollowGone:
		writeErr(w, 410, "resource_follow_gone", e.Error())
	default:
		writeErr(w, 500, "save_failed", "保存订阅失败。")
	}
}

func followAt(st store.State, id string) int {
	return slices.IndexFunc(st.ResourceFollows, func(f store.ResourceFollow) bool { return f.ID == id })
}

// 每次读取、定时检查和投递前都按同一份授权核对。面板助手和直连助手的同名标识不共用。
func (s *followService) scope(st store.State, id string) (store.ResourceGrant, string) {
	var empty store.ResourceGrant
	l, i := st.Lumibox, st.Indexer
	if l.URL == "" || l.ReadOnly || l.Connection == "" || l.Token == "" || i.URL == "" || i.Key == "" {
		return empty, ""
	}
	base := cardDigest("follow", st.ResourceEpoch, l.Connection, l.URL, l.User, l.Token, i.URL, i.Key, i.Kind)
	if id == "" {
		return empty, base
	}
	for _, g := range st.AgentRes.Active() {
		if g.ID != id || g.Hash == "" || g.Revision == "" || g.Target.Instance == "" || (g.Mode != "auto" && g.Mode != "confirm") {
			continue
		}
		t := g.Target
		if slices.ContainsFunc(st.LinkPending, func(o store.LinkOperation) bool { return o.Target == t }) {
			return empty, ""
		}
		key := st.Hostower.ChatToken
		if t.Kind == "" {
			if !validResourceTarget(t) || !st.Hosts || st.Hostower.URL != t.URL || key == "" {
				return empty, ""
			}
		} else {
			link, ok := s.ar.connection(st, t)
			if !ok || link.Key == "" {
				return empty, ""
			}
			key = cardDigest(link.Key, link.PinnedBinding, link.PinnedInstance)
		}
		return g, cardDigest(base, g.ID, g.Revision, g.Hash, g.Mode, t.Kind, t.Endpoint, t.Identity, t.URL, t.Host, t.Instance, t.Profile, key)
	}
	return empty, ""
}

func (s *followService) bound(st store.State, f store.ResourceFollow) bool {
	g, scope := s.scope(st, f.Grant)
	return followValid(f.FollowRule) && scope != "" && scope == f.Scope && resourceDirAllowed(st.Lumibox, f.Folder) &&
		(f.Grant == "" || slices.Contains(g.Dirs, f.Folder)) && (!f.Auto || g.Mode == "auto")
}

// 自动规则既不能重复搜索同一季，也不能把不同搜索结果投到同一个作品下。
// 临时失效的授权重新可用时也要重查，不能只在新建订阅时判断。
func (s *followService) autoConflict(st store.State, f store.ResourceFollow) bool {
	if !f.Auto {
		return false
	}
	for _, o := range st.ResourceFollows {
		if o.ID == f.ID || !o.Auto || o.Kind != f.Kind || o.Season != f.Season || o.Folder != f.Folder {
			continue
		}
		if (sameFollowWork(f.Title, f.Year, o.Title, o.Year) || sameFollowOutput(f.FollowRule, o.FollowRule)) && s.bound(st, o) {
			return true
		}
	}
	return false
}

func sameFollowWork(a string, yearA int, b string, yearB int) bool {
	return names.Same(a, b) && (yearA == 0 || yearB == 0 || yearA == yearB)
}

func sameFollowOutput(a, b store.FollowRule) bool {
	ta, ya := a.SaveWork()
	tb, yb := b.SaveWork()
	ta, tb = names.Clean(ta), names.Clean(tb)
	if sameFollowWork(ta, ya, tb, yb) {
		return true
	}
	// 不同年份也可能显式选了同一个纯片名目录，自动模式也会沿用这种目录。
	folderA := (saveAs{FolderStyle: a.FolderStyle}).standardFolder(names.Target{Kind: names.Series, Title: ta, Year: ya})
	folderB := (saveAs{FolderStyle: b.FolderStyle}).standardFolder(names.Target{Kind: names.Series, Title: tb, Year: yb})
	return strings.EqualFold(folderA, folderB) || names.Same(ta, tb) &&
		(a.FolderStyle == "title" && b.FolderStyle != "year" || b.FolderStyle == "title" && a.FolderStyle != "year")
}

func (s *followService) live(st store.State, f store.ResourceFollow) bool {
	return s.bound(st, f) && !s.autoConflict(st, f)
}

// 仅凭名字、旧的主机地址或相同的助手标识不能接管自动任务。
func (s *followService) verify(ctx context.Context, st store.State, g store.ResourceGrant) bool {
	if g.ID == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if g.Target.Kind == "" {
		return verifyResourceTarget(ctx, s.ar.st, st.Hostower, g.Target)
	}
	link, ok := s.ar.connection(st, g.Target)
	if !ok {
		return false
	}
	list := readLink(ctx, link, st.AgentRes.Active())
	matches := 0
	for _, b := range list.Bots {
		if b.Target == g.Target {
			if !b.Online || b.Conflict || link.Kind == pluginLink && b.managed != g.ID {
				return false
			}
			matches++
		}
	}
	return list.Problem == "" && matches == 1
}

// 清理之前先拒绝路径和链接，避免把非法输入悄悄当成另一个片名。
func followSaveTitle(r store.FollowRule) (string, bool) {
	if r.SaveTitle == "" {
		return "", r.SaveYear == 0 && r.FolderStyle == ""
	}
	if r.Kind != "series" && r.Kind != "movie" || r.SaveYear != 0 && (r.SaveYear < 1900 || r.SaveYear > 2099) ||
		!store.ValidFolderStyle(r.FolderStyle, r.SaveYear) || !validName(r.SaveTitle) ||
		utf8.RuneCountInString(r.SaveTitle) > 100 || unsafeFolder.MatchString(r.SaveTitle) ||
		strings.IndexFunc(r.SaveTitle, unicode.IsControl) >= 0 {
		return "", false
	}
	title := names.Clean(r.SaveTitle)
	return title, names.Key(title) != "" && !unsafeFolder.MatchString(title)
}

func followValid(r store.FollowRule) bool {
	if title, ok := followSaveTitle(r); !ok || title != r.SaveTitle {
		return false
	}
	if r.Title == "" || names.Key(r.Title) == "" || utf8.RuneCountInString(r.Title) > 100 || utf8.RuneCountInString(r.Keyword) > 40 ||
		unsafeFolder.MatchString(r.Title+" "+r.Keyword) || strings.IndexFunc(r.Title+r.Keyword, unicode.IsControl) >= 0 ||
		utf8.RuneCountInString(r.Folder) > 512 || strings.IndexFunc(r.Folder, unicode.IsControl) >= 0 || unsafeFolder.MatchString(r.Folder) ||
		r.Folder == "" || r.Folder == "/" || cleanDir(r.Folder) != r.Folder ||
		!slices.Contains([]int{6, 12, 24, 72}, r.Interval) || !slices.Contains([]int{0, 720, 1080, 2160}, r.Quality) ||
		(r.Year != 0 && (r.Year < 1888 || r.Year > 2100)) || r.Season < 0 || r.Season > 999 || r.From < 0 || r.From > 99999 {
		return false
	}
	if r.Continuous && (r.Kind != "series" || r.Season != 1) {
		return false
	}
	if r.Kind == "series" {
		return !r.Auto || r.Grant != "" && r.Season > 0
	}
	if r.Season != 0 || r.From != 0 || r.Auto {
		return false
	}
	return r.Kind == "movie" || names.Kind(r.Kind).Book() && r.Year == 0 && r.Quality == 0
}

// 待确认请求只在内存中存活。把对应结果暂时隐藏，过期或重启后可手动重新选择。
func (s *followService) pendingResults() map[string]bool {
	s.ar.rs.mu.Lock()
	defer s.ar.rs.mu.Unlock()
	pending := map[string]bool{}
	for _, p := range s.ar.approvals {
		if tok := p.candidate.follow; tok != nil && time.Now().Before(p.candidate.exp) {
			pending[tok.result] = true
		}
	}
	return pending
}

func (s *followService) list(w http.ResponseWriter, r *http.Request) {
	st := s.ar.st.Get()
	_, scope := s.scope(st, "")
	grants := []map[string]any{}
	for _, grant := range st.AgentRes.Active() {
		if grant.ID == "" {
			continue
		}
		g, key := s.scope(st, grant.ID)
		if key == "" {
			continue
		}
		dirs := resourceDirs(st.Lumibox, g.Dirs)
		if len(dirs) == 0 {
			continue
		}
		grants = append(grants, map[string]any{"id": g.ID, "name": g.Name, "mode": g.Mode, "chat_auto": chatPermit(st, g, key) != "", "dirs": dirs, "scope": key, "host": g.Target.Host, "instance": g.Target.Instance, "profile": g.Target.Profile})
	}
	pending := s.pendingResults()
	items := []map[string]any{}
	for _, f := range st.ResourceFollows {
		if hiddenPath(st.Lumibox, f.Folder) {
			continue
		}
		stale := !s.live(st, f)
		status := f.Status
		if status == "review" {
			status = "ok"
		}
		results := []resourceView{}
		unread := false
		if !stale && !f.Paused {
			for _, x := range f.Results {
				if pending[x.ID] {
					status = "review"
					continue
				}
				unread = unread || x.NewAt > 0
				results = append(results, resourceView{ID: x.ID, Title: x.Title, Source: x.Source, Size: x.Size, Seeders: x.Seeders, Guess: names.Parse(x.Title, nil)})
			}
		}
		s.mu.Lock()
		busy := s.busy[f.ID]
		s.mu.Unlock()
		items = append(items, map[string]any{
			"id": f.ID, "rev": f.Rev, "title": f.Title, "kind": f.Kind,
			"season": f.Season, "from": f.From, "year": f.Year, "quality": f.Quality,
			"save_title": f.SaveTitle, "save_year": f.SaveYear, "folder_style": f.FolderStyle,
			"keyword": f.Keyword, "interval": f.Interval, "grant": f.Grant, "folder": f.Folder,
			"auto": f.Auto, "continuous": f.Continuous, "paused": f.Paused, "stale": stale, "busy": busy,
			"checked": f.Checked, "next": f.Next, "status": status, "results": results,
			"unread": unread,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"ready": scope != "", "scope": scope, "grants": grants, "items": items})
}

func (s *followService) items(st store.State) []InboxItem {
	var out []InboxItem
	pending := s.pendingResults()
	for _, f := range st.ResourceFollows {
		if f.Paused || len(f.Results) == 0 || !s.live(st, f) {
			continue
		}
		item := InboxItem{Kind: "update", Title: f.Title, Link: "/downloads?follows=1"}
		for _, x := range f.Results {
			if pending[x.ID] || x.NewAt == 0 {
				continue
			}
			item.Count++
			if x.NewAt > item.At {
				item.At, item.ID, item.Detail = x.NewAt, "subscription:"+x.ID, clipInbox(x.Title)
			}
		}
		if item.Count > 0 {
			out = append(out, item)
		}
	}
	return out
}

func (s *followService) lock(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[id] {
		return false
	}
	s.busy[id] = true
	return true
}
func (s *followService) unlock(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
}

type followInput struct {
	store.FollowRule
	Rev      string `json:"rev"`
	Scope    string `json:"scope"`
	Result   string `json:"result"`
	Proposal string `json:"proposal,omitempty"`
	Checked  int64  `json:"checked"`
}

func (s *followService) write(au *authn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input followInput
		if !readJSON(w, r, &input) {
			return
		}
		id, action := r.PathValue("id"), r.PathValue("action")
		next := func(w http.ResponseWriter, r *http.Request) {
			if err := s.change(w, r, id, action, input); err != nil {
				followError(w, err)
				return
			}
			if action != "pick" {
				writeJSON(w, 200, map[string]bool{"ok": true})
			}
		}
		if action == "" && input.Auto || action == "resume" && slices.ContainsFunc(s.ar.st.Get().ResourceFollows, func(f store.ResourceFollow) bool { return f.ID == id && f.Auto }) {
			au.fresh(next)(w, r)
			return
		}
		next(w, r)
	}
}

func (s *followService) change(w http.ResponseWriter, r *http.Request, id, action string, in followInput) error {
	if action == "" {
		title, ok := followSaveTitle(in.FollowRule)
		if !ok {
			return errFollowInvalid
		}
		in.SaveTitle = title
		in.Title, in.Keyword = strings.TrimSpace(in.Title), strings.TrimSpace(in.Keyword)
	}
	if in.Proposal != "" {
		if _, err := s.claimProposal(r.Context(), id, action, in); err != nil {
			return err
		}
		err := s.updateRule(id, action, in, "")
		s.finishProposal(in.Proposal, in.FollowRule, err == nil)
		return err
	}
	if action == "pick" {
		if id == "" || in.Rev == "" || !s.lock(id) {
			return errFollowBusy
		}
		defer s.unlock(id)
		st := s.ar.st.Get()
		i := followAt(st, id)
		if i < 0 {
			return errFollowStale
		}
		old := st.ResourceFollows[i]
		if old.Rev != in.Rev || old.Paused || !s.live(st, old) {
			return errFollowStale
		}
		return s.pick(w, r, st, old, in.Result)
	}
	return s.updateRule(id, action, in, "")
}

func (s *followService) updateRule(id, action string, in followInput, permit string) error {
	fresh := id == ""
	if fresh && action != "" {
		return errFollowInvalid
	}
	if id == "" {
		id = store.NewID()
	} else if in.Rev == "" {
		return errFollowStale
	}
	wake := false
	defer func() {
		if wake {
			select {
			case s.wake <- struct{}{}:
			default:
			}
		}
	}()
	if action != "read" && action != "pause" && action != "delete" {
		if !s.lock(id) {
			return errFollowBusy
		}
		defer s.unlock(id)
	}
	st := s.ar.st.Get()
	index := followAt(st, id)

	var old store.ResourceFollow
	if !fresh {
		if index < 0 || st.ResourceFollows[index].Rev != in.Rev {
			return errFollowStale
		}
		old = st.ResourceFollows[index]
	}

	now := time.Now().Unix()
	err := s.ar.st.UpdateChecked(func(t *store.State) error {
		i := followAt(*t, id)
		if !fresh && (i < 0 || t.ResourceFollows[i].Rev != in.Rev) {
			return errFollowStale
		}
		var f *store.ResourceFollow
		if i >= 0 {
			f = &t.ResourceFollows[i]
		}
		switch action {
		case "":
			if !followValid(in.FollowRule) || fresh && len(t.ResourceFollows) >= maxFollows {
				return errFollowInvalid
			}
			item := store.ResourceFollow{ID: id, Rev: store.NewID(), Scope: in.Scope, Library: t.Lumibox.Connection, FollowRule: in.FollowRule, Status: "new", Next: now}
			if permit != "" {
				g, scope := s.scope(*t, item.Grant)
				if !fresh || !item.Auto || item.SaveTitle != "" || item.From <= 0 || chatPermit(*t, g, scope) != permit {
					return errFollowStale
				}
			}
			if !s.bound(st, item) || !s.bound(*t, item) {
				return errFollowStale
			}
			if s.autoConflict(*t, item) {
				return errFollowInvalid
			}
			for _, o := range t.ResourceFollows {
				if o.ID == id || !names.Same(o.Title, item.Title) || o.Folder != item.Folder || o.Kind != item.Kind || o.Season != item.Season {
					continue
				}
				if o.Scope == item.Scope && o.Year == item.Year && o.Keyword == item.Keyword && o.Quality == item.Quality {
					return errFollowInvalid
				}
			}
			if fresh {
				t.ResourceFollows = append(t.ResourceFollows, item)
			} else {
				item.Paused = old.Paused
				// 即使改了保存名或资料年份，同一网盘和原订阅下已占位的集数也不能重新自动投递。
				if old.Library == item.Library && old.Folder == item.Folder && old.Season == item.Season && old.Kind == item.Kind && names.Key(old.Title) == names.Key(item.Title) && old.Year == item.Year {
					item.Done, item.Review = old.Done, old.Review
					if old.Scope == item.Scope {
						item.Seen = old.Seen
					}
				}
				*f = item
			}
		case "delete":
			t.ResourceFollows = slices.Delete(t.ResourceFollows, i, i+1)
		case "pause":
			f.Paused = true
			f.Rev = store.NewID()
		case "resume", "check":
			if !s.live(st, *f) || !s.live(*t, *f) {
				return errFollowStale
			}
			if action == "check" {
				if f.Paused || f.Checked > now-60 || f.Next <= now {
					return errFollowBusy
				}
			} else {
				if !f.Paused {
					return errFollowStale
				}
				f.Paused = false
				f.Rev = store.NewID()
			}
			f.Next = now
		case "dismiss", "read":
			if f.Paused || !s.live(st, *f) || !s.live(*t, *f) {
				return errFollowStale
			}
			if action == "read" {
				if f.Checked != in.Checked {
					return errFollowStale
				}
				for j := range f.Results {
					f.Results[j].NewAt = 0
				}
			} else if !removeFollowResult(f, in.Result) {
				return errFollowGone
			}
		default:
			return errFollowInvalid
		}
		return nil
	})
	if err == nil && action != "read" && action != "dismiss" {
		if action != "check" {
			s.mu.Lock()
			delete(s.cached, id)
			s.mu.Unlock()
		}
		wake = true
	}
	return err
}

func removeFollowResult(f *store.ResourceFollow, id string) bool {
	n := slices.IndexFunc(f.Results, func(x store.FollowResult) bool { return x.ID == id })
	if n < 0 {
		return false
	}
	f.Seen = append(f.Seen, f.Results[n].Fingerprint)
	if len(f.Seen) > 256 {
		f.Seen = slices.Clone(f.Seen[len(f.Seen)-256:])
	}
	f.Results = slices.Delete(f.Results, n, n+1)
	return true
}

func followQuality(g names.Guess) int {
	v, _ := strconv.Atoi(strings.TrimRight(g.Quality, "pi"))
	return v
}
