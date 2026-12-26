package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func captureDevice(t *testing.T, s *Store, now time.Time) Session {
	t.Helper()
	device := Session{Method: "bill", ID: NewID(), Hash: "bill:" + NewID() + NewID(), Expires: now.Add(48 * time.Hour).Unix()}
	if err := s.Update(func(st *State) { st.Auth.Sessions = append(st.Auth.Sessions, device) }); err != nil {
		t.Fatal(err)
	}
	return device
}

func TestCaptureReceiptWindow(t *testing.T) {
	s := ledgerFixture(t)
	// 账本仍按上海日期核算。
	now := time.Date(2026, 1, 3, 15, 50, 0, 0, time.UTC)
	phone := captureDevice(t, s, now)
	post := func(in BillInput, at time.Time, want string) BillResult {
		t.Helper()
		out, err := s.CaptureBill(phone, in, at)
		if err != nil || out.Status != want {
			t.Fatalf("预期 %s，实际 %+v %v", want, out, err)
		}
		return out
	}
	payment := BillInput{Text: "支付宝\n付款成功 ¥25"}
	post(payment, now, "saved")
	post(payment, now.Add(30*time.Second), "duplicate")
	// 同样的文字也可能来自另一笔付款。超过防抖期应允许用户确认。
	review := post(payment, now.Add(2*time.Minute), "review")
	answer := BillInput{Ticket: review.Ticket, Answer: "-25"}
	post(answer, now.Add(3*time.Minute), "saved")
	post(answer, now.Add(5*time.Minute), "duplicate")
	post(payment, now.Add(11*time.Minute), "saved")
	if _, err := s.CaptureBill(phone, answer, now.Add(12*time.Minute)); !errors.Is(err, ErrBillReview) {
		t.Fatal(err)
	}
	question := post(BillInput{Text: "微信支付\n支付成功\n¥10\n交易时间 2025-02-29"}, now.Add(13*time.Minute), "review")
	post(BillInput{Ticket: question.Ticket, Answer: "-10.25 2025-02-28"}, now.Add(14*time.Minute), "saved")
	data, err := s.ViewLedger(now.Add(15 * time.Minute))
	if err != nil || len(data.Entries) != 4 || data.Entries[0].Date != "2026-01-04" || data.Entries[3].Date != "2025-02-28" || data.Entries[3].Cents != 1025 {
		t.Fatalf("%+v %v", data, err)
	}
}

func TestCaptureReceiptPrivacy(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Now()
	device := captureDevice(t, s, now)
	marker := "非账单正文不应存储"
	raw := BillInput{Text: "微信支付\n支付成功\n¥9.80\n交易单号 987654321\n" + marker}
	got, err := s.CaptureBill(device, raw, now)
	if err != nil || got.Status != "saved" {
		t.Fatal(got, err)
	}
	d, err := s.readLedger()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range d.Captures {
		if strings.Contains(m.Reference, "987654321") || strings.Contains(m.Content, marker) {
			t.Fatal("泄露交易单号或原文")
		}
	}
	if len(d.Captures) != 1 || strings.Contains(d.Entries[0].Merchant, marker) {
		t.Fatal("没有脱敏")
	}
	for i := 1; i < 30; i++ {
		if _, err := s.CaptureBill(device, raw, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CaptureBill(device, raw, now); !errors.Is(err, ErrBillFrequent) {
		t.Fatal("未限制频率")
	}
	if got, err := s.CaptureBill(device, raw, now.Add(time.Minute)); err != nil || got.Status != "duplicate" {
		t.Fatal(got, err)
	}
	if err := s.Update(func(st *State) { st.Auth.Sessions = nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CaptureBill(device, raw, now.Add(time.Minute)); !errors.Is(err, ErrBillSession) {
		t.Fatal("撤销后仍能记账")
	}
}

func TestCaptureMultipleOrders(t *testing.T) {
	entry, ok, _, ref := parseReceipt("微信支付\n支付成功\n¥16\n商户名称：甲超市\n交易单号 123456789\n订单号 192837465\n订单号 918273645", time.Now())
	if ok || ref != "" || entry.Merchant != "" {
		t.Fatal("不能把多笔交易混用")
	}
}

func TestCaptureDelayedReview(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Now()
	first, second := captureDevice(t, s, now), captureDevice(t, s, now)
	raw := BillInput{Text: "转账成功\n¥300"}
	a, err := s.CaptureBill(first, raw, now)
	if err != nil || a.Status != "review" {
		t.Fatal(a, err)
	}
	b, err := s.CaptureBill(second, raw, now.Add(time.Second))
	if err != nil || b.Status != "review" || a.Ticket == b.Ticket {
		t.Fatal(b, err)
	}
	got, err := s.CaptureBill(second, BillInput{Ticket: b.Ticket, Answer: "+300"}, now.Add(2*time.Minute))
	if err != nil || got.Status != "saved" {
		t.Fatal(got, err)
	}
	got, err = s.CaptureBill(first, BillInput{Ticket: a.Ticket, Answer: "+300"}, now.Add(5*time.Minute))
	if err != nil || got.Status != "duplicate" {
		t.Fatal(got, err)
	}
}

func TestCaptureReferenceScope(t *testing.T) {
	s := ledgerFixture(t)
	now := time.Now()
	device := captureDevice(t, s, now)
	check := func(channel, shop, field, id, want string) {
		t.Helper()
		text := channel + "\n支付成功\n¥25\n"
		if shop != "" {
			text += "商户名称：" + shop + "\n"
		}
		text += field + "：" + id
		got, err := s.CaptureBill(device, BillInput{Text: text}, now)
		if err != nil || got.Status != want {
			t.Errorf("单号隔离 %q，预期 %s，得到 %+v %v", text, want, got, err)
		}
		now = now.Add(2 * time.Minute)
	}
	check("微信支付", "松林商店", "订单号", "12345678", "saved")
	check("支付宝", "松林商店", "订单号", "12345678", "saved")
	check("微信支付", "小禾商店", "商户订单号", "12345678", "saved")
	check("微信支付", "松 林 商 店", "商户单号", "12345678", "duplicate")
	check("微信支付", "", "订单号", "12345678", "duplicate")
	check("微信支付", "", "订单号", "23456789", "saved")
	check("微信支付", "", "订单号", "23456789", "duplicate")
	check("微信支付", "小禾商店", "订单号", "23456789", "duplicate")
	check("微信支付", "松林商店", "交易单号", "12345678", "saved")
	check("微信支付", "小禾商店", "交易号", "12345678", "duplicate")
	check("支付宝", "松林商店", "交易单号", "12345678", "saved")
	data, err := s.ViewLedger(now)
	if err != nil || len(data.Entries) != 6 {
		t.Fatalf("不同平台或商户的订单不应合并，共 %d 条，%v", len(data.Entries), err)
	}
}
