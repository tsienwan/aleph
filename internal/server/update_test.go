package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/update"
)

// withUpdater 换上带更新功能的服务，再登录。
func withUpdater(t *testing.T, c update.Config) *harness {
	h := newBare(t)
	c.DataDir = h.dir
	h.au, h.su, h.h = build(Options{Version: c.Version, Store: h.st, Updater: update.New(c)})
	login(h)
	return h
}

func TestUpdateManaged(t *testing.T) {
	rel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v9.0.0","html_url":"https://example.com/r","assets":[]}`))
	}))
	defer rel.Close()
	h := withUpdater(t, update.Config{Version: "v0.1.0", API: rel.URL, ManagedBy: "hostower"})
	rec := h.do("POST", "/api/v1/update/check", "")
	var st updateReply
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("检查更新：%d %s", rec.Code, rec.Body)
	}
	if !st.Managed || st.CanApply || !st.Newer || st.Latest != "v9.0.0" || st.Reason == nil || st.Reason.Code != "update_hostower" {
		t.Fatalf("由 Hostower 管理时应该只能看：%s", rec.Body)
	}
	// 接口也不让升级、不让打开自动升级，不只是页面上不显示
	for _, c := range [][3]string{{"POST", "/api/v1/update/apply", ""}, {"PUT", "/api/v1/update", `{"auto":true}`}} {
		if rec := h.do(c[0], c[1], c[2]); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "update_hostower") {
			t.Errorf("%s %s 应该拒绝：%d %s", c[0], c[1], rec.Code, rec.Body)
		}
	}
	if h.st.Get().Update.Auto {
		t.Error("被拒绝的设置不该存下来")
	}
	if rec := h.do("PUT", "/api/v1/update", `{"auto":false}`); rec.Code != http.StatusOK {
		t.Errorf("关掉总是可以：%d", rec.Code)
	}
	h.cookie = nil
	if rec := h.do("GET", "/api/v1/update", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("没登录不该看到更新：%d", rec.Code)
	}
}

// 连不上发布页时给出代码，页面按它翻译；原因不带到页面上。
func TestUpdateUnreachable(t *testing.T) {
	rel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) }))
	defer rel.Close()
	h := withUpdater(t, update.Config{Version: "v0.1.0", API: rel.URL})
	rec := h.do("POST", "/api/v1/update/check", "")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "update_unreachable") || strings.Contains(rec.Body.String(), "500") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestQuiet(t *testing.T) {
	a := &activity{}
	in, out := make(chan struct{}), make(chan struct{})
	h := a.watch(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(in); <-out }))
	if a.quiet() {
		t.Error("刚启动不算没人用")
	}
	a.last.Store(time.Now().Add(-time.Hour).Unix())
	if !a.quiet() {
		t.Error("一小时没有请求应该算没人用")
	}
	done := make(chan struct{})
	go func() { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)); close(done) }()
	<-in
	if a.quiet() {
		t.Error("有请求没处理完（比如正在放视频）不算没人用")
	}
	close(out)
	<-done
	if a.quiet() {
		t.Error("刚用完不算没人用")
	}
}
