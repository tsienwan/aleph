package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

const grantsPath = "/api/v1/settings/indexer/grants"
const requestsPath = "/api/v1/resources/requests"

func (e *agentEnv) issue(name, mode string, limit int) (string, string) {
	e.t.Helper()
	body := fmt.Sprintf(`{"name":%q,"mode":%q,"dirs":["/视频/剧"],"limit":%d}`, name, mode, limit)
	var out struct {
		Key string
		ID  string `json:"grant_id"`
	}
	r := e.do("POST", grantsPath, body)
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || out.ID == "" || out.Key == "" {
		e.t.Fatalf("授权失败 %d", r.Code)
	}
	return out.ID, out.Key
}

func (e *agentEnv) queue() []requestView {
	e.t.Helper()
	var out struct{ Items []requestView }
	if r := e.do("GET", requestsPath, ""); r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil {
		e.t.Fatal("读取待确认任务失败")
	}
	return out.Items
}

func (e *agentEnv) saveID(id string) string {
	e.t.Helper()
	msg, _ := e.tool("save_resource", map[string]any{"id": id})
	return msg
}

func TestResourceSearchOnly(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(2)
	if err := e.st.SetLumibox(store.Lumibox{}); err != nil {
		t.Fatal(err)
	}
	id, key := e.issue("书房", "search", 10)
	e.key = key
	code, tools := e.post("/agent-resources", key, "", toolsList)
	if code != 200 || !strings.Contains(tools, id) || strings.Count(tools, "inputSchema") != 1 || !strings.Contains(tools, "find_resources") {
		t.Fatalf("不应公布保存和查看任务：%s", tools)
	}
	if len(e.find("片子")) != 2 {
		t.Fatal("只接索引也应该能搜")
	}
	for _, method := range []string{"save_resource", "list_downloads"} {
		_, body := e.post("/agent-resources", key, "", `{"id":1,"method":"tools/call","params":{"name":"`+method+`","arguments":{}}}`)
		if !strings.Contains(body, "-32602") {
			t.Fatalf("服务端必须限制工具 %s", method)
		}
	}
	r := e.do("GET", "/api/v1/settings/indexer", "").Body.String()
	if strings.Contains(r, key) || strings.Contains(r, hashAgentKey(key)) || strings.Contains(r, "revision") {
		t.Fatal("授权摘要不可见")
	}
	if e.do("POST", grantsPath, `{"name":"自动","mode":"auto","limit":1,"dirs":["/视频"]}`).Code == 200 {
		t.Fatal("未接网盘不应允许保存")
	}
	e.au.mu.Lock()
	clear(e.au.stepUp)
	e.au.mu.Unlock()
	if r := e.do("DELETE", grantsPath+"/"+id, ""); r.Code != 403 {
		t.Fatalf("授权变更应再验证：%d", r.Code)
	}
}

func TestResourceGrantsAndRotation(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(4)
	a, ka := e.issue("客厅", "auto", 1)
	b, kb := e.issue("卧室", "auto", 2)
	e.key = ka
	picks := e.find("片子")
	e.key = kb
	if msg := e.saveID(picks[0]); !strings.Contains(msg, "没有这个编号") {
		t.Fatalf("不应使用其他人的编号 %s", msg)
	}
	e.key = ka
	if msg := e.saveID(picks[0]); !strings.Contains(msg, "已经交给") {
		t.Fatal(msg)
	}
	if msg := e.saveID(picks[1]); !strings.Contains(msg, "一小时最多存 1 次") {
		t.Fatal(msg)
	}
	e.key = kb
	if msg := e.saveID(e.find("片子")[2]); !strings.Contains(msg, "已经交给") {
		t.Fatal(msg)
	}
	if list, _ := e.tool("list_downloads", nil); strings.Contains(list, "片子 00") || !strings.Contains(list, "片子 02") {
		t.Fatal(list)
	}
	var out struct{ Key string }
	r := e.do("POST", grantsPath+"/"+a+"/rotate", "")
	if json.Unmarshal(r.Body.Bytes(), &out) != nil || out.Key == "" {
		t.Fatal("未收到新密钥")
	}
	if code, _ := e.post("/agent-resources", ka, "", toolsList); code != 401 {
		t.Fatal("旧密钥应失效")
	}
	e.key = out.Key
	if msg := e.saveID(picks[1]); !strings.Contains(msg, "没有这个编号") {
		t.Fatal(msg)
	}
	if list, _ := e.tool("list_downloads", nil); !strings.Contains(list, "片子 00") || strings.Contains(list, "片子 02") {
		t.Fatal(list)
	}
	e.do("DELETE", grantsPath+"/"+b, "")
	if code, _ := e.post("/agent-resources", kb, "", toolsList); code != 401 {
		t.Fatal("撤销未生效")
	}
	again := e.again()
	if list, _ := again.list(mcpCall{ctx: t.Context(), grant: store.ResourceGrant{ID: a}}); !strings.Contains(list, "片子 00") || strings.Contains(list, "片子 02") {
		t.Fatal(list)
	}
}

func TestResourceApproval(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(3)
	id, key := e.issue("剧集", "confirm", 3)
	e.key = key
	picks := e.find("片子")
	for range 2 {
		e.saveID(picks[0])
	}
	q := e.queue()
	if len(q) != 1 || q[0].Source != "站一" || q[0].Folder != "/视频/剧" || q[0].State != "pending" || e.sent() != 0 {
		t.Fatalf("未点确认前不得投递：%+v", q)
	}
	if !strings.Contains(e.do("GET", "/api/v1/inbox", "").Body.String(), "resource_request") {
		t.Fatal("缺少确认提醒")
	}
	url := requestsPath + "/" + q[0].ID + "/approve"
	if code, _ := e.post(url, key, "", `{}`); code == 200 {
		t.Fatal("仅凭助手密钥不得确认")
	}
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 4 {
		wg.Go(func() {
			if e.do("POST", url, "").Code == 200 {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 || e.sent() != 1 || len(e.queue()) != 0 {
		t.Fatal("同时确认必须只提交一次")
	}
	e.saveID(picks[1])
	reject := requestsPath + "/" + e.queue()[0].ID
	if e.do("POST", reject+"/reject", "").Code != 200 || e.do("POST", reject+"/approve", "").Code == 200 {
		t.Fatal("已拒绝不能再确认")
	}
	e.saveID(picks[2])
	stale := requestsPath + "/" + e.queue()[0].ID
	e.do("PUT", grantsPath+"/"+id, `{"name":"剧集","mode":"search","limit":10}`)
	if e.do("POST", stale+"/approve", "").Code == 200 || len(e.queue()) != 0 || e.sent() != 1 {
		t.Fatal("收紧权限后不能提交旧请求")
	}
}

func TestResourceSimilarAfterSearch(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.saveID(e.find("片子")[0])
	e.items[0]["downloadUrl"] = "BASE/dl/0?signature=" + store.NewID()
	e.saveID(e.find("片子")[0])
	q := e.queue()
	if e.sent() != 1 || len(q) != 1 || !q[0].Similar {
		t.Fatal("重搜同一资源后应等待确认")
	}
	if r := e.do("POST", requestsPath+"/"+q[0].ID+"/approve", ""); r.Code != 200 || e.sent() != 2 {
		t.Fatal("确认另存应可再次提交")
	}
}

func TestResourceReceiptRestoresPlan(t *testing.T) {
	for _, code := range []int{0, 502, 504} {
		t.Run(fmt.Sprint(code), func(t *testing.T) { testResourceReceipt(t, code) })
	}
}

func testResourceReceipt(t *testing.T, code int) {
	e := newAgentEnv(t, "")
	var delivered, looked atomic.Int32
	var requestKey atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/token", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"offline_receipt":1}`) })
	mux.HandleFunc("GET /api/v1/fs/offline/receipt", func(w http.ResponseWriter, r *http.Request) {
		if key := r.Header.Get("Idempotency-Key"); len(key) != 32 || key != requestKey.Load() {
			t.Error("应使用原提交编号")
		}
		if r.URL.Query().Get("dst") != "/视频" {
			t.Error("应核对提交时的目标目录")
		}
		looked.Add(1)
		fmt.Fprint(w, `{"task":57,"created_at":12345}`)
	})
	mux.HandleFunc("POST /api/v1/fs/offline", func(w http.ResponseWriter, r *http.Request) {
		if n, err := io.Copy(io.Discard, r.Body); err != nil || n == 0 {
			t.Errorf("未完整收到下载请求，收到 %d 字节，错误 %v", n, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		delivered.Add(1)
		requestKey.Store(r.Header.Get("Idempotency-Key"))
		if code != 0 {
			w.WriteHeader(code)
			return
		}
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	s := e.again()
	a := s.rs.a
	conn := e.st.Lumibox().Connection
	p := parcel{links: []string{testMagnet}, title: "剧集", agent: true, owner: store.TaskOwner{Grant: "guest"}, deal: deal{dst: "/视频", plan: &store.Plan{Title: "剧集", Dst: "/视频", Kind: "series"}}}
	if _, err := a.hand(t.Context(), lumibox.New(srv.URL, e.st.Lumibox().Token), conn, p); err != errSilent {
		t.Fatalf("掉线应保留为待核对：%v", err)
	}
	s = e.again()
	if rows := s.requestList(); len(rows) != 1 || rows[0].State != "uncertain" {
		t.Fatalf("应保留待核对记录 %+v", rows)
	}
	s.recoverDeliveries(t.Context())
	s.recoverDeliveries(t.Context())
	if delivered.Load() != 1 || looked.Load() != 1 || len(s.requestList()) != 0 || !s.rs.a.news.FromGrant(conn, 57, 12345, "guest") || s.rs.a.news.FromGrant(conn, 57, 12346, "guest") {
		t.Fatal("启动后只按原请求查回执并恢复准确归属")
	}
	if plan := s.rs.a.plansFor(srv.URL)["57"]; plan.Title != "剧集" || plan.Created != 12345 || !plan.Agent {
		t.Fatal("未恢复命名计划")
	}
}

func TestResourceLegacyReopen(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.saveID(e.find("片子")[0])
	e.do("DELETE", "/api/v1/settings/indexer/agent", "")
	e.key = e.open()
	if text, _ := e.tool("list_downloads", nil); !strings.Contains(text, "还没有") {
		t.Fatal("撤销后创建的新授权不继承原历史")
	}
}

func TestResourceSearchBudget(t *testing.T) {
	var b searchLimiter
	now := time.Now()
	for range 60 {
		release := b.beginSearch("a", now)
		if release == nil {
			t.Fatal("过早限流")
		}
		release()
	}
	if b.beginSearch("a", now) != nil || b.beginSearch("b", now) == nil || b.beginSearch("a", now.Add(time.Minute)) == nil {
		t.Fatal("搜索限流须按独立授权、单独时间窗执行")
	}
}

// 任务还在，但该用户现在同一条路径可能指向另一个全局目录。未核对通过之前不能按旧名字写资料。
func TestResourceReceiptChangedRoot(t *testing.T) {
	e := newAgentEnv(t, "")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/fs/offline/receipt" || r.URL.Query().Get("dst") != "/视频/剧/片名" {
			t.Error("不应操作原目录")
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	a := e.again().rs.a
	cfg := e.st.Lumibox()
	p := store.Plan{ReceiptID: store.NewID() + store.NewID(), ReceiptDst: "/视频/剧/片名", Connection: cfg.Connection, URL: cfg.URL, Kind: "series", Title: "片名", Created: 123, Dst: "/视频/剧", Folder: "片名"}
	if err := a.news.SetPlan(3, p); err != nil {
		t.Fatal(err)
	}
	again := a.tidyOne(t.Context(), lumibox.New(srv.URL, cfg.Token), 3, p, p)
	if calls.Load() != 1 || again || !a.news.Plans()["3"].Done {
		t.Fatal("根目录变化后应停止整理")
	}
}

func TestResourcePendingRetry(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(agentShown)
	_, e.key = e.issue("审批", "confirm", 2)
	e.saveID(e.find("片子")[0])
	id := e.queue()[0].ID
	// 连续搜索使同一授权的结果超过上限。
	for range resourceMax/agentShown + 1 {
		e.find("片子")
	}
	retry := func(code string) {
		t.Helper()
		r := e.do("POST", requestsPath+"/"+id+"/approve", "")
		if r.Code == 200 || !strings.Contains(r.Body.String(), code) {
			t.Fatalf("没有返回可重试的原因 %s：%d %s", code, r.Code, r.Body.String())
		}
		if q := e.queue(); len(q) != 1 || q[0].ID != id || q[0].State != "pending" || e.sent() != 0 {
			t.Fatal("缓存被淘汰或临时失败后丢失请求")
		}
	}
	e.badFetch.Store(true)
	retry("agent_fetch")
	e.badFetch.Store(false)
	e.down.Store(true)
	retry("lumibox_error")
	e.down.Store(false)
	if r := e.do("POST", requestsPath+"/"+id+"/approve", ""); r.Code != 200 || e.sent() != 1 || len(e.queue()) != 0 {
		t.Fatalf("恢复后确认应只发一次 %d", r.Code)
	}
}

func TestResourcePendingBusy(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(2)
	_, e.key = e.issue("忙碌", "confirm", 1)
	g := e.st.AgentRes().Active()[1]
	s := e.again()
	cfg := e.st.Lumibox()
	c := mcpCall{ctx: t.Context(), grant: g, still: func() bool { return true }}
	rows, err := s.rs.lookFor(t.Context(), "片子", true, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		s.submit(c, row.ID, g.Dirs[0], nil)
	}
	if len(s.approvals) != 1 {
		t.Fatal("排队数量应受单份授权上限约束")
	}
	p := s.approvals[rows[0].ID]
	approve := func(code string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/", nil)
		r.SetPathValue("id", p.ID)
		w := httptest.NewRecorder()
		s.approve(w, r)
		if !strings.Contains(w.Body.String(), code) || s.approvals[rows[0].ID].State != "pending" {
			t.Fatalf("应保留待重试请求 %s：%s", code, w.Body.String())
		}
	}
	s.sent["busy"], s.owners["busy"] = time.Now(), g.ID
	approve("agent_download_limit")
	s.releaseLocked("busy")
	if err := s.rs.a.news.PutRename(store.Rename{ID: "busy", URL: cfg.URL, Connection: cfg.Connection, Dir: "/视频", Old: "剧", New: "剧集"}); err != nil {
		t.Fatal(err)
	}
	approve("rename_busy")
	if err := s.rs.a.news.DropRename("busy"); err != nil {
		t.Fatal(err)
	}
	// 模拟原本支持整理的网盘临时查不到能力，不能降级为原样投递或丢掉原确认。
	p.deal.plan = &store.Plan{Title: "片子", Dst: g.Dirs[0], Folder: "片子"}
	s.approvals[rows[0].ID] = p
	approve("agent_fetch")
	if e.sent() != 0 {
		t.Fatal("保存计划暂时无法核实，不能降级投递")
	}
	p.candidate.exp = time.Now().Add(-time.Minute)
	s.approvals[rows[0].ID] = p
	if len(s.requestList()) != 0 {
		t.Fatal("待确认快照不能延长候选有效期")
	}
}

func TestResourcePendingAcrossGrants(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	for _, mode := range []string{"confirm", "auto"} {
		_, e.key = e.issue(mode, mode, 3)
		e.saveID(e.find("片子")[0])
	}
	if q := e.queue(); len(q) != 2 || !q[0].Similar || !q[1].Similar || e.sent() != 0 {
		t.Fatal("不同助手重复提交同一目录同一资源需要提示核对")
	}
}

func TestResourceReceiptGone(t *testing.T) {
	e := newAgentEnv(t, "")
	var look atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/token" {
			fmt.Fprint(w, `{"offline_receipt":1}`)
			return
		}
		switch look.Add(1) {
		case 1:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":{"code":"not_found"}}`)
		case 2:
			w.WriteHeader(410)
			fmt.Fprint(w, `{"error":{"code":"other"}}`)
		default:
			w.WriteHeader(410)
			fmt.Fprint(w, `{"error":{"code":"receipt_gone"}}`)
		}
	}))
	defer srv.Close()
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	s := e.again()
	k := store.NewID() + store.NewID()
	if err := s.rs.a.news.BeginDelivery(store.Delivery{Key: k, Connection: e.st.Lumibox().Connection, At: time.Now().Add(-6 * time.Minute).Unix(), Owner: store.TaskOwner{Grant: "guest"}}); err != nil {
		t.Fatal(err)
	}
	s.recoverDeliveries(t.Context())
	s.recoverDeliveries(t.Context())
	if look.Load() != 1 || len(s.requestList()) != 1 {
		t.Fatal("404 只降低核对频率，不能清理")
	}
	delete(s.nextReceipt, k)
	s.recoverDeliveries(t.Context())
	if len(s.requestList()) != 1 {
		t.Fatal("无明确回执的 410 不能清理")
	}
	s.recoverDeliveries(t.Context())
	if len(s.requestList()) != 0 || len(s.rs.a.news.Charges()) != 1 {
		t.Fatal("明确清理的任务停止核对，不返还额度")
	}
}

func TestResourceReceiptDuringSwitch(t *testing.T) {
	e := newAgentEnv(t, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := e.st.SetLumibox(store.Lumibox{}); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"tasks":[15],"created_at":1700000000}`)
	}))
	defer srv.Close()
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	a := e.again().rs.a
	cfg := e.st.Lumibox()
	p := parcel{links: []string{testMagnet}, agent: true, owner: store.TaskOwner{Grant: "old"}, deal: deal{dst: "/视频"}}
	_, err := a.hand(t.Context(), lumibox.New(cfg.URL, cfg.Token), cfg.Connection, p)
	if err != errDownloadChanged || len(a.news.Deliveries()) != 0 || len(a.news.Charges()) != 1 || a.news.FromGrant(cfg.Connection, 15, 1700000000, "old") {
		t.Fatalf("收到旧连接回执后不应继续核对或关联到当前网盘：%v", err)
	}
}
