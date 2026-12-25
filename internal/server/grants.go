package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/store"
)

// 目录改名会同步改写授权和偏好，但不换内部版本。编辑标记也覆盖这些字段，不使用密钥或配对身份。
func grantStamp(g store.ResourceGrant) string {
	b, _ := json.Marshal([]any{g.ID, g.Revision, g.Name, g.Mode, g.Dirs, g.Preferred, g.Limit})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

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
		Name      string                `json:"name"`
		Mode      string                `json:"mode"`
		Dirs      []string              `json:"dirs"`
		Preferred map[string]string     `json:"preferred"`
		Limit     int                   `json:"limit"`
		Target    *store.ResourceTarget `json:"target"`
		Rekey     bool                  `json:"rekey"`
		Stamp     json.RawMessage       `json:"stamp"`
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
		for kind, dst := range in.Preferred {
			if !store.ValidPreference(dirs, kind, dst) {
				writeErr(w, 400, "bad_path", "请为支持的资源类型选择已授权的完整目录。")
				return
			}
		}
	}
	// 校验目标时不持有设置锁。换钥必须用已绑定的目标，不能借修改授权把它转给另一个助手。
	rekey := r.Method == http.MethodPost || in.Rekey
	var target store.ResourceTarget
	var revision string
	if create {
		if in.Target != nil {
			target = *in.Target
			if !validResourceTarget(target) {
				targetInvalid(w)
				return
			}
		}
	} else if rekey || in.Target != nil {
		for _, g := range s.st.AgentRes().Active() {
			if g.ID == id {
				target, revision = g.Target, g.Revision
				break
			}
		}
		if in.Target != nil && *in.Target != target {
			targetInvalid(w)
			return
		}
	}
	var checked store.Hostower
	if rekey && target != (store.ResourceTarget{}) {
		checked = s.st.Watched()
		if !verifyResourceTarget(r.Context(), s.st, checked, target) {
			targetInvalid(w)
			return
		}
	}
	var key string
	if !s.change(w, func(st *store.State) (string, string) {
		a := &st.AgentRes
		var g store.ResourceGrant
		for _, x := range a.Active() {
			if x.ID == id {
				g = x
			} else if create && target != (store.ResourceTarget{}) && x.Target == target {
				return "resource_target_taken", "这个助手已经有一份资源授权。"
			} else if edit && strings.EqualFold(x.Name, in.Name) {
				return "bad_request", "这个授权名称已经使用。"
			}
		}
		// 只有旧客户端会省略标记。和写入共用设置锁，避免旧页面把刚收紧的权限改回去。
		if r.Method == http.MethodPut && in.Stamp != nil {
			var stamp string
			if g.ID == "" || json.Unmarshal(in.Stamp, &stamp) != nil || stamp != grantStamp(g) {
				return "resource_grant_stale", "授权已变更，请刷新后重新编辑。"
			}
		}
		if create {
			if len(a.Active()) >= 32 {
				return "bad_request", "最多保留 32 份授权。"
			}
			id = store.NewID()
			g.ID, g.Target = id, target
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
		if rekey && g.Target != (store.ResourceTarget{}) && (g.Target != target || g.Revision != revision || !st.Hosts || st.Hostower != checked) {
			return "resource_target_invalid", "助手或连接已变更，请刷新后重新选择。"
		}
		if !create && g.Target != (store.ResourceTarget{}) && edit && in.Mode != g.Mode && !rekey {
			return "bad_request", "更改已配对助手的权限时，请同时更换密钥并重新配对。"
		}
		if edit {
			g.Name, g.Mode, g.Dirs, g.Limit = in.Name, in.Mode, dirs, in.Limit
			// 旧客户端不传这个字段。保留仍在授权范围内的偏好，显式传空对象则清空。
			if in.Preferred != nil {
				g.Preferred = in.Preferred
			}
		}
		if g.Mode != "search" && st.Lumibox.URL == "" {
			return "not_connected", "还没有连接 Lumibox。"
		}
		if rekey {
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
