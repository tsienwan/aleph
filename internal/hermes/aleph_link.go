package hermes

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// 插件只占用已绑定的网关，不另开管理端口。实例和助手使用独立的随机身份。
type LinkProfile struct {
	Profile  string `json:"profile"`
	Identity string `json:"identity"`
	Name     string `json:"name"`
	Online   bool   `json:"online"`
	State    string `json:"state"`
	Grant    string `json:"grant"`
	URL      string `json:"url"`
}
type LinkDirectory struct {
	Version  int           `json:"version"`
	Instance string        `json:"instance"`
	Binding  string        `json:"binding,omitempty"`
	URL      string        `json:"url"`
	Targets  []LinkProfile `json:"targets"`
}

var linkID = regexp.MustCompile("^[a-f0-9]{32}$")
var errLink = errors.New("请核对 Hermes 的直连插件、地址和授权")

func (c *Client) LinkProfiles(ctx context.Context) (LinkDirectory, error) {
	var d LinkDirectory
	if c.do(ctx, http.MethodGet, "/plugins/aleph-link/targets", nil, &d) != nil || d.Version != 1 || !linkID.MatchString(d.Instance) || len(d.Targets) == 0 || len(d.Targets) > 256 {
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
		seen[p.Profile], ids[p.Identity] = true, true
	}
	return d, nil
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
