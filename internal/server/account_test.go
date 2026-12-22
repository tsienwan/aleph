package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/auth"
	"github.com/tsienwan/aleph/internal/store"
)

// signIn 不带会话地登录一次。
func signIn(h *harness, password, code, from string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"password": password, "code": code})
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660/api/v1/auth/login", strings.NewReader(string(b)))
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	req.Header.Set("User-Agent", uaIPhone)
	req.Header.Set("X-Forwarded-For", "203.0.113.9, "+from)
	req.RemoteAddr = "172.18.0.1:5000"
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

// verifyOld 让当场验证都算过期了。
func verifyOld(h *harness) {
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
}

func TestRecoveryCodes(t *testing.T) {
	h := newHarness(t)
	verifyOld(h)
	if rec := h.do("POST", "/api/v1/auth/recovery", "{}"); rec.Code != http.StatusForbidden {
		t.Fatalf("生成恢复码要先当场验证，得到 %d", rec.Code)
	}
	verifyNow(h)
	var out struct{ Codes []string }
	rec := h.do("POST", "/api/v1/auth/recovery", "{}")
	json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Codes) != recoveryN || len(out.Codes[0]) != 19 {
		t.Fatalf("恢复码不对：%s", rec.Body)
	}
	for _, x := range h.st.Get().Auth.Recovery {
		if strings.Contains(strings.Join(out.Codes, ""), x) || len(x) != 64 {
			t.Fatal("只能存恢复码的哈希")
		}
	}
	// 小写、去掉横线也认；用过一次就作废
	code := strings.ToLower(strings.ReplaceAll(out.Codes[0], "-", ""))
	if rec := signIn(h, testPassword, code, "198.51.100.7"); rec.Code != http.StatusOK {
		t.Fatalf("恢复码应该能代替动态码：%d %s", rec.Code, rec.Body)
	}
	if rec := signIn(h, testPassword, code, "198.51.100.7"); rec.Code != http.StatusForbidden {
		t.Fatalf("用过的恢复码应该作废，得到 %d", rec.Code)
	}
	if rec := signIn(h, "wrong-password", out.Codes[1], "198.51.100.7"); rec.Code != http.StatusForbidden {
		t.Fatalf("密码不对时恢复码也不能登录，得到 %d", rec.Code)
	}
	if got := h.do("GET", "/api/v1/auth/me", "").Body.String(); !strings.Contains(got, `"recovery":7`) {
		t.Fatalf("应该还剩 7 个：%s", got)
	}
	// 当场验证也能用恢复码
	verifyOld(h)
	if rec := h.do("POST", "/api/v1/auth/verify", `{"code":"`+out.Codes[2]+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("当场验证也应该认恢复码：%d %s", rec.Code, rec.Body)
	}
	if n := len(h.st.Get().Auth.Recovery); n != 6 {
		t.Fatalf("应该还剩 6 个，得到 %d", n)
	}

	// 登录记录：成功的写明用了恢复码、从哪里来（只信最后一段转发地址）；连着输错的合成一条
	var log struct{ Logins []store.Login }
	json.Unmarshal(h.do("GET", "/api/v1/auth/logins", "").Body.Bytes(), &log)
	if len(log.Logins) != 3 || log.Logins[0].OK || log.Logins[0].N != 2 {
		t.Fatalf("登录记录不对：%+v", log.Logins)
	}
	if l := log.Logins[1]; !l.OK || l.Method != "recovery" || l.From != "198.51.100.7" || l.Device != "iPhone · Safari" {
		t.Fatalf("登录记录不对：%+v", l)
	}
}

func TestLoginNotice(t *testing.T) {
	h := newHarness(t)
	h.st.Update(func(st *store.State) { st.Auth.LogSeen = time.Now().Unix() - 60 })
	phone := otherDevice(t, h, uaIPhone, "password")
	kinds := func(body string) int { return strings.Count(body, `"kind":"login"`) }
	if n := kinds(h.do("GET", "/api/v1/inbox", "").Body.String()); n != 1 {
		t.Fatalf("别的设备登录了应该在铃铛里，得到 %d 条", n)
	}
	// 手机自己看：自己那一条不算，只看得到电脑那次
	if got := h.as(phone, "GET", "/api/v1/inbox").Body.String(); strings.Contains(got, "iPhone") {
		t.Fatalf("自己登录的不用提醒自己：%s", got)
	}
	if rec := h.do("POST", "/api/v1/inbox/read", `{"what":"logins"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("标成看过：%d %s", rec.Code, rec.Body)
	}
	if n := kinds(h.do("GET", "/api/v1/inbox", "").Body.String()); n != 0 {
		t.Fatalf("看过以后不再提醒，得到 %d 条", n)
	}
}

func TestChangePasswordAndAuthenticator(t *testing.T) {
	h := newHarness(t)
	phone := otherDevice(t, h, uaIPhone, "password")
	const next = "another-long-password"
	verifyOld(h)
	set := func(old, pw string) *httptest.ResponseRecorder {
		return h.do("POST", "/api/v1/auth/password", `{"old":"`+old+`","new":"`+pw+`"}`)
	}
	if rec := set(testPassword, next); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "need_verify") {
		t.Fatalf("改密码要先当场验证：%d %s", rec.Code, rec.Body)
	}
	verifyNow(h)
	if rec := set("wrong", next); !strings.Contains(rec.Body.String(), "bad_old_password") {
		t.Fatalf("现在的密码不对应该被拒绝：%s", rec.Body)
	}
	if rec := set(testPassword, "short"); !strings.Contains(rec.Body.String(), "weak_password") {
		t.Fatalf("太短的密码应该被拒绝：%s", rec.Body)
	}
	if rec := set(testPassword, next); rec.Code != http.StatusOK {
		t.Fatalf("改密码失败：%d %s", rec.Code, rec.Body)
	}
	if rec := h.as(phone, "GET", "/api/v1/auth/me"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("改了密码，别的设备应该要重新登录，得到 %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/auth/me", ""); rec.Code != http.StatusOK {
		t.Fatalf("这台设备应该还登录着，得到 %d", rec.Code)
	}

	// 换验证器：新的填对了才换过去
	old := h.st.Get().Auth.TOTPSecret
	verifyNow(h)
	var b struct{ Secret string }
	json.Unmarshal(h.do("POST", "/api/v1/auth/totp/begin", "{}").Body.Bytes(), &b)
	if b.Secret == "" || b.Secret == old {
		t.Fatal("应该给出新的密钥")
	}
	if rec := h.do("POST", "/api/v1/auth/totp/finish", `{"code":"000000"}`); rec.Code != http.StatusForbidden || h.st.Get().Auth.TOTPSecret != old {
		t.Fatalf("填错了不能换：%d", rec.Code)
	}
	other := otherDevice(t, h, uaWindows, "password")
	mine := h.cookie
	h.cookie = other
	good := `{"code":"` + auth.TOTPCode(b.Secret, auth.TOTPStep(time.Now())) + `"}`
	if rec := h.do("POST", "/api/v1/auth/totp/finish", good); rec.Code != http.StatusConflict {
		t.Fatalf("别的会话不能替它换完，得到 %d", rec.Code)
	}
	h.cookie = mine
	if rec := h.do("POST", "/api/v1/auth/totp/finish", good); rec.Code != http.StatusOK || h.st.Get().Auth.TOTPSecret != b.Secret {
		t.Fatalf("换验证器失败：%d %s", rec.Code, rec.Body)
	}
	if rec := signIn(h, next, auth.TOTPCode(b.Secret, auth.TOTPStep(time.Now())+1), "198.51.100.7"); rec.Code != http.StatusOK {
		t.Fatalf("新密码加新验证器应该能登录：%d %s", rec.Code, rec.Body)
	}
}

func TestClientAddr(t *testing.T) {
	for _, c := range [][3]string{
		{"192.0.2.5:99", "198.51.100.1", "192.0.2.5"}, // 直接连上来的，不信它自己写的头
		{"127.0.0.1:99", "198.51.100.1", "198.51.100.1"},
		{"10.0.0.2:99", "203.0.113.1, 198.51.100.1", "198.51.100.1"},
		{"127.0.0.1:99", "", ""},
		{"[::1]:99", "2001:db8::1", "2001:db8::1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c[0]
		if c[1] != "" {
			r.Header.Set("X-Forwarded-For", c[1])
		}
		if got := clientAddr(r); got != c[2] {
			t.Errorf("%s + %s：得到 %q，应该是 %q", c[0], c[1], got, c[2])
		}
	}
}
