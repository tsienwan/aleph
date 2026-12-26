package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 手机只能带入本次看到的文字，或者回答本设备刚收到的确认问题。
// 不接受账目编号、任意账目对象或客户端声称的识别置信度。
type BillInput struct {
	Text   string `json:"text"`
	Ticket string `json:"ticket"`
	Answer string `json:"answer"`
}

type BillResult struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Ticket  string `json:"ticket"`
}

var (
	ErrBillFrequent = errors.New("记账请求过于频繁，请稍后重试。")
	ErrBillSession  = errors.New("记账设备已退出。")
	ErrBillReview   = errors.New("确认已过期或不属于这台设备，请重新截屏。")
	ErrBillAnswer   = errors.New("请用正负号标明人民币收支，如 -12.50 或 +100。")
	billAmount      = regexp.MustCompile(`^([+-])([0-9]{1,9})(?:[.,]([0-9]{1,2}))?(?: +([0-9]{4}-[0-9]{2}-[0-9]{2}))?$`)
)

// 仅保留不可逆摘要。相同的交易号长期防重，缺少单号时不永久合并两笔同额交易。
type billMark struct {
	Reference string `json:"ref,omitempty"`
	OrderShop string `json:"order_shop,omitempty"`
	Content   string `json:"content"`
	At        int64  `json:"at"`
}

type billReview struct {
	session string
	expires time.Time
	mark    billMark
	entry   LedgerEntry
	reason  string
}

func billDigest(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// 商户订单号只在同一商户内唯一。交易单号由支付渠道发放，不依赖商户名。
// 两张截图只有一张识别出商户时，不因另一张缺少商户而重复记账。
func (m *billMark) setReference(text, ref string, entry LedgerEntry) {
	if ref == "" {
		return
	}
	kind := "trade"
	if id := tradeID.FindStringSubmatch(receiptText(text)); id == nil || id[1] != ref {
		kind = "order"
		m.OrderShop = billDigest(strings.ToLower(strings.Join(strings.Fields(entry.Merchant), "")))
	}
	if entry.Category == "refund" {
		kind = "refund:" + kind
	}
	m.Reference = billDigest(entry.Payment + ":" + kind + ":" + ref)
}

func newBillID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func billTotal(e LedgerEntry) string {
	sign := "-"
	if e.Type == "income" {
		sign = "+"
	}
	if e.Type == "" {
		sign = ""
	}
	if e.Cents <= 0 {
		return ""
	}
	return fmt.Sprintf("%s%d.%02d", sign, e.Cents/100, e.Cents%100)
}

func (r billReview) question() string {
	why := map[string]string{
		"ambiguous": "请确认只记录其中一笔", "amount": "金额不明确", "direction": "收支方向不明确", "date": "日期不明确",
		"currency": "币种不明确，请换算成人民币", "status": "请先核实交易是否完成",
		"duplicate": "可能重复，只有确实是另一笔才继续",
	}[r.reason]
	if why == "" {
		why = "请核对这笔交易"
	}
	if r.entry.Date == "" {
		why += "，请在金额后补上日期"
	}
	summary := strings.TrimSpace(r.entry.Date + " " + r.entry.Merchant + " " + billTotal(r.entry))
	return why + "。" + summary + "\n输入人民币金额，支出如 -25，收入如 +25。可在金额后加空格和日期 YYYY-MM-DD。取消不入账。"
}

func (r billReview) corrected(answer string) (LedgerEntry, error) {
	e := r.entry
	m := billAmount.FindStringSubmatch(strings.TrimSpace(strings.NewReplacer("＋", "+", "－", "-", "−", "-", "，", ",", "。", ".").Replace(answer)))
	if m == nil {
		return e, ErrBillAnswer
	}
	cents, _ := strconv.ParseInt(m[2]+(m[3] + "00")[:2], 10, 64)
	direction := "expense"
	if m[1] == "+" {
		direction = "income"
	}
	if e.Type != direction {
		e.Category = "other"
		if e.Payment == "bank_transfer" {
			e.Payment = "other"
		}
	}
	if m[4] != "" {
		e.Date = m[4]
	}
	e.Type, e.Cents = direction, cents
	if !e.valid() {
		return e, ErrBillAnswer
	}
	return e, nil
}

// 交易号和截屏内容独立判断。页面时钟、折扣提示变化时，疑似同一笔交给用户决定。
func (d *ledgerData) checkBill(mark billMark, e LedgerEntry) (duplicate, similar bool) {
	if _, ok := d.Captures[e.ID]; ok {
		return true, false
	}
	for _, old := range d.Captures {
		sameRef := mark.Reference != "" && mark.Reference == old.Reference &&
			(mark.OrderShop == "" || old.OrderShop == "" || mark.OrderShop == old.OrderShop)
		if sameRef ||
			mark.Content == old.Content && mark.At-old.At < 60 && old.At-mark.At <= 600 {
			return true, false
		}
	}
	if e.Cents > 0 {
		for _, old := range d.Entries {
			if e.Date < old.Date {
				continue
			}
			if e.Date > old.Date {
				break
			}
			if old.Cents != e.Cents || old.Type != e.Type {
				continue
			}
			other, fromPhone := d.Captures[old.ID]
			if !fromPhone {
				continue
			} // 受限设备不能探查网页手工输入的记录。
			if mark.Reference != "" && other.Reference != "" {
				continue
			}
			if e.Merchant == "" || old.Merchant == "" || strings.EqualFold(e.Merchant, old.Merchant) {
				return false, true
			}
		}
	}
	return false, false
}

func (s *Store) CaptureBill(session Session, in BillInput, now time.Time) (BillResult, error) {
	var result BillResult
	confirm := in.Ticket != ""
	if confirm && (in.Text != "" || len(in.Ticket) != 32 || len(in.Answer) > 80) ||
		!confirm && (strings.TrimSpace(in.Text) == "" || in.Answer != "" || utf8.RuneCountInString(in.Text) > 4096) {
		return result, ErrLedgerInvalid
	}
	// 先取账本锁，再取登录读锁。撤销返回时旧会话不会还有尚未写盘的请求。
	s.ledger.mu.Lock()
	defer s.ledger.mu.Unlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if active, ok := s.billSessionLocked(session.Hash, now.Unix()); !ok || active.ID != session.ID {
		return result, ErrBillSession
	}
	calls := s.ledger.billCalls
	for len(calls) > 0 && now.Sub(calls[0]) >= time.Minute {
		calls = calls[1:]
	}
	if len(calls) >= 30 {
		return result, ErrBillFrequent
	}
	s.ledger.billCalls = append(calls, now)
	_, err := s.ledgerUpdateLocked(now, false, func(d *ledgerData) (bool, error) {
		pending := s.ledger.reviews
		for k, v := range pending {
			if !now.Before(v.expires) {
				delete(pending, k)
			}
		}
		var draft billReview
		certain := false
		if confirm {
			var ok bool
			draft, ok = pending[in.Ticket]
			if !ok || draft.session != session.ID {
				return false, ErrBillReview
			}
		} else {
			loc, err := d.Prefs.location()
			if err != nil {
				return false, err
			}
			var ref string
			draft.entry, certain, draft.reason, ref = parseReceipt(in.Text, now.In(loc))
			draft.entry.ID = newBillID()
			draft.mark = billMark{Content: billDigest(strings.Join(strings.Fields(in.Text), " ")), At: now.Unix()}
			draft.mark.setReference(in.Text, ref, draft.entry)
			draft.session = session.ID
			draft.expires = now.Add(10 * time.Minute)
		}
		e := draft.entry
		// 用首次截屏时间核对。两次截屏一起等待时，较晚确认的那张不能再入一笔。
		duplicate, similar := d.checkBill(draft.mark, e)
		if duplicate {
			result = BillResult{Status: "duplicate", Message: "这笔交易已处理，未重复入账。"}
			return false, nil
		}
		if confirm {
			var err error
			e, err = draft.corrected(in.Answer)
			if err != nil {
				return false, err
			}
		} else if !certain || !e.valid() || similar {
			if similar {
				draft.reason = "duplicate"
			}
			if pending == nil {
				pending = make(map[string]billReview)
				s.ledger.reviews = pending
			}
			if len(pending) >= 128 {
				oldest := ""
				for k, r := range pending {
					if oldest == "" || r.expires.Before(pending[oldest].expires) {
						oldest = k
					}
				}
				delete(pending, oldest)
			}
			ticket := NewID() + NewID()
			pending[ticket] = draft
			result = BillResult{Status: "review", Ticket: ticket, Message: draft.question()}
			return false, nil
		}
		changed, err := d.insertEntry(e)
		if err != nil {
			return false, err
		}
		if d.Captures == nil {
			d.Captures = make(map[string]billMark)
		}
		draft.mark.At = now.Unix()
		d.Captures[e.ID] = draft.mark
		result = BillResult{Status: "saved", Message: "已入账 " + billTotal(e) + " 元"}
		return changed, nil
	})
	if err != nil {
		return BillResult{}, err
	}
	return result, nil
}
