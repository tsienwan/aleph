package store

import "slices"

// ChatFollowPermit 只用于所有者在会话内发出的明确追更指令。重新授权会生成新编号。
type ChatFollowPermit struct {
	ID    string `json:"id"`
	Grant string `json:"grant"`
	Scope string `json:"scope"`
}

// FollowRule 是用户明确选择的范围。助手只借用这份授权投递，不能读写订阅。
type FollowRule struct {
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	Season      int    `json:"season"`
	From        int    `json:"from"`
	Year        int    `json:"year"`
	SaveTitle   string `json:"save_title,omitempty"`   // 非空时指定保存用的影视作品名，不改搜索标题
	SaveYear    int    `json:"save_year,omitempty"`    // 指定作品名后，0 表示有意不填资料年份
	FolderStyle string `json:"folder_style,omitempty"` // 只影响最外层作品目录
	Quality     int    `json:"quality"`
	Keyword     string `json:"keyword"`
	Interval    int    `json:"interval"`
	Folder      string `json:"folder"`
	Grant       string `json:"grant"`
	Auto        bool   `json:"auto"`
	Continuous  bool   `json:"continuous,omitempty"`
}

// SaveWork 给查重和投递使用。未指定保存片名时沿用原来的订阅条件。
func (r FollowRule) SaveWork() (string, int) {
	if r.SaveTitle != "" {
		return r.SaveTitle, r.SaveYear
	}
	return r.Title, r.Year
}

// FollowResult 只存展示数据和资源指纹。重启后要重新向同一索引核对才能下载。
type FollowResult struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Source      string `json:"source"`
	Size        int64  `json:"size"`
	Seeders     int    `json:"seeders"`
	Fingerprint string `json:"fingerprint"`
	NewAt       int64  `json:"new_at,omitempty"` // 未读时记录首次发现的时间，后续检查不重置
}

type ResourceFollow struct {
	FollowRule
	Library string         `json:"library"` // 本机网盘连接标记，换助手后仍保留同目录下的投递记录
	ID      string         `json:"id"`
	Rev     string         `json:"rev"`
	Scope   string         `json:"scope"`
	Paused  bool           `json:"paused"`
	Checked int64          `json:"checked"`
	Next    int64          `json:"next"`
	Status  string         `json:"status"`
	Results []FollowResult `json:"results,omitempty"`
	Seen    []string       `json:"seen,omitempty"`   // 主动忽略过的版本
	Done    []int          `json:"done,omitempty"`   // 自动提交前持久占位，同一季的同一集只提交一次
	Review  []int          `json:"review,omitempty"` // 已转人工的集数不再静默投递
}

// 即使原地址和凭据被重新填回，也不能重新启用已失去授权的订阅。
// 仅作废受影响的目标，另一个实例和本机订阅不受影响。
func invalidateFollows(old State, next *State) {
	next.ChatFollowPermits = slices.DeleteFunc(next.ChatFollowPermits, func(p ChatFollowPermit) bool {
		return old.ResourceEpoch != next.ResourceEpoch || old.Lumibox.Connection != next.Lumibox.Connection ||
			old.Lumibox.URL != next.Lumibox.URL || old.Lumibox.Token != next.Lumibox.Token || next.Lumibox.ReadOnly ||
			!sameFollowGrant(old, next, p.Grant, "")
	})
	for i := range next.ResourceFollows {
		f := &next.ResourceFollows[i]
		if f.Scope == "" || f.Grant == "" {
			continue
		}
		if !sameFollowGrant(old, next, f.Grant, f.Folder) {
			f.Scope, f.Rev = "", NewID()
			f.Results = nil
		}
	}
}

func sameFollowGrant(old State, next *State, id, folder string) bool {
	g := slices.IndexFunc(old.AgentRes.Grants, func(g ResourceGrant) bool { return g.ID == id })
	if g < 0 {
		return false
	}
	before := old.AgentRes.Grants[g]
	t := before.Target
	if folder == "" && (t.Kind == "" && !next.Hosts || slices.ContainsFunc(next.LinkPending, func(op LinkOperation) bool { return op.Target == t })) {
		return false
	}
	valid := slices.ContainsFunc(next.AgentRes.Grants, func(g ResourceGrant) bool {
		return g.ID == before.ID && g.Revision == before.Revision && g.Hash == before.Hash &&
			g.Target == t && g.Mode == before.Mode && (folder != "" && slices.Contains(g.Dirs, folder) || folder == "" && g.Mode == "auto" && slices.Equal(g.Dirs, before.Dirs))
	})
	switch {
	case t.Kind == "":
		valid = valid && old.Hostower.URL == next.Hostower.URL && old.Hostower.ChatToken == next.Hostower.ChatToken
	case t.Host == "direct":
		valid = valid && old.Hermes.URL == next.Hermes.URL && old.Hermes.Key == next.Hermes.Key && old.HermesBinding == next.HermesBinding
	default:
		valid = valid && slices.ContainsFunc(old.ResourceLinks, func(l ResourceLink) bool {
			return l.ID == t.Host && slices.Contains(next.ResourceLinks, l)
		})
	}
	return valid
}
