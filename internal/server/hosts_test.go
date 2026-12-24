package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

const testMetricsToken = "htm_test_metrics_only"

const sampleMetrics = `# HELP hostower_hosts Number of hosts in the inventory.
# TYPE hostower_hosts gauge
hostower_hosts 2
hostower_host_up{host="web-1"} 1
hostower_host_alias{host="web-1",alias="官网 \"主站\""} 1
hostower_host_info{host="web-1",os="Ubuntu 24.04.1 LTS",kernel="6.8.0",arch=""} 1
hostower_host_up{host="db \"2\""} 0
hostower_host_cpu_percent{host="web-1"} 12.5
hostower_host_memory_percent{host="web-1"} 40
hostower_host_filesystem_used_percent{host="web-1",mount="/",device="/dev/vda1"} 55
hostower_host_filesystem_size_bytes{host="web-1",mount="/",device="/dev/vda1"} 1e+10
hostower_container_cpu_percent{host="web-1",container="app"} 3
`

// fakeHostower 模拟 Hostower 的 /metrics。
func fakeHostower(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/metrics":
			if r.Header.Get("Authorization") != "Bearer "+testMetricsToken {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			io.WriteString(w, sampleMetrics)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestHostower(t *testing.T) {
	ht := fakeHostower(t)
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

	// 填上指标令牌就能看主机。
	rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+ht.URL+`/","metrics_token":"`+testMetricsToken+`"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), testMetricsToken) || !strings.Contains(rec.Body.String(), `"metrics":true`) {
		t.Fatalf("连接的响应不对：%d %s", rec.Code, rec.Body)
	}
	var hosts struct {
		Hosts []struct {
			Name       string
			Alias      string
			Up         bool
			CPU        float64
			Containers int
			OS, Arch   string
			Disks      []struct{ Mount string }
		}
	}
	rec = h.do("GET", "/api/v1/hosts", "")
	json.Unmarshal(rec.Body.Bytes(), &hosts)
	if len(hosts.Hosts) != 2 || hosts.Hosts[0].Name != `db "2"` || hosts.Hosts[0].Up || hosts.Hosts[1].CPU != 12.5 ||
		hosts.Hosts[1].Containers != 1 || hosts.Hosts[1].OS != "Ubuntu 24.04.1 LTS" || hosts.Hosts[1].Arch != "" || len(hosts.Hosts[1].Disks) != 1 {
		t.Fatalf("主机状态不对：%s", rec.Body)
	}
	if hosts.Hosts[0].Alias != "" || hosts.Hosts[1].Name != "web-1" || hosts.Hosts[1].Alias != `官网 "主站"` {
		t.Fatalf("别名不对：%s", rec.Body)
	}
	// 快速打开里打真名、别名都找得到。
	for _, q := range []string{"web", "%E4%B8%BB%E7%AB%99"} {
		if got := h.do("GET", "/api/v1/jump?q="+q, "").Body.String(); !strings.Contains(got, `"hosts":[{"name":"web-1","alias":"官网 \"主站\""}]`) {
			t.Fatalf("快速打开 %s：%s", q, got)
		}
	}
	// 派任务的入口没有了：要做事就在会话里跟助手说。
	for _, x := range [][2]string{{"GET", "/api/v1/hosts/tasks"}, {"POST", "/api/v1/hosts/tasks"}, {"POST", "/api/v1/hosts/classify"}} {
		if rec := h.do(x[0], x[1], `{"hosts":["web-1"],"command":"uptime","intent":"看看"}`); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s 应该没有了，得到 %d", x[0], x[1], rec.Code)
		}
	}

	// 令牌不出现在设置接口和设置文件里；重新打开能解出来。
	if got := h.do("GET", "/api/v1/settings/hostower", "").Body.String(); strings.Contains(got, testMetricsToken) {
		t.Fatalf("设置接口露出了令牌：%s", got)
	}
	saved, _ := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if strings.Contains(string(saved), testMetricsToken) {
		t.Fatal("设置文件里有明文令牌")
	}
	st, err := store.Open(h.dir, "")
	if err != nil || st.Hostower().MetricsToken != testMetricsToken {
		t.Fatalf("重新打开后令牌不对：%v", err)
	}
	// 地址变了，令牌必须重填。
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"https://other.example.com"}`); !strings.Contains(rec.Body.String(), "token_required") {
		t.Fatalf("换地址不重填令牌应该被拒绝：%s", rec.Body)
	}
	if rec := h.do("DELETE", "/api/v1/settings/hostower", ""); rec.Code != http.StatusOK || h.st.Hostower().MetricsToken != "" {
		t.Fatalf("断开失败：%d", rec.Code)
	}
}
