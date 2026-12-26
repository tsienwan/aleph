package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func submitReceipt(t *testing.T, h *harness, key string, in store.BillInput, want int) store.BillResult {
	t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	rec := billRequest(h, "POST", billCapturePath, string(b), key, nil)
	var out store.BillResult
	if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("收到 %d %s", rec.Code, rec.Body)
	}
	return out
}

func TestCaptureBillEndToEnd(t *testing.T) {
	h := newBillHarness(t)
	key, id := billPair(t, h)
	other, _ := billPair(t, h)
	view := func(count int) store.Ledger {
		t.Helper()
		rec := billRequest(h, "GET", "/api/v1/ledger", "", "", h.cookie)
		var book store.Ledger
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &book) != nil || len(book.Entries) != count || strings.Contains(rec.Body.String(), "captures") || strings.Contains(rec.Body.String(), "193726481") {
			t.Fatalf("账本不符合预期 %s", rec.Body)
		}
		return book
	}
	auto := store.BillInput{Text: "微信支付\n支付成功\n¥ 35.20\n商家名称：松林超市\n订单号：193726481"}
	first := submitReceipt(t, h, key, auto, 200)
	if first.Status != "saved" || first.Ticket != "" || !strings.Contains(first.Message, "-35.20") {
		t.Fatal(first)
	}
	if got := view(1).Entries[0]; got.Payment != "wechat" || got.Cents != 3520 || got.Type != "expense" || got.Merchant != "松林超市" {
		t.Fatal(got)
	}
	if got := submitReceipt(t, h, other, store.BillInput{Text: "19:03\n" + auto.Text}, 200); got.Status != "duplicate" {
		t.Fatal(got)
	}
	// 同额不同交易号可以连续记账。
	another := store.BillInput{Text: strings.Replace(auto.Text, "193726481", "193726482", 1)}
	if got := submitReceipt(t, h, key, another, 200); got.Status != "saved" {
		t.Fatal(got)
	}
	if got := submitReceipt(t, h, key, store.BillInput{Text: "微信支付\n支付成功\n实付 35.20 元\n商家名称：松林超市"}, 200); got.Status != "review" {
		t.Fatal(got)
	}
	uncertain := store.BillInput{Text: "转账成功\n¥300"}
	question := submitReceipt(t, h, key, uncertain, 200)
	if question.Status != "review" || question.Ticket == "" {
		t.Fatal(question)
	}
	view(2)
	answer := store.BillInput{Ticket: question.Ticket, Answer: "+300.00"}
	submitReceipt(t, h, other, answer, 409)
	for _, bad := range []string{"", "300", "-0", "+0.001", "-1e8", "+100 2026-02-29", "-1; +7"} {
		submitReceipt(t, h, key, store.BillInput{Ticket: question.Ticket, Answer: bad}, 400)
	}
	view(2)
	if got := submitReceipt(t, h, key, answer, 200); got.Status != "saved" || !strings.Contains(got.Message, "+300.00") {
		t.Fatal(got)
	}
	if got := submitReceipt(t, h, key, answer, 200); got.Status != "duplicate" {
		t.Fatal(got)
	}
	book := view(3)
	if book.Entries[0].Cents != 30000 || book.Entries[0].Type != "income" {
		t.Fatal(book.Entries[0])
	}
	if err := h.st.DeleteLedgerEntry(book.Entries[0].ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := submitReceipt(t, h, key, answer, 200); got.Status != "duplicate" {
		t.Fatal(got)
	}
	view(2)
	bytes, err := os.ReadFile(filepath.Join(h.st.Dir(), "ledger.json"))
	if err != nil || strings.Contains(string(bytes), "松林") || strings.Contains(string(bytes), "193726481") || strings.Contains(string(bytes), key) {
		t.Fatal("账本保存了明文")
	}
	// 重启不丢配对和去重信息，但待确认请求不会落盘。
	current, err := store.Open(h.st.Dir(), "")
	if err != nil {
		t.Fatal(err)
	}
	o := h.au.o
	o.Store = current
	h.au, h.su, h.h = build(o)
	submitReceipt(t, h, key, answer, 409)
	if got := submitReceipt(t, h, key, auto, 200); got.Status != "duplicate" {
		t.Fatal(got)
	}
	view(2)
	verifyNow(h)
	if rec := billRequest(h, "DELETE", "/api/v1/auth/sessions/"+id, "", "", h.cookie); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	submitReceipt(t, h, key, auto, 401)
}

func TestCaptureBillRejectsUnsupportedInput(t *testing.T) {
	h := newBillHarness(t)
	key, _ := billPair(t, h)
	for _, raw := range []string{`{}`, `{"text":null}`, `{"text":"  "}`, `{"text":"x","answer":"+8"}`, `{"ticket":"x","text":"a"}`, `{"text":"x","image":"data:"}`, `{"text":"a","type":"expense"}`, `{"text":"x"}{}`, fmt.Sprintf(`{"text":%q}`, strings.Repeat("x", 4097))} {
		if rec := billRequest(h, "POST", billCapturePath, raw, key, nil); rec.Code != 400 {
			t.Fatal(rec.Code)
		}
	}
}

func TestCaptureBillParallel(t *testing.T) {
	h := newBillHarness(t)
	key, _ := billPair(t, h)
	other, _ := billPair(t, h)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			k := key
			if i%2 == 0 {
				k = other
			}
			rec := billRequest(h, "POST", billCapturePath, `{"text":"支付宝\n付款成功 ¥25"}`, k, nil)
			if rec.Code != 200 || (!strings.Contains(rec.Body.String(), `"saved"`) && !strings.Contains(rec.Body.String(), `"duplicate"`)) {
				t.Errorf("并发提交失败 %s", rec.Body)
			}
		})
	}
	wg.Wait()
	book, err := h.st.ViewLedger(time.Now())
	if err != nil || len(book.Entries) != 1 || book.Entries[0].Cents != 2500 {
		t.Fatalf("重复保存 %+v %v", book.Entries, err)
	}
}
