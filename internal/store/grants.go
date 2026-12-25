package store

import "slices"

// ResourceTarget 只记配对时的身份，别名、在线状态和名字由 Hostower 现查。
// Profile 为空表示这个实例的默认助手。整个结构为空表示手动授权。
type ResourceTarget struct {
	URL      string `json:"url"`
	Host     string `json:"host"`
	Instance string `json:"instance"`
	Profile  string `json:"profile"`
}

// ResourceGrant 的 ID 跟随任务，Revision 跟随本次权限。换钥、改权限后旧候选立即失效。
type ResourceGrant struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Mode     string         `json:"mode"`
	Limit    int            `json:"limit"`
	Created  int64          `json:"created"`
	Dirs     []string       `json:"dirs"`
	Hash     string         `json:"hash,omitempty"`
	Revision string         `json:"revision,omitempty"`
	Target   ResourceTarget `json:"target,omitzero"`
}

func (a AgentRes) clone() AgentRes {
	a.Dirs = slices.Clone(a.Dirs)
	a.Grants = slices.Clone(a.Grants)
	for i := range a.Grants {
		a.Grants[i].Dirs = slices.Clone(a.Grants[i].Dirs)
	}
	return a
}

// Active 返回各授权的副本，不直接用于接口响应。
func (a AgentRes) Active() []ResourceGrant {
	out := make([]ResourceGrant, 0, len(a.Grants)+1)
	if a.Hash != "" {
		out = append(out, ResourceGrant{ID: a.PrimaryID, Name: a.Name, Mode: a.Mode, Limit: a.Limit, Created: a.Created, Dirs: a.Dirs, Hash: a.Hash, Revision: a.Revision})
	}
	return append(out, a.Grants...)
}

func (a *AgentRes) PutGrant(g ResourceGrant) {
	if g.ID == a.PrimaryID {
		a.Name, a.Mode, a.Limit, a.Created, a.Dirs, a.Hash, a.Revision = g.Name, g.Mode, g.Limit, g.Created, g.Dirs, g.Hash, g.Revision
		return
	}
	for i, x := range a.Grants {
		if x.ID == g.ID {
			a.Grants[i] = g
			return
		}
	}
	a.Grants = append(a.Grants, g)
}

func (a *AgentRes) Revoke(id string) {
	if id == a.PrimaryID {
		*a = AgentRes{Grants: a.Grants, Dirs: a.Dirs}
		return
	}
	a.Grants = slices.DeleteFunc(a.Grants, func(g ResourceGrant) bool { return g.ID == id })
}

// 仅搜索的授权与网盘连接无关。直接更换和导入备份都遵循同一规则。
func (a *AgentRes) keepSearchOnly() {
	keep := slices.DeleteFunc(a.Grants, func(g ResourceGrant) bool { return g.Mode != "search" })
	if a.Mode != "search" {
		*a = AgentRes{}
	}
	a.Grants = keep
}
