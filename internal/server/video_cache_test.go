package server

import (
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

func TestVideoCacheSetting(t *testing.T) {
	const endpoint = "/api/v1/settings/video-cache"
	h := newHarness(t)
	if rec := h.do("PUT", endpoint, `{"override_gib":3}`); rec.Code != 409 {
		t.Fatalf("不能绕过启动参数：%d", rec.Code)
	}
	start := func() {
		au, _, handler := build(Options{Version: "test", Store: h.st, Chats: h.chats, Remux: RemuxOptions{Dir: filepath.Join(h.dir, "remux"), MaxBytes: 5 << 30}})
		h.h, h.au = handler, au
	}
	start()
	check := func(body string, override int) {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		rr := h.do(method, endpoint, body)
		var v struct {
			Enabled  bool
			Default  int `json:"default_gib"`
			Override int `json:"override_gib"`
		}
		if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &v) != nil || !v.Enabled || v.Default != 5 || v.Override != override || h.st.Get().RemuxCacheGiB != override {
			t.Fatalf("缓存设置不符 %d %s", rr.Code, rr.Body)
		}
	}
	check("", 0)
	check(`{"override_gib":8}`, 8)
	for _, body := range []string{`{}`, `{"override_gib":-1}`, `{"override_gib":null}`, `{"override_gib":1.5}`, `{"override_gib":1025}`} {
		if rr := h.do("PUT", endpoint, body); rr.Code != 400 {
			t.Fatalf("未拒绝错误的额度 %s：%d", body, rr.Code)
		}
	}
	st, err := store.Open(h.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	h.st = st
	start()
	check("", 8)
	check(`{"override_gib":2}`, 2)
	check(`{"override_gib":0}`, 0)
}

func TestVideoCacheTrimPreservesActive(t *testing.T) {
	r := testVideoCache(t)
	h := newHarness(t)
	a := &lb{o: Options{Store: h.st}, rx: r}
	change := func(body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		a.videoCache(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("设置失败：%d %s", rec.Code, rec.Body)
		}
	}
	change(`{"override_gib":7}`)
	if r.cacheLimit() != 7<<30 {
		t.Fatal("额度没有立刻生效")
	}
	active := addCachedVideo(t, r, "在看", 80, time.Hour)
	active.viewers = 1
	old := addCachedVideo(t, r, "闲置", 80, 2*time.Hour)
	// 测试实例启动额度是 50 字节，避免创建真实的大文件。
	change(`{"override_gib":0}`)
	if r.cacheLimit() != 50 || !active.trim {
		t.Fatal("没有恢复启动额度或未标记正在观看的影片")
	}
	if _, err := os.Stat(r.path(active)); err != nil {
		t.Fatal("误删正在播放的影片", err)
	}
	if _, err := os.Stat(r.path(old)); !os.IsNotExist(err) {
		t.Fatal("没有及时清理闲置缓存")
	}
}
