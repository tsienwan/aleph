package hermes

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/tsienwan/aleph/internal/update"
)

// 插件只占用已绑定的网关，不另开管理端口。实例和助手使用独立的随机身份。
type LinkProfile struct {
	Profile  string `json:"profile"`
	Identity string `json:"identity"`
	Name     string `json:"name"`
	Online   bool   `json:"online"`
	State    string `json:"state"`
	Skill    string `json:"skill,omitempty"`
	SkillVersions
	Grant string `json:"grant"`
	URL   string `json:"url"`
}
type LinkDirectory struct {
	Proactive bool          `json:"proactive,omitempty"`
	Version   int           `json:"version"`
	Instance  string        `json:"instance"`
	Binding   string        `json:"binding,omitempty"`
	URL       string        `json:"url"`
	Targets   []LinkProfile `json:"targets"`
}

var linkID = regexp.MustCompile("^[a-f0-9]{32}$")
var errLink = errors.New("请核对 Hermes 的直连插件、地址和授权")

// ErrLinkMissing 只表示网关明确回了 404。登录失败、目录损坏、超时不能当作没装插件。
var ErrLinkMissing = errors.New("Hermes 没有直连插件接口")

// 技能版本只来自当前实例的插件。没有版本信息的旧插件仍按原来的协议工作。
type SkillVersions struct {
	SkillVersion string `json:"skill_version,omitempty"`
	SkillLatest  string `json:"skill_latest,omitempty"`
}

var skillVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){2}$`)

func (v SkillVersions) valid() bool {
	return v == (SkillVersions{}) || skillVersion.MatchString(v.SkillLatest) &&
		(v.SkillVersion == "" || skillVersion.MatchString(v.SkillVersion))
}

// 可移除的冲突必须由插件核对过归属和摘要，且为同版异内容或已装版本更高。
// 用户自建、手改或来源不明的文件不会带有这一对版本。
func (v SkillVersions) RemovableConflict() bool {
	return v.valid() && v.SkillVersion != "" && !update.Newer(v.SkillLatest, v.SkillVersion)
}

func (p LinkProfile) validSkill() bool {
	if !p.SkillVersions.valid() {
		return false
	}
	if p.SkillLatest == "" {
		return true
	}
	switch p.Skill {
	case "installed":
		return p.SkillVersion == p.SkillLatest
	case "available", "disabled":
		return p.SkillVersion == ""
	case "update":
		// 旧安装记录可能只有受管文件的摘要，插件会在写入前再次核对。
		return p.SkillVersion == "" || update.Newer(p.SkillLatest, p.SkillVersion)
	}
	return p.Skill == "conflict"
}

func (c *Client) LinkProfiles(ctx context.Context) (LinkDirectory, error) {
	var d LinkDirectory
	err := c.do(ctx, http.MethodGet, "/plugins/aleph-link/targets", nil, &d)
	var he *Error
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		return LinkDirectory{}, ErrLinkMissing
	}
	if err != nil || d.Version != 1 || !linkID.MatchString(d.Instance) || len(d.Targets) == 0 || len(d.Targets) > 256 {
		return LinkDirectory{}, errLink
	}
	seen, ids := map[string]bool{}, map[string]bool{}
	for i, p := range d.Targets {
		if p.Profile != "" && (!dashboardProfile.MatchString(p.Profile) || p.Profile == "default" || p.Profile == "current") || seen[p.Profile] || (p.Identity == "" && (p.Online || p.State != "conflict")) || p.Identity != "" && (ids[p.Identity] || !linkID.MatchString(p.Identity)) {
			return LinkDirectory{}, errLink
		}
		if strings.Contains(p.Name, c.key) || strings.Contains(p.Name, "aleph_res_") || len(p.Name) > 400 {
			d.Targets[i].Name = ""
		}
		if p.State != "empty" && p.State != "managed" && p.State != "conflict" {
			return LinkDirectory{}, errLink
		}
		switch p.Skill {
		case "installed", "available", "disabled", "update", "conflict":
			if !p.validSkill() {
				// 不降级为无版本请求，也不影响同一网关的其他助手及其授权。
				d.Targets[i].Skill = "conflict"
				d.Targets[i].SkillVersions = SkillVersions{}
			}
		default:
			d.Targets[i].Skill = ""
			d.Targets[i].SkillVersions = SkillVersions{}
		}
		seen[p.Profile], ids[p.Identity] = true, true
	}
	return d, nil
}

type SkillResult struct {
	State string `json:"state"`
	SkillVersions
}

// SetResourceSkill 只允许安装插件随包提供的固定技能。不给网关发送任意路径、脚本或资源密钥。
func (c *Client) SetResourceSkill(ctx context.Context, instance, profile, identity, action string, versions SkillVersions) (SkillResult, error) {
	if !linkID.MatchString(instance) || !linkID.MatchString(identity) || action != "install" && action != "remove" || !versions.valid() {
		return SkillResult{}, errLink
	}
	const name = "aleph-resources"
	req := map[string]any{"version": 1, "instance": instance, "profile": profile, "identity": identity, "skill": name, "action": action}
	if versions.SkillLatest != "" {
		req["expected_version"] = versions.SkillLatest
		req["installed_version"] = versions.SkillVersion
	}
	var out struct {
		Version                   int
		Instance, Identity, Skill string
		Profile                   *string
		SkillResult
	}
	want := SkillResult{State: "installed", SkillVersions: SkillVersions{SkillVersion: versions.SkillLatest, SkillLatest: versions.SkillLatest}}
	if action == "remove" {
		want.State, want.SkillVersion = "disabled", ""
	}
	if c.do(ctx, http.MethodPost, "/plugins/aleph-link/skill", req, &out) != nil || out.Version != 1 || out.Instance != instance ||
		out.Identity != identity || out.Profile == nil || *out.Profile != profile || out.Skill != name || out.SkillResult != want {
		return SkillResult{}, errLink
	}
	return out.SkillResult, nil
}

type LinkUpdate struct {
	Version     int    `json:"version"`
	Bridge      string `json:"bridge"`
	Profile     string `json:"profile"`
	Identity    string `json:"identity"`
	URL         string `json:"url"`
	Grant       string `json:"grant"`
	Mode        string `json:"mode"`
	Key         string `json:"key,omitempty"`
	Transaction string `json:"transaction,omitempty"`
}

func (c *Client) UpdateLink(ctx context.Context, op string, u LinkUpdate) (bool, error) {
	if op != "disconnect" && op != "connect" && op != "finalize" && op != "rollback" ||
		(op == "connect") != (u.Key != "") || (op == "disconnect" && u.Transaction != "") || (op != "disconnect" && !linkID.MatchString(u.Transaction)) {
		return false, errLink
	}
	var resp struct {
		Version     int     `json:"version"`
		Bridge      string  `json:"bridge"`
		Profile     *string `json:"profile"`
		Identity    string  `json:"identity"`
		Grant       string  `json:"grant"`
		Mode        string  `json:"mode"`
		Reload      bool    `json:"reload"`
		Transaction string  `json:"transaction"`
	}
	if c.do(ctx, http.MethodPost, "/plugins/aleph-link/"+op, u, &resp) != nil || resp.Transaction != u.Transaction || resp.Version != 1 || resp.Bridge != u.Bridge || resp.Identity != u.Identity || resp.Profile == nil || *resp.Profile != u.Profile || resp.Grant != u.Grant || resp.Mode != u.Mode {
		return false, errLink
	}
	return resp.Reload, nil
}
