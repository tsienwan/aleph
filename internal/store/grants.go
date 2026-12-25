package store

import (
	"maps"
	"slices"
)

// ResourceLink 是另行连接的 Hermes 网关或控制台。和对话接口不共用凭据。
type ResourceLink struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	URL            string `json:"url"`
	Key            string `json:"key"`
	Endpoint       string `json:"endpoint"`
	PinnedInstance string `json:"-"` // 仅由本机已核验的受管绑定填入
	PinnedBinding  string `json:"-"`
}

// ResourceTarget 只记配对时的身份。直连时 Host 是本地连接编号，Instance 是网关或控制台的实例标识。
// Profile 为空表示这个实例的默认助手。整个结构为空表示手动授权。
type ResourceTarget struct {
	Kind     string `json:"kind,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Identity string `json:"identity,omitempty"`
	URL      string `json:"url"`
	Host     string `json:"host"`
	Instance string `json:"instance"`
	Profile  string `json:"profile"`
}

// LinkOperation 只保存待完成的直连操作及授权摘要，不记录明文密钥或目录。
// 与授权一起原子更新，断电后可以按原实例、助手和事务恢复。
type LinkOperation struct {
	Target      ResourceTarget `json:"target"`
	Transaction string         `json:"transaction"`
	Action      string         `json:"action"`
	Grant       string         `json:"grant"`
	Mode        string         `json:"mode"`
	Hash        string         `json:"hash"`
}

// ResourceGrant 的 ID 跟随任务，Revision 跟随本次权限。换钥、改权限后旧候选立即失效。
type ResourceGrant struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Mode      string            `json:"mode"`
	Limit     int               `json:"limit"`
	Created   int64             `json:"created"`
	Dirs      []string          `json:"dirs"`
	Preferred map[string]string `json:"preferred,omitempty"` // 各类资源推荐保存到哪个已授权的目录
	Hash      string            `json:"hash,omitempty"`
	Revision  string            `json:"revision,omitempty"`
	Target    ResourceTarget    `json:"target,omitzero"`
}

// ValidPreference 只允许把已授权的完整目录指定为某类资源的推荐目录。
func ValidPreference(dirs []string, kind, dst string) bool {
	switch kind {
	case "movie", "series", "anime", "comic", "novel":
		return dst != "" && slices.Contains(dirs, dst)
	}
	return false
}

// trimPreferred 兼顾旧的单授权管理入口和未指定偏好的编辑请求。移出授权的目录不再推荐，重新添加也不恢复旧偏好。
func (a *AgentRes) trimPreferred() {
	trim := func(mode string, dirs []string, preferred map[string]string) {
		maps.DeleteFunc(preferred, func(kind, dst string) bool {
			return (mode != "auto" && mode != "confirm") || !ValidPreference(dirs, kind, dst)
		})
	}
	trim(a.Mode, a.Dirs, a.Preferred)
	for _, g := range a.Grants {
		trim(g.Mode, g.Dirs, g.Preferred)
	}
}

func (g ResourceGrant) clone() ResourceGrant {
	g.Dirs, g.Preferred = slices.Clone(g.Dirs), maps.Clone(g.Preferred)
	return g
}

func (a AgentRes) clone() AgentRes {
	a.Dirs = slices.Clone(a.Dirs)
	a.Preferred = maps.Clone(a.Preferred)
	a.Grants = slices.Clone(a.Grants)
	for i := range a.Grants {
		a.Grants[i] = a.Grants[i].clone()
	}
	return a
}

// Active 返回各授权的副本，不直接用于接口响应。
func (a AgentRes) Active() []ResourceGrant {
	out := make([]ResourceGrant, 0, len(a.Grants)+1)
	if a.Hash != "" {
		out = append(out, ResourceGrant{
			ID: a.PrimaryID, Name: a.Name, Mode: a.Mode, Limit: a.Limit, Created: a.Created,
			Dirs: slices.Clone(a.Dirs), Preferred: maps.Clone(a.Preferred), Hash: a.Hash, Revision: a.Revision,
		})
	}
	for _, g := range a.Grants {
		out = append(out, g.clone())
	}
	return out
}

func (a *AgentRes) PutGrant(g ResourceGrant) {
	g = g.clone()
	if g.ID == a.PrimaryID {
		a.Preferred = g.Preferred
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
