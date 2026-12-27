package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

// 铃铛里“告诉你一声”的事：追的剧、漫画、小说有了新的一集，以及离线下载完成。放在数据目录的 news.json 里。
// Known 是每部作品上次看到有哪几集，和现在的一比就知道多了什么。

// newsMigrations 和设置的 migrations 一样：只在末尾追加。
var newsMigrations = []func(raw map[string]any){
	// 1 → 2：加上哪些下载任务是 Agent 交出去的。
	func(raw map[string]any) { raw["agent"] = map[string]any{} },
	// 2 → 3：开始认季文件夹，里面的集第一次被看见。以前记下的有哪几集不作数，重新记一遍，免得一下子说每部剧都更新了几十集。
	func(raw map[string]any) { raw["known"] = map[string]any{} },
	// 3 → 4：加上下载要存成什么、正在改的名字（见 moves.go）。
	func(raw map[string]any) { raw["plans"], raw["renames"] = map[string]any{}, []any{} },
	// 4 → 5：下载记录跟随提交时的地址。旧记录保留，但没有可靠来源，不能拿去操作某一台 Lumibox。
	func(raw map[string]any) { raw["origins"] = map[string]any{} },
	// 5 → 6：同一地址也可能换过账号。旧下载留档，不替它补连接编号；未完成的改名无法再可靠核对。
	func(raw map[string]any) {
		raw["origins"] = map[string]any{}
		jobs, _ := raw["renames"].([]any)
		for _, job := range jobs {
			if r, _ := job.(map[string]any); r != nil && r["state"] == "running" {
				r["state"], r["error"], r["ended"] = "failed", "rename_changed", time.Now().Unix()
			}
		}
	},
	// 6 → 7：以前只有一组 Agent 授权，历史任务只归它。
	func(raw map[string]any) {
		owners := map[string]any{}
		charges := map[string]any{}
		if tasks, ok := raw["agent"].(map[string]any); ok {
			for id, at := range tasks {
				charges[id] = map[string]any{"grant": "legacy", "at": at}
				owners[id] = map[string]any{"grant": "legacy"}
			}
		}
		raw["owners"], raw["charges"] = owners, charges
	},
	// 7 → 8：旧投递和任务都没有经过核对的消息来源，不能事后按时间或标题猜测。
	func(raw map[string]any) {
		owners, _ := raw["owners"].(map[string]any)
		for _, row := range owners {
			owner, _ := row.(map[string]any)
			delete(owner, "card")
		}
		deliveries, _ := raw["deliveries"].(map[string]any)
		for _, row := range deliveries {
			d, _ := row.(map[string]any)
			owner, _ := d["owner"].(map[string]any)
			delete(owner, "card")
		}
	},
	// 8 → 9：只有所有者明确记住的作品名才能复用，旧下载计划不当作纠正记录。
	func(raw map[string]any) { delete(raw, "corrections") },
	// 9 → 10：记住已核验过检索来源的轮次，旧消息不能根据正文推定来源。
	func(raw map[string]any) { delete(raw, "resource_turns") },
}

var newsVersion = len(newsMigrations) + 1

const (
	newsKeep  = 14 * 24 * time.Hour // 一条更新最多留多久
	newsNames = 200                 // 最多记多少个下载任务的名字，Agent 交出去的也最多记这么多个
	// newsDrift 是认 Agent 交出去的任务时，两边的时间最多差多少：Lumibox 清掉旧任务以后编号可能重用，不能只看编号
	newsDrift = 10 * time.Minute
)

// Update 是一部作品有了更新。N 是多了几集，Part 是最后那一集的编号，PartTitle 是它的标题。
type Update struct {
	Kind      string `json:"kind"`
	Dir       string `json:"dir"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Part      string `json:"part"`
	PartTitle string `json:"part_title"`
	N         int    `json:"n"`
	At        int64  `json:"at"`
}

type newsState struct {
	Version int                 `json:"version"`
	Known   map[string][]string `json:"known"`
	Updates []Update            `json:"updates"`
	// DownloadsSeen 是上次看下载任务页的时间：之后才完成的下载才算新的
	DownloadsSeen int64 `json:"downloads_seen"`
	// Names 是从资源搜索里加的下载任务叫什么（Lumibox 那边只有一串磁力链）
	Names   map[string]string `json:"names"`
	Origins map[string]string `json:"origins"` // 任务名字和 Agent 记号只对提交时的 Lumibox 有效
	// Agent 是 Agent 交出去的下载任务，和各是什么时候交的
	Agent      map[string]int64     `json:"agent"`
	Owners     map[string]TaskOwner `json:"owners,omitempty"`
	Charges    map[string]Charge    `json:"charges,omitempty"`
	Deliveries map[string]Delivery  `json:"deliveries,omitempty"`
	// Gone 是点过“知道了”的铃铛条目和什么时候点的
	Gone map[string]int64 `json:"gone,omitempty"`
	// Plans 是交出去的下载各要存成什么，键是任务编号；Renames 是正在改的和刚改完的名字（见 moves.go）
	Plans         map[string]Plan       `json:"plans"`
	Renames       []Rename              `json:"renames"`
	Corrections   map[string]Correction `json:"corrections,omitempty"`
	ResourceTurns []CardOrigin          `json:"resource_turns,omitempty"`
}

// News 是打开的 news.json。可以并发使用。
type News struct {
	path string
	mu   sync.Mutex
	s    newsState
}

// OpenNews 打开数据目录里的 news.json。
func OpenNews(dir string) (*News, error) {
	n := &News{path: filepath.Join(dir, "news.json"), s: newsState{Version: newsVersion, DownloadsSeen: time.Now().Unix()}}
	b, err := os.ReadFile(n.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读更新记录：%w", err)
	}
	if err == nil {
		if _, err := upgrade(b, "更新记录", newsMigrations, &n.s); err != nil {
			return nil, err
		}
	}
	n.s.fill()
	return n, nil
}

func (s *newsState) fill() {
	if s.Known == nil {
		s.Known = map[string][]string{}
	}
	if s.Origins == nil {
		s.Origins = map[string]string{}
	}
	if s.Names == nil {
		s.Names = map[string]string{}
	}
	if s.Owners == nil {
		s.Owners = map[string]TaskOwner{}
	}
	if s.Charges == nil {
		s.Charges = map[string]Charge{}
	}
	if s.Deliveries == nil {
		s.Deliveries = map[string]Delivery{}
	}
	if s.Agent == nil {
		s.Agent = map[string]int64{}
	}
	if s.Plans == nil {
		s.Plans = map[string]Plan{}
	}
	if s.Renames == nil {
		s.Renames = []Rename{}
	}
}

func (n *News) save() error {
	b, err := json.MarshalIndent(n.s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(n.path, b)
}

// Followed 是正在追的一部作品现在有哪几集，按顺序。
type Followed struct {
	Kind, Dir, Name, Title string
	Parts                  []FollowedPart
}

// FollowedPart 是其中一集。
type FollowedPart struct{ ID, Title string }

func followKey(kind, dir, name string) string { return kind + "\x00" + dir + "\x00" + name }

// Observe 记下一部作品现在有哪几集，多出来的变成一条更新。第一次见到的只记下，不提醒；
// 总数没变多的（改了名、换了版本）也不提醒；一集都没读到多半是网盘出了问题，当没看见。
func (n *News) Observe(f Followed, now time.Time) error {
	if len(f.Parts) == 0 {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	key := followKey(f.Kind, f.Dir, f.Name)
	ids := make([]string, 0, len(f.Parts))
	for _, p := range f.Parts {
		ids = append(ids, p.ID)
	}
	old, met := n.s.Known[key]
	if met && slices.Equal(old, ids) {
		return nil
	}
	n.s.Known[key] = ids
	if met && len(ids) > len(old) {
		var last FollowedPart
		count := 0
		for _, p := range f.Parts {
			if !slices.Contains(old, p.ID) {
				last = p
				count++
			}
		}
		count = min(count, len(ids)-len(old))
		u := Update{Kind: f.Kind, Dir: f.Dir, Name: f.Name, Title: f.Title, Part: last.ID, PartTitle: last.Title, N: count, At: now.Unix()}
		n.s.Updates = slices.DeleteFunc(n.s.Updates, func(x Update) bool {
			same := followKey(x.Kind, x.Dir, x.Name) == key
			if same {
				u.N += x.N // 上一次的更新还没看，又多了几集
			}
			return same
		})
		n.s.Updates = append([]Update{u}, n.s.Updates...)
	}
	return n.save()
}

// Forget 只留下还在追的作品的记录和更新，免得越积越多。
func (n *News) Forget(keep func(kind, dir, name string) bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	before := len(n.s.Known) + len(n.s.Updates)
	n.s.Updates = slices.DeleteFunc(n.s.Updates, func(u Update) bool { return !keep(u.Kind, u.Dir, u.Name) })
	maps.DeleteFunc(n.s.Known, func(key string, _ []string) bool {
		kind, dir, name := splitKey(key)
		return !keep(kind, dir, name)
	})
	if len(n.s.Known)+len(n.s.Updates) == before {
		return nil
	}
	return n.save()
}

func splitKey(key string) (kind, dir, name string) {
	out := [3]string{}
	i := 0
	for _, r := range key {
		if r == 0 && i < 2 {
			i++
			continue
		}
		out[i] += string(r)
	}
	return out[0], out[1], out[2]
}

// Updates 返回还没看过的更新，新的在前。
func (n *News) Updates() []Update {
	n.mu.Lock()
	defer n.mu.Unlock()
	since := time.Now().Add(-newsKeep).Unix()
	out := []Update{}
	for _, u := range n.s.Updates {
		if u.At >= since {
			out = append(out, u)
		}
	}
	return out
}

// Opened 打开了一部作品：现在有的这几集都算看到了，它的更新不再提醒。
func (n *News) Opened(f Followed) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	hit := false
	n.s.Updates = slices.DeleteFunc(n.s.Updates, func(u Update) bool {
		same := u.Kind == f.Kind && u.Dir == f.Dir && u.Name == f.Name
		hit = hit || same
		return same
	})
	key := followKey(f.Kind, f.Dir, f.Name)
	if old, met := n.s.Known[key]; met && len(f.Parts) > 0 {
		ids := make([]string, 0, len(f.Parts))
		for _, p := range f.Parts {
			ids = append(ids, p.ID)
		}
		if !slices.Equal(old, ids) {
			n.s.Known[key], hit = ids, true
		}
	}
	if !hit {
		return nil
	}
	return n.save()
}

// Read 把更新和下载完成都标成看过了；downloads 为真时只标下载。
func (n *News) Read(downloads bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !downloads {
		n.s.Updates = nil
	}
	n.s.DownloadsSeen = time.Now().Unix()
	return n.save()
}

// Dismiss 记下铃铛里的一条点过“知道了”；一个月以前的顺手清掉。
func (n *News) Dismiss(id string, now time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.s.Gone == nil {
		n.s.Gone = map[string]int64{}
	}
	maps.DeleteFunc(n.s.Gone, func(_ string, at int64) bool { return now.Unix()-at > 30*24*3600 })
	n.s.Gone[id] = now.Unix()
	return n.save()
}

// Dismissed 报告一条是不是点过“知道了”。
func (n *News) Dismissed(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.s.Gone[id] > 0
}

// Recall 收回“知道了”：同一件事好了以后又出，要重新提醒。
func (n *News) Recall(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.s.Gone[id] > 0 {
		delete(n.s.Gone, id)
		n.save()
	}
}

// DownloadsSeen 是上次看下载任务的时间。
func (n *News) DownloadsSeen() int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.s.DownloadsSeen
}

// NameTasks 记下这几个刚交出去的下载任务叫什么（空着是没有名字），是不是 Agent 交的。
// 没有名字的也要来说一声：Lumibox 清空任务以后编号从头来，以前那个的名字和记号不能留给它。
func (n *News) NameTasks(connection string, ids []int64, name string, agent bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	var owner TaskOwner
	if agent {
		owner.Grant = "legacy"
	}
	n.nameTasks(connection, ids, name, owner, time.Now().Unix())
	return n.save()
}

func (n *News) nameTasks(connection string, ids []int64, name string, owner TaskOwner, at int64) {
	for _, id := range ids {
		k := strconv.FormatInt(id, 10)
		n.s.Origins[k] = connection
		if n.s.Names[k] = name; name == "" {
			delete(n.s.Names, k)
		}
		delete(n.s.Owners, k)
		if delete(n.s.Agent, k); owner.Grant != "" {
			n.s.Agent[k] = at
			n.s.Owners[k] = owner
		}
	}
	keepNewest(n.s.Names, func(_, _ string) int { return 0 }) // 名字没有记时间，只能看编号
	keepNewest(n.s.Agent, cmp.Compare[int64])
	maps.DeleteFunc(n.s.Origins, func(k, _ string) bool { _, ok := n.s.Agent[k]; return !ok && n.s.Names[k] == "" })
	maps.DeleteFunc(n.s.Owners, func(k string, _ TaskOwner) bool { _, ok := n.s.Agent[k]; return !ok })
}

// keepNewest 只留最新的 newsNames 个。先按 older 比，一样的按任务编号；只看编号不够：Lumibox 清空任务以后，编号会从头来。
func keepNewest[T any](m map[string]T, older func(a, b T) int) {
	if len(m) <= newsNames {
		return
	}
	id := func(k string) int64 { v, _ := strconv.ParseInt(k, 10, 64); return v }
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return cmp.Or(older(m[a], m[b]), cmp.Compare(id(a), id(b))) })
	for _, k := range keys[:len(keys)-newsNames] {
		delete(m, k)
	}
}

// FromAgent 报告这个下载任务是不是 Agent 交出去的；created 是 Lumibox 说它什么时候建的。
func (n *News) FromAgent(connection string, id, created int64) bool {
	return n.FromGrant(connection, id, created, "")
}

func (n *News) FromGrant(connection string, id, created int64, grant string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := strconv.FormatInt(id, 10)
	if n.s.Origins[k] != connection {
		return false
	}
	owner := n.s.Owners[k]
	if grant != "" && grant != owner.Grant {
		return false
	}
	at, ok := n.s.Agent[k]
	if owner.Created > 0 {
		return ok && created == owner.Created
	}
	if p, found := n.s.Plans[k]; found && p.Created != 0 {
		return ok && p.Agent && p.Connection == connection && p.Created == created
	}
	// 新授权没有查到创建时间时不猜测任务归属。
	return ok && owner.Grant == "legacy" && max(at-created, created-at) <= int64(newsDrift/time.Second)
}

// AgentTasks 是 Agent 交出去的下载任务，和各是什么时候交的。
func (n *News) AgentTasks() map[string]int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.s.Agent)
}

// TaskName 返回一个下载任务记下的名字，没有时是空的。
func (n *News) TaskName(connection string, id int64) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := strconv.FormatInt(id, 10)
	if n.s.Origins[k] != connection {
		return ""
	}
	return n.s.Names[k]
}
