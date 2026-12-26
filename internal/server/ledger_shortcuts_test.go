package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func TestLedgerShortcuts(t *testing.T) {
	h := newBare(t)
	const path = "/api/v1/settings/shortcuts"
	const agent = `["direct","helper"]`
	var id [16]byte
	rand.Read(id[:])
	link := "https://www.icloud.com/shortcuts/" + hex.EncodeToString(id[:])
	for _, method := range []string{"GET", "PUT"} {
		if got := h.do(method, path, ""); got.Code != 401 {
			t.Fatal("快捷指令偏好必须登录")
		}
	}
	login(h)
	items := func() map[string]store.ShortcutItem {
		t.Helper()
		got := h.do("GET", path, "")
		var v struct {
			Items map[string]store.ShortcutItem `json:"items"`
		}
		if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(got.Body.Bytes(), &v) != nil || len(v.Items) != 12 || strings.Contains(got.Body.String(), "entries") {
			t.Fatalf("快捷指令接口返回错误，状态码 %d", got.Code)
		}
		return v.Items
	}
	put := func(v map[string]string, want int) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		r := h.do("PUT", path, string(b))
		if r.Code != want {
			t.Fatalf("期望 %d，实际 %d", want, r.Code)
		}
	}
	for _, key := range []string{"bill", "chat", "today", "agenda", "notes", "bookmark", "files", "download", "idea", "diary", "parcel", "invoice"} {
		if item, ok := items()[key]; !ok || item != (store.ShortcutItem{}) {
			t.Fatal("默认设置错误", key)
		}
	}
	for _, bad := range []string{"http" + link[5:], link + "/", link + "?x", link + "#x", link + "\n", link[:len(link)-1], link + "A", strings.Replace(link, ".com/", ".com.example.com/", 1), strings.Replace(link, "www.", "", 1)} {
		put(map[string]string{"id": "today", "link": bad}, 400)
	}
	put(map[string]string{"id": "unknown", "link": link}, 400)
	put(map[string]string{"id": "bill", "agent": "not-json"}, 400)
	put(map[string]string{"id": "bill"}, 400)
	put(map[string]string{"id": "today", "agent": agent, "link": link}, 200)
	put(map[string]string{"id": "bill", "link": link}, 200)
	first, _ := json.Marshal(map[string]any{"id": "bill", "agent": agent, "only_if_empty": true})
	if got := h.do("PUT", path, string(first)); got.Code != 200 {
		t.Fatal("未设金融管家时应当允许首次指定", got.Body)
	}
	for _, key := range []string{"bill", "today"} {
		body, _ := json.Marshal(map[string]any{"id": key, "agent": `["other"]`, "link": "", "only_if_empty": true})
		if got := h.do("PUT", path, string(body)); got.Code != 409 || !strings.Contains(got.Body.String(), "ledger_conflict") || items()[key] != (store.ShortcutItem{Agent: agent, Link: link}) {
			t.Fatal("指定过接收人后不能自动覆盖原来的助手或链接", key)
		}
	}
	d, err := h.st.ViewLedger(time.Now())
	if err != nil || d.Prefs.Agent != agent || items()["bill"] != (store.ShortcutItem{Agent: agent, Link: link}) {
		t.Fatal("账本没有同步金融管家", err)
	}
	if got := h.do("GET", "/api/v1/ledger", ""); strings.Contains(got.Body.String(), "icloud") {
		t.Fatal("账本接口泄露快捷指令链接")
	}
	if got := h.do("PUT", "/api/v1/ledger/prefs", `{"agent":"","period":"weekly","zone":"UTC"}`); got.Code != 200 {
		t.Fatal("修改记账偏好失败")
	}
	put(map[string]string{"id": "today", "link": ""}, 200)
	got := items()
	if got["bill"] != (store.ShortcutItem{Link: link}) || got["today"] != (store.ShortcutItem{Agent: agent}) {
		t.Fatal("局部更新影响了其他设置")
	}
	file, err := os.ReadFile(filepath.Join(h.dir, "ledger.json"))
	if err != nil || strings.Contains(string(file), "icloud") || strings.Contains(string(file), "helper") {
		t.Fatal("快捷指令设置未加密", err)
	}
	reopened, err := store.Open(h.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Shortcuts()
	if err != nil || got["bill"] != after["bill"] || got["today"] != after["today"] {
		t.Fatal("重启后偏好变化", err)
	}
}

func TestLedgerNoHosts(t *testing.T) {
	h := newHarness(t)
	const path = "/api/v1/settings/shortcuts"
	const agent = `["https://panel.example.com","web-1","hermes-a","hermes","helper"]`
	const hidden = `["hidden"]`
	put := func(target string, value any, want int) {
		t.Helper()
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		r := h.do("PUT", target, string(body))
		if r.Code != want {
			t.Fatalf("期望 %d，实际 %d", want, r.Code)
		}
	}
	for _, key := range []string{"bill", "today", "notes"} {
		put(path, map[string]string{"id": key, "agent": agent}, 200)
	}
	// 保留标识不能当作真实的接收人保存。
	put(path, map[string]string{"id": "today", "agent": hidden}, 409)
	h.st.DisableHosts()
	for _, target := range []string{path, "/api/v1/ledger"} {
		got := h.do("GET", target, "")
		body := got.Body.String()
		if got.Code != 200 || !strings.Contains(body, "hidden") || strings.Contains(body, "panel.example.com") ||
			strings.Contains(body, "web-1") || strings.Contains(body, "hermes-a") || strings.Contains(body, "helper") {
			t.Fatal("部署禁用主机后仍暴露接收人，或回退给了默认助手", target)
		}
	}
	const prefs = "/api/v1/ledger/prefs"
	p := store.LedgerPrefs{Agent: agent, Period: "monthly", Zone: "UTC"}
	put(prefs, p, 400)
	put(path, map[string]string{"id": "idea", "agent": agent}, 400)
	put(path, map[string]any{"id": "bill", "agent": agent, "only_if_empty": true}, 409)
	p.Agent = hidden
	put(prefs, p, 200)
	put(path, map[string]string{"id": "today", "agent": hidden}, 200)
	put(path, map[string]string{"id": "notes", "agent": ""}, 200)
	s, err := store.Open(h.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.Shortcuts()
	if err != nil || items["today"].Agent != agent || items["bill"].Agent != agent || items["notes"].Agent != "" || items["idea"].Agent != "" {
		t.Fatal("去掉禁用参数后未保留原有选择或清除结果", err)
	}
	d, err := s.ViewLedger(time.Now())
	if err != nil || d.Prefs.Agent != agent || d.Prefs.Period != "monthly" {
		t.Fatal("隐藏接收人影响了账本设置", err)
	}
}
