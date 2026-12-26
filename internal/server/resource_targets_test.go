package server

import (
	"crypto/sha256"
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

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

const targetPath = "/api/v1/hostower/resource-targets"

type targetPanel struct {
	*harness
	conf           store.Hostower
	scenario       atomic.Value
	calls, creates atomic.Int32
}

// 同一台主机的两个容器，智能体只在第二个里。另有一个离线实例。
func newTargetPanel(t *testing.T) *targetPanel {
	t.Helper()
	f := &targetPanel{harness: newHarness(t)}
	token := store.NewID()
	f.scenario.Store("")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("只应使用会话令牌")
			w.WriteHeader(401)
			return
		}
		mode := f.scenario.Load().(string)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /chatlink/v1/agents?bots=1&resources=1":
			switch mode {
			case "old":
				fmt.Fprint(w, `{"agents":[{"host":"web-2","container":true}],"newBots":true}`)
				return
			case "empty":
				fmt.Fprint(w, `{"resourceTargets":[]}`)
				return
			case "bound":
				sum := sha256.Sum256([]byte(f.st.Get().HermesBinding.ID))
				fmt.Fprintf(w, `{"resourceTargets":[
					{"host":"web-1","instance":"first","profile":"","name":"默认"},
					{"host":"web-1","instance":"first","profile":"trip","face":"ball.ink"},
					{"host":"web-2","instance":"first","profile":"","binding":"%x"},
					{"host":"web-2","instance":"first","profile":"trip","face":"burst.amber","binding":"%x"}]}`, sum, sum)
				return
			case "switch":
				if err := f.st.SetHostower(store.Hostower{URL: f.conf.URL, ChatToken: store.NewID()}); err != nil {
					t.Error(err)
				}
			case "duplicate":
				fmt.Fprint(w, `{"resourceTargets":[{"host":"web-2","instance":"second","profile":"trip","online":true},{"host":"web-2","instance":"second","profile":"trip","online":false}]}`)
				return
			}
			fmt.Fprintf(w, `{"resourceTargets":[
				{"host":"web-2","instance":"first","profile":"","name":"默认","online":true},
				{"host":"web-2","instance":"second","profile":"","name":"默认","online":true},
				{"host":"web-2","alias":"  书房  ","instance":"second","profile":"trip","name":"旅行","face":"drop.teal","online":%t,"secret":"ignored"},
				{"host":"web-3","instance":"first","profile":"","name":"默认","online":false},
				{"host":"web-2","instance":"../bad","profile":"trip","name":"错误","online":true}]}`, mode != "offline")
		case "GET /chatlink/v1/bots/web-2/trip":
			if mode == "switch" {
				if err := f.st.SetHostower(store.Hostower{}); err != nil {
					t.Error(err)
				}
			}
			fmt.Fprint(w, `{"bot":{"host":"web-2","instance":"second","kind":"hermes","profile":"trip","state":"ready"}}`)
		case "POST /chatlink/v1/bots":
			f.creates.Add(1)
			var in map[string]string
			if json.NewDecoder(r.Body).Decode(&in) != nil || in["instance"] != "second" || in["host"] != "web-2" || in["url"] != "" {
				t.Error("实例必须明确转发，不应转发面板地址")
			}
			instance := "second"
			if mode == "wrong" {
				instance = "first"
			}
			fmt.Fprintf(w, `{"bot":{"host":"web-2","instance":%q,"kind":"hermes","profile":"new-1","state":"pending"}}`, instance)
		default:
			t.Error("不应走其他路径")
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	f.conf = store.Hostower{URL: ts.URL, ChatToken: token, MetricsToken: store.NewID()}
	if err := f.st.Update(func(s *store.State) {
		s.Hosts, s.Hostower = true, f.conf
		s.Indexer.URL, s.Lumibox.URL = ts.URL, ts.URL
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestDirectAssistantFaces(t *testing.T) {
	f := newTargetPanel(t)
	b := store.HermesBinding{ID: store.NewID() + store.NewID(), Instance: store.NewID() + store.NewID(),
		Base: "https://bot.example.com", Endpoint: "https://media.example.com/agent-resources"}
	if err := f.st.Update(func(st *store.State) {
		st.Hermes = store.Hermes{URL: b.Base, Key: store.NewID()}
		st.HermesBinding = b
	}); err != nil {
		t.Fatal(err)
	}
	f.scenario.Store("bound")
	r := f.do("GET", targetPath, "")
	var response struct {
		Direct  *directDirectory
		Targets []hostower.ResourceTarget
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(b.ID)))
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &response) != nil || response.Direct == nil ||
		*response.Direct != (directDirectory{Host: "web-2", Instance: "first", Bridge: b.Instance}) ||
		len(response.Targets) != 4 || response.Targets[3].Face != "burst.amber" {
		t.Fatal("没有识别同名容器中已绑定的那一台")
	}
	for _, private := range []string{b.ID, sum, b.Base, b.Endpoint, f.conf.ChatToken, f.st.Hermes().Key} {
		if strings.Contains(r.Body.String(), private) {
			t.Fatal("不应把绑定信息、摘要或密钥送到网页")
		}
	}
	f.scenario.Store("")
	if r := f.do("GET", targetPath, ""); r.Code != 200 || strings.Contains(r.Body.String(), `"direct"`) {
		t.Fatal("旧面板返回的目标不能按名字匹配")
	}
	row := hostower.ResourceTarget{Host: "web-1", Instance: "books", Binding: sum}
	for _, other := range []hostower.ResourceTarget{
		{Host: "web-1", Instance: "books", Profile: "trip"},
		{Host: "web-2", Instance: "books", Binding: sum},
		{Host: "web-1", Instance: "films", Profile: "trip", Binding: sum},
	} {
		if matchDirectDirectory(b, []hostower.ResourceTarget{row, other}) != nil {
			t.Fatal("多处认领或记录不一致时不能使用面板头像")
		}
	}
	before := f.calls.Load()
	f.st.DisableHosts()
	if r := f.do("GET", targetPath, ""); r.Code == 200 || before != f.calls.Load() {
		t.Fatal("禁用主机功能后仍查询头像")
	}
}

func (f *targetPanel) grantBody(name, instance, profile string) string {
	return fmt.Sprintf(`{"name":%q,"mode":"search","target":{"url":%q,"host":"web-2","instance":%q,"profile":%q}}`, name, f.conf.URL, instance, profile)
}

func TestResourceTargetDiscoveryAndBot(t *testing.T) {
	f := newTargetPanel(t)
	if r := newBare(t).do("GET", targetPath, ""); r.Code != 401 {
		t.Fatal("未登录能读目标")
	}
	read := func(want string) {
		t.Helper()
		r := f.do("GET", targetPath, "")
		body := r.Body.String()
		if r.Code != 200 || !strings.Contains(body, want) || !strings.Contains(body, f.conf.URL) || strings.Contains(body, f.conf.ChatToken) || strings.Contains(body, "ignored") || strings.Contains(body, "../bad") {
			t.Fatalf("目标列表异常 %d", r.Code)
		}
	}
	read(`"alias":"书房"`)
	read(`"online":false`)
	create := func(base, host, instance string) *httptest.ResponseRecorder {
		return f.do("POST", "/api/v1/hostower/bots", fmt.Sprintf(`{"url":%q,"host":%q,"instance":%q,"name":"旅行"}`, base, host, instance))
	}
	for mode, want := range map[string]string{"old": `"targets":null`, "empty": `"targets":[]`} {
		f.scenario.Store(mode)
		read(want)
		if create(f.conf.URL, "web-2", "second").Code != 409 {
			t.Fatal("没有实例清单时不能新建")
		}
	}
	f.scenario.Store("")
	for _, r := range []*httptest.ResponseRecorder{
		create("", "web-2", "second"), create(f.conf.URL, "web-3", "first"),
		create(f.conf.URL, "web-2", "other"), create(f.conf.URL+"/different", "web-2", "second"),
		f.do("POST", "/api/v1/hostower/bots", `{"host":"web-2","name":"旅行","instance":null}`),
		f.do("POST", "/api/v1/hostower/bots", `{"host":"web-2","name":"旅行","instance":""}`),
	} {
		if r.Code != 409 {
			t.Fatal("目标已变更或不可用时不能新建")
		}
	}
	if f.creates.Load() != 0 {
		t.Fatal("不应尝试降级新建")
	}
	if r := create(f.conf.URL, "web-2", "second"); r.Code != 200 || !strings.Contains(r.Body.String(), `"instance":"second"`) {
		t.Fatal("没有返回指定实例")
	}
	f.scenario.Store("wrong")
	if create(f.conf.URL, "web-2", "second").Code != 409 || f.creates.Load() != 2 {
		t.Fatal("实例回显不符，不能接受也不能重试")
	}
	f.scenario.Store("switch")
	if r := f.do("GET", targetPath, ""); r.Code != 409 || strings.Contains(r.Body.String(), "web-2") {
		t.Fatal("会话令牌切换后仍返回旧清单")
	}
}

func TestResourceTargetBotProgress(t *testing.T) {
	f := newTargetPanel(t)
	const path = "/api/v1/hostower/bots/web-2/trip"
	bound := path + "?url=" + url.QueryEscape(f.conf.URL)
	for _, p := range []string{path + "?url=", path + "?url=%zz", path + "?url=https%3A%2F%2Fother.example.com", bound + "&url=other"} {
		if f.do("GET", p, "").Code != 409 || f.calls.Load() != 0 {
			t.Fatal("地址不匹配时不应将原主机与助手编号发给另一个面板")
		}
	}
	if f.do("GET", bound, "").Code != 200 || f.do("GET", path, "").Code != 200 {
		t.Fatal("当前面板和原有接口都应可以查进度")
	}
	f.scenario.Store("switch")
	if r := f.do("GET", bound, ""); r.Code != 409 || strings.Contains(r.Body.String(), "web-2") {
		t.Fatal("切换后不应返回旧进度")
	}
}

func TestResourceTargetGrant(t *testing.T) {
	f := newTargetPanel(t)
	body := f.grantBody("旅行", "second", "trip")
	for _, mode := range []string{"old", "empty", "offline", "duplicate", "switch"} {
		f.scenario.Store(mode)
		if r := f.do("POST", grantsPath, body); r.Code != 409 || !strings.Contains(r.Body.String(), "resource_target_invalid") || len(f.st.AgentRes().Active()) != 0 {
			t.Fatalf("错误目标仍然得到授权：%s", mode)
		}
	}
	if err := f.st.SetHostower(f.conf); err != nil {
		t.Fatal(err)
	}
	f.scenario.Store("")
	for _, bad := range []string{f.grantBody("旅行", "first", "trip"), f.grantBody("旅行", "second", "default"), f.grantBody("旅行", "../bad", "trip"), strings.Replace(body, f.conf.URL, "https://other.example.com", 1)} {
		if f.do("POST", grantsPath, bad).Code != 409 {
			t.Fatal("应逐项核对绑定目标")
		}
	}
	type issued struct {
		Key string
		ID  string `json:"grant_id"`
	}
	var a, b issued
	r := f.do("POST", grantsPath, body)
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &a) != nil || a.Key == "" || a.ID == "" || !strings.Contains(r.Body.String(), `"target":{`) {
		t.Fatalf("授权失败 %d", r.Code)
	}
	if r = f.do("POST", grantsPath, f.grantBody("另一个", "second", "trip")); r.Code != 409 || !strings.Contains(r.Body.String(), "resource_target_taken") {
		t.Fatal("重复绑定同一助手")
	}
	for _, inst := range []string{"first", "second"} {
		if f.do("POST", grantsPath, f.grantBody(inst, inst, "")).Code != 200 {
			t.Fatal("不同容器的默认助手应能分别授权")
		}
	}
	raw, err := os.ReadFile(filepath.Join(f.dir, "config.json"))
	if err != nil || strings.Contains(string(raw), a.Key) || strings.Contains(string(raw), f.conf.ChatToken) {
		t.Fatal("密钥或会话令牌明文落盘")
	}
	st, err := store.Open(f.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	g := st.AgentRes().Grants[0]
	if g.Target != (store.ResourceTarget{URL: f.conf.URL, Host: "web-2", Instance: "second", Profile: "trip"}) || g.Hash != hashAgentKey(a.Key) {
		t.Fatal("重启后目标或授权丢失")
	}
	path := grantsPath + "/" + a.ID
	update := `{"name":"旅行","mode":"confirm","limit":2,"dirs":["/电影"]`
	if f.do("PUT", path, update+`}`).Code != 409 || f.do("PUT", path, f.grantBody("换绑", "first", "")).Code != 409 {
		t.Fatal("更换绑定或直接改权限没有被拒绝")
	}
	f.scenario.Store("offline")
	if f.do("POST", path+"/rotate", "").Code != 409 || f.do("PUT", path, update+`,"rekey":true}`).Code != 409 {
		t.Fatal("目标离线时不能换钥")
	}
	if x := f.st.AgentRes().Grants[0]; x.Hash != g.Hash || x.Revision != g.Revision || x.Mode != "search" {
		t.Fatal("失败时应保留旧授权")
	}
	f.scenario.Store("")
	r = f.do("PUT", path, update+`,"rekey":true}`)
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &b) != nil || b.ID != a.ID || b.Key == "" || a.Key == b.Key {
		t.Fatal("改权限时没有一起换钥")
	}
	if x := f.st.AgentRes().Grants[0]; x.Hash != hashAgentKey(b.Key) || x.Target != g.Target || x.Mode != "confirm" {
		t.Fatal("改权限与换钥未原子生效")
	}
	r = f.do("GET", "/api/v1/settings/indexer", "")
	if strings.Contains(r.Body.String(), b.Key) || strings.Contains(r.Body.String(), hashAgentKey(b.Key)) || strings.Contains(r.Body.String(), "revision") {
		t.Fatal("读取设置泄露密钥")
	}
	if f.do("POST", path+"/rotate", "").Code != 200 {
		t.Fatal("就绪目标不能轮换")
	}
}

func TestResourceTargetConcurrentGrant(t *testing.T) {
	f := newTargetPanel(t)
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, name := range []string{"客厅", "书房"} {
		go func() { results <- f.do("POST", grantsPath, f.grantBody(name, "second", "trip")) }()
	}
	a, b := <-results, <-results
	if a.Code != 200 {
		a, b = b, a
	}
	if a.Code != 200 || b.Code != 409 || !strings.Contains(b.Body.String(), "resource_target_taken") || len(f.st.AgentRes().Active()) != 1 {
		t.Fatal("并发给同一个目标授权应只有一份成功")
	}
}

func TestResourceTargetHidden(t *testing.T) {
	f := newTargetPanel(t)
	if f.do("POST", grantsPath, f.grantBody("旅行", "second", "trip")).Code != 200 {
		t.Fatal("创建失败")
	}
	path := grantsPath + "/" + f.st.AgentRes().Grants[0].ID
	n := f.calls.Load()
	check := func() {
		t.Helper()
		r := f.do("GET", "/api/v1/settings/indexer", "")
		body := r.Body.String()
		if r.Code != 200 || !strings.Contains(body, `"target_hidden":true`) || strings.Contains(body, `"target":`) || strings.Contains(body, "web-2") {
			t.Fatal("应收起原绑定目标")
		}
		if f.do("POST", path+"/rotate", "").Code != 409 || f.calls.Load() != n {
			t.Fatal("隐藏的主机不应访问或轮换")
		}
	}
	if err := f.st.SetHostower(store.Hostower{URL: f.conf.URL + "/other", ChatToken: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	check()
	if err := f.st.SetHostower(store.Hostower{URL: f.conf.URL, MetricsToken: f.conf.MetricsToken}); err != nil {
		t.Fatal(err)
	}
	check()
	if f.do("GET", targetPath, "").Code != 409 {
		t.Fatal("指标令牌不能查目标")
	}
	if err := f.st.Update(func(s *store.State) { s.Hostower = f.conf; s.Hosts = false }); err != nil {
		t.Fatal(err)
	}
	check()
	if f.do("GET", targetPath, "").Code != 409 {
		t.Fatal("关闭主机不能查目标")
	}
	if err := f.st.Update(func(s *store.State) { s.Hosts = true }); err != nil {
		t.Fatal(err)
	}
	if r := f.do("GET", "/api/v1/settings/indexer", ""); !strings.Contains(r.Body.String(), `"target":{`) || strings.Contains(r.Body.String(), "target_hidden") {
		t.Fatal("重新显示同一连接后原绑定应该恢复可见")
	}
	f.st.DisableHosts()
	check()
	if f.do("GET", targetPath, "").Code != 403 || f.calls.Load() != n {
		t.Fatal("部署禁用主机后不能访问目标")
	}
	if f.do("DELETE", path, "").Code != 200 || len(f.st.AgentRes().Active()) != 0 {
		t.Fatal("即使禁用主机也必须允许撤销")
	}
}
