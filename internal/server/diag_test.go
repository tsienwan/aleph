package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func TestDiagnostics(t *testing.T) {
	h := newHarness(t)
	run := func() (out struct {
		Checks  []diagCheck
		Storage struct {
			Total int64
			Free  int64
			Parts []diagUsage
		}
	}, body string) {
		t.Helper()
		rec := h.do("GET", "/api/v1/diagnostics", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("诊断失败：%d %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out, rec.Body.String()
	}
	byID := func(cs []diagCheck) map[string]diagCheck {
		m := map[string]diagCheck{}
		for _, c := range cs {
			m[c.ID] = c
		}
		return m
	}

	// 主机收起来时不提 Hostower；放出来、什么都没连时每一项都是 off。
	if out, _ := run(); len(out.Checks) != 6 || byID(out.Checks)["hostower_mcp"].ID != "" {
		t.Fatalf("主机收起来时应该只有 6 项：%+v", out.Checks)
	}
	h.st.Update(func(s *store.State) { s.Hosts = true })
	out, _ := run()
	if len(out.Checks) != 8 {
		t.Fatalf("应该有 8 项检查：%+v", out.Checks)
	}
	for _, c := range out.Checks {
		if c.State != "off" {
			t.Errorf("%s 没设置时应该是 off：%+v", c.ID, c)
		}
	}

	lbx := fakeLumibox(t)
	defer lbx.Close()
	h.connect(lbx.URL)
	h.st.Update(func(s *store.State) { s.Lumibox.Libraries.Comic = []string{"/漫画", "/旧目录"} })
	ht, _ := fakeHostower(t)
	defer ht.Close()
	h.st.SetHostower(store.Hostower{URL: ht.URL, MetricsToken: testMetricsToken, MCPToken: "htm_wrong"})
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	h.st.SetHermes(store.Hermes{URL: gone.URL, Key: "secret-hermes-key"})
	os.MkdirAll(filepath.Join(h.dir, "attachments"), 0o700)
	os.WriteFile(filepath.Join(h.dir, "attachments", "a1"), make([]byte, 1000), 0o600)

	out, body := run()
	m := byID(out.Checks)
	if c := m["lumibox"]; c.State != "warn" || c.Code != "lumibox_missing_dirs" || c.Facts["user"] != "tester" || c.Facts["read_only"] != true ||
		len(c.Facts["missing"].([]any)) != 1 || c.Facts["missing"].([]any)[0] != "/旧目录" || c.MS <= 0 {
		t.Errorf("Lumibox 应该提醒有一个目录找不到了：%+v", c)
	}
	if c := m["hostower_metrics"]; c.State != "ok" || c.Facts["hosts"] != float64(2) {
		t.Errorf("指标令牌应该能用：%+v", c)
	}
	if c := m["hostower_mcp"]; c.State != "fail" || c.Code != "hostower_unauthorized" {
		t.Errorf("错的 MCP 令牌应该报不认：%+v", c)
	}
	if c := m["hermes"]; c.State != "fail" || c.Code != "hermes_unreachable" {
		t.Errorf("连不上的 Hermes 应该报连不上：%+v", c)
	}
	if m["openclaw"].State != "off" || m["ffmpeg"].State != "off" {
		t.Errorf("没设置的应该是 off：%+v %+v", m["openclaw"], m["ffmpeg"])
	}
	// 令牌和密钥不出现在结果里。
	for _, s := range []string{testMetricsToken, "htm_wrong", "secret-hermes-key"} {
		if strings.Contains(body, s) {
			t.Errorf("诊断结果里不该有令牌 %q", s)
		}
	}
	var att, other diagUsage
	for _, p := range out.Storage.Parts {
		switch p.ID {
		case "attachments":
			att = p
		case "other":
			other = p
		}
	}
	if att.Bytes != 1000 || att.Files != 1 || other.Files == 0 || out.Storage.Total < 1000 || out.Storage.Free <= 0 {
		t.Errorf("数据目录的统计不对：%+v", out.Storage)
	}
}
