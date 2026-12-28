package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/skillsite"
	"github.com/tsienwan/aleph/internal/store"
)

func TestSkillPageRoute(t *testing.T) {
	h := newHarness(t)
	path := skillsPath + "/" + store.NewID() + "/read"
	// 使用未绑定的编号，路由检查即使失效也不能发起真实请求。
	body := `{"revision":"","credential":"","credential_revision":"","path":"/"}`
	if w := h.do("POST", path, body); w.Code != 409 || !strings.Contains(w.Body.String(), "custom_skill_changed") {
		t.Fatal("近期验证过的用户应进入技能校验")
	}
	for _, bad := range []string{
		"{}", strings.Replace(body, `"/"`, "null", 1), body + "{}",
		strings.Replace(body, "{", `{"path":"/",`, 1),
		strings.Replace(body, "{", `{"origin":"https://other.example.com",`, 1),
		strings.Replace(body, "{", `{"cookie":"",`, 1),
	} {
		if w := h.do("POST", path, bad); w.Code != 400 || !strings.Contains(w.Body.String(), "bad_request") {
			t.Fatal("非法字段或重复输入未拒绝")
		}
	}
	if w := h.do("POST", path+"?path=/other", body); w.Code != 400 {
		t.Fatal("不能从查询参数覆盖读取目标")
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+path, strings.NewReader(body))
	req.Header.Set("Origin", "https://example.com")
	req.AddCookie(h.cookie)
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, req)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "bad_origin") {
		t.Fatal("跨站读取未拒绝")
	}
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	if w := h.do("POST", path, body); w.Code != 403 || !strings.Contains(w.Body.String(), "need_verify") {
		t.Fatal("读取需要近期验证")
	}
	h.cookie = nil
	if h.do("POST", path, body).Code != 401 {
		t.Fatal("未登录可以读取页面")
	}
}

func TestSkillPageAccess(t *testing.T) {
	h := newHarness(t)
	if err := h.st.Update(func(s *store.State) { s.Hosts = true }); err != nil {
		t.Fatal(err)
	}
	secret := rand.Text()
	in := credentialBody("读者账号", "cookie")
	in["origin"], in["secret"] = "https://Books.Example.com:443/", "sid="+secret
	first := credentialCall(h, "POST", "", in, 200, "")[0]
	other := maps.Clone(in)
	other["name"], other["secret"] = "另一账号", "sid="+rand.Text()
	second := credentialCall(h, "POST", "", other, 200, "")[1]
	key := credentialCall(h, "POST", "", credentialBody("另一服务", "api_key"), 200, "")[2]
	skill := skillCall(h, "POST", "", skillBody("文章摘录", first.ID, key.ID), 200, "")[0]
	another := skillCall(h, "POST", "", skillBody("其他文章", second.ID), 200, "")[1]
	hidden := skillCall(h, "POST", "", skillBody("主机资料", first.ID, "hostower"), 200, "")[2]
	s := customSkillSettings{h.st}
	call := func(x customSkill, c credentialInfo, status int, code string, during func() error) {
		t.Helper()
		const path = "/article?season=1"
		data, _ := json.Marshal(map[string]string{
			"revision": x.Revision, "credential": c.ID, "credential_revision": c.Revision, "path": path,
		})
		r := httptest.NewRequest("POST", "/", strings.NewReader(string(data)))
		r.SetPathValue("id", x.ID)
		w := httptest.NewRecorder()
		called := false
		text := rand.Text()
		s.previewPage(w, r, func(ctx context.Context, origin, page, cookie string) (string, error) {
			if during == nil || called || origin != "https://books.example.com" || page != path || cookie != "sid="+secret {
				t.Fatal("不应读取或读取目标与绑定不一致")
			}
			called = true
			return text, during()
		})
		var out struct {
			Text  string
			Error struct{ Code string }
		}
		if w.Code != status || called != (during != nil) || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error.Code != code {
			t.Fatalf("读取返回 %d %s，预期 %d %s", w.Code, out.Error.Code, status, code)
		}
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), secret) ||
			status != 200 && strings.Contains(w.Body.String(), text) || status == 200 && out.Text != text {
			t.Fatal("读取内容或保密策略异常")
		}
	}
	success := func() error { return nil }
	call(skill, first, 200, "", success)
	call(skill, second, 409, "custom_skill_changed", nil)
	call(another, first, 409, "custom_skill_changed", nil)
	call(skill, key, 409, "credential_changed", nil)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{skillsite.ErrTarget, 400, "skill_site_target"},
		{skillsite.ErrLogin, 422, "skill_site_login"},
		{skillsite.ErrChallenge, 422, "skill_site_challenge"},
		{skillsite.ErrContent, 422, "skill_site_content"},
		{skillsite.ErrUnavailable, 422, "skill_site_unavailable"},
		{errors.New(secret), 422, "skill_site_unavailable"},
	} {
		call(skill, first, tc.status, tc.code, func() error { return tc.err })
	}

	// 让状态变更恰好发生在请求发出后、正文返回前，避免依赖计时。
	call(hidden, first, 409, "custom_skill_changed", func() error {
		h.st.DisableHosts()
		return nil
	})
	call(hidden, first, 409, "custom_skill_changed", nil)
	next := rand.Text()
	var rotated credentialInfo
	call(skill, first, 409, "credential_changed", func() error {
		in["revision"], in["secret"] = first.Revision, "sid="+next
		rotated = credentialCall(h, "PUT", first.ID, in, 200, "")[0]
		return nil
	})
	secret = next
	call(skill, first, 409, "credential_changed", nil)
	call(skill, rotated, 200, "", success)
	call(skill, rotated, 409, "custom_skill_changed", func() error {
		update := skillBody(skill.Name)
		update["revision"] = skill.Revision
		skillCall(h, "PUT", skill.ID, update, 200, "")
		return nil
	})
	call(skill, rotated, 409, "custom_skill_changed", nil)
}
