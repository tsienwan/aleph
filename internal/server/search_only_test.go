package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResourceStandaloneSearch(t *testing.T) {
	key, _ := newAgentKey("aleph_res_")
	api, _ := newAgentKey("index_")
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search" || r.Header.Get("X-Api-Key") != api {
			t.Error("只能访问配置的索引搜索接口")
		}
		json.NewEncoder(w).Encode([]map[string]any{{"title": "海风 1080p " + api, "indexer": "测试站", "protocol": "torrent", "downloadUrl": testMagnet, "magnetUrl": testMagnet}})
	}))
	defer svc.Close()
	h, err := SearchOnly(svc.URL, api, key)
	if err != nil {
		t.Fatal(err)
	}
	send := func(k, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+k)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if send(api, "/agent-resources", toolsList).Code != 401 || send(key, "/api/v1/settings", toolsList).Code != 404 {
		t.Fatal("独立适配器不可开放其他服务或接受索引密钥")
	}
	if r := send(key, "/agent-resources", toolsList); strings.Count(r.Body.String(), "inputSchema") != 1 || !strings.Contains(r.Body.String(), `"mode":"search"`) || !strings.Contains(r.Body.String(), `"limit":10`) {
		t.Fatal("独立适配器必须兼容已有中继的只读握手，只能有一个搜索工具")
	}
	call := `{"id":1,"method":"tools/call","params":{"name":"find_resources","arguments":{"query":"海风"}}}`
	body := send(key, "/agent-resources", call).Body.String()
	if !strings.Contains(body, "海风") || !strings.Contains(body, "Prowlarr") || strings.Contains(body, "magnet") || strings.Contains(body, api) {
		t.Fatal("应只返回脱敏元数据")
	}
	if body := send(key, "/agent-resources", strings.ReplaceAll(call, "find_resources", "save_resource")).Body.String(); !strings.Contains(body, "-32602") {
		t.Fatal("不得投递任务")
	}
}
