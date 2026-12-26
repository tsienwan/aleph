package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

const (
	folderA = "/视频/剧"
	folderB = "/视频/电影"
)

func (e *agentEnv) folderGrant() string {
	e.t.Helper()
	id, key := e.issue("书房", "confirm", 2)
	e.key = key
	if r := e.do("PUT", grantsPath+"/"+id, `{"name":"书房","mode":"confirm","dirs":["/视频/剧","/视频/电影"],"limit":2}`); r.Code != 200 {
		e.t.Fatal(r.Code)
	}
	return id
}

func (e *agentEnv) queueIn(id, dst string) requestView {
	e.t.Helper()
	msg, _ := e.tool("save_resource", map[string]any{"id": id, "folder": dst})
	if !strings.Contains(msg, "等待") {
		e.t.Fatal(msg)
	}
	for _, p := range e.queue() {
		if p.Dst == dst {
			return p
		}
	}
	e.t.Fatal("没有待确认的请求")
	return requestView{}
}

func (e *agentEnv) changeFolder(id, dst string, status int) requestView {
	e.t.Helper()
	r := e.do("POST", requestsPath+"/"+id+"/folder", fmt.Sprintf(`{"dst":%q}`, dst))
	if r.Code != status {
		e.t.Fatalf("换目录 %d：%s", r.Code, r.Body)
	}
	if status != 200 {
		return requestView{}
	}
	var p requestView
	if json.Unmarshal(r.Body.Bytes(), &p) != nil || p.ID == "" || p.ID == id || p.Dst != dst || p.State != "pending" {
		e.t.Fatalf("换目录后应返回新预览：%s", r.Body)
	}
	return p
}

func TestResourceWriteAccessBeforeSaving(t *testing.T) {
	for _, mode := range []string{"auto", "confirm"} {
		t.Run(mode, func(t *testing.T) {
			e := newAgentEnv(t, "")
			e.seed(1)
			if mode == "confirm" {
				e.items[0]["title"] = "未标明类型"
				e.folderGrant()
			} else {
				_, e.key = e.issue("书房", mode, 2)
			}
			id := e.find("片子")[0]
			var fetched atomic.Bool
			e.onFetch = func() { fetched.Store(true) }
			if err := e.st.Update(func(st *store.State) { st.Lumibox.ReadOnly = true }); err != nil {
				t.Fatal(err)
			}
			msg := e.saveID(id)
			if fetched.Load() || e.sent() != 0 || len(e.queue()) != 0 || !strings.Contains(msg, "不允许写入") {
				t.Fatalf("只读连接不能取种、投递或保留待确认请求，取种=%t，投递=%d，审批=%d", fetched.Load(), e.sent(), len(e.queue()))
			}
		})
	}
	t.Run("folder", func(t *testing.T) {
		v, _ := newAgentSaving(t, &shelfOfWorks{})
		v.d.noWrite = true
		msg, _ := v.save("系统镜像.zip", "/软件", nil)
		if !strings.Contains(msg, "不允许写入") || len(v.l.sent()) != 0 {
			t.Fatal("目录明确不可写时不能自动保存")
		}
	})
}

func TestResourceFolderWriteAndOffline(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	mux := http.NewServeMux()
	var revoked atomic.Bool
	mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == folderA && !revoked.Load() {
			fmt.Fprint(w, `{"write":true,"perms":["write","offline"],"items":[]}`)
			return
		}
		fmt.Fprint(w, `{"write":true,"perms":["write"],"items":[]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	e.folderGrant()
	var fetched atomic.Bool
	e.onFetch = func() { fetched.Store(true) }
	id := e.find("片子")[0]
	if msg, _ := e.tool("save_resource", map[string]any{"id": id, "folder": folderB}); !strings.Contains(msg, "不允许写入") || len(e.queue()) != 0 {
		t.Fatal("仅允许普通写入时不能发起离线下载")
	}
	p := e.queueIn(id, folderA)
	e.changeFolder(p.ID, folderB, 403)
	if q := e.queue(); len(q) != 1 || q[0].ID != p.ID || q[0].Dst != folderA {
		t.Fatal("改选无权离线下载的目录不应改变审批")
	}
	revoked.Store(true)
	if r := e.do("POST", requestsPath+"/"+p.ID+"/approve", ""); r.Code != 502 || !strings.Contains(r.Body.String(), "lumibox_forbidden") || fetched.Load() {
		t.Fatalf("确认时离线权限已撤销，不能取种，得到 %d", r.Code)
	}
}

func TestResourceFolderScope(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	s := e.again()
	h := cardWorld(t, s)
	o := store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}
	cardSave(t, s, e.key, o, "")
	base := oneCard(t, s, o, "pending")
	if base.Dst != folderA || base.Recommended != folderA || cardDo(h, base.ID, "folder", folderB) != 200 {
		t.Fatal("未限定范围时可以改选其他目录")
	}
	selected := oneCard(t, s, o, "pending")
	limit := func(paths ...string) {
		t.Helper()
		if err := e.st.Update(func(st *store.State) { st.Lumibox.Scopes = paths }); err != nil {
			t.Fatal(err)
		}
	}
	for _, root := range []string{"/", "/视频"} {
		limit(root)
		if row := oneCard(t, s, o, "pending"); row.ID != selected.ID {
			t.Fatal("令牌的上层范围仍覆盖所有已授权的目录，不应更换审批编号")
		}
	}
	limit(folderA+"/子目录", folderB)
	row := oneCard(t, s, o, "pending")
	if row.ID == selected.ID || row.Card != selected.Card || row.Recommended != "" || row.Dst != folderB || !slices.Equal(row.Dirs, []string{folderB}) {
		t.Fatal("范围缩小后只保留有权限的已选目录，并更新审批")
	}
	if q := s.requestList(); len(q) != 1 || q[0].ID != row.ID || cardDo(h, selected.ID, "approve", "") != 409 || cardDo(h, row.ID, "folder", folderA) != 400 {
		t.Fatal("旧页面不能审批，不能选超出范围的上级目录")
	}
	msg, _ := e.tool("find_resources", map[string]any{"query": "片子"})
	if strings.Contains(msg, folderA) || !strings.Contains(msg, folderB) {
		t.Fatal("搜索不能提示超出范围的目录")
	}
	id := resID.FindStringSubmatch(msg)[1]
	if msg, _ := e.tool("save_resource", map[string]any{"id": id, "folder": "/不存在"}); strings.Contains(msg, folderA) {
		t.Fatal("目录选择错误时不能提示超出范围的目录")
	}
	if msg := e.saveID(id); !strings.Contains(msg, "选择保存目录") {
		t.Fatal("失去推荐目录后，不能自动改存其他目录")
	}
	if q := e.queue(); len(q) != 1 || q[0].Dst != "" || q[0].Recommended != "" || !slices.Equal(q[0].Dirs, []string{folderB}) {
		t.Fatal("未选目录的请求仍需用户明确选择")
	}
	limit("/视频/电")
	if cardDo(h, row.ID, "approve", "") != 409 || e.sent() != 0 || len(e.queue()) != 0 {
		t.Fatal("路径前缀相同不代表授权，原请求应失效")
	}
	oneCard(t, s, o, "expired")
}

func TestResourceWriteAccessChanged(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		scope bool
	}{
		{"auto", false}, {"confirm", false}, {"auto", true}, {"confirm", true},
	} {
		t.Run(fmt.Sprintf("%s/scope=%t", tc.mode, tc.scope), func(t *testing.T) {
			e := newAgentEnv(t, "")
			e.seed(1)
			_, e.key = e.issue("书房", tc.mode, 2)
			id := e.find("片子")[0]
			var fetched atomic.Bool
			e.onFetch = func() {
				fetched.Store(true)
				if err := e.st.Update(func(st *store.State) {
					if tc.scope {
						st.Lumibox.Scopes = []string{folderB}
					} else {
						st.Lumibox.ReadOnly = true
					}
				}); err != nil {
					t.Error(err)
				}
			}
			if tc.mode == "confirm" {
				p := e.queueIn(id, folderA)
				if w := e.do("POST", requestsPath+"/"+p.ID+"/approve", ""); w.Code != 409 {
					t.Fatalf("取种时失去目录写权限，应让旧审批失效，得到 %d", w.Code)
				}
			} else {
				e.saveID(id)
			}
			if !fetched.Load() || e.sent() != 0 || len(e.queue()) != 0 {
				t.Fatal("取种时失去写入权限，不得继续投递或重新开放旧请求")
			}
		})
	}
}

func TestResourceFolderSwitch(t *testing.T) {
	e := newAgentEnv(t, `["/别处"]`)
	e.seed(2)
	grant := e.folderGrant()
	conf := e.st.AgentRes()
	var fetched atomic.Int32
	e.onFetch = func() { fetched.Add(1) }
	picks := e.find("片子")
	p := e.queueIn(picks[0], folderA)
	other := e.queueIn(picks[1], folderB)
	if p.GrantID != grant || !slices.Equal(p.Dirs, []string{folderA, folderB}) || p.Folder != folderA {
		t.Fatal("仅能列出当前授权的目录", p)
	}
	url := requestsPath + "/" + p.ID
	// 正确来源但只有 MCP 密钥，或者有用户登录但来源不对，都不能改。
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+url+"/folder", strings.NewReader(`{"dst":"/视频/电影"}`))
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	req.Header.Set("Authorization", "Bearer "+e.key)
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("不能只凭助手密钥改目录：%d", w.Code)
	}
	if code, _ := e.post(url+"/folder", "", "https://example.com", `{"dst":"/视频/电影"}`); code != 403 {
		t.Fatal("跨站请求", code)
	}
	for _, dst := range []string{"", "电影", "/视频", "/别处", folderB + "/", folderB + "/新目录", folderA + "/../电影"} {
		e.changeFolder(p.ID, dst, 400)
	}
	if r := e.do("POST", url+"/folder", `{"dst":"/视频/电影","url":"https://example.com/"}`); r.Code != 400 {
		t.Fatal("不能提交其他字段")
	}
	e.gone.Store(folderB, true)
	e.changeFolder(p.ID, folderB, 502)
	e.gone.Delete(folderB)
	moved := e.changeFolder(p.ID, folderB, 200)
	if moved.Expires != p.Expires || moved.Title != p.Title || moved.GrantID != grant || moved.Folder != folderB || moved.Similar || !slices.Equal(moved.Dirs, p.Dirs) {
		t.Fatalf("换目录改变了无关字段：%+v", moved)
	}
	for _, op := range []string{"approve", "reject"} {
		if r := e.do("POST", url+"/"+op, ""); r.Code != 409 || !strings.Contains(r.Body.String(), "agent_request_stale") {
			t.Fatal("旧审批必须失效", op, r.Code)
		}
	}
	e.changeFolder(p.ID, folderA, 409)
	q := e.queue()
	if len(q) != 2 || !slices.ContainsFunc(q, func(x requestView) bool { return reflect.DeepEqual(x, other) }) || !slices.ContainsFunc(q, func(x requestView) bool { return reflect.DeepEqual(x, moved) }) || !reflect.DeepEqual(conf, e.st.AgentRes()) {
		t.Fatal("只能更新本次审批，不改其他请求、目录或授权")
	}
	if fetched.Load() != 0 || e.sent() != 0 {
		t.Fatal("预览不能取种子或投递")
	}
	for _, x := range []requestView{moved, other} {
		if r := e.do("POST", requestsPath+"/"+x.ID+"/approve", ""); r.Code != 200 {
			t.Fatal("改选不占用每小时额度", r.Code, r.Body)
		}
		e.changeFolder(x.ID, folderA, 409)
	}
	if e.sent() != 2 || fetched.Load() != 2 || !strings.HasPrefix(e.got[0], folderB+" ") {
		t.Fatal("最终未按预览目录提交", e.got)
	}
}

func TestResourceFolderSimilarity(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	p := e.queueIn(e.find("片子")[0], folderA)
	q := e.queueIn(e.find("片子")[0], folderB)
	if p.Similar || q.Similar {
		t.Fatal("不同目录不是重复")
	}
	q = e.changeFolder(q.ID, folderA, 200)
	if !q.Similar {
		t.Fatal("重选到同一目录应提示重复")
	}
	if r := e.do("POST", requestsPath+"/"+p.ID+"/approve", ""); r.Code != 409 || !strings.Contains(r.Body.String(), "agent_request_stale") || e.sent() != 0 {
		t.Fatal("确认前有新相似项，必须重新提醒", r.Code)
	}
	seen := false
	for _, x := range e.queue() {
		if x.ID == q.ID {
			continue
		}
		if x.ID == p.ID || !x.Similar || x.State != "pending" {
			t.Fatal("更新提醒和编号", x)
		}
		if r := e.do("POST", requestsPath+"/"+x.ID+"/approve", ""); r.Code != 200 {
			t.Fatal("再次确认后才提交", r.Code)
		}
		seen = true
	}
	if !seen || e.sent() != 1 {
		t.Fatal("第一次确认不能吞掉任务")
	}
	q = e.changeFolder(q.ID, folderB, 200)
	if q.Similar {
		t.Fatal("已不在相同目录应该取消提醒")
	}
	if p := e.changeFolder(q.ID, folderA, 200); !p.Similar {
		t.Fatal("应重新核对一小时内已交的任务")
	}
}

func TestResourceFolderPendingOnly(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	grant := e.folderGrant()
	p := e.queueIn(e.find("片子")[0], folderA)
	if r := e.do("POST", grantsPath+"/"+grant+"/rotate", ""); r.Code != 200 {
		t.Fatal(r.Code)
	}
	e.changeFolder(p.ID, folderB, 409)
	if len(e.queue()) != 0 || e.sent() != 0 {
		t.Fatal("旧授权必须失效")
	}
	e = newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	p = e.queueIn(e.find("片子")[0], folderA)
	e.mute.Store(true)
	e.onFetch = func() {
		for _, q := range e.queue() {
			if q.State != "submitting" || q.Dst != "" || q.Dirs != nil || q.Recommended != "" {
				t.Error("提交中不能改目录")
			}
		}
		if r := e.do("POST", requestsPath+"/"+p.ID+"/folder", `{"dst":"/视频/电影"}`); r.Code != 409 {
			t.Error("已提交中", r.Code)
		}
	}
	if r := e.do("POST", requestsPath+"/"+p.ID+"/approve", ""); r.Code != 409 || !strings.Contains(r.Body.String(), "agent_uncertain") {
		t.Fatal(r.Code, r.Body)
	}
	q := e.queue()
	if len(q) != 1 || q[0].State != "uncertain" || q[0].Dst != "" || q[0].Dirs != nil || q[0].Recommended != "" {
		t.Fatal("状态不明的请求不能选目录", q)
	}
	e.changeFolder(q[0].ID, folderB, 409)
	if e.sent() != 1 {
		t.Fatal("未收到回执不能再发")
	}
}

func TestResourceFolderAtomic(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	p := e.queueIn(e.find("片子")[0], folderA)
	url := requestsPath + "/" + p.ID
	var wg sync.WaitGroup
	var ok atomic.Int32
	for _, op := range []string{"folder", "folder", "approve", "reject"} {
		wg.Go(func() {
			status := e.do("POST", url+"/"+op, `{"dst":"/视频/电影"}`).Code
			if status == 200 {
				ok.Add(1)
			} else if status != 409 {
				t.Error(op, status)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 || e.sent()+len(e.queue()) > 1 {
		t.Fatal("并发处理旧审批只能成功一次")
	}
}

func TestResourceFolderRevokedDuringRead(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	var read atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/token", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) })
	mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == folderB {
			read.Add(1)
			if err := e.st.Update(func(st *store.State) { st.AgentRes = store.AgentRes{} }); err != nil {
				t.Error(err)
			}
		}
		fmt.Fprint(w, `{"items":[],"write":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
		t.Fatal(err)
	}
	e.folderGrant()
	p := e.queueIn(e.find("片子")[0], folderA)
	e.changeFolder(p.ID, folderB, 409)
	if read.Load() != 1 || len(e.queue()) != 0 {
		t.Fatal("查询目录时撤销授权，不能恢复已失效的请求")
	}
}

func TestResourceFolderWarningInvalidatesOldApproval(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	p := e.queueIn(e.find("片子")[0], folderA)
	e.queueIn(e.find("片子")[0], folderA)
	if r := e.do("POST", requestsPath+"/"+p.ID+"/approve", ""); r.Code != 409 || e.sent() != 0 {
		t.Fatal("尚未展示相似项的旧页面不能确认", r.Code)
	}
	q := e.queue()
	if len(q) != 2 || !q[0].Similar || !q[1].Similar {
		t.Fatal("应保留两条等待重新确认的请求")
	}
}

func TestResourceFolderOmitted(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(3)
	e.items[0]["title"] = "雾港来信.2021.2160p.HDR.HEVC"
	e.items[0]["categories"] = []map[string]int{{"id": 2000}}
	e.items[1]["title"] = "未标明类型"
	e.folderGrant()
	var fetched atomic.Int32
	e.onFetch = func() { fetched.Add(1) }
	text, ok := e.tool("find_resources", map[string]any{"query": "片子"})
	ids := resID.FindAllStringSubmatch(text, -1)
	if !ok || len(ids) != 3 || !strings.Contains(text, "可省略 folder") {
		t.Fatal("逐次确认没有告知可以留待页面选目录")
	}
	// 显式传空值、错误类型或未经授权的路径，都不是让页面选。
	for _, bad := range []any{nil, "", 5, "/不存在", "/视频/剧/新目录"} {
		e.tool("save_resource", map[string]any{"id": ids[0][1], "folder": bad})
		if len(e.queue()) != 0 {
			t.Fatal("不能把无效目录替换成推荐", bad)
		}
	}
	e.saveID(ids[0][1])
	q := e.queue()
	if len(q) != 1 || q[0].Dst != folderB || q[0].Recommended != folderB || q[0].Folder != folderB || q[0].Dirs[0] != folderA {
		t.Fatal("按资源类型预览，不能默认第一项", q)
	}
	known := q[0]
	if msg := e.saveID(ids[1][1]); !strings.Contains(msg, "选择保存目录") {
		t.Fatal("没有推荐应留待选择", msg)
	}
	q = e.queue()
	i := slices.IndexFunc(q, func(v requestView) bool { return v.ID != known.ID })
	if len(q) != 2 || i < 0 {
		t.Fatal("缺少待选请求")
	}
	p := q[i]
	if p.State != "pending" || p.Dst != "" || p.Folder != "" || p.Filename != "" || p.Recommended != "" || !slices.Equal(p.Dirs, known.Dirs) {
		t.Fatal("待选请求目录应留空", p)
	}
	if w := e.do("POST", requestsPath+"/"+p.ID+"/approve", ""); w.Code != 400 || !strings.Contains(w.Body.String(), "bad_path") {
		t.Fatal("未选择时不得确认", w.Code)
	}
	if msg := e.saveID(ids[2][1]); !strings.Contains(msg, "太多") || len(e.queue()) != 2 {
		t.Fatal("待选请求也受排队上限约束", msg)
	}
	p = e.changeFolder(p.ID, folderA, 200)
	if fetched.Load() != 0 || e.sent() != 0 {
		t.Fatal("入队和改选都不能提前下载")
	}
	for _, item := range []requestView{p, known} {
		if r := e.do("POST", requestsPath+"/"+item.ID+"/approve", ""); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if e.sent() != 2 || fetched.Load() != 2 || !strings.HasPrefix(e.got[0], folderA+" ") || !strings.HasPrefix(e.got[1], folderB+" ") {
		t.Fatal("实际保存应分别使用手选目录和确认过的推荐目录")
	}
}

func TestResourceFolderUnselectedRejectAndAuto(t *testing.T) {
	e := newAgentEnv(t, `["/视频/剧","/视频/电影"]`)
	e.seed(1)
	e.items[0]["title"] = "雾港来信.2021.2160p.HDR.HEVC"
	if msg := e.saveID(e.find("片子")[0]); !strings.Contains(msg, "要说存到哪个目录") || len(e.queue()) != 0 || e.sent() != 0 {
		t.Fatal("多目录自动模式不能用推荐代替用户选择")
	}
	e.folderGrant()
	e.items[0]["title"] = "未标明类型"
	e.saveID(e.find("片子")[0])
	e.saveID(e.find("片子")[0])
	q := e.queue()
	if len(q) != 2 || q[0].Similar || q[1].Similar {
		t.Fatal("未选择不能判定为同目录", q)
	}
	for _, p := range q {
		if w := e.do("POST", requestsPath+"/"+p.ID+"/reject", ""); w.Code != 200 {
			t.Fatal("未选择也能直接拒绝", w.Code)
		}
	}
	if len(e.queue()) != 0 || e.sent() != 0 {
		t.Fatal("拒绝后不能投递")
	}
}

func TestResourceFolderChangedClearsOldWarning(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.folderGrant()
	e.queueIn(e.find("片子")[0], folderA)
	e.queueIn(e.find("片子")[0], folderA)
	both := e.queue()
	e.changeFolder(both[0].ID, folderB, 200)
	for _, p := range e.queue() {
		if p.Similar || p.ID == both[1].ID {
			t.Fatal("换到别处后应更新原目录的提示及审批编号")
		}
	}
	if w := e.do("POST", requestsPath+"/"+both[1].ID+"/approve", ""); w.Code != 409 || e.sent() != 0 {
		t.Fatal("旧提示不能直接批准")
	}
}

func TestResourceFolderUnavailableSuggestion(t *testing.T) {
	for _, status := range []int{403, 404, 200} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e := newAgentEnv(t, "")
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("path") == folderA {
					fmt.Fprint(w, `{"items":[],"write":true}`)
					return
				}
				w.WriteHeader(status)
				fmt.Fprint(w, `{"items":[],"write":false,"error":{"code":"denied","message":"不应回显"}}`)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			if err := e.st.SetLumibox(store.Lumibox{URL: srv.URL, Token: store.NewID()}); err != nil {
				t.Fatal(err)
			}
			e.seed(1)
			e.items[0]["title"] = "雾港来信.2021.2160p.HDR.HEVC"
			e.folderGrant()
			id := e.find("片子")[0]
			msg, _ := e.tool("save_resource", map[string]any{"id": id, "folder": folderB})
			if strings.Contains(msg, "不应回显") || len(e.queue()) != 0 {
				t.Fatal("显式指定的错误目录不能自动改为待选")
			}
			if msg := e.saveID(id); !strings.Contains(msg, "选择保存目录") || strings.Contains(msg, "不应回显") {
				t.Fatal("失效推荐应留给用户改选")
			}
			q := e.queue()
			if len(q) != 1 || q[0].Dst != "" || q[0].Recommended != "" || q[0].Folder != "" {
				t.Fatal("不能预选失效推荐", q)
			}
			e.changeFolder(q[0].ID, folderA, 200)
		})
	}
}

func TestResourceFolderHidden(t *testing.T) {
	hidden := "/私密/原名?token=" + store.NewID() + "/电影"
	e := newAgentEnv(t, fmt.Sprintf("[%q]", hidden))
	e.seed(1)
	e.items[0]["title"] = "雾港来信.2021.2160p.HDR.HEVC"
	check := func(msg string, want string) {
		t.Helper()
		if !strings.Contains(msg, want) || strings.Contains(msg, "私密") || strings.Contains(msg, "?token=") {
			t.Fatal("助手回复缺少结果或带出了隐藏目录")
		}
	}
	id := e.find("片子")[0]
	e.gone.Store(hidden, true)
	check(e.saveID(id), "找不到")
	e.gone.Delete(hidden)
	s := e.again()
	cfg := e.st.Lumibox()
	if err := s.rs.a.news.PutRename(store.Rename{ID: "busy", URL: cfg.URL, Connection: cfg.Connection, Dir: "/", Old: "私密", New: "其他"}); err != nil {
		t.Fatal(err)
	}
	g := e.st.AgentRes().Active()[0]
	rows, err := s.rs.lookFor(t.Context(), "片子", true, g)
	if err != nil {
		t.Fatal(err)
	}
	msg, _, _ := s.submit(mcpCall{ctx: t.Context(), grant: g, still: func() bool { return true }}, rows[0].ID, hidden, nil)
	check(msg, "正在改名")
	if err := s.rs.a.news.DropRename("busy"); err != nil {
		t.Fatal(err)
	}
	check(e.saveID(id), "已经交给")
	e.tasks[0]["state"], e.tasks[0]["error"] = "failed", hidden+" 失败"
	msg, _ = e.tool("list_downloads", nil)
	check(msg, "失败")

	grant, key := e.issue("多目录", "confirm", 2)
	e.key = key
	body := fmt.Sprintf(`{"name":"多目录","mode":"confirm","limit":2,"dirs":[%q,%q],"preferred":{"movie":%q}}`, folderB, hidden, hidden)
	if r := e.do("PUT", grantsPath+"/"+grant, body); r.Code != 200 {
		t.Fatal(r.Code)
	}
	msg, _ = e.tool("find_resources", map[string]any{"query": "片子"})
	check(msg, "已隐藏")
	if strings.Contains(msg, `推荐目录 "`) {
		t.Fatal("不能隐藏原推荐后改推别的目录")
	}
	check(e.saveID(resID.FindStringSubmatch(msg)[1]), "选择保存目录")
	if q := e.queue(); len(q) != 1 || q[0].Recommended != "" || q[0].Dst != "" {
		t.Fatal("隐藏目录不能作为默认预览")
	}
}

func TestResourceFolderNaming(t *testing.T) {
	v, _ := newAgentSaving(t, &shelfOfWorks{tmdb: []tmdbWork{{id: 1, year: 2021, zh: "雾港来信", own: "Fog Harbor Letters"}}})
	_, hash := newAgentKey("aleph_res_")
	g := store.ResourceGrant{ID: store.NewID(), Revision: store.NewID(), Hash: hash, Mode: "confirm", Name: "客厅", Limit: 1, Dirs: []string{"/影视", "/收藏"}}
	if err := v.ar.st.Update(func(st *store.State) { st.AgentRes.PutGrant(g) }); err != nil {
		t.Fatal(err)
	}
	v.l.landed("/收藏")
	id := v.found(fogTitle, testMagnet)
	f := v.s.m[id]
	f.agent, f.grant, f.revision = true, g.ID, g.Revision
	v.s.m[id] = f
	if _, _, err := v.ar.submit(mcpCall{ctx: t.Context(), grant: g, still: func() bool { return true }}, id, "/影视", nil); err != nil {
		t.Fatal(err)
	}
	p := v.ar.approvals[id]
	if p.Folder != fogDir || p.view().Recommended != "/影视" {
		t.Fatal("应该预览整理后的目录", p.Folder)
	}
	move := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"dst":"/收藏"}`))
		r.SetPathValue("id", p.ID)
		w := httptest.NewRecorder()
		v.ar.requestFolder(w, r)
		return w
	}
	v.d.noWrite = true
	if w := move(); w.Code != 403 || v.ar.approvals[id].ID != p.ID {
		t.Fatal("不可写不能改选", w.Code)
	}
	v.d.noWrite = false
	w := move()
	var out requestView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Dst != "/收藏" || out.Folder != "/收藏/雾港来信 (2021)" || out.Filename != p.Filename || out.ID == p.ID || len(v.ar.sent) != 0 || len(v.l.sent()) != 0 ||
		out.Recommended != "/影视" || !slices.Equal(out.Dirs, g.Dirs) {
		t.Fatal("重新预览根目录和实际目录", w.Code, w.Body)
	}
	p = v.ar.approvals[id]
	p.candidate.exp = time.Now().Add(-time.Second)
	v.ar.approvals[id] = p
	if w := move(); w.Code != 409 || len(v.ar.approvals) != 0 {
		t.Fatal("过期审批不可改选", w.Code)
	}
}
