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

func TestLedgerRoutes(t *testing.T) {
	h := newBare(t)
	const path = "/api/v1/ledger"
	const entry = `{"id":"12345678-1234-4321-8abc-def012345678","date":"2024-02-29","cents":123,"merchant":"示例商店","category":"food","account":"credit","payment":"card"}`
	const prefs = `{"period":"monthly","zone":"Asia/Shanghai","agent":"[\"hermes\",\"demo\"]"}`
	const del = path + "/12345678-1234-4321-8abc-def012345678"
	call := func(method, target, body string, want int, code string) string {
		t.Helper()
		rec := h.do(method, target, body)
		if rec.Code != want || !strings.Contains(rec.Body.String(), code) || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	for method, target := range map[string]string{"GET": path, "POST": path, "DELETE": del, "PUT": path + "/prefs"} {
		call(method, target, "", http.StatusUnauthorized, "unauthorized")
	}
	login(h)
	raw := call("GET", path, "", 200, "")
	if !strings.Contains(raw, `"entries":[]`) || !strings.Contains(raw, `"reports":[]`) || !strings.Contains(raw, `"period":"off"`) {
		t.Fatal(raw)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8660"+path, strings.NewReader(entry))
	r.Header.Set("Origin", "https://example.com")
	r.AddCookie(h.cookie)
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal("允许了跨源记账")
	}
	call("POST", path, entry+entry, 400, "bad_request")
	call("POST", path, strings.Replace(entry, "123,", "1.23,", 1), 400, "bad_request")
	call("POST", path, strings.Replace(entry, `"merchant"`, `"image"`, 1), 400, "bad_request")
	call("POST", path, strings.Replace(entry, "2024-02-29", "2023-02-29", 1), 400, "ledger_invalid")
	call("PUT", path+"/prefs", strings.Replace(prefs, "Asia/Shanghai", "bad-zone", 1), 400, "ledger_invalid")
	call("DELETE", path+"/abc", "", 400, "ledger_invalid")
	call("PUT", path+"/prefs", prefs, 200, "ok")
	call("POST", path, entry, 200, "ok")
	call("POST", path, `{"type":"expense",`+entry[1:], 200, "ok")
	call("POST", path, entry, 200, "ok")
	for _, invalid := range []string{`null`, `""`, `"unknown"`, `"income"`} {
		call("POST", path, `{"type":`+invalid+`,`+entry[1:], 400, "ledger_invalid")
	}
	call("POST", path, strings.Replace(entry, "123,", "124,", 1), 409, "ledger_conflict")
	var data store.Ledger
	if err := json.Unmarshal([]byte(call("GET", path, "", 200, `"type":"expense"`)), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Entries) != 1 || data.Entries[0].Cents != 123 || data.Prefs.Agent != `["hermes","demo"]` || len(data.Reports) < 1 {
		t.Fatalf("账本不一致：%+v", data)
	}
	const income = `{"id":"22345678-1234-4321-8abc-def012345678","type":"income","date":"2024-03-01","cents":999,"merchant":"示例付款方","category":"salary","account":"debit","payment":"bank_transfer"}`
	call("POST", path, strings.Replace(income, `"type":"income",`, "", 1), 400, "ledger_invalid")
	call("POST", path, income, 200, "ok")
	call("POST", path, income, 200, "ok")
	call("POST", path, strings.Replace(income, "22345678", "12345678", 1), 409, "ledger_conflict")
	raw = call("GET", path, "", 200, `"type":"income"`)
	if err := json.Unmarshal([]byte(raw), &data); err != nil || len(data.Entries) != 2 ||
		data.Entries[0].Type != "income" || data.Entries[1].Type != "expense" ||
		!strings.Contains(raw, `"income_categories":`) || !strings.Contains(raw, `"income_count":`) || !strings.Contains(raw, `"income_cents":`) {
		t.Fatal("接口未明确区分收支或重试重复记账", err)
	}
	call("DELETE", strings.Replace(del, "12345678", "22345678", 1), "", 200, "ok")
	call("POST", path, income, 409, "ledger_conflict")
	call("DELETE", del, "", 200, "ok")
	call("DELETE", del, "", 200, "ok")
	call("POST", path, entry, 409, "ledger_conflict")
	if got := call("GET", path, "", 200, `"entries":[]`); strings.Contains(got, "示例商店") || strings.Contains(got, "12345678") {
		t.Fatal("删除后还返回明细或编号")
	}
	if err := os.WriteFile(filepath.Join(h.dir, "ledger.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := call("GET", path, "", 500, "ledger_unavailable"); strings.Contains(got, h.dir) {
		t.Fatal("错误不应返回存储路径")
	}
}
