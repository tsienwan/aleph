package server

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

type fakePushService struct {
	mu     sync.Mutex
	hits   []string // 收到的推送地址
	status int
}

func (f *fakePushService) RoundTrip(r *http.Request) (*http.Response, error) {
	io.Copy(io.Discard, r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits = append(f.hits, r.URL.String())
	return &http.Response{StatusCode: f.status, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func browserKeys(t *testing.T) (string, string) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth)
}

func TestPush(t *testing.T) {
	fake := &fakePushService{status: http.StatusCreated}
	old := pushClient
	pushClient = &http.Client{Transport: fake}
	defer func() { pushClient = old }()
	h := newHarness(t)

	// 第一次读设置时生成 VAPID 密钥，只给公钥
	var conf struct {
		Key    string
		Events []string
		Subs   []pushSubView
	}
	json.Unmarshal(h.do("GET", "/api/v1/push", "").Body.Bytes(), &conf)
	if len(conf.Key) < 80 || len(conf.Events) != 8 || len(conf.Subs) != 0 {
		t.Fatalf("推送设置不对：%+v", conf)
	}
	if priv := h.st.Get().Push.Key; priv == "" || strings.Contains(h.do("GET", "/api/v1/push", "").Body.String(), priv) {
		t.Fatal("私钥要存下，但不能给出去")
	}

	// 只认几家推送服务
	p256, auth := browserKeys(t)
	sub := func(endpoint string) *http.Response {
		rec := h.do("POST", "/api/v1/push/subscribe", `{"endpoint":"`+endpoint+`","keys":{"p256dh":"`+p256+`","auth":"`+auth+`"},"lang":"zh"}`)
		return rec.Result()
	}
	if r := sub("https://evil.example.com/push"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("不认识的推送服务应该拒绝：%d", r.StatusCode)
	}
	if r := sub("https://fcm.googleapis.com/fcm/send/one"); r.StatusCode != http.StatusOK {
		t.Fatalf("订阅失败：%d", r.StatusCode)
	}
	sub("https://fcm.googleapis.com/fcm/send/one") // 同一个地址再订阅一次只留一份
	json.Unmarshal(h.do("GET", "/api/v1/push", "").Body.Bytes(), &conf)
	if len(conf.Subs) != 1 {
		t.Fatalf("设备列表不对：%+v", conf.Subs)
	}

	// 发一条试试
	var res struct {
		Results []struct {
			OK    bool
			Error string
		}
	}
	json.Unmarshal(h.do("POST", "/api/v1/push/test", `{}`).Body.Bytes(), &res)
	if len(res.Results) != 1 || !res.Results[0].OK || len(fake.hits) != 1 {
		t.Fatalf("试发不对：%+v %v", res, fake.hits)
	}

	// 只推选了的事
	h.do("PUT", "/api/v1/push/events", `{"events":["approval","bogus"]}`)
	if ev := h.st.Get().Push.Events; len(ev) != 1 || ev[0] != "approval" {
		t.Fatalf("事件设置不对：%v", ev)
	}
	p := newPusher(Options{Store: h.st}, nil)
	p.agentDone(store.Chat{ID: "c_1", Title: "整理照片"}, RunView{State: "completed", Text: "好了"}, time.Minute)
	if len(fake.hits) != 1 {
		t.Fatal("没选“回答完了”就不该推")
	}
	h.do("PUT", "/api/v1/push/events", `{"events":["agent_done"]}`)
	p.agentDone(store.Chat{ID: "c_1", Title: "整理照片"}, RunView{State: "completed", Text: "好了"}, 5*time.Second)
	if len(fake.hits) != 1 {
		t.Fatal("很快就答完的不该推")
	}
	p.agentDone(store.Chat{ID: "c_1", Title: "整理照片"}, RunView{State: "completed", Text: "好了"}, time.Minute)
	if len(fake.hits) != 2 {
		t.Fatal("跑得久的回答完了应该推")
	}

	// 铃铛里新出现的事才推：第一次看只记下已有的
	h.do("PUT", "/api/v1/push/events", `{"events":["approval","download"]}`)
	bell := []InboxItem{{ID: "a1", Kind: "approval", Title: "重启 web-1"}}
	h.st.Update(func(st *store.State) {
		st.Hostower.URL, st.Lumibox.URL = "https://hostower.example.com", "https://files.example.com"
	})
	// 启动后第一次看时 Lumibox 还连不上：不能把“什么也没有”当成起点，否则它恢复后旧事会一股脑推出来
	down := []string{"lumibox"}
	p.items = func(context.Context) ([]InboxItem, []string) { return bell, down }
	p.check(context.Background())
	if len(fake.hits) != 2 {
		t.Fatal("开始时已经在铃铛里的事不该推")
	}
	down = nil
	bell = append(bell, InboxItem{ID: "d0", Kind: "download", Title: "早就失败的.mkv"})
	p.check(context.Background())
	if len(fake.hits) != 2 {
		t.Fatal("服务恢复后第一次看到的旧事不该推")
	}
	bell = append(bell, InboxItem{ID: "d1", Kind: "download", Title: "movie.mkv"}, InboxItem{ID: "g1", Kind: "agent", Title: "整理照片"})
	p.check(context.Background())
	if len(fake.hits) != 3 {
		t.Fatalf("新的下载失败应该推一次（Agent 等确认没选，不推）：%d", len(fake.hits))
	}
	p.check(context.Background())
	if len(fake.hits) != 3 {
		t.Fatal("推过的不该再推")
	}

	// 推送服务说订阅没了：删掉
	fake.status = http.StatusGone
	h.do("POST", "/api/v1/push/test", `{}`)
	if n := len(h.st.Get().Push.Subs); n != 0 {
		t.Fatalf("失效的订阅应该删掉，还剩 %d", n)
	}
	if rec := h.do("POST", "/api/v1/push/test", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("没有设备时试发应该是 404：%d", rec.Code)
	}

	// 取消订阅
	fake.status = http.StatusCreated
	sub("https://web.push.apple.com/two")
	h.do("POST", "/api/v1/push/unsubscribe", `{"endpoint":"https://web.push.apple.com/two"}`)
	if n := len(h.st.Get().Push.Subs); n != 0 {
		t.Fatalf("取消订阅之后应该没有设备了，还剩 %d", n)
	}
}

// TestPushFollowsLogin：让一台设备退出，它收的通知也要停。丢了的手机不能退出以后还在锁屏上弹出会话内容。
func TestPushFollowsLogin(t *testing.T) {
	const fcm = "https://fcm.googleapis.com/fcm/send/"
	p256, secret := browserKeys(t)
	post := func(h *harness, c *http.Cookie, ua, path, body string) int {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+path, strings.NewReader(body))
		req.Header.Set("Origin", "http://127.0.0.1:8660")
		req.Header.Set("User-Agent", ua)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		return rec.Code
	}
	left := func(h *harness) string {
		names := []string{}
		for _, s := range h.st.Get().Push.Subs {
			names = append(names, strings.TrimPrefix(s.Endpoint, fcm))
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	// 自己的电脑、一台手机、另一台电脑都在收；还有两条对不上登录的：以前的版本留下的（old-*，没有记是哪个登录）。
	setup := func(t *testing.T) (h *harness, phone, pc *http.Cookie) {
		h = newHarness(t)
		phone, pc = otherDevice(t, h, uaIPhone, "password"), otherDevice(t, h, uaWindows, "password")
		for name, c := range map[string]*http.Cookie{"me": h.cookie, "phone": phone, "pc": pc} {
			ua := uaWindows
			if name == "phone" {
				ua = uaIPhone
			}
			if got := post(h, c, ua, "/api/v1/push/subscribe", `{"endpoint":"`+fcm+name+`","keys":{"p256dh":"`+p256+`","auth":"`+secret+`"},"lang":"zh"}`); got != http.StatusOK {
				t.Fatalf("%s 订阅失败：%d", name, got)
			}
		}
		h.st.Update(func(st *store.State) {
			st.Push.Subs = append(st.Push.Subs,
				store.PushSub{ID: "o1", Endpoint: fcm + "old-phone", P256dh: p256, Auth: secret, Name: "iPhone · Safari"},
				store.PushSub{ID: "o2", Endpoint: fcm + "old-mac", P256dh: p256, Auth: secret, Name: "Mac · Safari"})
		})
		verifyNow(h)
		return h, phone, pc
	}
	check := func(t *testing.T, h *harness, want string) {
		t.Helper()
		if got := left(h); got != want {
			t.Fatalf("还在收通知的是 %q，应该是 %q", got, want)
		}
	}

	t.Run("单个退出", func(t *testing.T) {
		h, phone, _ := setup(t)
		id, _ := h.st.SessionID(hashToken(phone.Value))
		if rec := h.do("DELETE", "/api/v1/auth/sessions/"+id, ""); rec.Code != http.StatusOK {
			t.Fatalf("退出失败：%d %s", rec.Code, rec.Body)
		}
		check(t, h, "me old-mac pc") // 分不清是不是它的 old-phone 一起去掉
		// 真的不再往那台手机上推
		fake := &fakePushService{status: http.StatusCreated}
		p := newPusher(Options{Store: h.st}, nil)
		p.hc = &http.Client{Transport: fake}
		p.agentDone(store.Chat{ID: "c_1", Title: "体检报告怎么看"}, RunView{State: "completed", Text: "好了"}, time.Minute)
		if slices.Sort(fake.hits); strings.Join(fake.hits, " ") != fcm+"me "+fcm+"old-mac "+fcm+"pc" {
			t.Fatalf("推到了不该推的设备：%v", fake.hits)
		}
	})
	t.Run("退出其他所有设备", func(t *testing.T) {
		h, _, _ := setup(t)
		h.do("POST", "/api/v1/auth/sessions/revoke-others", "")
		check(t, h, "me")
	})
	t.Run("改密码", func(t *testing.T) {
		h, _, _ := setup(t)
		if rec := h.do("POST", "/api/v1/auth/password", `{"old":"`+testPassword+`","new":"another-long-password"}`); rec.Code != http.StatusOK {
			t.Fatalf("改密码失败：%d %s", rec.Code, rec.Body)
		}
		check(t, h, "me")
	})
	t.Run("退出登录", func(t *testing.T) {
		h, _, _ := setup(t)
		h.do("POST", "/api/v1/auth/logout", "{}")
		check(t, h, "old-mac old-phone pc phone") // 只管自己这台
	})
	t.Run("到期以后重新登录", func(t *testing.T) {
		h, phone, _ := setup(t)
		h.st.Update(func(st *store.State) {
			st.Auth.Sessions = slices.DeleteFunc(st.Auth.Sessions, func(s store.Session) bool { return s.Hash == hashToken(phone.Value) })
		})
		check(t, h, "me old-mac old-phone pc phone") // 自己到期的，通知照收
		again := otherDevice(t, h, uaIPhone, "password")
		if got := post(h, again, uaIPhone, "/api/v1/push/renew", `{"endpoint":"`+fcm+`phone"}`); got != http.StatusNoContent {
			t.Fatalf("改到新的登录名下：%d", got)
		}
		post(h, again, uaIPhone, "/api/v1/push/renew", `{"endpoint":"`+fcm+`removed"}`)
		h.cookie = again
		verifyNow(h)
		h.do("POST", "/api/v1/auth/sessions/revoke-others", "")
		check(t, h, "phone") // 正在用的这台还在收；没订阅过的不会被加进来
	})
}
