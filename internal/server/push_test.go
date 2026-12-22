package server

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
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
