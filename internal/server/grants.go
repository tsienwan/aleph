package server

import (
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/store"
)

func (s *agentRes) authenticate(hash string) (store.ResourceGrant, bool) {
	for _, g := range s.st.AgentRes().Active() {
		if g.Hash != "" && subtle.ConstantTimeCompare([]byte(g.Hash), []byte(hash)) == 1 && (g.Mode == "search" || g.Mode == "confirm" || g.Mode == "auto") {
			return g, true
		}
	}
	return store.ResourceGrant{}, false
}

// 无论从哪个客户端改，都会换掉候选的版本。密钥只在新建和轮换时显示。
func (s *agentRes) editGrant(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	create := r.Method == http.MethodPost && id == ""
	edit := create || r.Method == http.MethodPut
	var in struct {
		Name  string   `json:"name"`
		Mode  string   `json:"mode"`
		Dirs  []string `json:"dirs"`
		Limit int      `json:"limit"`
	}
	dirs := []string{}
	if edit {
		if !readJSON(w, r, &in) {
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Mode == "" && create {
			in.Mode = "search"
		}
		if in.Limit == 0 && in.Mode == "search" {
			in.Limit = agentPerHour
		}
		if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 ||
			in.Limit < 1 || in.Limit > agentPerHour || (in.Mode != "auto" && in.Mode != "confirm" && in.Mode != "search") {
			writeErr(w, 400, "bad_request", "请检查授权名称、权限和每小时保存次数。")
			return
		}
		if in.Mode != "search" {
			for _, d := range in.Dirs {
				d = cleanDir(d)
				if d == "" {
					writeErr(w, 400, "bad_path", "请填写完整目录。")
					return
				}
				if !slices.Contains(dirs, d) {
					dirs = append(dirs, d)
				}
			}
			if len(dirs) == 0 {
				writeErr(w, 400, "agent_dirs_required", "至少选一个目录。")
				return
			}
			if len(dirs) > agentDirsMax {
				writeErr(w, 400, "agent_dirs_many", "最多选 10 个目录。")
				return
			}
		}
	}
	var key string
	if !s.change(w, func(st *store.State) (string, string) {
		a := &st.AgentRes
		var g store.ResourceGrant
		for _, x := range a.Active() {
			if x.ID == id {
				g = x
			} else if edit && strings.EqualFold(x.Name, in.Name) {
				return "bad_request", "这个授权名称已经使用。"
			}
		}
		if create {
			if len(a.Active()) >= 32 {
				return "bad_request", "最多保留 32 份授权。"
			}
			id = store.NewID()
			g.ID = id
		} else if g.ID == "" {
			return "bad_request", "授权已失效。"
		}
		if r.Method == http.MethodDelete {
			a.Revoke(id)
			return "", ""
		}
		if st.Indexer.URL == "" {
			return "indexer_off", "还没有接资源搜索。"
		}
		if edit {
			g.Name, g.Mode, g.Dirs, g.Limit = in.Name, in.Mode, dirs, in.Limit
		}
		if g.Mode != "search" && st.Lumibox.URL == "" {
			return "not_connected", "还没有连接 Lumibox。"
		}
		if r.Method == http.MethodPost {
			key, g.Hash = newAgentKey("aleph_res_")
			g.Created = time.Now().Unix()
		}
		g.Revision = store.NewID()
		a.PutGrant(g)
		return "", ""
	}) {
		return
	}
	out := indexerView(s.st.Get())
	if key != "" {
		out["key"] = key
		out["grant_id"] = id
	}
	writeJSON(w, 200, out)
}

type searchLimiter struct {
	mu       sync.Mutex
	searches map[string]*searchBudget
}

type searchBudget struct {
	active int
	times  []time.Time
}

// 单独限制搜索，防止一个助手占住其他助手的搜索连接或一直刷新缓存。
func (s *searchLimiter) beginSearch(id string, now time.Time) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.searches == nil {
		s.searches = make(map[string]*searchBudget)
	}
	for k, b := range s.searches {
		b.times = slices.DeleteFunc(b.times, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
		if b.active == 0 && len(b.times) == 0 {
			delete(s.searches, k)
		}
	}
	b := s.searches[id]
	if b == nil {
		b = &searchBudget{}
		s.searches[id] = b
	}
	if b.active >= 3 || len(b.times) >= 60 {
		return nil
	}
	b.active++
	b.times = append(b.times, now)
	return func() { s.mu.Lock(); b.active--; s.mu.Unlock() }
}
