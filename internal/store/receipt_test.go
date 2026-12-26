package store

import (
	"testing"
	"time"
)

func TestReceiptSettled(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.FixedZone("账本", 8*3600))
	for _, tt := range []struct {
		name, text, kind, day                     string
		cents                                     int64
		category, merchant, payment, account, ref string
	}{
		{"微信折扣", "00:01\n微信支付\n商户名称：白桦咖啡\n支付成功\n商品金额 ￥30.00\n优惠 -￥4.00\n实付金额：￥26.00\n支付方式\n储蓄卡(1234)\n推荐开通信用卡\n2024年2月29日 10:06\n交易单号\nWX1234567890\n商户单号\nA12345678", "expense", "2024-02-29", 2600, "food", "白桦咖啡", "wechat", "debit", "WX1234567890"},
		{"支付宝详情", "支付宝\n地铁\n-4.00\n信用卡(1234)\n2025/6/9 13:20", "expense", "2025-06-09", 400, "transport", "地铁", "alipay", "credit", ""},
		{"分行", "微信支付\r\n支付成功\n白桦咖啡\n−\n￥\n１，２３４ ． ５６\n商品金额：1300.00\n优惠\n−¥65.44\n付款方式：零钱\n支付时间 昨天", "expense", "2025-12-31", 123456, "food", "白桦咖啡", "wechat", "balance", ""},
		{"多日期", "昨天\n订单创建时间 2025年12月30日\n支付时间\n2025-12-31 15:00\n银行卡\n扣款成功\n实付￥1,200.00，原价￥1,300.00\n商家名称：松林超市\n信用卡尾号 9988\n订单号：12345678", "expense", "2025-12-31", 120000, "shopping", "松林超市", "card", "credit", "12345678"},
		{"微信收款", "微信支付\n收款成功\n＋￥５６．１０\n付款人：138****1234", "income", "2026-01-01", 5610, "other", "", "wechat", "unknown", ""},
		{"已到账退款", "微信支付\n退款已到账\n退款金额 20元\n原订单金额 80元\n支付时间 2025-12-30\n到账时间 2025-12-31", "income", "2025-12-31", 2000, "refund", "", "wechat", "unknown", ""},
		{"银行转入", "转账收入\n＋￥1,000.10\n付款人：北湾书社\n到账账户：城中银行储蓄卡(1234)\n到账日期：2025年12月31日\n可用余额 12560.99 元", "income", "2025-12-31", 100010, "transfer", "北湾书社", "bank_transfer", "debit", ""},
		{"净额", "工资到账\n应发 10,000.00 元\n实发\n￥8,999.97\n代扣税费 1000.03\n发放单位 某司", "income", "2026-01-01", 899997, "salary", "某司", "other", "unknown", ""},
		{"小额", "微信支付\n支付成功\n实付 ０．０１ 元\n申请退款", "expense", "2026-01-01", 1, "other", "", "wechat", "unknown", ""},
		{"整数", "付款成功 ¥25", "expense", "2026-01-01", 2500, "other", "", "other", "unknown", ""},
		{"紧凑格式", "微信支付 支付成功 ¥25.50\n商户全称：松林药房", "expense", "2026-01-01", 2550, "health", "松林药房", "wechat", "unknown", ""},
		{"日期识别", "微信支付\n已付款\n¥ 1.99\n支付时间\n2025.12.31 23:00:00", "expense", "2025-12-31", 199, "other", "", "wechat", "unknown", ""},
		{"收入渠道", "工资到账 8200.00 元，账户余额 9900 元\n付款方式\n信用卡(1234)\n入账账户：城中银行储蓄卡(5678)", "income", "2026-01-01", 820000, "salary", "", "bank_transfer", "debit", ""},
		{"行内退款", "支付宝退款已到账 16.99 元", "income", "2026-01-01", 1699, "refund", "", "alipay", "unknown", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, certain, reason, ref := parseReceipt(tt.text, now)
			want := LedgerEntry{Type: tt.kind, Date: tt.day, Cents: tt.cents, Category: tt.category, Merchant: tt.merchant, Payment: tt.payment, Account: tt.account}
			if !certain || reason != "" || ref != tt.ref || e != want {
				t.Errorf("得到 %+v 确定=%v 原因=%q 单号=%q，期望 %+v 单号=%q", e, certain, reason, ref, want, tt.ref)
			}
			e.ID = testExpense(e.Date, e.Cents).ID
			if !e.valid() {
				t.Error("自动入账的字段必须能通过账本校验")
			}
		})
	}
}

func TestReceiptReview(t *testing.T) {
	now := time.Date(2026, 1, 1, 6, 0, 0, 0, time.UTC)
	for cause, examples := range map[string][]string{
		"amount":    {"", "相册\n13:20\n4G\n91", "支付成功\n余额 123.20", "收款成功\n尾号 6789", "支付成功\n订单号 987654", "支付成功\n信用卡(1234)", "支付成功\n商品金额 ¥30\n优惠 -¥5", "支付成功\n实付 ¥100.001", "实付 ￥0.00\n原价 ¥12", "实付￥1,00.50", "实付￥1000000000", "实付￥3.3O", "支付成功\n实付金额 ——\n¥20.00", "支付成功\n¥ 1 2", "实付 1e5", "实付 0x20", "收款成功\n+86 138****1234", "收款成功\n+86\n138****1234", "支付成功\n¥ 10.00\n实付金额\n优惠 20元"},
		"direction": {"¥20.10", "转账成功\n¥300", "银行转账成功 ￥300.00", "工资到账 -¥100", "支付成功\n+¥20", "银行卡\n+300\n转账成功"},
		"ambiguous": {"实付 30 元\n实付 30 元", "实付 30 元\n实付 20 元", "支付成功\n¥30\n¥12", "支付成功\n收款成功\n¥200", "支付成功\n¥10.00\n交易单号 12345678\n交易单号 23456789", "实付 30 元\n共2笔"},
		"date":      {"支付成功\n¥10\n支付时间 2025-02-29", "支付成功\n¥10\n支付时间 2027-01-01", "支付成功\n¥10\n2025-12-31\n2025-12-30", "实付 2元\n支付时间 2025-12-31\n交易时间 2025-12-30"},
		"currency":  {"支付宝\n支付成功\n$8", "收款成功\n+50\n美元", "支付成功\n¥99 JPY", "退款已到账\n+23\n港元", "付款成功\nEUR 12", "支付成功\n¥2\n外币交易"},
		"status":    {"已取消\n实付 19", "交易失败\n实付 25", "待付款\n实付 25", "支付金额 ￥13", "退款成功\n+25", "工资待到账 3000", "预计\n到账 ¥88", "微信支付\n-25.00\n已退款", "还款成功\n+20.00", "收款成功\n验证码 123456", "支付宝\n收款方已到账 30元", "已转出 230 元", "支付宝\n已撤销\n-4.00"},
	} {
		for _, text := range examples {
			e, certain, reason, _ := parseReceipt(text, now)
			if certain || reason != cause {
				t.Errorf("%q 应复核 %q，得到 %+v 确定=%v 原因=%q", text, cause, e, certain, reason)
			}
			e.ID = testExpense(e.Date, e.Cents).ID
			for _, answer := range []string{"+25.50", "-25.50"} {
				if e.Date == "" {
					answer += " 2025-12-31"
				}
				corrected, err := (billReview{entry: e, reason: reason}).corrected(answer)
				if err != nil || corrected.Cents != 2550 || !corrected.valid() {
					t.Errorf("%q 手动确认 %q 未通过，得到 %+v %v", text, answer, corrected, err)
				}
			}
		}
	}
}

func TestReceiptPrivateFields(t *testing.T) {
	for _, field := range []string{"尾号 1234", "张**", "某人 55555555", "名字 @ 账号", "银行账号", "借记卡", "交易成功", "金额", "订单编号", "电话 +86 13800000000", "账户余额", "交易单号", "卡号", "王××", "一行\u0000文字", "付款方式", "https://example.com"} {
		e, _, _, ref := parseReceipt("收款成功\n+¥3.00\n付款人："+field, time.Now())
		if e.Merchant != "" || ref != "" {
			t.Errorf("备注不应包含 %q，得到 %+v", field, e)
		}
	}
}

func TestReceiptNeverUseMetadataAsMoney(t *testing.T) {
	for _, field := range []string{
		"交易号", "交易流水号", "交易编号", "交易单号", "转账单号", "商户订单号", "支付单号", "流水号", "商户单号",
		"卡号", "手机号码", "储蓄卡尾号", "银行卡尾号", "信用卡尾号", "银行卡余额", "账户余额", "账户可用余额", "卡余额", "信用卡可用额度",
		"可用额度", "可用余额", "剩余额度", "零钱余额", "微信零钱余额", "支付宝余额", "余额宝余额", "卡内余额", "优惠金额",
	} {
		for _, x := range []string{"\n￥123.10", "（元）：\n123.10", "：\n-1234", " 1234"} {
			text := "支付成功\n" + field + x
			e, certain, _, _ := parseReceipt(text, time.Now())
			if certain || e.Cents != 0 {
				t.Errorf("%q 不应取作金额，得到 %+v", text, e)
			}
		}
	}
}

func TestReceiptDirectionSafety(t *testing.T) {
	for _, text := range []string{
		"对方已支付\n￥25.50", "买家已付款\n￥25.50", "收款方已到账\n￥25", "微信支付\n商家已收款\n￥25",
		"未知是否支付成功\n¥20", "支付成功了吗\n¥50", "收款成功\n实付金额 -2.30", "支付成功\n收入金额 ￥30",
		"收款成功\n付款金额 30", "工资已到账\n-100.00", "收入\n-25.00", "微信支付\n退款处理中\n+20.00",
		"支付成功\n-4.00\n+2.00", "微信支付\n转账成功\n+25", "支付宝\n提现到账\n+200.00", "银行卡\n-100\n信用卡还款",
		"微信\n+100", "支付宝\n+86", "微信支付\n收款成功\n+86\n18900000000", "支付失败\n实付 20",
		"确认订单\n实付¥12.30\n立即支付", "实付 15.00\n请付款", "收银台\n实付金额¥100.00",
		"支付成功\n ¥30\n ¥50\n 实付 ¥30", "付款成功\n支付时间 12月30日\n¥12.99", "支付成功\n支付日期 2025-12-O1\n¥12.99",
	} {
		if e, certain, why, _ := parseReceipt(text, time.Now()); certain || why == "" {
			t.Errorf("%q 应转人工确认，得到 %+v", text, e)
		}
	}
}

func TestReceiptSplitFraction(t *testing.T) {
	for _, text := range []string{
		"微信支付\n支付成功\n¥12\n.50", "支付成功\n¥12\n50", "支付宝\n实付 12\n．５",
		"付款成功\n实付 12\n  ０８ ", "工资到账\n＋￥２５\n.01元", "收款成功\n¥25\n.50",
	} {
		e, certain, reason, _ := parseReceipt(text, time.Now())
		if certain || reason != "amount" || e.Cents != 0 {
			t.Errorf("分行金额需确认 %q，得到 %+v %s", text, e, reason)
		}
	}
}
