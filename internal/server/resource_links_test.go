package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

const linksPath = "/api/v1/settings/indexer/links"
const linkOrigin = "https://media.example.com"

func TestHermesResourceLink(t *testing.T) {
	testHermesResourceLink(t, "")
}

func TestHermesBindingResourceLink(t *testing.T) {
	testHermesResourceLink(t, store.NewID()+store.NewID())
}

func testHermesResourceLink(t *testing.T, binding string) {
	e := newAgentEnv(t, "")
	public, _ := url.Parse(linkOrigin)
	callback := linkOrigin + "/agent-resources"
	if binding != "" {
		callback = "http://library-hw-ab-" + binding[:20] + ":8660/agent-resources"
	}
	verified := e.au.stepUp
	e.au, _, e.h = build(Options{Version: "test", Store: e.st, Chats: e.chats, PublicURL: public})
	e.au.stepUp = verified
	instance, identity := store.NewID()+store.NewID(), store.NewID()+store.NewID()
	api := store.NewID()
	var current, token, scenario, before, previousToken, tx atomic.Value
	token.Store("")
	tx.Store("")
	current.Store("")
	scenario.Store("")
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+api {
			t.Error("网关凭据错误")
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /plugins/aleph-link/targets":
			state := "empty"
			grant := current.Load().(string)
			if grant != "" {
				state = "managed"
			}
			if scenario.Load() == "conflict" {
				state = "conflict"
			}
			d := hermes.LinkDirectory{Version: 1, Instance: instance, Binding: binding, URL: callback, Targets: []hermes.LinkProfile{{Profile: "writer", Name: "星河", Identity: identity, Online: true, State: state, Grant: grant, URL: callback}}}
			switch scenario.Load() {
			case "other_binding":
				d.Binding = store.NewID() + store.NewID()
			case "other_instance":
				d.Instance = store.NewID() + store.NewID()
			case "other_callback":
				d.URL = linkOrigin + "/agent-resources"
			}
			json.NewEncoder(w).Encode(d)
		case "POST /plugins/aleph-link/connect", "POST /plugins/aleph-link/disconnect", "POST /plugins/aleph-link/finalize", "POST /plugins/aleph-link/rollback":
			writes.Add(1)
			var u hermes.LinkUpdate
			if json.NewDecoder(r.Body).Decode(&u) != nil || u.Bridge != instance || u.Profile != "writer" || u.Identity != identity || u.URL != callback {
				t.Error("目标不一致")
				w.WriteHeader(400)
				return
			}
			if scenario.Load() == "offline" {
				w.WriteHeader(503)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/rollback") || strings.HasSuffix(r.URL.Path, "/finalize") {
				if u.Transaction == "" || tx.Load() != u.Transaction || u.Key != "" {
					t.Error("收尾事务不一致")
					w.WriteHeader(409)
					return
				}
				if strings.HasSuffix(r.URL.Path, "/rollback") {
					current.Store(before.Load())
					token.Store(previousToken.Load())
				}
				tx.Store("")
			} else if strings.HasSuffix(r.URL.Path, "/connect") {
				before.Store(current.Load())
				previousToken.Store(token.Load())
				tx.Store(u.Transaction)
				current.Store(u.Grant)
				token.Store(u.Key)
				if scenario.Load() == "no-probe" {
					u.Key = ""
					json.NewEncoder(w).Encode(u)
					return
				}
				if c, b := e.post(callback, u.Key, "", `{"id":1,"method":"tools/list"}`); c != 200 || !strings.Contains(b, u.Grant) {
					t.Error("验证阶段缺少授权信息")
				}
				if c, _ := e.post("/agent-resources", u.Key, "", `{"id":2,"method":"tools/call","params":{"name":"find_resources"}}`); c != 401 {
					t.Error("完成接入之前不可使用工具")
				}
				if scenario.Load() == "parallel" || scenario.Load() == "stale" {
					if err := e.st.Update(func(st *store.State) {
						if scenario.Load() == "parallel" {
							st.AgentRes.Name = "月亮"
						} else {
							for i, g := range st.AgentRes.Grants {
								if g.ID == u.Grant {
									st.AgentRes.Grants[i].Limit = 12
								}
							}
						}
					}); err != nil {
						t.Error(err)
					}
				}
				if scenario.Load() == "fail" {
					w.WriteHeader(409)
					fmt.Fprint(w, u.Key)
					return
				}
				current.Store(u.Grant)
				token.Store(u.Key)
			} else {
				if u.Key != "" || u.Grant != current.Load() {
					t.Error("不能删除别的授权")
				}
				current.Store("")
			}
			u.Key = ""
			json.NewEncoder(w).Encode(u)
		default:
			t.Error("未预期的远端请求")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	if err := e.st.SetHermes(store.Hermes{URL: srv.URL, Key: api}); err != nil {
		t.Fatal(err)
	}
	if binding != "" {
		if err := e.st.Update(func(st *store.State) {
			st.HermesBinding = store.HermesBinding{ID: binding, Instance: instance, Base: srv.URL, Endpoint: callback}
		}); err != nil {
			t.Fatal(err)
		}
	}
	e.st.DisableHosts()
	var list struct{ Groups []linkGroup }
	got := e.do("GET", linksPath, "")
	if json.Unmarshal(got.Body.Bytes(), &list) != nil || len(list.Groups) != 1 || len(list.Groups[0].Bots) != 1 || strings.Contains(got.Body.String(), api) {
		t.Fatal("已绑定的 Hermes 应当独立列出，不返回凭据")
	}
	target := list.Groups[0].Bots[0].Target
	if target.Endpoint != callback || binding != "" && strings.Contains(got.Body.String(), binding) {
		t.Fatal("未使用已核验的回连地址或泄露了完整绑定编号")
	}
	post := func(to store.ResourceTarget, limit, n int) *httptest.ResponseRecorder {
		dirs := []string{}
		for i := range n {
			dirs = append(dirs, fmt.Sprintf("/视频/%d", i))
		}
		b, _ := json.Marshal(map[string]any{"name": "星河", "mode": "confirm", "limit": limit, "dirs": dirs, "target": to})
		return e.do("POST", grantsPath, string(b))
	}
	if binding != "" {
		for _, mismatch := range []string{"other_instance", "other_binding", "other_callback"} {
			scenario.Store(mismatch)
			if post(target, 10, 1).Code != 409 || writes.Load() != 0 {
				t.Fatal("不能向其他绑定、实例或回连地址下发授权")
			}
		}
		scenario.Store("")
	}
	for _, field := range []string{"instance", "host", "url", "profile", "identity", "endpoint", "kind"} {
		x := target
		switch field {
		case "instance":
			x.Instance += store.NewID()
		case "host":
			x.Host = "another"
		case "url":
			x.URL += "/wrong"
		case "profile":
			x.Profile = ""
		case "identity":
			x.Identity = store.NewID() + store.NewID()
		case "endpoint":
			x.Endpoint = "https://other.example.com/agent-resources"
		case "kind":
			x.Kind = "dashboard"
		}
		if post(x, 10, 1).Code == 200 {
			t.Fatal("未拒绝错误目标", field)
		}
	}
	scenario.Store("conflict")
	if a, b, c := post(target, 20, 20), post(target, 21, 20), post(target, 20, 21); a.Code != 409 || b.Code != 400 || c.Code != 400 || writes.Load() != 0 {
		t.Fatalf("越界、冲突或跨助手写入 %d %d %d %d %s", a.Code, b.Code, c.Code, writes.Load(), b.Body)
	}
	scenario.Store("")
	got = post(target, 20, 20)
	if got.Code != 200 || strings.Contains(got.Body.String(), "aleph_res_") || strings.Contains(got.Body.String(), api) || writes.Load() != 2 {
		t.Fatalf("直接配对失败或泄露凭据 %d", got.Code)
	}
	if binding != "" {
		rec := e.do("DELETE", "/api/v1/settings/hermes", "")
		if rec.Code != 409 || !strings.Contains(rec.Body.String(), "hermes_binding_in_use") || e.st.Get().HermesBinding.ID != binding {
			t.Fatal("助手仍在使用时不能断开受管网关")
		}
	}
	check := func(key string, want int) {
		if c, _ := e.post("/agent-resources", key, "", `{"id":1,"method":"tools/list"}`); c != want {
			t.Fatalf("密钥状态 %d，要求 %d", c, want)
		}
	}
	key := token.Load().(string)
	check(key, 200)
	id := current.Load().(string)
	if post(target, 10, 2).Code != 409 || writes.Load() != 2 {
		t.Fatal("允许重复配对")
	}
	scenario.Store("stale")
	if rec := e.do("POST", grantsPath+"/"+id+"/rotate", ""); rec.Code != 409 || token.Load() != key || e.st.Get().AgentRes.Grants[0].Limit != 12 {
		t.Fatal("同助手并发修改必须回退远端，保留本地编辑")
	}
	scenario.Store("no-probe")
	if rec := e.do("POST", grantsPath+"/"+id+"/rotate", ""); rec.Code != 409 {
		t.Fatal("未收到本机探测时不可替换密钥")
	}
	check(key, 200)
	if token.Load() != key || len(e.st.Get().LinkPending) != 0 {
		t.Fatal("未收到探测后没有恢复原配对")
	}
	scenario.Store("fail")
	if rec := e.do("POST", grantsPath+"/"+id+"/rotate", ""); rec.Code != 409 || strings.Contains(rec.Body.String(), "aleph_res_") {
		t.Fatal("换钥失败时泄露新密钥")
	}
	check(key, 200)
	if token.Load() != key || len(e.st.Get().LinkPending) != 0 {
		t.Fatal("回执丢失后没有恢复原配对")
	}
	scenario.Store("parallel")
	if rec := e.do("POST", grantsPath+"/"+id+"/rotate", ""); rec.Code != 200 || e.st.Get().AgentRes.Name != "月亮" {
		t.Fatal("换钥失败")
	}
	scenario.Store("")
	check(key, 401)
	check(token.Load().(string), 200)
	if rec := e.do("DELETE", grantsPath+"/"+id, ""); rec.Code != 200 || current.Load() != "" {
		t.Fatal("撤销未同步")
	}
	check(token.Load().(string), 401)
	check(e.key, 200)
	scenario.Store("no-probe")
	if post(target, 10, 1).Code != 409 || current.Load() != "" || len(e.st.Get().LinkPending) != 0 {
		t.Fatal("首次交付失败后留下配置")
	}
	scenario.Store("")
	if post(target, 10, 1).Code != 200 {
		t.Fatal("失败后无法重新授权")
	}
	id = current.Load().(string)
	scenario.Store("offline")
	if rec := e.do("DELETE", grantsPath+"/"+id, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "cleanup") || len(e.st.Get().LinkPending) != 1 {
		t.Fatal("离线撤销未记录")
	}
	check(token.Load().(string), 401)
	if binding != "" {
		ar := &agentRes{st: e.st}
		scenario.Store("other_binding")
		before := writes.Load()
		ar.recoverBoundLinks(t.Context())
		if writes.Load() != before || len(e.st.Get().LinkPending) != 1 {
			t.Fatal("其他绑定不能代为清理")
		}
		scenario.Store("")
		ar.recoverBoundLinks(t.Context())
		if current.Load() != "" || len(e.st.Get().LinkPending) != 0 {
			t.Fatal("同一实例恢复后应继续离线清理")
		}
	}
	scenario.Store("")
	if post(target, 10, 1).Code != 200 || current.Load() == id || len(e.st.Get().LinkPending) != 0 {
		t.Fatal("离线撤销后恢复失败")
	}
	body, _ := json.Marshal(map[string]string{"url": srv.URL, "key": api, "kind": "plugin", "base": linkOrigin})
	if e.do("POST", linksPath, string(body)).Code != 409 {
		t.Fatal("内置网关被二次添加")
	}
}

func TestResourceConnectionsEncrypted(t *testing.T) {
	e := newHarness(t)
	k := store.NewID()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+k {
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, `{"version":1,"instance":"%s","url":"%s/agent-resources","targets":[{"profile":"","online":true,"identity":"%s","state":"empty"}]}`, store.NewID()+store.NewID(), linkOrigin, store.NewID()+store.NewID())
	}))
	defer srv.Close()
	b, _ := json.Marshal(map[string]string{"url": srv.URL, "key": k, "kind": "plugin", "base": linkOrigin})
	if q := e.do("POST", linksPath, string(b)); q.Code != 200 || strings.Contains(q.Body.String(), k) {
		t.Fatal("添加连接失败")
	}
	if e.do("POST", linksPath, string(b)).Code != 409 {
		t.Fatal("重复连接未被拒绝")
	}
	data, err := os.ReadFile(filepath.Join(e.dir, "config.json"))
	if err != nil || strings.Contains(string(data), k) {
		t.Fatal("发现明文凭据或未落盘")
	}
	again, err := store.Open(e.dir, "")
	if err != nil || again.Get().ResourceLinks[0].Key != k || e.st.Get().ResourceLinks[0].Key != k {
		t.Fatal("密钥无法恢复")
	}
	link := e.st.Get().ResourceLinks[0]
	if e.do("DELETE", linksPath+"/"+link.ID, "").Code != 200 || len(e.st.Get().ResourceLinks) > 0 {
		t.Fatal("连接未移除")
	}
}
