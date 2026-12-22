package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

const (
	uaIPhone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
	uaWindows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0"
)

// otherDevice 在另一台设备上登录（直接建会话，不走密码和动态码），返回它的 Cookie。
func otherDevice(t *testing.T, h *harness, ua, method string) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660/api/v1/auth/login", nil)
	req.Header.Set("User-Agent", ua)
	rec := httptest.NewRecorder()
	if err := h.au.startSession(rec, req, method, nil); err != nil {
		t.Fatal(err)
	}
	return rec.Result().Cookies()[0]
}

// as 用指定的 Cookie 发请求。
func (h *harness) as(c *http.Cookie, method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://127.0.0.1:8660"+target, strings.NewReader(""))
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

type sessionList struct {
	Sessions []sessionView `json:"sessions"`
}

func listSessions(t *testing.T, rec *httptest.ResponseRecorder) []sessionView {
	t.Helper()
	var out sessionList
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("会话列表不对：%d %s", rec.Code, rec.Body)
	}
	return out.Sessions
}

func TestSessions(t *testing.T) {
	h := newHarness(t)
	phone := otherDevice(t, h, uaIPhone, "passkey")
	pc := otherDevice(t, h, uaWindows, "password")

	rec := h.do("GET", "/api/v1/auth/sessions", "")
	list := listSessions(t, rec)
	if len(list) != 3 || !list[0].Current || list[1].Current || list[2].Current {
		t.Fatalf("这台设备要排第一：%s", rec.Body)
	}
	if list[0].Method != "password" || list[0].Created == 0 || list[0].LastUsed == 0 {
		t.Errorf("这台设备的信息不对：%+v", list[0])
	}
	var phoneID string
	for _, s := range list {
		if s.Device == "iPhone · Safari" && s.Method == "passkey" {
			phoneID = s.ID
		}
	}
	if phoneID == "" {
		t.Fatalf("没认出 iPhone 上的登录：%s", rec.Body)
	}
	// 列表里只有对外的编号，没有会话令牌和它的哈希。
	for _, c := range []*http.Cookie{h.cookie, phone, pc} {
		if strings.Contains(rec.Body.String(), c.Value) || strings.Contains(rec.Body.String(), hashToken(c.Value)) {
			t.Fatal("会话列表露出了令牌或哈希")
		}
	}

	// 退出别的设备要先当场输过动态码：偷到会话的人踢不掉所有者。
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	if rec := h.as(pc, "DELETE", "/api/v1/auth/sessions/"+list[0].ID); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "need_verify") {
		t.Fatalf("没输动态码时不能退出别的设备：%d %s", rec.Code, rec.Body)
	}
	if rec := h.as(pc, "POST", "/api/v1/auth/sessions/revoke-others"); rec.Code != http.StatusForbidden {
		t.Fatalf("没输动态码时不能退出所有别的设备：%d", rec.Code)
	}
	verifyNow(h)

	// 单个退出：那台设备马上失效，别的不受影响。
	rec = h.do("DELETE", "/api/v1/auth/sessions/"+phoneID, "")
	if got := listSessions(t, rec); len(got) != 2 {
		t.Fatalf("退出一台之后应该剩两个：%s", rec.Body)
	}
	if rec := h.as(phone, "GET", "/api/v1/auth/sessions"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("退出的设备应该进不来了，得到 %d", rec.Code)
	}
	if rec := h.do("DELETE", "/api/v1/auth/sessions/"+phoneID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("已经退出的再退出应该是 404，得到 %d", rec.Code)
	}
	// 这台设备不能用它退出（那是“退出登录”）。
	if rec := h.do("DELETE", "/api/v1/auth/sessions/"+list[0].ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("这台设备不该用单个退出，得到 %d", rec.Code)
	}

	// 退出所有别的设备：只剩这一台。
	rec = h.do("POST", "/api/v1/auth/sessions/revoke-others", "")
	if got := listSessions(t, rec); len(got) != 1 || !got[0].Current {
		t.Fatalf("应该只剩这台：%s", rec.Body)
	}
	if rec := h.as(pc, "GET", "/api/v1/auth/sessions"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("别的设备应该都进不来了，得到 %d", rec.Code)
	}
}

// verifyNow 让这个会话算作刚刚输过动态码。
func verifyNow(h *harness) {
	h.au.mu.Lock()
	h.au.stepUp[hashToken(h.cookie.Value)] = time.Now().Add(stepUpTTL)
	h.au.mu.Unlock()
}

// TestSessionLimit 会话太多时退出最久没用的那个，正在用的不受影响。
func TestSessionLimit(t *testing.T) {
	h := newHarness(t)
	first := otherDevice(t, h, uaIPhone, "passkey")
	for range maxSessions - 2 { // 加上这台和 first，正好满
		otherDevice(t, h, uaWindows, "password")
	}
	// 这台设备最近用过，不会被挤掉。
	h.au.o.Store.Update(func(st *store.State) {
		for i := range st.Auth.Sessions {
			if st.Auth.Sessions[i].Hash == hashToken(h.cookie.Value) {
				st.Auth.Sessions[i].LastUsed = time.Now().Add(time.Hour).Unix()
			}
		}
	})
	otherDevice(t, h, uaWindows, "password")
	if n := len(h.st.Get().Auth.Sessions); n != maxSessions {
		t.Fatalf("会话数应该停在 %d，得到 %d", maxSessions, n)
	}
	if rec := h.do("GET", "/api/v1/auth/sessions", ""); rec.Code != http.StatusOK {
		t.Fatalf("最近用过的会话不该被挤掉：%d", rec.Code)
	}
	if rec := h.as(first, "GET", "/api/v1/auth/sessions"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("最久没用的会话应该被退出，得到 %d", rec.Code)
	}
}

func TestDeviceOf(t *testing.T) {
	for ua, want := range map[string]string{
		uaIPhone:  "iPhone · Safari",
		uaWindows: "Windows · Edge",
		"Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36":                  "Android · Chrome",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15":                  "Mac · Safari",
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                                 "Linux · Firefox",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/140.0 Mobile/15E148 Safari/604.1": "iPhone · Chrome",
		"curl/8.0": "",
		"":         "",
	} {
		if got := deviceOf(ua); got != want {
			t.Errorf("%q：得到 %q，应该是 %q", ua, got, want)
		}
	}
}
