package store

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // 容器里不一定装了时区数据库。
	"unicode"
	"unicode/utf8"
)

// 账本只在本机使用，不放进配置、云端备份、聊天或推送。商户、金融管家和统计一起加密。
type ledgerStore struct {
	key       cipher.AEAD
	mu        sync.Mutex
	next      time.Time // 下次需要检查的时间。记账或改设置时总是重新计算。
	billCalls []time.Time
	reviews   map[string]billReview // 只存等待手机确认的字段，重启后失效。
}

const (
	maxLedgerEntries = 50_000
	maxLedgerCents   = 99_999_999_999 // 所有记录求和也在浏览器的安全整数范围内。
	ledgerVersion    = 2
	ledgerAAD        = "aleph-ledger:2"
)

var (
	ErrLedgerInvalid    = errors.New("请检查金额、日期、分类或账本设置。")
	ErrLedgerConflict   = errors.New("记录或助手设置已有变化，请刷新后重试。")
	ErrLedgerFull       = errors.New("账本已满，最多保存 5 万笔记录。")
	errLedgerUnreadable = errors.New("账本无法读取，或由更新版本写入")
	ledgerEntryID       = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
	ledgerZone          = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$`)
)

// LedgerEntry 是一笔人民币收支。金额始终用正整数分，收入或支出由 Type 决定。
type LedgerEntry struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Date     string `json:"date"`
	Cents    int64  `json:"cents"`
	Category string `json:"category"`
	Merchant string `json:"merchant"` // 收入时为付款方或备注
	Payment  string `json:"payment"`
	Account  string `json:"account"`
}

func (e LedgerEntry) valid() bool {
	var categories []string
	switch e.Type {
	case "expense":
		categories = []string{"food", "transport", "shopping", "home", "fun", "health", "other"}
	case "income":
		categories = []string{"salary", "bonus", "freelance", "business", "investment", "gift", "refund", "transfer", "other"}
	default:
		return false
	}
	day, err := time.Parse(time.DateOnly, e.Date)
	return err == nil && day.Year() > 0 && ledgerEntryID.MatchString(e.ID) && e.Cents > 0 && e.Cents <= maxLedgerCents &&
		utf8.RuneCountInString(e.Merchant) <= 120 && strings.IndexFunc(e.Merchant, unicode.IsControl) < 0 &&
		slices.Contains(categories, e.Category) &&
		(e.Type == "income" && e.Payment == "bank_transfer" || slices.Contains([]string{"alipay", "wechat", "card", "paypal", "cash", "other"}, e.Payment)) &&
		slices.Contains([]string{"debit", "credit", "balance", "other", "unknown"}, e.Account)
}

type LedgerPrefs struct {
	Agent  string `json:"agent"` // 空串表示主助手。只供界面恢复选择，不能当地址或授权。
	Period string `json:"period"`
	Zone   string `json:"zone"`
}

func (p LedgerPrefs) location() (*time.Location, error) {
	if p.Period != "off" && p.Period != "weekly" && p.Period != "monthly" ||
		len(p.Zone) > 100 || p.Zone == "Local" || !ledgerZone.MatchString(p.Zone) || !validShortcutAgent(p.Agent) {
		return nil, ErrLedgerInvalid
	}
	loc, err := time.LoadLocation(p.Zone)
	if err != nil {
		return nil, ErrLedgerInvalid
	}
	return loc, nil
}

// LedgerReport 的首尾两天都计入。保留原来的支出字段，收入单独统计，两个方向不抵消。
type LedgerReport struct {
	From             string           `json:"from"`
	To               string           `json:"to"`
	Cents            int64            `json:"cents"`
	Count            int              `json:"count"`
	Categories       map[string]int64 `json:"categories"`
	IncomeCents      int64            `json:"income_cents"`
	IncomeCount      int              `json:"income_count"`
	IncomeCategories map[string]int64 `json:"income_categories"`
}

type Ledger struct {
	Entries []LedgerEntry  `json:"entries"`
	Prefs   LedgerPrefs    `json:"prefs"`
	Reports []LedgerReport `json:"reports"`
}

type ledgerData struct {
	Ledger
	Captures  map[string]billMark     `json:"captures,omitempty"` // 与账目一起加密，永不随账本返回。
	upgraded  bool                    // 已迁移旧数据，下一次核算时连同报表原子写入
	Shortcuts map[string]ShortcutItem `json:"shortcuts,omitempty"`
	Deleted   []string                `json:"deleted,omitempty"` // 只留近期删掉的随机编号，延迟的重试不会让已删记录重新出现。
}

type ledgerFile struct {
	Version int    `json:"version"`
	Cipher  []byte `json:"cipher"`
}

func (s *Store) readLedger() (ledgerData, error) {
	var d ledgerData
	b, err := os.ReadFile(filepath.Join(s.Dir(), "ledger.json"))
	if errors.Is(err, os.ErrNotExist) {
		d.Entries = []LedgerEntry{}
		d.Reports = []LedgerReport{}
		d.Prefs = LedgerPrefs{Period: "off", Zone: "Asia/Shanghai"}
		return d, nil
	}
	if err != nil {
		return d, err
	}
	var f ledgerFile
	key := s.ledger.key
	n := key.NonceSize()
	if json.Unmarshal(b, &f) != nil || (f.Version != 1 && f.Version != ledgerVersion) || len(f.Cipher) < n {
		return d, errLedgerUnreadable
	}
	// 版本号也参与认证，旧版不能把新账本里的收入当作支出。
	aad := ledgerAAD
	if f.Version == 1 {
		aad = "aleph-ledger:1"
	}
	plain, err := key.Open(nil, f.Cipher[:n], f.Cipher[n:], []byte(aad))
	if err != nil || json.Unmarshal(plain, &d) != nil || d.Entries == nil || d.Reports == nil {
		return ledgerData{}, errLedgerUnreadable
	}
	if f.Version == 1 {
		for i := range d.Entries {
			if d.Entries[i].Type != "" {
				return ledgerData{}, errLedgerUnreadable
			}
			d.Entries[i].Type = "expense"
		}
		d.upgraded = true
	}
	for _, e := range d.Entries {
		if !e.valid() {
			return ledgerData{}, errLedgerUnreadable
		}
	}
	return d, nil
}

func (s *Store) writeLedger(d ledgerData) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	key := s.ledger.key
	nonce := make([]byte, key.NonceSize())
	rand.Read(nonce)
	data, err := json.Marshal(ledgerFile{Version: ledgerVersion, Cipher: key.Seal(nonce, nonce, b, []byte(ledgerAAD))})
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.Dir(), "ledger.json"), data)
}

// reportPeriods 只取已经结束的周一到周日或自然月。先按账本时区取今天，
// 再用日历推算边界，不用固定的小时数，避免受夏令时影响。
func (d *ledgerData) reportPeriods(today time.Time) []LedgerReport {
	out := []LedgerReport{}
	if d.Prefs.Period == "off" {
		return out
	}
	y, m, day := today.Date()
	end := time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
	months, days := 0, -7
	if d.Prefs.Period == "monthly" {
		months, days = -1, 0
		end = end.AddDate(0, 0, 1-day)
	} else {
		end = end.AddDate(0, 0, -(int(end.Weekday())+6)%7)
	}
	// 最新的在前，跨过的空档也补上。首次开启时至少给出上一期。
	i := 0
	for len(out) < 12 {
		start := end.AddDate(0, months, days)
		r := LedgerReport{
			From: start.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly),
			Categories: map[string]int64{}, IncomeCategories: map[string]int64{},
		}
		for i < len(d.Entries) && d.Entries[i].Date >= r.From {
			e := d.Entries[i]
			i++
			if e.Date > r.To {
				continue
			}
			if e.Type == "income" {
				r.IncomeCents += e.Cents
				r.IncomeCount++
				r.IncomeCategories[e.Category] += e.Cents
			} else {
				r.Cents += e.Cents
				r.Count++
				r.Categories[e.Category] += e.Cents
			}
		}
		out = append(out, r)
		if i == len(d.Entries) {
			break
		}
		end = start
	}
	return out
}

func sameReport(a, b LedgerReport) bool {
	return a.From == b.From && a.To == b.To &&
		a.Count == b.Count && a.Cents == b.Cents && maps.Equal(a.Categories, b.Categories) &&
		a.IncomeCount == b.IncomeCount && a.IncomeCents == b.IncomeCents && maps.Equal(a.IncomeCategories, b.IncomeCategories)
}

// ledgerUpdate 在同一把锁里读、改、重算和写盘。写失败不会留下只改了一半的账本。
// 分钟检查平时只看内存中的时间，到期或重启才读盘。补录和删除会同步修正已出的报告。
func (s *Store) ledgerUpdate(now time.Time, background bool, edit func(*ledgerData) (bool, error)) (Ledger, error) {
	l := &s.ledger
	l.mu.Lock()
	defer l.mu.Unlock()
	return s.ledgerUpdateLocked(now, background, edit)
}

func (s *Store) ledgerUpdateLocked(now time.Time, background bool, edit func(*ledgerData) (bool, error)) (Ledger, error) {
	l := &s.ledger
	if background && now.Before(l.next) {
		return Ledger{}, nil
	}
	d, err := s.readLedger()
	if err != nil {
		return Ledger{}, err
	}
	changed := false
	if edit != nil {
		if changed, err = edit(&d); err != nil {
			return Ledger{}, err
		}
	}
	loc, err := d.Prefs.location()
	if err != nil {
		return Ledger{}, err
	}
	today := now.In(loc)
	reports := d.reportPeriods(today)
	if d.upgraded || changed || !slices.EqualFunc(d.Reports, reports, sameReport) {
		d.Reports = reports
		if err := s.writeLedger(d); err != nil {
			return Ledger{}, err
		}
	}
	y, m, day := today.Date()
	l.next = time.Date(y, m, day+1, 0, 0, 0, 0, loc)
	return d.Ledger, nil
}

func (s *Store) ViewLedger(now time.Time) (Ledger, error) {
	d, err := s.ledgerUpdate(now, false, nil)
	d.Prefs.Agent = s.visibleShortcutAgent(d.Prefs.Agent)
	return d, err
}

func (s *Store) RefreshLedger(now time.Time) error {
	_, err := s.ledgerUpdate(now, true, nil)
	return err
}

func (s *Store) AddLedgerEntry(e LedgerEntry, now time.Time) error {
	e.ID = strings.ToLower(e.ID)
	e.Merchant = strings.TrimSpace(e.Merchant)
	if !e.valid() {
		return ErrLedgerInvalid
	}
	_, err := s.ledgerUpdate(now, false, func(d *ledgerData) (bool, error) {
		return d.insertEntry(e)
	})
	return err
}

func (d *ledgerData) insertEntry(e LedgerEntry) (bool, error) {
	for _, it := range d.Entries {
		if it.ID == e.ID {
			if it == e {
				return false, nil
			}
			return false, ErrLedgerConflict
		}
	}
	if slices.Contains(d.Deleted, e.ID) {
		return false, ErrLedgerConflict
	}
	if len(d.Entries) >= maxLedgerEntries {
		return false, ErrLedgerFull
	}
	i := ledgerEntryIndex(d.Entries, e.Date)
	d.Entries = slices.Insert(d.Entries, i, e)
	return true, nil
}

func ledgerEntryIndex(entries []LedgerEntry, date string) int {
	i, _ := slices.BinarySearchFunc(entries, date, func(e LedgerEntry, s string) int { return strings.Compare(s, e.Date) })
	return i
}

func (s *Store) DeleteLedgerEntry(id string, now time.Time) error {
	id = strings.ToLower(id)
	if !ledgerEntryID.MatchString(id) {
		return ErrLedgerInvalid
	}
	_, err := s.ledgerUpdate(now, false, func(d *ledgerData) (bool, error) {
		i := slices.IndexFunc(d.Entries, func(e LedgerEntry) bool { return e.ID == id })
		if i < 0 {
			return false, nil
		}
		d.Entries = slices.Delete(d.Entries, i, i+1)
		d.Deleted = append(d.Deleted, id)
		if len(d.Deleted) > maxLedgerEntries {
			delete(d.Captures, d.Deleted[0])
			d.Deleted = d.Deleted[1:]
		}
		return true, nil
	})
	return err
}

func (s *Store) SetLedgerPrefs(p LedgerPrefs, now time.Time) error {
	_, err := s.ledgerUpdate(now, false, func(d *ledgerData) (bool, error) {
		chosen, err := s.chosenShortcutAgent(p.Agent, d.Prefs.Agent)
		if err != nil {
			return false, err
		}
		p.Agent = chosen
		changed := d.Prefs != p
		d.Prefs = p
		return changed, nil
	})
	return err
}
