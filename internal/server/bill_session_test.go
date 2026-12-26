package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

const (
	billOrigin = "https://aleph.example.com"
	billAlt    = "https://alt.aleph.example.com"
	billPath   = "/api/v1/auth/bill-sessions"
)

func newBillHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	o := h.au.o
	o.PublicURL, _ = ParsePublicURL(billOrigin)
	o.AltURLs, _ = ParseAltURLs(o.PublicURL, billAlt)
	h.au, h.su, h.h = build(o)
	verifyNow(h)
	return h
}

func billRequest(h *harness, method, path, body, key string, cookie *http.Cookie) *httptest.ResponseRecorder {
	return billRequestAt(h, billOrigin, method, path, body, key, cookie)
}

func billRequestAt(h *harness, site, method, path, body, key string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, site+path, strings.NewReader(body))
	req.Header.Set("Origin", site)
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if key != "" {
		req.Header.Set(billHeader, key)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func billSecret() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func billPairBody(key string) string {
	return `{"name":"测试手机","digest":"` + hashToken(key) + `"}`
}

func billPair(t *testing.T, h *harness) (key, id string) {
	t.Helper()
	key = billSecret()
	rec := billRequest(h, "POST", billPath, billPairBody(key), "", h.cookie)
	var out struct {
		ID      string
		Expires int64
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.ID == "" ||
		out.Expires < time.Now().Add(billSessionTTL-time.Minute).Unix() || out.Expires > time.Now().Add(billSessionTTL).Unix() ||
		len(rec.Result().Cookies()) != 0 || strings.Contains(rec.Body.String(), key) || strings.Contains(rec.Body.String(), hashToken(key)) {
		t.Fatalf("记账配对结果不对，状态码 %d", rec.Code)
	}
	return key, out.ID
}

func TestBillPairing(t *testing.T) {
	h := newBillHarness(t)
	body := billPairBody(billSecret())
	for _, method := range []string{"GET", "POST"} {
		if rec := billRequest(h, method, billPath, body, "", nil); rec.Code != 401 {
			t.Fatalf("未登录访问配对 %s %d", method, rec.Code)
		}
	}
	if rec := h.do("GET", billPath, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatal("回环地址不应提供配对")
	}
	if rec := h.do("POST", billPath, body); rec.Code != 403 || !strings.Contains(rec.Body.String(), "bill_https") {
		t.Fatal("允许了 HTTP 配对")
	}
	clear(h.au.stepUp)
	if rec := billRequest(h, "POST", billPath, body, "", h.cookie); rec.Code != 403 || !strings.Contains(rec.Body.String(), "need_verify") {
		t.Fatal("允许了未经再次验证的配对")
	}
	verifyNow(h)
	for _, bad := range []string{
		strings.Replace(body, "测试手机", " ", 1), strings.Replace(body, "测试手机", `换\n行`, 1),
		strings.Replace(body, "测试手机", strings.Repeat("名", 33), 1), strings.Replace(body, `"digest":"`, `"digest":"Q`, 1),
		strings.Replace(body, `"digest"`, `"key"`, 1), body + body, "",
	} {
		if rec := billRequest(h, "POST", billPath, bad, "", h.cookie); rec.Code != 400 {
			t.Fatalf("错误配对请求返回 %d", rec.Code)
		}
	}
	key, id := billPair(t, h)
	rec := billRequest(h, "POST", billPath, billPairBody(key), "", h.cookie)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), id) {
		t.Fatal("重试创建了新会话")
	}
	rec = billRequest(h, "GET", billPath, "", "", h.cookie)
	var list struct {
		Enabled bool
		Items   []billDevice
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil || !list.Enabled ||
		len(list.Items) != 1 || list.Items[0].Name != "测试手机" || list.Items[0].ID != id || list.Items[0].LastUsed != 0 {
		t.Fatal("配对列表不对")
	}
	auth := h.st.Get().Auth
	if len(auth.Sessions) != 2 || auth.Log[0].Method != "bill" || auth.Log[0].Session != id ||
		!strings.HasPrefix(auth.Sessions[1].Hash, "bill:") {
		t.Fatal("配对没有记为独立的受限登录")
	}
	if _, ok := h.st.CheckSession(auth.Sessions[1].Hash, time.Now().Unix()); ok {
		t.Fatal("网页认证接纳了受限会话")
	}
	data, err := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, response := range []string{rec.Body.String(), string(data), h.do("GET", "/api/v1/auth/sessions", "").Body.String()} {
		if strings.Contains(response, key) || strings.Contains(response, hashToken(key)) || strings.Contains(response, billOrigin) {
			t.Fatal("保存或回传了配对凭据、客户端摘要或站点地址")
		}
	}
}

func TestBillSessionIsolation(t *testing.T) {
	h := newBillHarness(t)
	key, _ := billPair(t, h)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/ledger"}, {"POST", "/api/v1/ledger"}, {"DELETE", "/api/v1/ledger/1"},
		{"GET", billPath}, {"POST", billPath}, {"GET", "/api/v1/auth/sessions"}, {"POST", "/api/v1/auth/logout"},
		{"GET", billCapturePath}, {"POST", billCapturePath + "/extra"}, {"POST", billCapturePath + "?key=x"},
		{"POST", "/api/v1/ledger/c%61pture"}, {"POST", "/api/v1/ledger%2Fcapture"},
	} {
		if rec := billRequest(h, tc.method, tc.path, "{}", key, h.cookie); rec.Code != 401 {
			t.Errorf("带受限凭据时不能改用页面会话 %s %s %d", tc.method, tc.path, rec.Code)
		}
	}
	for _, k := range []string{"", h.cookie.Value, key[:63], billSecret(), hashToken(key)} {
		if rec := billRequest(h, "POST", billCapturePath, "{}", k, h.cookie); rec.Code != 401 {
			t.Errorf("记账设备认证接受了错误凭据，状态码 %d", rec.Code)
		}
	}
	if rec := billRequest(h, "GET", "/api/v1/ledger", "", "", &http.Cookie{Name: sessionCookie, Value: key}); rec.Code != 401 {
		t.Fatal("把记账凭据当作网页 Cookie 接受了")
	}
	for _, tc := range []struct {
		site, origin string
		duplicate    bool
		want         int
	}{
		{billOrigin, "", false, 403}, {billOrigin, billAlt, false, 403},
		{billAlt, billAlt, false, 401}, {"https://other.example.com", billOrigin, false, 403},
		{billOrigin, billOrigin, true, 401}, {billOrigin, billOrigin + "/path", false, 401},
	} {
		req := httptest.NewRequest("POST", tc.site+billCapturePath, nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set(billHeader, key)
		if tc.duplicate {
			req.Header.Add(billHeader, key)
		}
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("来源校验错误，状态码 %d，预期 %d", rec.Code, tc.want)
		}
	}
	req := httptest.NewRequest("GET", billAlt+billPath, nil)
	req.AddCookie(h.cookie)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatal("备用地址看到了其他地址配对的设备")
	}
	if rec := billRequest(newBillHarness(t), "POST", billCapturePath, "{}", key, nil); rec.Code != 401 {
		t.Fatal("其他实例接受了本机凭据")
	}
}

func TestBillSessionLifecycle(t *testing.T) {
	h := newBillHarness(t)
	key, id := billPair(t, h)
	reopened, err := store.Open(h.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	opts := h.au.o
	h.st, opts.Store = reopened, reopened
	h.au, h.su, h.h = build(opts)
	// 故意发送空正文，只检查能否进入记账校验，不创建账目。
	probe := func(want int) {
		t.Helper()
		if rec := billRequest(h, "POST", billCapturePath, "", key, nil); rec.Code != want {
			t.Fatalf("记账设备认证状态码 %d，预期 %d", rec.Code, want)
		}
	}
	probe(400)
	if h.st.Get().Auth.Sessions[1].LastUsed == 0 {
		t.Fatal("重启后未更新设备活跃时间")
	}
	revoke := func(want int) {
		t.Helper()
		if rec := billRequest(h, "DELETE", "/api/v1/auth/sessions/"+id, "", "", h.cookie); rec.Code != want {
			t.Fatalf("撤销请求返回 %d，预期 %d", rec.Code, want)
		}
	}
	revoke(403)
	verifyNow(h)
	if err := h.st.Update(func(st *store.State) {
		st.Push.Subs = []store.PushSub{{ID: store.NewID(), Name: "测试手机"}}
	}); err != nil {
		t.Fatal(err)
	}
	revoke(200)
	probe(401)
	if len(h.st.Get().Push.Subs) != 1 {
		t.Fatal("撤销记账权限误删了同名推送订阅")
	}
	key, id = billPair(t, h)
	if err := h.st.Update(func(st *store.State) {
		for i, s := range st.Auth.Sessions {
			if s.ID == id {
				st.Auth.Sessions[i].Expires = time.Now().Unix()
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	probe(401)
	key, _ = billPair(t, h)
	if rec := billRequest(h, "POST", "/api/v1/auth/sessions/revoke-others", "", "", h.cookie); rec.Code != 200 {
		t.Fatal("无法退出其他设备")
	}
	probe(401)
	key, _ = billPair(t, h)
	if err := h.st.ResetLogin(); err != nil {
		t.Fatal(err)
	}
	probe(401)
}

func TestBillSessionQuota(t *testing.T) {
	h := newBillHarness(t)
	key, _ := billPair(t, h)
	for range maxSessions - 1 {
		otherDevice(t, h, uaIPhone, "passkey")
	}
	for range maxBillSessions - 1 {
		billPair(t, h)
	}
	if rec := billRequest(h, "POST", billPath, billPairBody(billSecret()), "", h.cookie); rec.Code != 409 ||
		!strings.Contains(rec.Body.String(), "bill_limit") {
		t.Fatalf("设备达到上限后得到 %d", rec.Code)
	}
	otherDevice(t, h, uaWindows, "password")
	if n := len(h.st.Get().Auth.Sessions); n != maxSessions+maxBillSessions {
		t.Fatalf("受限会话与网页会话挤占了彼此的名额，合计 %d", n)
	}
	if rec := billRequest(h, "POST", billCapturePath, "", key, nil); rec.Code != 400 {
		t.Fatal("网页登录挤出了记账设备")
	}
}

func TestBillSessionQuotaAcrossAddresses(t *testing.T) {
	h := newBillHarness(t)
	var otherID string
	check := func(site string, total, visible int) {
		t.Helper()
		rec := billRequestAt(h, site, "GET", billPath, "", "", h.cookie)
		var out struct {
			Total *int
			Items []billDevice
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Total == nil ||
			*out.Total != total || len(out.Items) != visible {
			t.Fatalf("记账配额应统计 %d 台，仅展示 %d 台", total, visible)
		}
		if site == billOrigin && otherID != "" && (strings.Contains(rec.Body.String(), otherID) || strings.Contains(rec.Body.String(), "备用设备")) {
			t.Fatal("配对列表泄露其他地址的设备信息")
		}
	}
	check(billOrigin, 0, 0)
	for i := range maxBillSessions {
		body := strings.Replace(billPairBody(billSecret()), "测试手机", "备用设备", 1)
		rec := billRequestAt(h, billAlt, "POST", billPath, body, "", h.cookie)
		var device billDevice
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &device) != nil || device.ID == "" {
			t.Fatal("备用地址配对失败")
		}
		otherID = device.ID
		check(billOrigin, i+1, 0)
	}
	check(billAlt, maxBillSessions, maxBillSessions)
	if rec := billRequest(h, "POST", billPath, billPairBody(billSecret()), "", h.cookie); rec.Code != 409 {
		t.Fatal("当前地址未遵守全站配额")
	}
	if rec := billRequest(h, "GET", "/api/v1/auth/sessions", "", "", h.cookie); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), otherID) {
		t.Fatal("账号的登录设备列表里找不到待撤销设备")
	}
	if rec := billRequest(h, "DELETE", "/api/v1/auth/sessions/"+otherID, "", "", h.cookie); rec.Code != 200 {
		t.Fatal("无法从账号页释放其他地址的名额")
	}
	check(billOrigin, maxBillSessions-1, 0)
	_, id := billPair(t, h)
	check(billOrigin, maxBillSessions, 1)
	check(billAlt, maxBillSessions, maxBillSessions-1)
	if err := h.st.Update(func(st *store.State) {
		for i, s := range st.Auth.Sessions {
			if s.ID == id {
				st.Auth.Sessions[i].Expires = time.Now().Unix()
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	check(billOrigin, maxBillSessions-1, 0)
	check(billAlt, maxBillSessions-1, maxBillSessions-1)
}

type billSlowBody struct {
	*strings.Reader
	pause func()
}

func (b *billSlowBody) Read(p []byte) (int, error) {
	if b.pause != nil {
		b.pause()
		b.pause = nil
	}
	return b.Reader.Read(p)
}

// 验证请求头后、读完正文前撤销登录。即使同一凭据被重新配对，先前的请求也必须失效。
func TestBillSessionRevokedWhileReading(t *testing.T) {
	h := newBillHarness(t)
	key, id := billPair(t, h)
	req := httptest.NewRequest("POST", billOrigin+billCapturePath, &billSlowBody{
		Reader: strings.NewReader(`{"text":"支付成功 实付 25.00 元"}`),
		pause: func() {
			if rec := billRequest(h, "DELETE", "/api/v1/auth/sessions/"+id, "", "", h.cookie); rec.Code != 200 {
				t.Fatal("未撤销旧凭据")
			}
			if rec := billRequest(h, "POST", billPath, billPairBody(key), "", h.cookie); rec.Code != 200 || strings.Contains(rec.Body.String(), id) {
				t.Fatal("未建立新的记账会话")
			}
		},
	})
	req.Header.Set("Origin", billOrigin)
	req.Header.Set(billHeader, key)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal("旧请求借用了新会话")
	}
	req = httptest.NewRequest("POST", billOrigin+billPath, &billSlowBody{
		Reader: strings.NewReader(billPairBody(billSecret())),
		pause: func() {
			if rec := h.do("POST", "/api/v1/auth/logout", ""); rec.Code != 200 {
				t.Fatal("无法退出网页登录")
			}
		},
	})
	req.Header.Set("Origin", billOrigin)
	req.AddCookie(h.cookie)
	rec = httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal("退出网页后仍能配对新设备")
	}
}
