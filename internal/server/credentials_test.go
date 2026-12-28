package server

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

const credentialsPath = "/api/v1/settings/credentials"

func credentialBody(name, kind string) map[string]string {
	in := map[string]string{"name": name, "kind": kind, "origin": "", "user": "", "secret": rand.Text()}
	if kind == "password" {
		in["user"] = rand.Text()
	}
	return in
}

func credentialCall(h *harness, method, id string, in map[string]string, status int, code string) []credentialInfo {
	h.t.Helper()
	path := credentialsPath
	if id != "" {
		path += "/" + id
	}
	b, _ := json.Marshal(in)
	w := h.do(method, path, string(b))
	var out struct {
		Credentials []credentialInfo
		Error       struct{ Code string }
	}
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error.Code != code || status == 200 && out.Credentials == nil {
		h.t.Fatalf("%s 凭据收到 %d %s，期望 %d %s", method, w.Code, out.Error.Code, status, code)
	}
	for _, field := range []string{"user", "secret"} {
		if strings.Contains(w.Body.String(), `"`+field+`":`) || len(in[field]) >= 16 && strings.Contains(w.Body.String(), in[field]) {
			h.t.Fatal("返回了账号或秘密")
		}
	}
	return out.Credentials
}

func TestCustomCredentials(t *testing.T) {
	h := newHarness(t)
	if len(credentialCall(h, "GET", "", nil, 200, "")) != 0 {
		t.Fatal("初次使用时应没有自定义凭据")
	}
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	in := credentialBody("  图鉴  ", "password")
	in["origin"] = " HTTPS://Books.Example.com:443/ "
	x := credentialCall(h, "POST", "", in, 200, "")[0]
	if !credentialID.MatchString(x.ID) || x.Name != "图鉴" || x.Revision == "" || x.Origin != "https://books.example.com" || x.Kind != "password" {
		t.Fatal("编号、版本、名称或地址未正确保存")
	}
	in["origin"] = x.Origin
	in["revision"] = x.Revision
	if list := credentialCall(h, "GET", "", in, 200, ""); len(list) != 1 || list[0] != x {
		t.Fatal("列表与创建结果不同")
	}
	for _, path := range []string{"/api/v1/settings", skillsPath, credentialsPath} {
		w := h.do("GET", path, "")
		if w.Code != 200 || strings.Contains(w.Body.String(), in["user"]) || strings.Contains(w.Body.String(), in["secret"]) {
			t.Fatal("其他接口暴露凭据")
		}
	}
	at := h.st.Get().CustomCredentials
	for _, field := range []string{"kind", "origin"} {
		bad := maps.Clone(in)
		if field == "kind" {
			bad["kind"], bad["user"] = "bearer", ""
		} else {
			bad["origin"] = "https://other.example.com"
		}
		credentialCall(h, "PUT", x.ID, bad, 409, "credential_target")
	}
	for _, field := range []string{"secret", "user", "revision"} {
		bad := maps.Clone(in)
		delete(bad, field)
		if field == "revision" {
			credentialCall(h, "PUT", x.ID, bad, 409, "credential_changed")
		} else {
			credentialCall(h, "PUT", x.ID, bad, 400, "credential_invalid")
		}
	}
	if h.st.Get().CustomCredentials != at {
		t.Fatal("失败后旧凭据被更改")
	}
	in["name"], in["user"], in["secret"] = "新图鉴", rand.Text(), " "+rand.Text()+" "
	y := credentialCall(h, "PUT", x.ID, in, 200, "")[0]
	if y.ID != x.ID || y.Revision == x.Revision || y.Name != "新图鉴" {
		t.Fatal("编辑没有保留编号并刷新版本")
	}
	file, err := loadCredentials[storedCredential](h.st.Get().CustomCredentials)
	if err != nil || file.Credentials[0].Secret != in["secret"] || file.Credentials[0].User != in["user"] {
		t.Fatal("没有按原文更换账号和秘密")
	}
	credentialCall(h, "PUT", x.ID, in, 409, "credential_changed")
	credentialCall(h, "DELETE", x.ID, map[string]string{"revision": x.Revision}, 409, "credential_changed")
	credentialCall(h, "DELETE", x.ID, map[string]string{"revision": y.Revision}, 200, "")
	credentialCall(h, "DELETE", x.ID, map[string]string{"revision": y.Revision}, 409, "credential_changed")
	other := credentialBody("新图鉴", "api_key")
	other["origin"] = server.URL
	if z := credentialCall(h, "POST", "", other, 200, "")[0]; z.ID == x.ID || z.Origin != server.URL || calls.Load() != 0 {
		t.Fatal("删除后重建复用了身份或连接了服务")
	}
}

func TestCustomCredentialValidation(t *testing.T) {
	h := newHarness(t)
	base := credentialBody("日报", "bearer")
	for _, field := range []string{"id", "revision", "Name", "token", "header", "url"} {
		in := maps.Clone(base)
		in[field] = rand.Text()
		credentialCall(h, "POST", "", in, 400, "bad_request")
	}
	for _, bad := range []string{`{"origin":null}`, `{"name":"甲","name":"乙"}`, `{} {}`, `{"user":1}`} {
		if h.do("POST", credentialsPath, bad).Code != 400 {
			t.Fatal("不应接受类型错误、重复字段或额外 JSON")
		}
	}
	if h.do("GET", credentialsPath+"?show=all", "").Code != 400 {
		t.Fatal("不接受额外参数")
	}
	for _, s := range []string{"http://example.com", "https://books.example.com/opds/", "https://example.com/path", "https://a@example.com", "https://example.com?", "https://example.com#", "https://example.com:0", "https://example.com/%2f"} {
		in := maps.Clone(base)
		in["origin"] = s
		credentialCall(h, "POST", "", in, 400, "credential_origin")
	}
	for _, kind := range []string{"bearer", "api_key", "password", "other"} {
		in := credentialBody("图鉴", kind)
		if kind == "password" {
			in["user"] = ""
		} else {
			in["user"] = rand.Text()
		}
		credentialCall(h, "POST", "", in, 400, "credential_invalid")
	}
	for key, limit := range map[string]int{"name": 48, "user": 256, "secret": 4096} {
		for _, s := range []string{" ", "甲\n乙", "甲\u2028乙", "甲\u2029乙", "甲\u202e乙", strings.Repeat("文", limit+1)} {
			in := credentialBody("清单", "password")
			in[key] = s
			credentialCall(h, "POST", "", in, 400, "credential_invalid")
		}
	}
	for _, name := range []string{"hostower", "图书账号", "Hermes", "资源搜索"} {
		credentialCall(h, "POST", "", credentialBody(name, "api_key"), 409, "credential_duplicate")
	}
	in := credentialBody(strings.Repeat("字", 48), "password")
	in["user"], in["secret"] = strings.Repeat("字", 256), strings.Repeat("📚", 4096)
	credentialCall(h, "POST", "", in, 200, "")
	credentialCall(h, "POST", "", credentialBody("Archive", "api_key"), 200, "")
	credentialCall(h, "POST", "", credentialBody(" archive ", "password"), 409, "credential_duplicate")
}

func TestCustomCredentialSkills(t *testing.T) {
	h := newHarness(t)
	in := credentialBody("目录", "bearer")
	x := credentialCall(h, "POST", "", in, 200, "")[0]
	skillCall(h, "POST", "", skillBody("清单", x.ID, x.ID), 400, "custom_skill_requires")
	skillCall(h, "POST", "", skillBody("清单", "cred_"+store.NewID()), 400, "custom_skill_requires")
	skill := skillCall(h, "POST", "", skillBody("清单", "books", x.ID), 200, "")[0]
	if !reflect.DeepEqual(skill.Requires, []string{"books", x.ID}) {
		t.Fatal("依赖编号或顺序丢失")
	}
	if strings.Contains(h.st.Get().CustomSkills, in["secret"]) {
		t.Fatal("技能复制了密钥")
	}
	in["revision"], in["secret"] = x.Revision, rand.Text()
	x = credentialCall(h, "PUT", x.ID, in, 200, "")[0]
	del := map[string]string{"revision": x.Revision}
	credentialCall(h, "DELETE", x.ID, del, 409, "credential_in_use")
	y := skillBody("清单", "books")
	y["revision"] = skill.Revision
	skillCall(h, "PUT", skill.ID, y, 200, "")
	credentialCall(h, "DELETE", x.ID, del, 200, "")
	skillCall(h, "POST", "", skillBody("另一个技能", x.ID), 400, "custom_skill_requires")
	x = credentialCall(h, "POST", "", credentialBody("目录", "api_key"), 200, "")[0]
	if err := h.st.Update(func(s *store.State) { s.Hosts = true }); err != nil {
		t.Fatal(err)
	}
	skillCall(h, "POST", "", skillBody("主机清单", "hostower", x.ID), 200, "")
	h.st.DisableHosts()
	credentialCall(h, "DELETE", x.ID, map[string]string{"revision": x.Revision}, 409, "credential_in_use")
}

func TestCustomCredentialLimit(t *testing.T) {
	h := newHarness(t)
	var list []credentialInfo
	for i := range maxCredentials {
		list = credentialCall(h, "POST", "", credentialBody(fmt.Sprintf("目录%d", i), "api_key"), 200, "")
	}
	credentialCall(h, "POST", "", credentialBody("超限", "api_key"), 409, "credential_limit")
	x := list[0]
	in := credentialBody(list[1].Name, "api_key")
	in["revision"] = x.Revision
	credentialCall(h, "PUT", x.ID, in, 409, "credential_duplicate")
	in["name"] = "更新"
	credentialCall(h, "PUT", x.ID, in, 200, "")
	if err := h.st.Update(func(s *store.State) { s.Hosts = true }); err != nil {
		t.Fatal(err)
	}
	ids := append([]string{}, skillServices[:]...)
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	skillCall(h, "POST", "", skillBody("所有凭据", ids...), 200, "")
}

func TestCustomCredentialAuth(t *testing.T) {
	h := newHarness(t)
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		id := ""
		if method != "POST" {
			id = "cred_" + store.NewID()
		}
		credentialCall(h, method, id, nil, 403, "need_verify")
	}
	credentialCall(h, "GET", "", nil, 200, "")
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+credentialsPath, nil)
	req.Header.Set("Origin", "https://example.com")
	req.AddCookie(h.cookie)
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, req)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "bad_origin") {
		t.Fatal("跨站写入没有拦截")
	}
	h.cookie = nil
	if h.do("GET", credentialsPath, "").Code != 401 {
		t.Fatal("未登录可以读取凭据")
	}
}

func TestCustomCredentialConcurrentReferences(t *testing.T) {
	h := newHarness(t)
	c := credentialSettings{h.st}
	s := customSkillSettings{h.st}
	for range 10 {
		x := credentialCall(h, "POST", "", credentialBody("图鉴", "bearer"), 200, "")[0]
		start := make(chan struct{})
		remove, add := make(chan error, 1), make(chan error, 1)
		go func() {
			<-start
			_, err := c.save("DELETE", storedCredential{credentialInfo: x})
			remove <- err
		}()
		go func() {
			<-start
			add <- s.save("POST", customSkill{Name: "清单", Description: "简介", Instructions: "说明", Requires: []string{x.ID}})
		}()
		close(start)
		d, a := <-remove, <-add
		switch {
		case d == nil && a == errSkillRequires:
		case d == errCredentialInUse && a == nil:
			skill := skillCall(h, "GET", "", nil, 200, "")[0]
			skillCall(h, "DELETE", skill.ID, map[string]string{"revision": skill.Revision}, 200, "")
			credentialCall(h, "DELETE", x.ID, map[string]string{"revision": x.Revision}, 200, "")
		default:
			t.Fatal("并发删除和新增引用必须只有一方成功")
		}
	}
}

func TestCustomCredentialUnknownVersion(t *testing.T) {
	h := newHarness(t)
	const newer = `{"version":2,"credentials":[]}`
	if err := h.st.Update(func(s *store.State) { s.CustomCredentials = newer }); err != nil {
		t.Fatal(err)
	}
	credentialCall(h, "GET", "", nil, 500, "save_failed")
	credentialCall(h, "POST", "", credentialBody("图鉴", "bearer"), 500, "save_failed")
	skillCall(h, "POST", "", skillBody("旧技能", "books"), 200, "")
	skillCall(h, "POST", "", skillBody("新技能", "cred_"+store.NewID()), 500, "custom_skill_unavailable")
	if h.st.Get().CustomCredentials != newer {
		t.Fatal("不认识的版本被覆盖")
	}
}
