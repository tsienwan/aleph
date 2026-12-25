package hermes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Dashboard 单独连接 Hermes 控制台。它和对话接口有不同的地址与凭据，
// 这里只用列助手、增删和测试单个 MCP 服务的接口，不读原始配置。
type Dashboard struct {
	client *Client
}

var (
	ErrDashboardAuth        = errors.New("Hermes 控制台拒绝了连接，请检查控制台令牌和权限。")
	ErrDashboardProfile     = errors.New("找不到指定的 Hermes 助手，或无法确认它的身份。")
	ErrDashboardConflict    = errors.New("这个助手已有其他资源配置，或配置已被修改。请先检查 Hermes。")
	ErrDashboardVerify      = errors.New("Hermes 未能验证资源工具，请检查从 Hermes 到 Aleph 的连接。")
	ErrDashboardUnavailable = errors.New("无法访问 Hermes 控制台，或控制台不支持此操作。")
	errDashboardMissing     = errors.New("控制台未找到该项")
	dashboardPath           = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
	dashboardProfile        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	dashboardInstance       = regexp.MustCompile(`^[a-f0-9]{32}$`)
	dashboardGrant          = regexp.MustCompile(`^[a-f0-9]{16}$`)
	dashboardHash           = regexp.MustCompile(`^[a-f0-9]{64}$`)
	dashboardKey            = regexp.MustCompile(`^aleph_res_[A-Za-z0-9_-]{43}$`)
	dashboardEnvChar        = regexp.MustCompile(`[^A-Z0-9_]`)
)

// CleanDashboardURL 保留反代前缀。控制台不使用聊天接口的 /v1 规则。
func CleanDashboardURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(raw, "?#%") || strings.HasSuffix(u.Host, ":") {
		return "", ErrDashboardUnavailable
	}
	if u.Port() != "" {
		if n, err := strconv.Atoi(u.Port()); err != nil || n < 1 || n > 65535 {
			return "", ErrDashboardUnavailable
		}
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || ip.IsPrivate() || ip.IsLoopback())) {
		return "", ErrDashboardUnavailable
	}
	path := strings.TrimSuffix(u.Path, "/")
	if path != "" {
		for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
			if !dashboardPath.MatchString(part) || part == "." || part == ".." {
				return "", ErrDashboardUnavailable
			}
		}
	}
	return u.Scheme + "://" + u.Host + path, nil
}

func NewDashboard(base, token string) *Dashboard {
	base, _ = CleanDashboardURL(base)
	return &Dashboard{client: New(base, token)}
}

// 控制台的错误正文可能含配置和原始入参。无论是哪一层报错都只传固定错误。
func (d *Dashboard) request(ctx context.Context, method, path string, in, out any) error {
	if d.client.base == "" || d.client.key == "" {
		return ErrDashboardUnavailable
	}
	req, err := d.client.req(ctx, method, path, in)
	if err != nil {
		return ErrDashboardUnavailable
	}
	resp, err := d.client.hc.Do(req)
	if err != nil {
		return ErrDashboardUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrDashboardAuth
	case http.StatusNotFound:
		return errDashboardMissing
	case http.StatusConflict:
		return ErrDashboardConflict
	case http.StatusOK, http.StatusCreated:
		const maxBody = 2 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		if err == nil && len(data) <= maxBody && json.Unmarshal(data, out) == nil {
			return nil
		}
	}
	return ErrDashboardUnavailable
}

type DashboardProfile struct {
	Profile string `json:"profile"`
	Name    string `json:"name"`
}

// Instance 返回 Hermes 保存在安装目录里的随机编号。单靠 URL 和助手名，
// 反代改指另一台同名实例时可能把工具装错地方。
func (d *Dashboard) Instance(ctx context.Context) (string, error) {
	var status struct {
		ID string `json:"install_id"`
	}
	if err := d.request(ctx, http.MethodGet, "/api/status", nil, &status); err != nil {
		if err == errDashboardMissing {
			return "", ErrDashboardUnavailable
		}
		return "", err
	}
	if !dashboardInstance.MatchString(status.ID) {
		return "", ErrDashboardProfile
	}
	return status.ID, nil
}

func (d *Dashboard) Profiles(ctx context.Context) ([]DashboardProfile, error) {
	var result struct {
		Profiles []struct {
			ID      string `json:"name"`
			Display string `json:"display_name"`
			Title   string `json:"bot_title"`
			Default bool   `json:"is_default"`
		} `json:"profiles"`
	}
	if err := d.request(ctx, http.MethodGet, "/api/profiles", nil, &result); err != nil {
		if err == errDashboardMissing {
			return nil, ErrDashboardUnavailable
		}
		return nil, err
	}
	if result.Profiles == nil {
		return nil, ErrDashboardUnavailable
	}
	out := make([]DashboardProfile, 0, len(result.Profiles))
	seen := make(map[string]bool)
	for _, p := range result.Profiles {
		// 控制台把 current 解释为进程的当前助手。不能把同名目录当成它。
		if !dashboardProfile.MatchString(p.ID) || p.ID == "current" {
			continue
		}
		if p.Default != (p.ID == "default") || seen[p.ID] {
			return nil, ErrDashboardProfile
		}
		seen[p.ID] = true
		name := strings.TrimSpace(p.Display)
		if name == "" {
			name = strings.TrimSpace(p.Title)
		}
		if p.Default {
			p.ID = ""
		}
		if name == "" || strings.Contains(name, d.client.key) || strings.Contains(name, "aleph_res_") {
			name = p.ID
			if name == "" {
				name = "Hermes"
			}
		}
		runes := []rune(name)
		out = append(out, DashboardProfile{Profile: p.ID, Name: string(runes[:min(80, len(runes))])})
	}
	return out, nil
}

// ResourceLink 的 ID 和 Hash 都来自 Aleph 后端保存的授权，不能由页面指定。
type ResourceLink struct {
	Instance, Profile, ID, Endpoint, Mode, Hash string
}

func (l ResourceLink) valid() bool {
	base, err := CleanDashboardURL(strings.TrimSuffix(l.Endpoint, "/agent-resources"))
	return err == nil && base+"/agent-resources" == l.Endpoint &&
		(l.Profile == "" || dashboardProfile.MatchString(l.Profile) && l.Profile != "current" && l.Profile != "default") &&
		dashboardInstance.MatchString(l.Instance) && dashboardGrant.MatchString(l.ID) && dashboardHash.MatchString(l.Hash) &&
		(l.Mode == "search" || l.Mode == "confirm" || l.Mode == "auto")
}

// 新旧授权在轮换期间暂时共存。每次换钥都用不同的服务名及环境变量，
// 确认新工具可以调用以后才移除旧配置，避免覆盖其他助手或手工接入的工具。
func (l ResourceLink) name() string {
	sum := sha256.Sum256([]byte(l.Instance + "\n" + l.Profile + "\n" + l.ID + "\n" + l.Endpoint + "\n" + l.Hash))
	return "aleph_" + l.ID + "_" + hex.EncodeToString(sum[:8])
}

func (l ResourceLink) profile() string {
	if l.Profile == "" {
		return "default"
	}
	return l.Profile
}

const serversPath = "/api/mcp/servers"

func (l ResourceLink) path(suffix string) string {
	return serversPath + suffix + "?profile=" + url.QueryEscape(l.profile())
}

type dashboardServer struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Source    string `json:"source"`
	Transport string `json:"transport"`
	Auth      string `json:"auth"`
	Enabled   bool   `json:"enabled"`
	Tools     any    `json:"tools"`
}

func (s dashboardServer) matches(l ResourceLink) bool {
	return s.Name == l.name() && s.URL == l.Endpoint && s.Source == "config" &&
		s.Transport == "http" && s.Auth == "header" && s.Tools == nil
}

// 控制台把大小写、连字符等折叠到同一个环境变量。检查同名服务时也要防止
// 例如手动添加的 ALEPH-... 和受管的 aleph_... 共用密钥。
func (s dashboardServer) sameEnv(l ResourceLink) bool {
	return strings.Trim(dashboardEnvChar.ReplaceAllString(strings.ToUpper(s.Name), "_"), "_") == strings.ToUpper(l.name())
}

// 老控制台可能不识别 profile 参数。用一个不存在的助手做只读检查，拒绝静默回落的实现。
func (d *Dashboard) ensureProfile(ctx context.Context, l ResourceLink) error {
	if !l.valid() {
		return ErrDashboardProfile
	}
	instance, err := d.Instance(ctx)
	if err != nil {
		return err
	}
	if instance != l.Instance {
		return ErrDashboardProfile
	}
	profiles, err := d.Profiles(ctx)
	if err != nil {
		return err
	}
	for _, p := range profiles {
		if p.Profile == l.Profile {
			var probe [8]byte
			rand.Read(probe[:])
			err := d.request(ctx, http.MethodGet, serversPath+"?profile=aleph-"+hex.EncodeToString(probe[:]), nil, &struct{}{})
			if err == errDashboardMissing {
				return nil
			}
			if err != nil {
				return err
			}
			return ErrDashboardProfile
		}
	}
	return ErrDashboardProfile
}

func (d *Dashboard) servers(ctx context.Context, l ResourceLink) ([]dashboardServer, error) {
	var result struct {
		Servers []dashboardServer `json:"servers"`
	}
	if err := d.request(ctx, http.MethodGet, l.path(""), nil, &result); err != nil {
		if err == errDashboardMissing {
			return nil, ErrDashboardProfile
		}
		return nil, err
	}
	if result.Servers == nil {
		return nil, ErrDashboardUnavailable
	}
	return result.Servers, nil
}

func (d *Dashboard) probe(ctx context.Context, l ResourceLink) error {
	var result struct {
		OK    bool                    `json:"ok"`
		Tools []struct{ Name string } `json:"tools"`
	}
	if err := d.request(ctx, http.MethodPost, l.path("/"+l.name()+"/test")+"&refresh=true", nil, &result); err != nil {
		if err == ErrDashboardAuth {
			return err
		}
		return ErrDashboardVerify
	}
	want := map[string]bool{"find_resources": true}
	if l.Mode != "search" {
		want["save_resource"], want["list_downloads"] = true, true
	}
	for _, tool := range result.Tools {
		if !want[tool.Name] {
			return ErrDashboardVerify
		}
		delete(want, tool.Name)
	}
	if !result.OK || len(want) != 0 {
		return ErrDashboardVerify
	}
	return nil
}

func (d *Dashboard) Check(ctx context.Context, l ResourceLink) error {
	if err := d.ensureProfile(ctx, l); err != nil {
		return err
	}
	servers, err := d.servers(ctx, l)
	if err != nil {
		return err
	}
	for _, s := range servers {
		if s.matches(l) && s.Enabled {
			return d.probe(ctx, l)
		}
	}
	return ErrDashboardVerify
}

// Prepare 将新服务写入并验证，保留原服务。调用方提交本地授权后再断开 previous，
// 提交失败时只断开 l。轮换必须生成新密钥，保证两者的配置和变量不同。
func (d *Dashboard) Prepare(ctx context.Context, l ResourceLink, key string, previous *ResourceLink) error {
	sum := sha256.Sum256([]byte(key))
	if !dashboardKey.MatchString(key) || hex.EncodeToString(sum[:]) != l.Hash {
		return ErrDashboardVerify
	}
	if previous != nil && (!previous.valid() || previous.Instance != l.Instance || previous.ID != l.ID ||
		previous.Profile != l.Profile || previous.Endpoint != l.Endpoint || previous.name() == l.name()) {
		return ErrDashboardConflict
	}
	if err := d.ensureProfile(ctx, l); err != nil {
		return err
	}
	servers, err := d.servers(ctx, l)
	if err != nil {
		return err
	}
	have, old := false, false
	for _, s := range servers {
		switch {
		case s.matches(l) && s.Enabled && !have:
			have = true
		case previous != nil && s.matches(*previous) && !old:
			old = true
		case s.sameEnv(l) || previous != nil && s.sameEnv(*previous) ||
			s.Name == "aleph_resources" || s.Name == "hostower_aleph" || strings.Contains(s.URL, "/agent-resources"):
			return ErrDashboardConflict
		}
	}
	if !have {
		body := map[string]string{"name": l.name(), "url": l.Endpoint, "auth": "header", "bearer_token": key, "profile": l.profile()}
		var created dashboardServer
		err = d.request(ctx, http.MethodPost, l.path(""), body, &created)
		if err == errDashboardMissing {
			return ErrDashboardProfile
		}
		if err == ErrDashboardAuth || err == ErrDashboardConflict {
			return err
		}
		if err == nil && (!created.matches(l) || !created.Enabled) {
			err = ErrDashboardConflict
		}
	}
	if err == nil {
		err = d.probe(ctx, l)
	}
	if err != nil && !have {
		// POST 后断线也可能已落盘。重新核对实例、助手和本次专属服务后再清理。
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if d.Disconnect(cleanup, l) != nil {
			return ErrDashboardConflict
		}
	}
	return err
}

// Connect 用于本地授权已生效的接入。需要本地提交的轮换必须先调用 Prepare。
func (d *Dashboard) Connect(ctx context.Context, l ResourceLink, key string, previous *ResourceLink) error {
	if err := d.Prepare(ctx, l, key, previous); err != nil {
		return err
	}
	if previous != nil {
		return d.Disconnect(ctx, *previous)
	}
	return nil
}

// Disconnect 只删本授权生成、地址和认证方式都未被替换的配置。
func (d *Dashboard) Disconnect(ctx context.Context, l ResourceLink) error {
	if err := d.ensureProfile(ctx, l); err != nil {
		return err
	}
	servers, err := d.servers(ctx, l)
	if err != nil {
		return err
	}
	found := false
	for _, s := range servers {
		if !s.sameEnv(l) {
			continue
		}
		if found || !s.matches(l) {
			return ErrDashboardConflict
		}
		found = true
	}
	if !found {
		return nil
	}
	var removed struct{ OK bool }
	err = d.request(ctx, http.MethodDelete, l.path("/"+l.name()), nil, &removed)
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	if err != nil || !removed.OK {
		// 删除成功但响应丢失时不要再撤回新配置。
		if d.ensureProfile(cleanup, l) != nil {
			return ErrDashboardConflict
		}
		current, e := d.servers(cleanup, l)
		if e != nil {
			return ErrDashboardConflict
		}
		for _, s := range current {
			if s.sameEnv(l) {
				return ErrDashboardConflict
			}
		}
	}
	// Hermes 删服务不会清理原来存于该助手 .env 的值。只处理已移除服务的专属变量；
	// 清理失败也不回滚已切换的连接，旧密钥由 Aleph 作废。
	env := map[string]string{"profile": l.profile(), "key": "MCP_" + strings.ToUpper(l.name()) + "_API_KEY"}
	_ = d.request(cleanup, http.MethodDelete, "/api/env?profile="+l.profile(), env, &struct{}{})
	return nil
}
