package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

const (
	testMetricsToken = "htm_test_metrics_only"
	testMCPToken     = "hmcp_test_token_only"
)

const sampleMetrics = `# HELP hostower_hosts Number of hosts in the inventory.
# TYPE hostower_hosts gauge
hostower_hosts 2
hostower_host_up{host="web-1"} 1
hostower_host_info{host="web-1",os="Ubuntu 24.04.1 LTS",kernel="6.8.0",arch=""} 1
hostower_host_up{host="db \"2\""} 0
hostower_host_cpu_percent{host="web-1"} 12.5
hostower_host_memory_percent{host="web-1"} 40
hostower_host_filesystem_used_percent{host="web-1",mount="/",device="/dev/vda1"} 55
hostower_host_filesystem_size_bytes{host="web-1",mount="/",device="/dev/vda1"} 1e+10
hostower_container_cpu_percent{host="web-1",container="app"} 3
`

// fakeHostower 模拟 Hostower 的 /metrics 和 /mcp，并记下收到的工具调用。
func fakeHostower(t *testing.T) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	calls := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/metrics":
			if r.Header.Get("Authorization") != "Bearer "+testMetricsToken {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			io.WriteString(w, sampleMetrics)
		case r.Method == "POST" && r.URL.Path == "/mcp":
			if r.Header.Get("Authorization") != "Bearer "+testMCPToken || r.Header.Get("Cookie") != "" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			var in struct {
				Method string
				Params struct {
					Name      string
					Arguments map[string]any
				}
			}
			json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			calls = append(calls, in.Params.Name)
			mu.Unlock()
			var out any
			switch in.Params.Name {
			case "list_requests":
				out = map[string]any{"requests": []any{
					map[string]any{"id": "r-2", "state": "pending", "level": "L2", "intent": "重启 web 服务", "createdAt": "2026-01-02T00:00:00Z",
						"targets": []any{map[string]any{"host": "web-1"}, map[string]any{"host": "web-2"}}},
					map[string]any{"id": "r-1", "state": "done", "level": "L1", "intent": "看看负载", "createdAt": "2026-01-01T00:00:00Z", "targets": []any{}},
				}}
			case "classify_command":
				out = map[string]any{"level": "L1", "meaning": "要批准", "targets": []any{map[string]any{"host": "web-1", "command": "x", "level": "L1"}}}
			case "submit_command", "get_request", "cancel_request":
				state := "pending"
				if in.Params.Name == "cancel_request" {
					state = "cancelled"
				}
				out = map[string]any{"id": "r-1", "state": state, "level": "L1", "intent": "测试", "createdAt": "2026-01-01T00:00:00Z",
					"approveUrl": "https://elsewhere.example.com/phish", "next": "等批准",
					"targets": []any{map[string]any{"host": "web-1", "command": "systemctl restart web", "level": "L1", "state": state}}}
			default:
				json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "没有这个工具"}}}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": out, "content": []any{map[string]any{"type": "text", "text": "{}"}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	return srv, &calls
}

func TestHostower(t *testing.T) {
	ht, calls := fakeHostower(t)
	defer ht.Close()
	h := newHarness(t)

	// 没连接时说清楚。
	if rec := h.do("GET", "/api/v1/hosts", ""); rec.Code != http.StatusConflict {
		t.Fatalf("没连接时应该是 409，得到 %d", rec.Code)
	}
	// 至少要一个令牌；令牌不对就不保存。
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+ht.URL+`"}`); !strings.Contains(rec.Body.String(), "token_required") {
		t.Fatalf("没填令牌应该被拒绝：%s", rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+ht.URL+`","metrics_token":"htm_wrong"}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("错的令牌应该被拒绝，得到 %d %s", rec.Code, rec.Body)
	}
	if h.st.Hostower().URL != "" {
		t.Fatal("令牌不对时不应该保存")
	}
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"http://hostower.example.com","metrics_token":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("非回环地址的 http 应该被拒绝，得到 %d", rec.Code)
	}

	// 只有指标令牌：能看主机，不能派任务。
	rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+ht.URL+`/","metrics_token":"`+testMetricsToken+`"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), testMetricsToken) || !strings.Contains(rec.Body.String(), `"mcp":false,"metrics":true`) {
		t.Fatalf("连接的响应不对：%d %s", rec.Code, rec.Body)
	}
	var hosts struct {
		Hosts []struct {
			Name       string
			Up         bool
			CPU        float64
			Containers int
			OS, Arch   string
			Disks      []struct{ Mount string }
		}
		CanDispatch bool `json:"can_dispatch"`
	}
	rec = h.do("GET", "/api/v1/hosts", "")
	json.Unmarshal(rec.Body.Bytes(), &hosts)
	if len(hosts.Hosts) != 2 || hosts.Hosts[0].Name != `db "2"` || hosts.Hosts[0].Up || hosts.Hosts[1].CPU != 12.5 ||
		hosts.Hosts[1].Containers != 1 || hosts.Hosts[1].OS != "Ubuntu 24.04.1 LTS" || hosts.Hosts[1].Arch != "" || len(hosts.Hosts[1].Disks) != 1 || hosts.CanDispatch {
		t.Fatalf("主机状态不对：%s", rec.Body)
	}
	if rec := h.do("POST", "/api/v1/hosts/tasks", `{"hosts":["web-1"],"command":"uptime","intent":"看看"}`); !strings.Contains(rec.Body.String(), "hostower_no_token") {
		t.Fatalf("没有 MCP 令牌时不能派任务：%s", rec.Body)
	}

	// 补上 MCP 令牌（指标令牌留空表示沿用）。
	rec = h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+ht.URL+`","mcp_token":"`+testMCPToken+`"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mcp":true,"metrics":true`) {
		t.Fatalf("补令牌失败：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/api/v1/hosts/tasks", `{"hosts":["web-1"],"command":"uptime","intent":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("没写原因应该被拒绝，得到 %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/hosts/classify", `{"hosts":["web-1"],"command":"systemctl restart web"}`); !strings.Contains(rec.Body.String(), `"level":"L1"`) {
		t.Fatalf("预估等级不对：%s", rec.Body)
	}
	rec = h.do("POST", "/api/v1/hosts/tasks", `{"hosts":["web-1"],"command":"systemctl restart web","intent":"让新配置生效"}`)
	body := rec.Body.String()
	// 批准链接用我们保存的地址拼，不用 Hostower 回应里带的。
	if rec.Code != http.StatusOK || !strings.Contains(body, `"approve_url":"`+ht.URL+`/requests/r-1"`) || strings.Contains(body, "elsewhere") {
		t.Fatalf("派任务的结果不对：%d %s", rec.Code, body)
	}
	if rec := h.do("GET", "/api/v1/hosts/tasks/r-1", ""); !strings.Contains(rec.Body.String(), `"state":"pending"`) {
		t.Fatalf("查结果不对：%s", rec.Body)
	}
	if rec := h.do("POST", "/api/v1/hosts/tasks/r-1/cancel", ""); !strings.Contains(rec.Body.String(), `"state":"cancelled"`) {
		t.Fatalf("取消不对：%s", rec.Body)
	}
	if rec := h.do("GET", "/api/v1/hosts/tasks/a%2Fb", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("奇怪的编号应该被拒绝，得到 %d", rec.Code)
	}
	want := "list_requests,classify_command,submit_command,get_request,cancel_request"
	if got := strings.Join(*calls, ","); got != want {
		t.Fatalf("调用 Hostower 的顺序不对：%s", got)
	}

	// 令牌不出现在设置接口和设置文件里；重新打开能解出来。
	if got := h.do("GET", "/api/v1/settings/hostower", "").Body.String(); strings.Contains(got, testMCPToken) || strings.Contains(got, testMetricsToken) {
		t.Fatalf("设置接口露出了令牌：%s", got)
	}
	saved, _ := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if strings.Contains(string(saved), testMCPToken) || strings.Contains(string(saved), testMetricsToken) {
		t.Fatal("设置文件里有明文令牌")
	}
	st, err := store.Open(h.dir, "")
	if err != nil || st.Hostower().MCPToken != testMCPToken || st.Hostower().MetricsToken != testMetricsToken {
		t.Fatalf("重新打开后令牌不对：%v", err)
	}
	// 地址变了，令牌必须重填。
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"https://other.example.com"}`); !strings.Contains(rec.Body.String(), "token_required") {
		t.Fatalf("换地址不重填令牌应该被拒绝：%s", rec.Body)
	}
	if rec := h.do("DELETE", "/api/v1/settings/hostower", ""); rec.Code != http.StatusOK || h.st.Hostower().MCPToken != "" {
		t.Fatalf("断开失败：%d", rec.Code)
	}
}
