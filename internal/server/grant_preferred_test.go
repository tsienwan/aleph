package server

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func TestGrantPreferredPaths(t *testing.T) {
	e := newAgentEnv(t, "")
	payload := `{"name":"独立授权","mode":"confirm","limit":2,"dirs":["/影视","/书架"],"preferred":{"movie":"/影视","series":"/影视","anime":"/影视","comic":"/书架","novel":"/书架"}}`
	r := e.do("POST", grantsPath, payload)
	var out struct {
		Grants []store.ResourceGrant
		ID     string `json:"grant_id"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || out.ID == "" {
		t.Fatal("新建带分类偏好的授权失败")
	}
	want := map[string]string{"movie": "/影视", "series": "/影视", "anime": "/影视", "comic": "/书架", "novel": "/书架"}
	if len(out.Grants) != 2 || out.Grants[1].ID != out.ID || !maps.Equal(out.Grants[1].Preferred, want) ||
		out.Grants[1].Hash != "" || out.Grants[1].Revision != "" || len(out.Grants[0].Preferred) != 0 {
		t.Fatal("只能在对应授权上返回已选偏好，不能显示内部身份字段")
	}
	path := grantsPath + "/" + out.ID
	before := e.st.AgentRes()
	for _, bad := range []string{
		strings.Replace(payload, `"movie"`, `"video"`, 1),
		strings.Replace(payload, `"comic"`, `"Comic"`, 1),
		strings.Replace(payload, `"confirm"`, `"search"`, 1),
		strings.Replace(payload, `"movie":"/影视"`, `"movie":"/视频/电影"`, 1),
		strings.Replace(payload, `"movie":"/影视"`, `"movie":"/影视/子目录"`, 1),
		strings.Replace(payload, `"movie":"/影视"`, `"movie":"/影视/../书架"`, 1),
		strings.Replace(payload, `"movie":"/影视"`, `"movie":"影视"`, 1),
		strings.Replace(payload, `"movie":"/影视"`, `"movie":""`, 1),
	} {
		if rec := e.do("PUT", path, bad); rec.Code != 400 || !strings.Contains(rec.Body.String(), "bad_path") || !reflect.DeepEqual(e.st.AgentRes(), before) {
			t.Fatal("类型或目录无效时应拒绝，保留原授权")
		}
	}
	if rec := e.do("POST", path+"/rotate", ""); rec.Code != 200 || !maps.Equal(e.st.AgentRes().Grants[0].Preferred, want) ||
		e.st.AgentRes().Grants[0].Hash == before.Grants[0].Hash {
		t.Fatal("换钥要保留偏好")
	}
	// 原有客户端编辑时不传 preferred，只清除不再授权的目录。
	if rec := e.do("PUT", path, `{"name":"独立授权","mode":"confirm","limit":2,"dirs":["/书架"]}`); rec.Code != 200 ||
		!maps.Equal(e.st.AgentRes().Grants[0].Preferred, map[string]string{"comic": "/书架", "novel": "/书架"}) {
		t.Fatal("应仅保留仍在授权范围内的偏好")
	}
	if rec := e.do("PUT", path, `{"name":"独立授权","mode":"confirm","limit":2,"dirs":["/书架"],"preferred":{}}`); rec.Code != 200 || len(e.st.AgentRes().Grants[0].Preferred) != 0 {
		t.Fatal("显式空对象应该清空全部偏好")
	}
	if e.do("PUT", path, payload).Code != 200 || e.do("PUT", path, `{"name":"独立授权","mode":"search"}`).Code != 200 ||
		len(e.st.AgentRes().Grants[0].Preferred) != 0 {
		t.Fatal("切换到仅搜索要清除保存偏好")
	}
}

func TestGrantPreferredLegacy(t *testing.T) {
	e := newAgentEnv(t, "")
	id := e.st.AgentRes().PrimaryID
	want := map[string]string{"movie": "/电影", "anime": "/动画"}
	if rec := e.do("PUT", grantsPath+"/"+id, `{"name":"原有助手","mode":"auto","limit":2,"dirs":["/电影","/动画"],"preferred":{"movie":"/电影","anime":"/动画"}}`); rec.Code != 200 ||
		!maps.Equal(e.st.AgentRes().Preferred, want) {
		t.Fatal("原有主授权也能设置分类偏好")
	}
	e.open()
	if !maps.Equal(e.st.AgentRes().Active()[0].Preferred, want) {
		t.Fatal("旧入口换钥不应清除偏好")
	}
	const path = "/api/v1/settings/indexer/agent"
	for _, body := range []string{`{"dirs":["/电影"]}`, `{"dirs":["/电影","/动画"]}`} {
		if e.do("PUT", path, body).Code != 200 || !maps.Equal(e.st.AgentRes().Preferred, map[string]string{"movie": "/电影"}) {
			t.Fatal("旧入口移出目录后不能继续推荐，重新加入也不能复活原偏好")
		}
	}
	if e.do("DELETE", path, "").Code != 200 || len(e.st.AgentRes().Preferred) != 0 {
		t.Fatal("关闭主授权后不能留下偏好")
	}
	e.open()
	if len(e.st.AgentRes().Preferred) != 0 {
		t.Fatal("新授权不能继承旧偏好")
	}
}
