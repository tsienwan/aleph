package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

func TestResourceSkillScope(t *testing.T) {
	e := newAgentEnv(t, "")
	const path = "/api/v1/settings/skills/aleph-resources"
	secret, instance, identity, binding := store.NewID(), store.NewID()+store.NewID(), store.NewID()+store.NewID(), store.NewID()+store.NewID()
	endpoint := linkOrigin + "/agent-resources"
	var state atomic.Value
	state.Store("available")
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("使用了别的连接")
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /plugins/aleph-link/targets":
			json.NewEncoder(w).Encode(hermes.LinkDirectory{Version: 1, Instance: instance, Binding: binding, URL: endpoint, Targets: []hermes.LinkProfile{
				{Profile: "reader", Identity: identity, Name: "读者", Online: true, State: "empty", Skill: state.Load().(string)},
			}})
		case "POST /plugins/aleph-link/skill":
			var data map[string]any
			if json.NewDecoder(r.Body).Decode(&data) != nil || len(data) != 6 || data["identity"] != identity || data["instance"] != instance || data["profile"] != "reader" || data["skill"] != "aleph-resources" || data["version"] != float64(1) {
				t.Error("接收者不对或发送了多余数据")
				w.WriteHeader(400)
				return
			}
			writes.Add(1)
			if state.Load() == "update" {
				data["identity"] = store.NewID() + store.NewID()
			}
			if data["action"] == "install" {
				state.Store("installed")
			} else {
				state.Store("disabled")
			}
			delete(data, "action")
			data["state"] = state.Load()
			json.NewEncoder(w).Encode(data)
		default:
			t.Error("尝试修改授权或请求其他接口")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	if err := e.st.Update(func(st *store.State) {
		st.Hermes = store.Hermes{URL: srv.URL, Key: secret}
		st.HermesBinding = store.HermesBinding{Base: srv.URL, ID: binding, Instance: instance, Endpoint: endpoint}
	}); err != nil {
		t.Fatal(err)
	}
	var out struct{ Groups []linkGroup }
	w := e.do("GET", linksPath, "")
	if w.Code != 200 || strings.Contains(w.Body.String(), secret) || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Groups) != 1 || len(out.Groups[0].Bots) != 1 || out.Groups[0].Bots[0].Skill != "available" {
		t.Fatal("读技能清单失败")
	}
	target := out.Groups[0].Bots[0].Target
	submit := func(dst store.ResourceTarget, action string) int {
		raw, _ := json.Marshal(map[string]any{"target": dst, "action": action})
		r := e.do("POST", path, string(raw))
		if strings.Contains(r.Body.String(), secret) {
			t.Fatal("连接密钥泄露")
		}
		return r.Code
	}
	for _, change := range []func(*store.ResourceTarget){
		func(t *store.ResourceTarget) { t.Identity = store.NewID() + store.NewID() },
		func(t *store.ResourceTarget) { t.Instance = store.NewID() + store.NewID() },
		func(t *store.ResourceTarget) { t.Host = "another" },
		func(t *store.ResourceTarget) { t.Profile = "" },
		func(t *store.ResourceTarget) { t.URL += "/other" },
		func(t *store.ResourceTarget) { t.Kind = dashboardLink },
	} {
		other := target
		change(&other)
		if submit(other, "install") != 409 {
			t.Fatal("篡改接收者得到放行")
		}
	}
	for _, bad := range []string{"conflict", "", secret} {
		state.Store(bad)
		if submit(target, "install") != 409 {
			t.Fatal("覆盖了已有技能或尝试操作不支持的版本")
		}
	}
	state.Store("available")
	if submit(target, "exec") != 409 || writes.Load() != 0 {
		t.Fatal("不应触发修改")
	}
	before := e.st.AgentRes()
	if submit(target, "install") != 200 || state.Load() != "installed" || !reflect.DeepEqual(e.st.AgentRes(), before) {
		t.Fatal("安装不应添加资源授权")
	}
	_, key := e.issue("助手", "confirm", 10)
	if submit(target, "remove") != 200 || state.Load() != "disabled" || writes.Load() != 2 {
		t.Fatal("移除失败")
	}
	if code, _ := e.post("/agent-resources", key, "", toolsList); code != 200 {
		t.Fatal("移除说明不应撤销凭证")
	}
	state.Store("update")
	if submit(target, "install") != 409 {
		t.Fatal("使用了其他助手的回执")
	}
}

func TestResourceSkillVersions(t *testing.T) {
	e := newAgentEnv(t, "")
	const path = "/api/v1/settings/skills/aleph-resources"
	const latest = "1.10.0"
	key, binding := store.NewID(), store.NewID()+store.NewID()
	target := store.ResourceTarget{
		Kind: pluginLink, Host: directLink, Endpoint: linkOrigin + "/agent-resources",
		Instance: store.NewID() + store.NewID(), Identity: store.NewID() + store.NewID(),
	}
	type versionCase struct {
		state, version, latest string
		badReceipt             string
	}
	var current atomic.Value
	var writes atomic.Int32
	var conflict atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("错误的网关密钥")
			w.WriteHeader(401)
			return
		}
		row := current.Load().(versionCase)
		switch r.Method + " " + r.URL.Path {
		case "GET /plugins/aleph-link/targets":
			state := "empty"
			if conflict.Load() {
				state = "conflict"
			}
			json.NewEncoder(w).Encode(map[string]any{
				"version": 1, "instance": target.Instance, "binding": binding, "url": target.Endpoint,
				"targets": []map[string]any{{
					"profile": "", "identity": target.Identity, "state": state, "online": true,
					"skill": row.state, "skill_version": row.version, "skill_latest": row.latest,
				}},
			})
		case "POST /plugins/aleph-link/skill":
			writes.Add(1)
			var req map[string]any
			if json.NewDecoder(r.Body).Decode(&req) != nil || len(req) != 8 ||
				req["expected_version"] != row.latest || req["installed_version"] != row.version ||
				req["instance"] != target.Instance || req["identity"] != target.Identity || req["profile"] != "" {
				t.Error("未锁定清单中的目标和版本")
				w.WriteHeader(400)
				return
			}
			if row.badReceipt == "changed" {
				w.WriteHeader(409)
				return
			}
			res := map[string]any{"version": 1, "instance": target.Instance, "profile": "", "identity": target.Identity,
				"skill": "aleph-resources", "state": "installed", "skill_version": row.latest, "skill_latest": row.latest}
			if req["action"] == "remove" {
				res["state"] = "disabled"
				delete(res, "skill_version")
			}
			if row.badReceipt != "" {
				res[row.badReceipt] = "1.11.0"
			}
			json.NewEncoder(w).Encode(res)
		default:
			t.Error("不应调用其他接口")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	target.URL = srv.URL
	if err := e.st.Update(func(st *store.State) {
		st.Hermes = store.Hermes{URL: srv.URL, Key: key}
		st.HermesBinding = store.HermesBinding{Base: srv.URL, ID: binding, Instance: target.Instance, Endpoint: target.Endpoint}
	}); err != nil {
		t.Fatal(err)
	}
	list := func() linkBot {
		t.Helper()
		var out struct{ Groups []linkGroup }
		w := e.do("GET", linksPath, "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Groups) != 1 || len(out.Groups[0].Bots) != 1 {
			t.Fatal("无法读取插件的技能列表")
		}
		return out.Groups[0].Bots[0]
	}
	submit := func(action, expected, installed string, code int, sent int32) {
		t.Helper()
		req := map[string]any{"target": target, "action": action}
		if expected != "-" {
			req["expected_version"] = expected
		}
		if installed != "-" {
			req["installed_version"] = installed
		}
		raw, _ := json.Marshal(req)
		writes.Store(0)
		w := e.do("POST", path, string(raw))
		if w.Code != code || writes.Load() != sent {
			t.Fatalf("状态 %d，写入 %d 次，预期 %d 和 %d", w.Code, writes.Load(), code, sent)
		}
		if w.Code != 200 {
			return
		}
		var got map[string]string
		want := map[string]string{"state": "installed", "skill_latest": latest, "skill_version": latest}
		if action == "remove" {
			want = map[string]string{"state": "disabled", "skill_latest": latest}
		}
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("未按实际操作返回版本信息")
		}
	}
	current.Store(versionCase{"update", "1.9.0", latest, ""})
	if b := list(); b.Target != target || b.Skill != "update" || b.SkillVersion != "1.9.0" || b.SkillLatest != latest {
		t.Fatal("清单应按数字比较版本且不能丢失助手身份")
	}
	submit("install", latest, "1.9.0", 200, 1)
	submit("install", "-", "-", 200, 1) // 旧页面也要在从读取到写入之间锁定版本。
	submit("install", "1.9.1", "1.9.0", 409, 0)
	submit("install", latest, "", 409, 0)
	submit("install", latest, "-", 409, 0)
	submit("remove", "-", "1.9.0", 409, 0)
	for _, state := range []string{"available", "disabled", "update"} {
		current.Store(versionCase{state, "", latest, ""})
		submit("install", latest, "", 200, 1)
	}
	current.Store(versionCase{"installed", latest, latest, ""})
	submit("remove", latest, latest, 200, 1)
	submit("remove", latest, "1.9.0", 409, 0)
	current.Store(versionCase{"installed", "", "", ""})
	submit("remove", latest, latest, 409, 0) // 页面打开期间插件降级，不得改发无版本请求。
	for _, bad := range []string{"skill_version", "skill_latest", "state", "changed"} {
		current.Store(versionCase{"update", "1.9.0", latest, bad})
		submit("install", latest, "1.9.0", 409, 1)
	}
	current.Store(versionCase{"installed", latest, latest, "skill_version"})
	submit("remove", latest, latest, 409, 1)
	// 受管的同版内容冲突和高版本冲突只允许所有者核对后显式移除，不能降级或覆盖。
	for _, installed := range []string{latest, "1.10.1", "1.11.0", "2.0.0"} {
		current.Store(versionCase{"conflict", installed, latest, ""})
		submit("install", latest, installed, 409, 0)
		submit("remove", "-", "-", 409, 0)
		submit("remove", latest, "1.9.0", 409, 0)
		submit("remove", "1.9.0", installed, 409, 0)
		conflict.Store(true)
		submit("remove", latest, installed, 409, 0)
		conflict.Store(false)
		submit("remove", latest, installed, 200, 1)
	}
	for _, installed := range []string{"", "1.9.0", "01.10.0", "v1.10.0", "1.10.0-rc.1", "1000000000.0.0"} {
		current.Store(versionCase{"conflict", installed, latest, ""})
		submit("remove", latest, installed, 409, 0)
	}
	current.Store(versionCase{"conflict", "", "", ""})
	submit("remove", "-", "-", 409, 0)
	current.Store(versionCase{"conflict", latest, "", ""})
	submit("remove", "-", "-", 409, 0)
	current.Store(versionCase{"conflict", latest, "1.09.0", ""})
	submit("remove", "1.09.0", latest, 409, 0)
	current.Store(versionCase{"conflict", latest, latest, "changed"})
	submit("remove", latest, latest, 409, 1)
	for _, row := range []versionCase{
		{"update", "1.9.0", "", ""}, {"update", "1.10.1", latest, ""}, {"update", latest, latest, ""},
		{"available", "1.0.0", latest, ""}, {"installed", "1.0.0", latest, ""},
		{"update", key, latest, ""}, {"available", "", "01.0.0", ""}, {"available", "", "1.0.0-rc.1", ""},
		{"available", "", "1.1000000000.0", ""},
	} {
		current.Store(row)
		if b := list(); b.Skill != "conflict" || b.SkillVersion != "" || b.SkillLatest != "" || !b.Online {
			t.Fatal("错误版本应单独禁用技能操作，不影响助手连接")
		}
		submit("install", "-", "-", 409, 0)
	}
}

func TestResourceInstructions(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{{"search", "Search only"}, {"confirm", "Omit folder"}, {"auto", "exact path"}} {
		t.Run(tc.mode, func(t *testing.T) {
			e := newAgentEnv(t, "")
			_, key := e.issue("助手", tc.mode, 10)
			code, msg := e.post("/agent-resources", key, "", `{"id":1,"method":"initialize","params":{}}`)
			if code != 200 || !strings.Contains(msg, tc.want) || strings.Contains(msg, key) || (tc.mode == "search") == strings.Contains(msg, "reply_to") {
				t.Fatal(code, msg)
			}
		})
	}
}
