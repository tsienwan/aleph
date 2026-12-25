package server

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func readGrantStamp(t *testing.T, e *agentEnv, id string) string {
	t.Helper()
	r := e.do("GET", "/api/v1/settings/indexer", "")
	var out struct {
		Grants []struct{ ID, Stamp string }
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil {
		t.Fatal("读取授权失败")
	}
	for _, g := range e.st.AgentRes().Active() {
		if strings.Contains(r.Body.String(), g.Hash) || strings.Contains(r.Body.String(), g.Revision) {
			t.Fatal("授权列表泄露了内部凭据或版本")
		}
	}
	for _, g := range out.Grants {
		if g.ID == id && g.Stamp != "" {
			return g.Stamp
		}
	}
	t.Fatal("没有找到授权的编辑标记")
	return ""
}

func TestGrantStampStaleEditor(t *testing.T) {
	e := newAgentEnv(t, "")
	const grant = `{"name":"新助手","mode":"auto","limit":2,"dirs":["/电影","/动漫"]}`
	if e.do("POST", grantsPath, grant).Code != 200 {
		t.Fatal("新建授权失败")
	}
	id := e.st.AgentRes().Grants[0].ID
	path := grantsPath + "/" + id
	stamp := readGrantStamp(t, e, id)
	other := readGrantStamp(t, e, e.st.AgentRes().PrimaryID)
	if stamp == other || stamp != readGrantStamp(t, e, id) {
		t.Fatal("各授权标记应独立，重复读取应稳定")
	}
	// 两个页面都打开了自动保存。第一个页面先收紧权限，第二个页面只改推荐目录。
	if r := e.do("PUT", path, `{"name":"新助手","mode":"search","stamp":"`+stamp+`"}`); r.Code != 200 {
		t.Fatal("有效的编辑标记应该允许收紧权限")
	}
	before := e.st.AgentRes()
	if before.Grants[0].Mode != "search" || len(before.Grants[0].Dirs) != 0 {
		t.Fatal("没有切换到仅搜索")
	}
	for _, bad := range []string{`"` + stamp + `"`, `"` + other + `"`, `""`, "null", "123"} {
		body := strings.TrimSuffix(grant, "}") + `,"preferred":{"movie":"/电影"},"rekey":true,"stamp":` + bad + "}"
		r := e.do("PUT", path, body)
		if r.Code != 409 || !strings.Contains(r.Body.String(), "resource_grant_stale") ||
			strings.Contains(r.Body.String(), `"key"`) || !reflect.DeepEqual(before, e.st.AgentRes()) {
			t.Fatal("无效标记不能恢复旧权限或换钥")
		}
	}
	if e.do("PUT", path, grant).Code != 200 {
		t.Fatal("旧客户端未传编辑标记，仍应允许保存")
	}
}

func TestGrantStampLegacyAndRename(t *testing.T) {
	e := newAgentEnv(t, `["/电影","/动漫"]`)
	id := e.st.AgentRes().PrimaryID
	path := grantsPath + "/" + id
	stamp := readGrantStamp(t, e, id)
	body := func(stamp string) string {
		return `{"name":"旧助手","mode":"auto","limit":2,"dirs":["/电影","/动漫"],"preferred":{"movie":"/电影"},"stamp":"` + stamp + `"}`
	}
	if e.do("PUT", path, body(stamp)).Code != 200 {
		t.Fatal("原有主授权应能使用编辑标记")
	}
	stamp = readGrantStamp(t, e, id)
	g := e.st.AgentRes().Active()[0]
	g.Preferred["movie"] = "/动漫"
	if grantStamp(g) == stamp {
		t.Fatal("单独改变偏好也应使编辑标记失效")
	}
	if err := e.st.Renamed(store.Move{Dir: "/", Old: "电影", New: "影片"}); err != nil {
		t.Fatal(err)
	}
	if readGrantStamp(t, e, id) == stamp || e.st.AgentRes().Revision != g.Revision {
		t.Fatal("目录改名即使没有改变内部版本也应使编辑标记失效")
	}
	if r := e.do("PUT", path, body(stamp)); r.Code != 409 || e.st.AgentRes().Preferred["movie"] != "/影片" {
		t.Fatal("旧页面不能把授权目录和偏好改回旧路径")
	}
	before := readGrantStamp(t, e, id)
	e.open()
	if readGrantStamp(t, e, id) == before {
		t.Fatal("轮换密钥后不能复用旧的编辑标记")
	}
}

func TestGrantStampConcurrentEdit(t *testing.T) {
	e := newAgentEnv(t, "")
	id := e.st.AgentRes().PrimaryID
	stamp := readGrantStamp(t, e, id)
	start, result := make(chan struct{}), make(chan int, 2)
	for _, name := range []string{"甲", "乙"} {
		go func() {
			<-start
			result <- e.do("PUT", grantsPath+"/"+id, `{"name":"`+name+`","mode":"search","stamp":"`+stamp+`"}`).Code
		}()
	}
	close(start)
	a, b := <-result, <-result
	if min(a, b) != 200 || max(a, b) != 409 {
		t.Fatalf("同一编辑标记的并发修改只能成功一次，得到 %d 和 %d", a, b)
	}
}
