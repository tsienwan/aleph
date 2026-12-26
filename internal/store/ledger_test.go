package store

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func ledgerFixture(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testExpense(day string, cents int64) LedgerEntry {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	id := fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	return LedgerEntry{ID: id, Type: "expense", Date: day, Cents: cents, Category: "food", Merchant: "松林小铺", Payment: "wechat", Account: "balance"}
}

func TestLedgerV1Migration(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// 用旧版原始格式构造，不能借用新版结构序列化。
	legacy := []byte(`{
		"entries":[{"id":"12345678-1234-4321-8abc-def012345678","date":"2024-02-29","cents":123,"merchant":"示例商店","category":"food","payment":"card","account":"credit"}],
		"prefs":{"period":"monthly","zone":"UTC","agent":"[\"helper\"]"},
		"reports":[{"from":"2024-02-01","to":"2024-02-29","cents":123,"count":1,"categories":{"food":123}}],
		"shortcuts":{"today":{"agent":"[\"planner\"]","link":""}},
		"deleted":["22345678-1234-4321-8abc-def012345678"]
	}`)
	path := filepath.Join(s.Dir(), "ledger.json")
	key := s.ledger.key
	nonce := make([]byte, key.NonceSize())
	rand.Read(nonce)
	raw, err := json.Marshal(ledgerFile{Version: 1, Cipher: key.Seal(nonce, nonce, legacy, []byte("aleph-ledger:1"))})
	must(err)
	must(os.WriteFile(path, raw, 0600))
	// 模拟临时文件创建失败，旧文件不能丢失，下一次仍可继续迁移。
	must(os.Mkdir(path+".tmp", 0700))
	if s.RefreshLedger(now) == nil {
		t.Fatal("迁移写入失败时应报错")
	}
	before, err := os.ReadFile(path)
	must(err)
	if !bytes.Equal(before, raw) {
		t.Fatal("迁移失败时改写了旧账本")
	}
	must(os.Remove(path + ".tmp"))
	must(s.RefreshLedger(now))
	after, err := os.ReadFile(path)
	must(err)
	var f ledgerFile
	must(json.Unmarshal(after, &f))
	if f.Version != 2 || bytes.Contains(after, []byte("示例商店")) {
		t.Fatal("未写入加密的新版账本")
	}
	s, err = Open(s.Dir(), "")
	must(err)
	d, err := s.ViewLedger(now)
	must(err)
	want := LedgerEntry{ID: "12345678-1234-4321-8abc-def012345678", Type: "expense", Date: "2024-02-29", Cents: 123, Merchant: "示例商店", Category: "food", Payment: "card", Account: "credit"}
	if len(d.Entries) != 1 || d.Entries[0] != want || len(d.Reports) != 1 || d.Reports[0].IncomeCategories == nil ||
		d.Reports[0].IncomeCount != 0 || d.Reports[0].Categories["food"] != 123 || d.Prefs.Period != "monthly" || d.Prefs.Zone != "UTC" {
		t.Fatal("旧支出或月报没有正确迁移")
	}
	items, err := s.Shortcuts()
	must(err)
	if items["bill"].Agent != `["helper"]` || items["today"].Agent != `["planner"]` {
		t.Fatal("迁移丢失了快捷指令接收人")
	}
	must(s.AddLedgerEntry(want, now))
	again, err := os.ReadFile(path)
	must(err)
	if !bytes.Equal(after, again) {
		t.Fatal("重启或重试不应重复迁移")
	}
	want.ID = "22345678-1234-4321-8abc-def012345678"
	if !errors.Is(s.AddLedgerEntry(want, now), ErrLedgerConflict) {
		t.Fatal("迁移后丢失了删除记录")
	}
	income := testExpense("2024-02-29", 456)
	income.Type, income.Category = "income", "other"
	must(s.AddLedgerEntry(income, now))
	after, err = os.ReadFile(path)
	must(err)
	must(json.Unmarshal(after, &f))
	n := key.NonceSize()
	if _, err := key.Open(nil, f.Cipher[:n], f.Cipher[n:], []byte("aleph-ledger:1")); err == nil {
		t.Fatal("旧格式可读到新版收入")
	}
	f.Version = 1
	downgraded, err := json.Marshal(f)
	must(err)
	must(os.WriteFile(path, downgraded, 0600))
	if _, err := s.ViewLedger(now); !errors.Is(err, errLedgerUnreadable) {
		t.Fatal("误读了版本被修改的账本")
	}
}

func TestLedgerIncomeReports(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC) // 周一和月初重合
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p := LedgerPrefs{Period: "weekly", Zone: "UTC"}
	must(s.SetLedgerPrefs(p, now))
	expense := testExpense("2024-03-25", 75)
	expense.Category = "other"
	first, last, salary, current := testExpense("2024-03-01", 200), testExpense("2024-03-31", 75), testExpense("2024-03-25", 300), testExpense("2024-04-01", 999)
	for _, e := range []*LedgerEntry{&first, &last, &salary, &current} {
		e.Type, e.Category = "income", "other"
	}
	first.Category = "bonus"
	salary.Category, salary.Payment = "salary", "bank_transfer"
	for _, e := range []LedgerEntry{current, expense, first, salary, last, last} {
		must(s.AddLedgerEntry(e, now))
	}
	changed := last
	changed.Type = "expense"
	if !errors.Is(s.AddLedgerEntry(changed, now), ErrLedgerConflict) {
		t.Fatal("同一编号不能改变收支方向")
	}
	check := func(want LedgerReport) {
		t.Helper()
		data, err := s.ViewLedger(now)
		must(err)
		if len(data.Reports) == 0 || !sameReport(data.Reports[0], want) {
			t.Fatalf("收支统计不一致：%+v", data.Reports)
		}
	}
	want := LedgerReport{
		From: "2024-03-25", To: "2024-03-31", Cents: 75, Count: 1, Categories: map[string]int64{"other": 75},
		IncomeCents: 375, IncomeCount: 2, IncomeCategories: map[string]int64{"salary": 300, "other": 75},
	}
	check(want)
	p.Period = "monthly"
	must(s.SetLedgerPrefs(p, now))
	want.From, want.IncomeCents, want.IncomeCount = "2024-03-01", 575, 3
	want.IncomeCategories["bonus"] = 200
	check(want)
	must(s.DeleteLedgerEntry(last.ID, now))
	want.IncomeCents, want.IncomeCount = 500, 2
	delete(want.IncomeCategories, "other")
	check(want)
	must(s.DeleteLedgerEntry(expense.ID, now))
	want.Cents, want.Count, want.Categories = 0, 0, map[string]int64{}
	check(want)
	var err error
	s, err = Open(s.Dir(), "")
	must(err)
	must(s.RefreshLedger(now))
	check(want)
}

func TestLedgerWeekly(t *testing.T) {
	s := ledgerFixture(t)
	// 上海时间周日 23:59:59，跨年周的最后一秒。
	now := time.Date(2027, 1, 3, 15, 59, 59, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p := LedgerPrefs{Agent: `{"profile":"helper"}`, Period: "weekly", Zone: "Asia/Shanghai"}
	must(s.SetLedgerPrefs(p, now))
	a, b, c, d := testExpense("2026-12-28", 101), testExpense("2027-01-03", 101), testExpense("2027-01-03", 1), testExpense("2026-12-27", 30)
	c.Category = "transport"
	for _, e := range []LedgerEntry{b, d, a, c} {
		must(s.AddLedgerEntry(e, now))
	}
	must(s.AddLedgerEntry(b, now))
	data, err := s.ViewLedger(now)
	must(err)
	if len(data.Entries) != 4 || data.Entries[0] != c || data.Entries[1] != b || len(data.Reports) != 1 || data.Reports[0].Cents != 30 {
		t.Fatalf("排序、重试或周界不正确：%+v", data)
	}
	now = now.Add(time.Second)
	must(s.RefreshLedger(now))
	// 不调查询接口，直接检查后台已经写好的报告。
	disk, err := s.readLedger()
	must(err)
	want := LedgerReport{From: "2026-12-28", To: "2027-01-03", Count: 3, Cents: 203, Categories: map[string]int64{"food": 202, "transport": 1}}
	if len(disk.Reports) != 2 || !sameReport(disk.Reports[0], want) {
		t.Fatalf("周报未按时生成：%+v", disk.Reports)
	}
	file := filepath.Join(s.Dir(), "ledger.json")
	first, err := os.ReadFile(file)
	must(err)
	for _, word := range []string{a.Merchant, a.Date, a.ID, "helper", "transport", "weekly"} {
		if bytes.Contains(first, []byte(word)) {
			t.Fatal("账本存在未加密数据")
		}
	}
	s, err = Open(s.Dir(), "")
	must(err)
	must(s.RefreshLedger(now))
	must(s.SetLedgerPrefs(p, now))
	again, err := os.ReadFile(file)
	must(err)
	if !bytes.Equal(first, again) {
		t.Fatal("重启或重复设置不应重新写入")
	}
	must(s.DeleteLedgerEntry(c.ID, now))
	must(s.DeleteLedgerEntry(c.ID, now))
	if !errors.Is(s.AddLedgerEntry(c, now), ErrLedgerConflict) {
		t.Fatal("删除后延迟送达的重试不能让旧记录重新出现")
	}
	data, err = s.ViewLedger(now)
	must(err)
	if data.Prefs != p || data.Reports[0].Cents != 202 || data.Reports[0].Count != 2 || len(data.Reports[0].Categories) != 1 {
		t.Fatalf("删除未同步修正报告：%+v", data)
	}
	must(s.AddLedgerEntry(testExpense("2027-01-02", 99), now))
	data, err = s.ViewLedger(now)
	must(err)
	if data.Reports[0].Cents != 301 {
		t.Fatal("补录未同步修正报告")
	}
}

func TestLedgerCalendar(t *testing.T) {
	s := ledgerFixture(t)
	// 美国西部跨夏令时的周只有 167 小时。
	now := time.Date(2024, 3, 11, 6, 59, 59, 0, time.UTC)
	p := LedgerPrefs{Period: "weekly", Zone: "America/Los_Angeles"}
	if err := s.SetLedgerPrefs(p, now); err != nil {
		t.Fatal(err)
	}
	for _, e := range []LedgerEntry{testExpense("2024-02-29", 6), testExpense("2024-03-01", 9), testExpense("2024-03-10", 1)} {
		if err := s.AddLedgerEntry(e, now); err != nil {
			t.Fatal(err)
		}
	}
	check := func(at time.Time, n int, from, to string, cents int64) {
		t.Helper()
		d, err := s.ViewLedger(at)
		if err != nil || len(d.Reports) != n || n > 0 && (d.Reports[0].From != from || d.Reports[0].To != to || d.Reports[0].Cents != cents) {
			t.Fatalf("周期错误：%+v %v", d.Reports, err)
		}
	}
	check(now, 1, "2024-02-26", "2024-03-03", 15)
	now = now.Add(time.Second)
	check(now, 2, "2024-03-04", "2024-03-10", 1)
	p.Period = "monthly"
	if err := s.SetLedgerPrefs(p, now); err != nil {
		t.Fatal(err)
	}
	check(now, 1, "2024-02-01", "2024-02-29", 6)
	april := time.Date(2024, 4, 1, 7, 0, 0, 0, time.UTC)
	check(april, 2, "2024-03-01", "2024-03-31", 10)
	after := april.AddDate(2, 0, 0)
	check(after, 12, "2026-03-01", "2026-03-31", 0)
	p.Period = "off"
	if err := s.SetLedgerPrefs(p, after); err != nil {
		t.Fatal(err)
	}
	check(after, 0, "", "", 0)
}

func TestLedgerValidation(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Now()
	e := testExpense("2024-02-29", maxLedgerCents)
	e.Merchant = strings.Repeat("店", 120)
	if err := s.AddLedgerEntry(e, now); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*LedgerEntry){
		func(x *LedgerEntry) { x.ID = "bad" }, func(x *LedgerEntry) { x.Date = "2023-02-29" }, func(x *LedgerEntry) { x.Date = "2024-12-3" },
		func(x *LedgerEntry) { x.Cents = 0 }, func(x *LedgerEntry) { x.Cents = -1 }, func(x *LedgerEntry) { x.Cents++ },
		func(x *LedgerEntry) { x.Merchant += "店" }, func(x *LedgerEntry) { x.Merchant = "店\n铺" },
		func(x *LedgerEntry) { x.Account = "" }, func(x *LedgerEntry) { x.Payment = "bad" }, func(x *LedgerEntry) { x.Category = "bad" },
		func(x *LedgerEntry) { x.Type = "" }, func(x *LedgerEntry) { x.Type = "unknown" }, func(x *LedgerEntry) { x.Payment = "bank_transfer" },
	} {
		bad := e
		edit(&bad)
		if !errors.Is(s.AddLedgerEntry(bad, now), ErrLedgerInvalid) {
			t.Fatal("放过了无效记录")
		}
	}
	for _, category := range []string{"salary", "bonus", "freelance", "business", "investment", "gift", "refund", "transfer", "other"} {
		entry := e
		entry.Category = category
		if entry.valid() != (category == "other") {
			t.Fatal("仅其他分类可同时用于收入和支出", category)
		}
		entry.Type = "income"
		for _, payment := range []string{"alipay", "wechat", "card", "paypal", "cash", "other", "bank_transfer"} {
			entry.Payment = payment
			if !entry.valid() {
				t.Fatal("拒绝了合法收入", category, payment)
			}
		}
	}
	for _, category := range []string{"food", "transport", "shopping", "home", "fun", "health", "bad"} {
		entry := e
		entry.Type, entry.Category = "income", category
		if entry.valid() {
			t.Fatal("接受了无效收入分类", category)
		}
	}
	for _, bad := range []LedgerPrefs{
		{Period: "daily", Zone: "UTC"}, {Period: "off", Zone: "Local"}, {Period: "weekly", Zone: "../invalid"},
		{Period: "monthly", Zone: "UTC", Agent: "not-json"}, {Period: "monthly", Zone: "UTC", Agent: strings.Repeat("a", 2049)},
	} {
		if !errors.Is(s.SetLedgerPrefs(bad, now), ErrLedgerInvalid) {
			t.Fatal("放过了无效设置")
		}
	}
	e.Cents--
	if !errors.Is(s.AddLedgerEntry(e, now), ErrLedgerConflict) {
		t.Fatal("不能用同一编号改写一笔支出")
	}
}

func TestLedgerConcurrentAndDamaged(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Now()
	var wg sync.WaitGroup
	for i := range 8 {
		e := testExpense("2024-02-29", int64(i+1))
		for range 3 {
			wg.Go(func() {
				if err := s.AddLedgerEntry(e, now); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	d, err := s.ViewLedger(now)
	if err != nil || len(d.Entries) != 8 {
		t.Fatalf("并发丢失或重复：%d %v", len(d.Entries), err)
	}
	path := filepath.Join(s.Dir(), "ledger.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f ledgerFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	future := f
	future.Version++
	unknown, err := json.Marshal(future)
	if err != nil {
		t.Fatal(err)
	}
	f.Cipher[len(f.Cipher)-1] ^= 1
	damaged, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{damaged, unknown} {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ViewLedger(now); err == nil {
			t.Fatal("不能读取损坏的账本")
		}
		if err := s.DeleteLedgerEntry(d.Entries[0].ID, now); err == nil {
			t.Fatal("不能重置损坏的账本")
		}
		if left, err := os.ReadFile(path); err != nil || !bytes.Equal(left, raw) {
			t.Fatal("损坏的账本被覆盖")
		}
	}
	// 新版文件若缺少方向，不能照搬旧页面提交时的默认值。
	for _, kind := range []string{"", "unknown"} {
		d.Entries[0].Type = kind
		if err := s.writeLedger(ledgerData{Ledger: d}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ViewLedger(now); !errors.Is(err, errLedgerUnreadable) {
			t.Fatal("把无效方向当作支出")
		}
	}
}

func TestLedgerShortcutFirstWriter(t *testing.T) {
	s := ledgerFixture(t)
	for _, id := range []string{"bill", "notes"} {
		var wg sync.WaitGroup
		results := make(chan string, 6)
		for i := range 6 {
			wg.Go(func() {
				agent := fmt.Sprintf(`["helper-%d"]`, i)
				err := s.UpdateShortcut(id, &agent, nil, true, time.Now())
				if err == nil {
					results <- agent
				} else if !errors.Is(err, ErrLedgerConflict) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		close(results)
		if len(results) != 1 {
			t.Fatal("并发指定时只能有一个成功", id)
		}
		items, err := s.Shortcuts()
		if err != nil || items[id].Agent != <-results {
			t.Fatal("已有接收人被覆盖", id, err)
		}
	}
}
