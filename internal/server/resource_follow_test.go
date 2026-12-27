package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func TestResourceFollowAuth(t *testing.T) {
	h := newHarness(t)
	const path = "/api/v1/resource-follows"
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	if r := h.do("POST", path, `{"auto":true}`); r.Code != 403 || !strings.Contains(r.Body.String(), "need_verify") {
		t.Fatal("开启自动保存前必须重新验证")
	}
	if r := h.do("GET", path, ""); r.Code != 200 {
		t.Fatal("登录后无法查看订阅")
	}
	if r := h.do("POST", path, `{"link":"https://example.com/"}`); r.Code != 400 {
		t.Fatal("接受了外部链接")
	}
	h.cookie = nil
	if r := h.do("GET", path, ""); r.Code != 401 {
		t.Fatal("匿名请求未被拒绝", r.Code)
	}
}

// 真正通过登录、设置、确认和下载路由。定时检查与网页分开创建，模拟两次操作间重启。
func TestResourceFollowHTTP(t *testing.T) {
	h := newHarness(t)
	v := newFollowFixture(t, "", watchEpisode)
	cfg := v.ar.st.Get()
	if err := h.st.Update(func(st *store.State) { st.Indexer = cfg.Indexer; st.Lumibox = cfg.Lumibox }); err != nil {
		t.Fatal(err)
	}
	v.a.o.Store = h.st
	service := newFollows(newAgentRes(v.s))
	const path = "/api/v1/resource-follows"
	var opts struct {
		Scope string
		Items []struct {
			ID, Rev string
			Results []resourceView
		}
	}
	if rec := h.do("GET", path, ""); rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &opts) != nil || opts.Scope == "" {
		t.Fatal("无法加载订阅")
	}
	v.in.Scope = opts.Scope
	body, _ := json.Marshal(v.in)
	if rec := h.do("POST", path, string(body)); rec.Code != 200 {
		t.Fatal("无法创建订阅", rec.Code)
	}
	service.run(t.Context(), h.st.Get().ResourceFollows[0].ID)
	if rec := h.do("GET", path, ""); rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &opts) != nil || len(opts.Items) != 1 || len(opts.Items[0].Results) != 1 {
		t.Fatal("新订阅没有候选")
	}
	f := opts.Items[0]
	body, _ = json.Marshal(map[string]string{"result": f.Results[0].ID, "rev": f.Rev})
	var preview struct{ Item resourceView }
	rec := h.do("POST", path+"/"+f.ID+"/pick", string(body))
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &preview) != nil || preview.Item.ID == "" || preview.Item.Recommended != "/影视" || len(v.l.sent()) != 0 {
		t.Fatal("未进入正确的保存预览", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/resources/"+preview.Item.ID+"/download", `{"dst":"/影视"}`); rec.Code != 200 || len(v.l.sent()) != 1 {
		t.Fatal("未交给网盘", rec.Code)
	}
	if rec := h.do("POST", path+"/"+f.ID+"/dismiss", string(body)); rec.Code != 200 || len(h.st.Get().ResourceFollows[0].Results) != 0 {
		t.Fatal("保存后未移除已处理的结果")
	}
}

func TestResourceFollowLateReply(t *testing.T) {
	for _, action := range []string{"pause", "disconnect", "revoke"} {
		h := newFollowFixture(t, "auto", watchEpisode)
		f := h.current()
		ch := make(chan struct{})
		h.block.Store(&ch)
		done := make(chan struct{})
		go func() { defer close(done); h.svc.run(t.Context(), f.ID) }()
		select {
		case <-ch:
		case <-time.After(8 * time.Second):
			t.Fatal("索引未收到请求")
		}
		h.svc.run(t.Context(), f.ID)
		switch action {
		case "pause":
			if _, err := h.action(f, "pause", ""); err != nil {
				t.Error(err)
			}
		case "disconnect":
			h.update(func(st *store.State) { st.Hostower = store.Hostower{} })
			h.update(func(st *store.State) { st.Hostower = h.panel.conf })
		case "revoke":
			h.update(func(st *store.State) { st.AgentRes.Grants = nil })
		}
		close(ch)
		<-done
		if h.calls.Load() != 1 || len(h.l.sent()) != 0 || len(h.current().Results) != 0 || h.svc.live(h.ar.st.Get(), h.current()) && !h.current().Paused {
			t.Fatal("旧结果越权或重复投递", action)
		}
	}
}

func TestResourceFollowNoDoubleAuto(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	in := h.in
	g := h.ar.st.Get().AgentRes.Grants[0]
	g.ID, g.Target.Host, g.Revision = store.NewID(), "web-1", store.NewID()
	h.update(func(st *store.State) { st.AgentRes.PutGrant(g) })
	in.Grant = g.ID
	_, in.Scope = h.svc.scope(h.ar.st.Get(), g.ID)
	if err := h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), "", "", in); err != errFollowInvalid {
		t.Fatalf("同一网盘同一季不能向两台机器重复授权 %v", err)
	}
}

const watchTitle = "星川漫游"
const watchEpisode = watchTitle + " S01E07 1080p"

type followFixture struct {
	*agentSaving
	svc   *followService
	panel *targetPanel
	in    followInput
	calls atomic.Int32
	block atomic.Pointer[chan struct{}]
}

func newFollowFixture(t *testing.T, mode string, titles ...string) *followFixture {
	t.Helper()
	v, _ := newAgentSaving(t, &shelfOfWorks{})
	h := &followFixture{agentSaving: v, svc: newFollows(v.ar)}
	v.mux.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		h.calls.Add(1)
		if ptr := h.block.Load(); ptr != nil {
			select {
			case *ptr <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			select {
			case <-*ptr:
			case <-r.Context().Done():
				return
			}
		}
		var hits []map[string]any
		for i, title := range titles {
			hash := fmt.Sprintf("%040x", i+1)
			hits = append(hits, map[string]any{"title": title, "protocol": "torrent", "magnetUrl": "magnet:?xt=urn:btih:" + hash, "infoHash": hash, "seeders": 5 + i, "size": 100, "indexer": "示例索引"})
		}
		_ = json.NewEncoder(w).Encode(hits)
	})
	rule := store.FollowRule{Title: watchTitle, Kind: "series", Season: 1, From: 7, Quality: 1080, Interval: 6, Folder: "/影视"}
	if mode != "" {
		h.panel = newTargetPanel(t)
		g := store.ResourceGrant{ID: store.NewID(), Name: "测试助手", Hash: hashAgentKey(store.NewID()), Revision: store.NewID(), Mode: mode, Dirs: []string{rule.Folder}, Target: store.ResourceTarget{URL: h.panel.conf.URL, Host: "web-2", Instance: "second", Profile: "trip"}}
		h.update(func(st *store.State) { st.Hosts = true; st.Hostower = h.panel.conf; st.AgentRes.PutGrant(g) })
		rule.Grant, rule.Auto = g.ID, mode == "auto"
	}
	_, scope := h.svc.scope(v.ar.st.Get(), rule.Grant)
	h.in = followInput{FollowRule: rule, Scope: scope}
	if err := h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), "", "", h.in); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *followFixture) update(fn func(*store.State)) {
	h.t.Helper()
	if err := h.ar.st.Update(fn); err != nil {
		h.t.Fatal(err)
	}
}

func (h *followFixture) current() store.ResourceFollow { return h.ar.st.Get().ResourceFollows[0] }
func (h *followFixture) run() store.ResourceFollow {
	h.update(func(st *store.State) { st.ResourceFollows[0].Next = 0 })
	h.svc.run(h.t.Context(), h.current().ID)
	return h.current()
}
func (h *followFixture) action(f store.ResourceFollow, action, id string) (string, error) {
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", f.ID)
	w := httptest.NewRecorder()
	err := h.svc.change(w, r, f.ID, action, followInput{Rev: f.Rev, Result: id, Checked: f.Checked})
	return w.Body.String(), err
}

func TestResourceFollowOwner(t *testing.T) {
	h := newFollowFixture(t, "", watchEpisode, watchTitle+" S01E06 1080p", watchTitle+" S02E07 1080p", watchTitle+" S01E08 720p", "星川漫游记 S01E07 1080p")
	f := h.run()
	if f.Status != "ok" || len(f.Results) != 1 || f.Results[0].Title != watchEpisode || len(h.l.sent()) != 0 || len(h.svc.items(h.ar.st.Get())) != 1 {
		t.Fatalf("订阅状态 %s 结果 %d 搜索 %d", f.Status, len(f.Results), h.calls.Load())
	}
	w := httptest.NewRecorder()
	h.svc.list(w, httptest.NewRequest("GET", "/", nil))
	for _, s := range []string{"magnet:", h.idx.Key, h.ar.st.Lumibox().Token, f.Results[0].Fingerprint} {
		if s != "" && strings.Contains(w.Body.String(), s) {
			t.Error("返回了内部数据")
		}
	}
	if _, err := h.action(f, "read", ""); err != nil {
		t.Fatal(err)
	}
	id := f.Results[0].ID
	h.svc = newFollows(h.ar)
	body, err := h.action(f, "pick", id)
	var data struct{ Item resourceView }
	if err != nil || json.Unmarshal([]byte(body), &data) != nil || h.calls.Load() != 2 {
		t.Fatalf("重启重新核对失败 %v", err)
	}
	if x, ok := h.s.pickUp(data.Item.ID); !ok || x.Title != watchEpisode {
		t.Fatal("没有交给下载预览")
	}
	f = h.run()
	if len(h.svc.items(h.ar.st.Get())) > 0 || len(f.Results) != 1 || f.Results[0].ID != id {
		t.Fatal("相同资源应保持已读")
	}
	if _, err := h.action(f, "pause", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.s.pickUp(data.Item.ID); ok {
		t.Fatal("暂停后候选还有效")
	}
	if _, err := h.action(f, "resume", ""); err != errFollowStale {
		t.Fatal("晚到的恢复请求不能重开订阅")
	}
	if _, err := h.action(h.current(), "resume", ""); err != nil {
		t.Fatal(err)
	}
	f = h.run()
	if _, err := h.action(f, "dismiss", id); err != nil {
		t.Fatal(err)
	}
	if f = h.run(); len(f.Results) > 0 {
		t.Fatal("忽略后又出现")
	}
	if _, err := h.action(f, "delete", ""); err != nil || len(h.ar.st.Get().ResourceFollows) != 0 {
		t.Fatal("取消失败")
	}
}
func TestResourceFollowExisting(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.l.with(func() {
		h.d.dirs["/影视"] = files(watchTitle + "/")
		h.d.dirs["/影视/"+watchTitle] = files(watchTitle + " S01E07.mkv")
	})
	if f := h.run(); f.Status != "empty" || len(h.l.sent()) > 0 {
		t.Fatal("已入库单集不能再次投递", f.Status)
	}
}

func TestResourceFollowRotate(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.l.silent = true
	f := h.run()
	if f.Status != "uncertain" {
		t.Fatal(f.Status)
	}
	h.update(func(st *store.State) { st.AgentRes.Grants[0].Revision = store.NewID() })
	in := h.in
	in.Rev = h.current().Rev
	_, in.Scope = h.svc.scope(h.ar.st.Get(), in.Grant)
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", f.ID)
	if err := h.svc.change(httptest.NewRecorder(), r, f.ID, "", in); err != nil {
		t.Fatal(err)
	}
	if len(h.current().Done) != 1 {
		t.Fatal("换授权丢失投递记录")
	}
	h.run()
	if len(h.l.sent()) != 1 {
		t.Fatal("同一目录换授权后重复投递")
	}
}

func TestResourceFollowRestartApproval(t *testing.T) {
	h := newFollowFixture(t, "confirm", watchEpisode)
	f := h.run()
	id := f.Results[0].ID
	if _, err := h.action(f, "pick", id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.action(f, "pick", id); err != errFollowGone {
		t.Fatal("重复确认")
	}
	if len(h.svc.items(h.ar.st.Get())) != 0 {
		t.Fatal("已送审不能再次提醒")
	}
	h.svc = newFollows(newAgentRes(h.s))
	w := httptest.NewRecorder()
	h.svc.list(w, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(w.Body.String(), id) || strings.Contains(w.Body.String(), `"status":"review"`) {
		t.Fatal("重启后应允许重新选择")
	}
}

func TestResourceFollowManualRecovery(t *testing.T) {
	h := newFollowFixture(t, "auto", watchTitle+" S01E08 1080p", watchEpisode)
	h.update(func(st *store.State) { st.ResourceFollows[0].Done = []int{7} })
	f := h.run()
	if f.Status != "sent" || len(f.Results) != 1 || f.Results[0].Title != watchEpisode || len(h.l.sent()) != 1 || len(f.Done) != 2 {
		t.Fatal("已处理但未找到的集数要留给用户补选，不得妨碍其他集")
	}
}

func TestResourceFollowRetry(t *testing.T) {
	h := newFollowFixture(t, "", watchEpisode)
	f := h.run()
	if len(f.Results) != 1 {
		t.Fatal("缺少测试结果")
	}
	h.update(func(st *store.State) { st.ResourceFollows[0].Checked -= 120 })
	if _, err := h.action(f, "check", ""); err != nil {
		t.Fatal(err)
	}
	h.svc.ar.searches.beginSearch("follows", time.Now())
	h.svc.ar.searches.beginSearch("follows", time.Now())
	h.svc.ar.searches.beginSearch("follows", time.Now())
	f = h.run()
	if f.Status != "limited" || f.Next-f.Checked != 3600 || len(f.Results) != 1 {
		t.Fatal("临时限额应保留候选并稍后再试")
	}
	if _, err := h.action(f, "pick", f.Results[0].ID); err != nil || h.calls.Load() != 1 {
		t.Fatal("有效期内应保留原结果", err)
	}
}

func TestResourceFollowAuto(t *testing.T) {
	for _, silent := range []bool{false, true} {
		h := newFollowFixture(t, "auto", watchEpisode)
		h.l.silent = silent
		f := h.run()
		want := "sent"
		if silent {
			want = "uncertain"
		}
		if len(h.l.sent()) != 1 || f.Status != want || len(f.Done) != 1 {
			t.Fatalf("投递 %d 状态 %s，审批 %d", len(h.l.sent()), f.Status, len(h.ar.approvals))
		}
		h.svc = newFollows(h.ar)
		h.run()
		if len(h.l.sent()) != 1 {
			t.Fatal("重启后重复提交")
		}
	}
}

func TestResourceFollowReview(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode, watchTitle+" S01E07 2160p")
	f := h.run()
	if len(h.l.sent()) != 0 || len(f.Results) != 2 {
		t.Fatalf("多个版本必须人工选择 %s %d", f.Status, len(f.Results))
	}
	if _, err := h.action(f, "pick", f.Results[0].ID); err != nil || len(h.ar.approvals) != 1 || len(h.l.sent()) > 0 {
		t.Fatal("点选仅能生成确认请求", err)
	}
	if _, err := h.action(f, "pause", ""); err != nil {
		t.Fatal(err)
	}
	for _, p := range h.ar.approvals {
		if p.candidate.follow.active(h.ar.st.Get()) {
			t.Error("审批未失效")
		}
	}
}

func TestResourceFollowScope(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.panel.scenario.Store("empty")
	if f := h.run(); f.Status != "unavailable" || h.calls.Load() != 0 {
		t.Fatal("目标不在清单仍然搜索", f.Status)
	}
	h.panel.scenario.Store("")
	for _, change := range []func(*store.State){
		func(st *store.State) { st.AgentRes.Grants[0].Target.Host = "web-1" },
		func(st *store.State) { st.AgentRes.Grants[0].Target.Instance = "first" },
		func(st *store.State) { st.AgentRes.Grants[0].Target.Profile = "" },
		func(st *store.State) { st.AgentRes.Grants[0].Dirs = []string{"/漫画"} },
		func(st *store.State) { st.AgentRes.Grants[0].Mode = "confirm" },
		func(st *store.State) { st.Hostower.ChatToken = store.NewID() },
		func(st *store.State) { st.Hosts = false },
		func(st *store.State) { st.Indexer.Key = store.NewID() },
		func(st *store.State) { st.Lumibox.Connection = store.NewID() },
		func(st *store.State) { st.Lumibox.ReadOnly = true },
	} {
		st := h.ar.st.Get()
		change(&st)
		if h.svc.live(st, h.current()) {
			t.Fatal("范围变化后仍然可用")
		}
	}
	h.update(func(st *store.State) { st.Indexer.Key = store.NewID() })
	h.update(func(st *store.State) { st.Indexer = h.idx })
	if h.svc.live(h.ar.st.Get(), h.current()) {
		t.Fatal("重新连接旧索引不应复活授权")
	}
}
