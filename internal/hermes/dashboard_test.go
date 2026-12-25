package hermes

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func dashboardRandom(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func dashboardRotate(l ResourceLink) (ResourceLink, string) {
	var raw [32]byte
	rand.Read(raw[:])
	key := "aleph_res_" + base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(key))
	l.Hash = hex.EncodeToString(hash[:])
	return l, key
}

type mockDashboard struct {
	mu         sync.Mutex
	instance   string
	token      string
	items      map[string]map[string]dashboardServer
	keys       map[string]map[string]bool
	saving     bool
	fallback   bool
	losePost   bool
	loseDelete bool
	writes     int
}

func newMockDashboard(t *testing.T) (*Dashboard, *mockDashboard, ResourceLink, string) {
	t.Helper()
	f := &mockDashboard{
		instance: dashboardRandom(16),
		token:    dashboardRandom(32),
		items:    map[string]map[string]dashboardServer{"default": {}, "bot-a": {}, "bot-b": {}},
		keys:     map[string]map[string]bool{"default": {}, "bot-a": {}, "bot-b": {}},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+f.token {
			http.Error(w, "未授权", 401)
			return
		}
		enc := json.NewEncoder(w)
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/api/status":
				enc.Encode(map[string]string{"install_id": f.instance})
				return
			case "/api/profiles":
				w.Write([]byte(`{"profiles":[{"name":"default","is_default":true},{"name":"bot-a","bot_title":"一号"},{"name":"bot-b","display_name":"二号"},{"name":"current"}]}`))
				return
			}
		}
		p := r.URL.Query().Get("profile")
		if p == "" {
			t.Error("未明确指定助手")
		}
		if f.fallback {
			p = "default"
		}
		servers := f.items[p]
		if servers == nil {
			http.Error(w, "没有这个助手", 404)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == serversPath:
			all := []dashboardServer{}
			for _, item := range servers {
				all = append(all, item)
			}
			enc.Encode(map[string]any{"servers": all})
		case r.Method == http.MethodPost && r.URL.Path == serversPath:
			f.writes++
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["profile"] != p ||
				body["auth"] != "header" || !dashboardKey.MatchString(body["bearer_token"]) {
				t.Error("接入参数不完整")
			}
			name := body["name"]
			if _, exists := servers[name]; exists {
				http.Error(w, "重名", 409)
				return
			}
			entry := dashboardServer{Name: name, URL: body["url"], Auth: "header", Source: "config", Transport: "http", Enabled: true}
			servers[name] = entry
			f.keys[p]["MCP_"+strings.ToUpper(name)+"_API_KEY"] = true
			if f.losePost {
				http.Error(w, "已写入但返回失败", 502)
				return
			}
			enc.Encode(entry)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/test"):
			name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, serversPath+"/"), "/test")
			if _, ok := servers[name]; !ok || r.URL.Query().Get("refresh") != "true" {
				t.Error("没有强制刷新刚写入的配置")
			}
			if f.saving {
				w.Write([]byte(`{"ok":true,"tools":[{"name":"save_resource"},{"name":"find_resources"},{"name":"list_downloads"}]}`))
			} else {
				w.Write([]byte(`{"ok":true,"tools":[{"name":"find_resources"}]}`))
			}
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, serversPath+"/"):
			f.writes++
			delete(servers, strings.TrimPrefix(r.URL.Path, serversPath+"/"))
			if f.loseDelete {
				http.Error(w, "已删除但返回失败", 502)
				return
			}
			w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/env":
			f.writes++
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["profile"] != p || !f.keys[p][body["key"]] {
				t.Error("清理了其他助手或其他服务的变量")
			}
			delete(f.keys[p], body["key"])
			w.Write([]byte(`{"ok":true}`))
		default:
			t.Errorf("不应访问 %s %s", r.Method, r.URL.Path)
			http.Error(w, "不支持", 400)
		}
	}))
	t.Cleanup(s.Close)
	l, key := dashboardRotate(ResourceLink{Instance: f.instance, Profile: "bot-a", ID: dashboardRandom(8), Endpoint: "https://example.com/agent-resources", Mode: "search"})
	return NewDashboard(s.URL, f.token), f, l, key
}

func (f *mockDashboard) expect(t *testing.T, profile string, links ...ResourceLink) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.items[profile]) != len(links) || len(f.keys[profile]) != len(links) {
		t.Fatalf("%s 的服务或变量数量不对", profile)
	}
	for _, l := range links {
		if !f.items[profile][l.name()].matches(l) || !f.keys[profile]["MCP_"+strings.ToUpper(l.name())+"_API_KEY"] {
			t.Fatalf("%s 的授权不匹配", profile)
		}
	}
}

func TestDashboardGrantLifecycle(t *testing.T) {
	ctx := t.Context()
	d, f, l, key := newMockDashboard(t)
	profiles, err := d.Profiles(ctx)
	if err != nil || len(profiles) != 3 || profiles[0].Profile != "" || profiles[1].Name != "一号" || profiles[2].Name != "二号" {
		t.Fatalf("助手清单不对 %v %v", profiles, err)
	}
	for range 2 {
		if err := d.Connect(ctx, l, key, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Check(ctx, l); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "default")
	f.expect(t, "bot-b")
	main, mainKey := dashboardRotate(l)
	main.ID, main.Profile = dashboardRandom(8), ""
	if err := d.Connect(ctx, main, mainKey, nil); err != nil {
		t.Fatal(err)
	}
	// 新工具没有保存权限，不能替换原来的配置。
	next, nextKey := dashboardRotate(l)
	next.Mode = "confirm"
	if err := d.Connect(ctx, next, nextKey, &l); err != ErrDashboardVerify {
		t.Fatalf("应该拒绝权限不一致的工具，得到 %v", err)
	}
	f.expect(t, "bot-a", l)
	f.mu.Lock()
	f.saving = true
	f.mu.Unlock()
	if err := d.Check(ctx, l); err != ErrDashboardVerify {
		t.Fatal("只搜索不应出现保存工具")
	}
	if err := d.Connect(ctx, next, nextKey, &l); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "bot-a", next)
	if err := d.Disconnect(ctx, l); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "bot-a", next)
	for range 2 {
		if err := d.Disconnect(ctx, next); err != nil {
			t.Fatal(err)
		}
	}
	f.expect(t, "bot-a")
	f.expect(t, "default", main)
	f.expect(t, "bot-b")
}

func TestDashboardPrepareRotation(t *testing.T) {
	ctx := t.Context()
	d, f, current, key := newMockDashboard(t)
	if err := d.Prepare(ctx, current, key, nil); err != nil {
		t.Fatal(err)
	}
	next, nextKey := dashboardRotate(current)
	other, otherKey := dashboardRotate(current)
	other.ID = dashboardRandom(8)
	// 同一助手不能再分配另一份授权。原样重用一个服务做轮换也会让补偿误删它。
	if d.Prepare(ctx, other, otherKey, nil) != ErrDashboardConflict ||
		d.Prepare(ctx, next, nextKey, nil) != ErrDashboardConflict ||
		d.Prepare(ctx, current, key, &current) != ErrDashboardConflict {
		t.Fatal("未阻止重复授权或原地覆盖")
	}
	f.expect(t, current.Profile, current)
	if err := d.Prepare(ctx, next, nextKey, &current); err != nil {
		t.Fatal(err)
	}
	f.expect(t, current.Profile, current, next)
	if err := d.Check(ctx, current); err != nil {
		t.Fatal("准备期间原密钥仍须可用", err)
	}
	if d.Prepare(ctx, other, otherKey, nil) != ErrDashboardConflict {
		t.Fatal("轮换期间不能插入另一份授权")
	}
	// 本地提交失败，补偿可以重复，旧配置与旧变量均在。
	for range 2 {
		if err := d.Disconnect(ctx, next); err != nil {
			t.Fatal(err)
		}
	}
	f.expect(t, current.Profile, current)
	if err := d.Check(ctx, current); err != nil {
		t.Fatal("本地提交失败破坏了旧配置", err)
	}
	// 模拟重试成功，提交后只移除旧配置。
	if err := d.Prepare(ctx, next, nextKey, &current); err != nil {
		t.Fatal(err)
	}
	if err := d.Disconnect(ctx, current); err != nil {
		t.Fatal(err)
	}
	f.expect(t, current.Profile, next)
	if err := d.Check(ctx, next); err != nil {
		t.Fatal("提交后新配置不可用", err)
	}
}

func TestDashboardRejectAmbiguousTargets(t *testing.T) {
	ctx := t.Context()
	d, f, l, key := newMockDashboard(t)
	for _, p := range []string{"default", "current", "wrong", "../other", "bot-a?profile=bot-b"} {
		item := l
		item.Profile = p
		if err := d.Connect(ctx, item, key, nil); err != ErrDashboardProfile {
			t.Fatalf("不应给 %s 授权，得到 %v", p, err)
		}
	}
	wrong := l
	wrong.Instance = dashboardRandom(16)
	if d.Connect(ctx, wrong, key, nil) != ErrDashboardProfile || d.Disconnect(ctx, wrong) != ErrDashboardProfile {
		t.Fatal("同一地址指向新实例应拒绝修改")
	}
	if d.Connect(ctx, l, key, &wrong) != ErrDashboardConflict || d.Connect(ctx, l, key+" ", nil) != ErrDashboardVerify {
		t.Fatal("没有拒绝跨实例替换或错误密钥")
	}
	f.mu.Lock()
	f.fallback = true
	f.mu.Unlock()
	if d.Connect(ctx, l, key, nil) != ErrDashboardProfile {
		t.Fatal("不应接受忽略 profile 的控制台")
	}
	f.mu.Lock()
	f.fallback = false
	f.items["bot-a"]["manual"] = dashboardServer{Name: "manual", URL: l.Endpoint}
	f.mu.Unlock()
	if d.Connect(ctx, l, key, nil) != ErrDashboardConflict {
		t.Fatal("不应覆盖已有手工配置")
	}
	f.mu.Lock()
	delete(f.items["bot-a"], "manual")
	alias := strings.ReplaceAll(strings.ToUpper(l.name()), "_", "-")
	f.items["bot-a"][alias] = dashboardServer{Name: alias}
	f.mu.Unlock()
	if d.Connect(ctx, l, key, nil) != ErrDashboardConflict {
		t.Fatal("不应与其他服务共用同一环境变量")
	}
	f.mu.Lock()
	delete(f.items["bot-a"], alias)
	f.items["bot-a"][l.name()] = dashboardServer{Name: l.name(), URL: l.Endpoint, Source: "plugin", Transport: "http", Auth: "header", Enabled: true}
	f.mu.Unlock()
	if d.Disconnect(ctx, l) != ErrDashboardConflict || d.Connect(ctx, l, key, nil) != ErrDashboardConflict {
		t.Fatal("不应删除或替换插件配置")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writes != 0 {
		t.Fatal("校验失败仍改动了控制台")
	}
}

func TestDashboardReconcileLostResponses(t *testing.T) {
	ctx := t.Context()
	d, f, l, key := newMockDashboard(t)
	f.mu.Lock()
	f.losePost = true
	f.mu.Unlock()
	if d.Connect(ctx, l, key, nil) != ErrDashboardUnavailable {
		t.Fatal("未收到写入确认，不能报成功")
	}
	f.expect(t, "bot-a")
	f.mu.Lock()
	f.losePost = false
	f.loseDelete = true
	f.mu.Unlock()
	if err := d.Connect(ctx, l, key, nil); err != nil {
		t.Fatal(err)
	}
	next, nextKey := dashboardRotate(l)
	if err := d.Connect(ctx, next, nextKey, &l); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "bot-a", next)
}

func TestDashboardBoundary(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://user@example.com", "https://example.com#x", "https://example.com/?key", "https://example.com/%2e", "https://example.com/./", "https://example.com:65536", "https://example.com//prefix"} {
		if _, err := CleanDashboardURL(raw); err == nil {
			t.Errorf("不应接收 %s", raw)
		}
	}
	if base, err := CleanDashboardURL(" https://example.com/dashboard/ "); err != nil || base != "https://example.com/dashboard" {
		t.Errorf("反代前缀丢失 %s %v", base, err)
	}
	token := dashboardRandom(32)
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Store(true)
	}))
	defer target.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/status" {
			http.Error(w, token, http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer s.Close()
	d := NewDashboard(s.URL, token)
	if _, err := d.Instance(t.Context()); err != ErrDashboardAuth || strings.Contains(err.Error(), token) {
		t.Fatal("不应转发控制台的错误正文")
	}
	if _, err := d.Profiles(t.Context()); err != ErrDashboardUnavailable || redirected.Load() {
		t.Fatal("不应跟随控制台重定向")
	}
}
