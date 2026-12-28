package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 像收到工具调用那样带上已核对的来源。只测试审批和下载，不依赖模型生成的文字。
func cardSave(t *testing.T, s *agentRes, key string, origin store.CardOrigin, dst string) string {
	t.Helper()
	g, ok := s.authenticate(hashAgentKey(key))
	if !ok {
		t.Fatal("授权不可用")
	}
	items, err := s.rs.lookFor(t.Context(), "示例", true, g)
	if err != nil || len(items) == 0 {
		t.Fatal("找不到测试资源", err)
	}
	c := mcpCall{ctx: t.Context(), grant: g, origin: origin, still: func() bool {
		current, active := s.authenticate(g.Hash)
		return active && current.Revision == g.Revision
	}}
	msg, ok, err := s.submit(c, items[0].ID, dst, nil)
	if err != nil || !ok {
		t.Fatal(msg, err)
	}
	return items[0].ID
}

func cardWorld(t *testing.T, s *agentRes) *http.ServeMux {
	t.Helper()
	h := http.NewServeMux()
	h.HandleFunc("POST /{id}/folder", s.requestFolder)
	h.HandleFunc("POST /{id}/approve", s.approve)
	h.HandleFunc("POST /{id}/reject", s.reject)
	return h
}

func cardDo(h *http.ServeMux, id, action, dst string) int {
	raw, _ := json.Marshal(map[string]string{"dst": dst})
	req := httptest.NewRequest("POST", "/"+id+"/"+action, strings.NewReader(string(raw)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code
}

func oneCard(t *testing.T, s *agentRes, origin store.CardOrigin, want string) downloadCard {
	t.Helper()
	rows := s.downloadCards(t.Context(), origin.Scope)
	if len(rows) != 1 || rows[0].Card == "" || rows[0].Turn != origin.Turn || rows[0].State != want {
		t.Fatalf("应为 %s，实际 %+v", want, rows)
	}
	return rows[0]
}

func TestDownloadCardLifecycle(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	g := e.folderGrant()
	s := e.again()
	h := cardWorld(t, s)
	o := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	id := cardSave(t, s, e.key, o, "")
	p := oneCard(t, s, o, "pending")
	if p.Card == id || p.Card == p.ID || p.GrantID != g || p.Dst != folderA || p.Recommended != p.Dst || !slices.Equal(p.Dirs, []string{folderA, folderB}) ||
		len(s.downloadCards(t.Context(), ""))+len(s.downloadCards(t.Context(), store.NewID())) != 0 {
		t.Fatalf("卡片编号、目录或来源不正确：%+v", p)
	}
	if cardDo(h, p.ID, "folder", folderB) != 200 {
		t.Fatal("选择目录失败")
	}
	q := oneCard(t, s, o, "pending")
	if q.ID == p.ID || q.Card != p.Card || q.Dst != folderB || s.requestList()[0].ID != q.ID || e.sent() != 0 {
		t.Fatal("改选目录时应只更换审批编号，同步两个入口")
	}
	if cardDo(h, p.ID, "approve", "") != 409 || cardDo(h, p.Card, "approve", "") != 409 {
		t.Fatal("不得用旧审批或卡片编号批准")
	}
	// 慢投递时从两个页面同时确认。等待索引时不能占用会话查询的锁。
	in, resume := make(chan struct{}), make(chan struct{})
	e.onFetch = func() { close(in); <-resume }
	done := make(chan int, 1)
	go func() { done <- cardDo(h, q.ID, "approve", "") }()
	select {
	case <-in:
	case <-time.After(5 * time.Second):
		close(resume)
		t.Fatal("未收到投递")
	}
	rows := s.downloadCards(t.Context(), o.Scope)
	duplicate := cardDo(h, q.ID, "approve", "")
	close(resume)
	if <-done != 200 || duplicate != 409 || len(rows) != 1 || rows[0].State != "submitting" || len(rows[0].Dirs) != 0 || e.sent() != 1 {
		t.Fatal("提交中状态错误或重复提交")
	}
	e.mu.Lock()
	e.tasks[0]["speed"] = 123456
	e.mu.Unlock()
	row := oneCard(t, s, o, "running")
	if row.Card != p.Card || row.Folder != folderB || row.ID != "" || len(row.Dirs) != 0 || row.DoneBytes != 50 || row.TotalBytes != 200 || row.Speed != 123456 || len(s.requestList()) != 0 {
		t.Fatal("投递后未关联到正确任务", row)
	}
	// 重新打开会话时通过持久化记录恢复。失败文字不应含有网盘令牌、索引密钥或远程链接。
	s = e.again()
	e.mu.Lock()
	e.tasks[0]["state"] = "paused"
	e.mu.Unlock()
	if paused := oneCard(t, s, o, "paused"); paused.Speed != 0 || paused.DoneBytes != 50 || paused.TotalBytes != 200 {
		t.Fatal("已暂停的卡片应保留进度并隐藏速度")
	}
	e.mu.Lock()
	e.tasks[0]["state"], e.tasks[0]["error"] = "failed", "失败 "+testIndexerKey+" https://example.com/private"
	e.mu.Unlock()
	row = oneCard(t, s, o, "failed")
	body, _ := json.Marshal(row)
	for _, needle := range []string{testIndexerKey, "https://", "private", o.Scope, e.key} {
		if strings.Contains(string(body), needle) {
			t.Fatal("卡片泄露了连接细节")
		}
	}
	if row.Speed != 0 || !strings.Contains(row.Error, "失败") || row.Card != p.Card {
		t.Fatal("失败信息错误")
	}
	e.mu.Lock()
	e.tasks[0]["state"] = "succeeded"
	e.mu.Unlock()
	oneCard(t, s, o, "succeeded")
	e.mu.Lock()
	e.tasks[0]["created_at"] = time.Now().Add(time.Hour).Unix()
	e.mu.Unlock()
	if row = oneCard(t, s, o, "unavailable"); row.DoneBytes != 0 || row.Error != "" {
		t.Fatal("不能使用回收编号的进度")
	}
	e.mu.Lock()
	previous := e.tasks
	e.tasks = nil
	e.mu.Unlock()
	if len(s.downloadCards(t.Context(), o.Scope)) != 0 {
		t.Fatal("已清除的下载不再显示进度卡")
	}
	e.mu.Lock()
	e.tasks = previous
	e.mu.Unlock()
	if rec := e.do("POST", grantsPath+"/"+g+"/rotate", ""); rec.Code != 200 {
		t.Fatalf("换钥失败：%d", rec.Code)
	}
	if len(s.downloadCards(t.Context(), o.Scope)) != 0 {
		t.Fatal("换钥后不能显示以前的卡片")
	}
}

func TestDownloadCardDuplicateExpires(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	s := e.again()
	a := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	b := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	id := cardSave(t, s, e.key, a, folderA)
	cardSave(t, s, e.key, b, folderA)
	before := oneCard(t, s, b, "pending")
	if !before.Similar {
		t.Fatal("不同会话申请同一资源和目录应提醒重复")
	}
	s.rs.mu.Lock()
	p := s.approvals[id]
	p.candidate.exp = time.Now().Add(-time.Second)
	s.approvals[id] = p
	s.rs.mu.Unlock()
	oneCard(t, s, a, "expired")
	after := oneCard(t, s, b, "pending")
	if after.Similar || after.ID == before.ID || after.Card != before.Card || s.requestList()[0].ID != after.ID {
		t.Fatal("相似请求过期时，卡片和下载页应同步取消重复提示并更换审批编号")
	}
	if cardDo(cardWorld(t, s), before.ID, "approve", "") != 409 || e.sent() != 0 {
		t.Fatal("旧提示不能再批准")
	}
}

func TestDownloadCardIsolation(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	s := e.again()
	a, b := store.CardOrigin{Scope: store.NewID(), Turn: "同一轮"}, store.CardOrigin{Scope: store.NewID(), Turn: "同一轮"}
	id := cardSave(t, s, e.key, a, "")
	cardSave(t, s, e.key, b, "")
	_, old := e.issue("书房二", "confirm", 1)
	cardSave(t, s, old, store.CardOrigin{Scope: b.Scope}, folderA)
	p := oneCard(t, s, a, "pending")
	q := oneCard(t, s, b, "pending")
	if p.Card == q.Card || p.ID == q.ID || len(s.requestList()) != 3 {
		t.Fatalf("不能按资源名、助手名或相同轮次合并请求：%+v", s.requestList())
	}
	if cardDo(cardWorld(t, s), q.ID, "reject", "") != 200 {
		t.Fatal("拒绝失败")
	}
	if r := oneCard(t, s, b, "rejected"); r.Card != q.Card || r.ID != "" || len(r.Dirs) != 0 {
		t.Fatal("拒绝后不应保留按钮权限")
	}
	s.rs.mu.Lock()
	row := s.approvals[id]
	row.candidate.exp = time.Now().Add(-time.Second)
	s.approvals[id] = row
	s.rs.mu.Unlock()
	if r := oneCard(t, s, a, "expired"); r.Card != p.Card || r.ID != "" || len(r.Dirs) != 0 || len(s.requestList()) != 1 {
		t.Fatal("过期处理不完整")
	}
}

func TestDownloadCardAutomaticSave(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	_, key := e.issue("书房", "auto", 3)
	s := e.again()
	o := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	cardSave(t, s, key, o, folderA)
	row := oneCard(t, s, o, "running")
	if row.ID != "" || row.Folder != folderA || e.sent() != 1 || len(s.requestList()) != 0 {
		t.Fatalf("自动保存不得伪造审批或重复提交：%+v", row)
	}
	// 同一个自动授权的相似任务仍须复核，卡片与原有下载互不干扰。
	o2 := store.CardOrigin{Scope: store.NewID(), Turn: o.Turn}
	cardSave(t, s, key, o2, folderA)
	review := oneCard(t, s, o2, "pending")
	if !review.Similar || review.ID == "" || review.Card == row.Card || e.sent() != 1 {
		t.Fatalf("相似任务必须保留单独的会话和审批：%+v", review)
	}
	e.mu.Lock()
	e.tasks[0]["state"] = "canceled"
	e.mu.Unlock()
	if q := oneCard(t, e.again(), o, "canceled"); q.Card != row.Card || q.at != row.at {
		t.Fatal("重启后卡片编号或时间变化")
	}
}

func TestDownloadCardUncertain(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	_, key := e.issue("书房", "confirm", 3)
	s := e.again()
	o := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	cardSave(t, s, key, o, folderA)
	p := oneCard(t, s, o, "pending")
	h := cardWorld(t, s)
	e.down.Store(true)
	if cardDo(h, p.ID, "approve", "") == 200 {
		t.Fatal("明确拒收不能报成功")
	}
	if q := oneCard(t, s, o, "pending"); q.ID != p.ID || q.Card != p.Card {
		t.Fatal("允许重试时应保留原始审批")
	}
	e.down.Store(false)
	e.mute.Store(true)
	if status := cardDo(h, p.ID, "approve", ""); status != 409 || e.sent() != 1 {
		t.Fatalf("无回执应要求核对，实际状态 %d，收到 %d 次投递", status, e.sent())
	}
	s = e.again()
	row := oneCard(t, s, o, "uncertain")
	if row.Card != p.Card || row.ID != s.requestList()[0].ID || row.ID == p.ID || cardDo(h, p.ID, "approve", "") != 409 {
		t.Fatal("待核对不能二次提交")
	}
	for k := range s.rs.a.news.Deliveries() {
		e.mu.Lock()
		created := e.tasks[0]["created_at"].(int64)
		e.mu.Unlock()
		if err := s.rs.a.news.FinishDelivery(k, 100, created, true); err != nil {
			t.Fatal(err)
		}
	}
	if x := oneCard(t, s, o, "running"); x.Card != p.Card || e.sent() != 1 {
		t.Fatal("回执处理丢失原卡片或重复下载")
	}
}

func TestDownloadCardChangeDuringProgress(t *testing.T) {
	e := newAgentEnv(t, "")
	var reads atomic.Int32
	begin, finish := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			close(begin)
		}
		<-finish
		w.Write([]byte(`[{"id":7,"kind":"offline","created_at":10,"state":"running"}]`))
	}))
	defer srv.Close()
	defer close(finish)
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	_, key := e.issue("测试", "auto", 2)
	s := e.again()
	g, ok := s.authenticate(hashAgentKey(key))
	if !ok {
		t.Fatal("授权失败")
	}
	conn := e.st.Lumibox().Connection
	n := s.rs.a.news
	o := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	c := &store.DownloadCard{ID: store.NewID(), CardOrigin: o, Revision: g.Revision}
	d := store.Delivery{Key: store.NewID(), At: time.Now().Unix(), Connection: conn, Owner: store.TaskOwner{Grant: g.ID, Card: c}}
	if n.BeginDelivery(d) != nil || n.FinishDelivery(d.Key, 7, 10, true) != nil {
		t.Fatal("写入投递失败")
	}
	if len(s.downloadCards(t.Context(), store.NewID())) != 0 || reads.Load() != 0 {
		t.Fatal("无关会话不能读取任务")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	results := make(chan []downloadCard, 1)
	go func() { results <- s.downloadCards(ctx, o.Scope) }()
	select {
	case <-begin:
	case <-time.After(5 * time.Second):
		t.Fatal("未开始查询")
	}
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	cancel()
	if rows := <-results; len(rows) != 0 || reads.Load() != 1 {
		t.Fatal("连接切换后不应显示原会话卡片")
	}
}
