package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

const skillsPath = "/api/v1/settings/custom-skills"

func skillBody(name string, requires ...string) map[string]any {
	if requires == nil {
		requires = []string{}
	}
	return map[string]any{"name": name, "description": "比较不同版本", "instructions": "先核对书名和作者。\n列出译者和版次。", "requires": requires}
}

func skillCall(h *harness, method, id string, data any, status int, code string) []customSkill {
	h.t.Helper()
	body, err := json.Marshal(data)
	if err != nil {
		h.t.Fatal(err)
	}
	path := skillsPath
	if id != "" {
		path += "/" + id
	}
	w := h.do(method, path, string(body))
	var out struct {
		Skills []customSkill
		Error  struct{ Code string }
	}
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error.Code != code || status == 200 && out.Skills == nil {
		h.t.Fatalf("%s 自定义技能返回 %d %s，期望 %d %s", method, w.Code, out.Error.Code, status, code)
	}
	return out.Skills
}

func TestCustomSkills(t *testing.T) {
	h := newHarness(t)
	if got := skillCall(h, "GET", "", nil, 200, ""); len(got) != 0 {
		t.Fatal("新安装没有自定义技能")
	}
	if err := h.st.Update(func(s *store.State) {
		s.AgentRes = store.AgentRes{PrimaryID: store.NewID(), Hash: store.NewID(), Mode: "search"}
		s.BookSources = mockBookSources(store.BookAccount{URL: "https://books.example.com", User: store.NewID(), Password: store.NewID(), Revision: store.NewID()})
	}); err != nil {
		t.Fatal(err)
	}
	before := h.st.Get()
	in := skillBody(" 读书清单 ", "books", "indexer", "lumibox")
	all := skillCall(h, "POST", "", in, 200, "")
	if len(all) != 1 || all[0].Name != "读书清单" || all[0].ID == "" || all[0].Revision == "" ||
		all[0].Instructions != in["instructions"] || !reflect.DeepEqual(all[0].Requires, in["requires"]) {
		t.Fatal("创建后应保留正文和依赖，并生成编号与版本")
	}
	first := all[0]
	if got := skillCall(h, "GET", "", nil, 200, ""); !reflect.DeepEqual(got, all) {
		t.Fatal("列表与创建结果不一致")
	}
	w := h.do("GET", skillsPath, "")
	for _, secret := range []string{before.DefaultBookAccount().User, before.DefaultBookAccount().Password, before.DefaultBookAccount().URL, before.AgentRes.Hash} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("技能列表泄露了连接或凭据")
		}
	}
	if got := h.st.Get(); got.DefaultBookAccount() != before.DefaultBookAccount() || !reflect.DeepEqual(got.AgentRes, before.AgentRes) {
		t.Fatal("声明服务不能更改凭据或助手权限")
	}
	in = skillBody("新清单")
	skillCall(h, "PUT", first.ID, in, 409, "custom_skill_changed")
	skillCall(h, "DELETE", first.ID, map[string]string{}, 409, "custom_skill_changed")
	in["revision"] = first.Revision
	delete(in, "requires")
	skillCall(h, "PUT", first.ID, in, 400, "custom_skill_requires")
	if got := skillCall(h, "GET", "", nil, 200, ""); !reflect.DeepEqual(got, all) {
		t.Fatal("缺少版本或依赖的请求不能覆盖旧设置")
	}
	in["requires"] = []string{}
	changed := skillCall(h, "PUT", first.ID, in, 200, "")
	if len(changed) != 1 || changed[0].ID != first.ID || changed[0].Name != "新清单" || changed[0].Revision == first.Revision ||
		changed[0].Requires == nil || len(changed[0].Requires) != 0 {
		t.Fatal("编辑后应更新版本、保留编号，允许清空依赖")
	}
	skillCall(h, "PUT", first.ID, in, 409, "custom_skill_changed")
	skillCall(h, "DELETE", first.ID, map[string]string{"revision": first.Revision}, 409, "custom_skill_changed")
	ref := map[string]string{"revision": changed[0].Revision}
	if got := skillCall(h, "DELETE", first.ID, ref, 200, ""); len(got) != 0 {
		t.Fatal("删除后列表应为空")
	}
	skillCall(h, "DELETE", first.ID, ref, 409, "custom_skill_changed")
}

func TestCustomSkillInput(t *testing.T) {
	h := newHarness(t)
	for _, key := range []string{"id", "revision", "script", "url", "token", "action", "Name"} {
		in := skillBody("测试")
		in[key] = store.NewID()
		skillCall(h, "POST", "", in, 400, "bad_request")
	}
	for _, body := range []string{
		`{"name":"甲","name":"乙","description":"简介","instructions":"说明","requires":[]}`,
		`{"name":"甲","description":"简介","instructions":"说明","requires":[]} {}`,
	} {
		if h.do("POST", skillsPath, body).Code != 400 {
			t.Fatal("不能接受重复字段或多份 JSON")
		}
	}
	for _, field := range []struct {
		key string
		n   int
	}{{"name", 48}, {"description", 180}, {"instructions", 8000}} {
		in := skillBody("测试")
		delete(in, field.key)
		skillCall(h, "POST", "", in, 400, "custom_skill_fields")
		for _, value := range []string{"   ", "甲\x00乙", strings.Repeat("星", field.n+1)} {
			in := skillBody("测试")
			in[field.key] = value
			skillCall(h, "POST", "", in, 400, "custom_skill_fields")
		}
		for _, ch := range "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069" {
			in := skillBody("测试")
			in[field.key] = "甲" + string(ch) + "乙"
			skillCall(h, "POST", "", in, 400, "custom_skill_fields")
		}
		if field.key != "instructions" {
			for _, value := range []string{"甲\u2028乙", "甲\u2029乙", "\u2028甲", "乙\u2029"} {
				in := skillBody("测试")
				in[field.key] = value
				skillCall(h, "POST", "", in, 400, "custom_skill_fields")
			}
		}
	}
	for _, deps := range [][]string{{"unknown"}, {"indexer", "indexer"}, {"hostower"}, {"books", ""}} {
		skillCall(h, "POST", "", skillBody("测试", deps...), 400, "custom_skill_requires")
	}
	in := skillBody("测试")
	delete(in, "requires")
	skillCall(h, "POST", "", in, 400, "custom_skill_requires")
	for _, id := range []string{"aleph-resources", "ebook-library", "aleph-skill-creator", "制作技能"} {
		skillCall(h, "POST", "", skillBody(id), 409, "custom_skill_name")
		skillCall(h, "DELETE", id, map[string]string{"revision": store.NewID()}, 409, "custom_skill_changed")
	}
	in = skillBody(strings.Repeat("星", 48), "indexer", "lumibox", "meta", "books", "hermes", "openclaw", "codex")
	in["description"], in["instructions"] = strings.Repeat("书", 180), strings.Repeat("📚", 8000)
	if got := skillCall(h, "POST", "", in, 200, ""); len(got) != 1 || got[0].Instructions != in["instructions"] {
		t.Fatal("应按字符数验证，不按 UTF-8 字节数截断")
	}
	skillCall(h, "POST", "", skillBody("My Books"), 200, "")
	skillCall(h, "POST", "", skillBody(" my books "), 409, "custom_skill_name")
	in = skillBody("分段")
	in["instructions"] = "甲\u2028乙\u2029丙"
	skillCall(h, "POST", "", in, 200, "")
}

func TestCustomSkillLimit(t *testing.T) {
	h := newHarness(t)
	var all []customSkill
	for i := 1; i <= 32; i++ {
		all = skillCall(h, "POST", "", skillBody(fmt.Sprintf("技能%d", i)), 200, "")
	}
	skillCall(h, "POST", "", skillBody("超出数量"), 409, "custom_skill_limit")
	in := skillBody("仍然可编辑")
	in["revision"] = all[0].Revision
	skillCall(h, "PUT", all[0].ID, in, 200, "")
	in["name"] = all[1].Name
	in["revision"] = skillCall(h, "GET", "", nil, 200, "")[0].Revision
	skillCall(h, "PUT", all[0].ID, in, 409, "custom_skill_name")
}

func TestCustomSkillsHiddenHosts(t *testing.T) {
	h := newHarness(t)
	show := func(on bool) {
		t.Helper()
		if err := h.st.Update(func(s *store.State) { s.Hosts = on }); err != nil {
			t.Fatal(err)
		}
	}
	show(true)
	hidden := skillCall(h, "POST", "", skillBody("主机清单", "hostower"), 200, "")[0]
	show(false)
	if got := skillCall(h, "POST", "", skillBody("读书清单"), 200, ""); len(got) != 1 || got[0].Name != "读书清单" {
		t.Fatal("保存其他技能时不应返回主机技能")
	}
	deny := func() {
		t.Helper()
		if got := skillCall(h, "GET", "", nil, 200, ""); len(got) != 1 || got[0].Name != "读书清单" {
			t.Fatal("隐藏主机时不能列出主机技能")
		}
		skillCall(h, "POST", "", skillBody("主机状态", "hostower"), 400, "custom_skill_requires")
		in := skillBody("换名")
		in["revision"] = hidden.Revision
		skillCall(h, "PUT", hidden.ID, in, 409, "custom_skill_changed")
		skillCall(h, "DELETE", hidden.ID, map[string]string{"revision": hidden.Revision}, 409, "custom_skill_changed")
	}
	deny()
	show(true)
	if got := skillCall(h, "GET", "", nil, 200, ""); len(got) != 2 || !reflect.DeepEqual(got[0], hidden) {
		t.Fatal("隐藏期间不应损坏已有的主机技能")
	}
	host := store.Hostower{URL: "https://panel.example.com", MetricsToken: store.NewID(), ChatToken: store.NewID()}
	if err := h.st.SetHostower(host); err != nil {
		t.Fatal(err)
	}
	h.st.DisableHosts()
	if st := h.st.Get(); st.Hosts || st.Hostower != (store.Hostower{}) {
		t.Fatal("部署禁用主机后，Get 必须隐藏主机开关和连接")
	}
	deny()
	w := h.do("GET", skillsPath, "")
	for _, s := range []string{host.URL, host.ChatToken, host.MetricsToken, "hostower", hidden.ID, hidden.Revision, hidden.Name} {
		if strings.Contains(w.Body.String(), s) {
			t.Fatal("部署禁用主机后，技能列表泄露了主机或相关技能信息")
		}
	}
}

func TestCustomSkillAuth(t *testing.T) {
	h := newHarness(t)
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		id := ""
		if method != "POST" {
			id = store.NewID()
		}
		skillCall(h, method, id, nil, 403, "need_verify")
	}
	skillCall(h, "GET", "", nil, 200, "")
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+skillsPath, nil)
	req.Header.Set("Origin", "https://example.com")
	req.AddCookie(h.cookie)
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, req)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "bad_origin") {
		t.Fatal("跨站写入必须由统一入口拒绝")
	}
	h.cookie = nil
	if h.do("GET", skillsPath, "").Code != 401 {
		t.Fatal("未登录不能读取自定义技能")
	}
}

func TestCustomSkillUnknownVersion(t *testing.T) {
	h := newHarness(t)
	const newer = `{"version":2,"skills":[]}`
	if err := h.st.Update(func(s *store.State) { s.CustomSkills = newer }); err != nil {
		t.Fatal(err)
	}
	skillCall(h, "GET", "", nil, 500, "custom_skill_unavailable")
	skillCall(h, "POST", "", skillBody("读书清单"), 500, "custom_skill_unavailable")
	if h.st.Get().CustomSkills != newer {
		t.Fatal("不能覆盖无法读取的新版技能")
	}
}
