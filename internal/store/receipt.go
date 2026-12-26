package store

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// 快捷指令提交的是不可信的整屏文字。只有单笔、方向明确且有成交依据的人民币
// 收支才能直接写入。原文不进账本，交易单号只供调用方生成去重指纹。
func parseReceipt(text string, today time.Time) (entry LedgerEntry, certain bool, reason string, reference string) {
	text = receiptText(text)
	lines := strings.Split(text, "\n")
	entry.Cents, entry.Type, reason = receiptAmount(lines, receiptContext.MatchString(text))
	income := entry.Type == "income"
	entry.Payment, entry.Account = receiptFunding(lines, income)
	if entry.Type != "" {
		entry.Merchant = receiptMerchant(lines, income)
	}
	entry.Category = receiptCategory(entry.Merchant+"\n"+text, income)
	entry.Date = receiptDate(text, today, income)
	if income && entry.Payment == "card" && (entry.Category == "salary" || entry.Category == "transfer") {
		entry.Payment = "bank_transfer"
	}
	ref, multiple := receiptReference(text)
	switch {
	case foreignMoney.MatchString(text):
		entry.Cents, reason = 0, "currency"
	case badStatus.MatchString(text):
		entry.Cents, reason = 0, "status"
	case strings.Contains(text, "转账成功"):
		// 完成转账不代表自己是收款方。
		entry.Type, reason = "", "direction"
	case multiple || mixedReceipt.MatchString(text):
		entry.Cents, reason = 0, "ambiguous"
	case entry.Date == "":
		reason = "date"
	}
	if multiple || mixedReceipt.MatchString(text) || reason == "ambiguous" {
		ref, entry.Merchant, entry.Category, entry.Payment, entry.Account = "", "", "other", "other", "unknown"
	}
	return entry, reason == "", reason, ref
}

var (
	foreignMoney = regexp.MustCompile(`(?i)[€£$₩₽₹฿]|美元|美金|日[元圆]|港[币元]|欧元|英镑|韩[币元]|台[币元]|澳[元币]|加元|新加坡元|外币|汇率|(?:^|[^a-z])(?:usd|hkd|eur|gbp|jpy|krw|twd|aud|cad|sgd|chf|nzd|thb|mop|myr|rub|inr|vnd)(?:$|[^a-z])`)
	badStatus    = regexp.MustCompile(`失败|已关闭|交易关闭|订单关闭|撤销|撤回|取消|待[确支付收领到入]|未[支付收到入]|预计|预期|处理中|支付中|到账中|受理中|退款中|退款成功|已退款|已部分退款|已退回|还款|贷款|本金|借款|提现|转出|转给|验证码|取件码|发红包|待退款|退款受理|退货中|支付超时|尚未|支付结果未知|(?:买家|对方|收款方|商家|付款方)已(?:收款|到账|支付|付款)|是否支付|成功了吗|确认订单|提交订单|立即支付|立即付款|待结算|去支付|去付款|请选择支付方式|请付款|请支付|收银台|应付合计|订单预览|确认支付|等待支付`)
	mixedReceipt = regexp.MustCompile(`账单列表|交易记录列表|收支明细|本月支出|本月收入|合计[0-9]+笔|共[2-9][0-9]*笔|[0-9] +[0-9]+ *(元|[.][0-9])`)
	receiptSpace = regexp.MustCompile(`[ \t]+`)
	decimalSpace = regexp.MustCompile(`([0-9]) *\. *([0-9])`)
	splitField   = regexp.MustCompile(`([0-9元])[,; ]*(原价|原订单|优惠|折扣|抵扣|立减|应付|支付金额|实付|实发|税后|应发|税前|余额|账户余额|可用余额|手续费|手续费减免|实际到账|到账金额|实际支付|实收|支付方式|付款方式|支付时间|交易时间|交易单号|订单号)`)
	splitSymbol  = regexp.MustCompile(`(?im)^([-+¥]|人民币|CNY|RMB) *\n`)
)

func receiptText(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			return r - 0xfee0
		case r == '￥':
			return '¥'
		case strings.ContainsRune("−–—‐‑‒", r):
			return '-'
		case r == '\r' || r == '\n' || r == '\u2028' || r == '\u2029':
			return '\n'
		case unicode.IsSpace(r):
			return ' '
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' }), "\n")
	text = decimalSpace.ReplaceAllString(receiptSpace.ReplaceAllString(text, " "), "$1.$2")
	text = splitField.ReplaceAllString(text, "$1\n$2")
	return strings.TrimSpace(splitSymbol.ReplaceAllString(text, "$1"))
}

var (
	// 成交状态只作为方向佐证。不能拿优惠、应付、余额或手机号充当成交金额。
	channelPrefix = regexp.MustCompile(`^(?:(?:支付宝|微信支付|银行卡?) *:? *)?(?:(?:交易状态|当前状态|状态) *:? *)?`)
	paidState     = regexp.MustCompile(`^(?:支付成功|付款成功|已支付|已付款|扣款成功|已扣款|消费成功)`)
	receivedState = regexp.MustCompile(`^(?:收款成功|收钱成功|已收款|到账成功|(?:工资|奖金|退款|薪资)?已到账|入账成功|已入账|工资到账|奖金到账|退款到账|(?:已)?收到退款|转入成功)`)
	detailAmount  = regexp.MustCompile(`^(实付(?:款)?|实际(?:支付|付款|扣款)|支出|支付金额|付款金额|扣款金额|消费金额|实收|实发|税后|实际到账|到账金额|入账金额|收入|转账收入|退款金额|交易金额|金额)(?:金额)? *(?:\(元\))? *:? *`)
	grossField    = regexp.MustCompile(`^(?:商品(?:金额|总价|价格)?|原价|原订单金额|原交易金额|优惠(?:金额)?|折扣|抵扣|立减|红包减免|商家红包|应付|订单金额|订单总额|应发|税前|(?:账户|卡内|银行卡|信用卡|储蓄卡|借记卡|卡|微信|支付宝|微信零钱|零钱|余额宝)?(?:可用|剩余)?(?:余额|额度)|手续费|税费|代扣税费|节省|已省|积分|(?:储蓄卡|借记卡|信用卡|银行卡)?尾号|卡号|手机号(?:码)?|流水号|订单号|交易号|交易单号|商户单号|转账单号|商户订单号|交易流水号|交易编号|支付单号) *(?:\(元\))?`)
	numericMoney  = regexp.MustCompile(`(?i)^([+-]?) *(¥|人民币|CNY|RMB)? *([+-]?) *([0-9]{1,9}|[0-9]{1,3}(?:,[0-9]{3}){1,2})(?:\.([0-9]{1,2}))? *(元|人民币|CNY|RMB)?$`)
	moneyHint     = regexp.MustCompile(`(?i)[¥]|人民币|CNY|RMB|[0-9] *元|^[+-] *[0-9]|^[0-9]+[.,][0-9]`)
	fractionLine  = regexp.MustCompile(`^[.,][0-9]{1,2} *(?:元)?$`)
	smallInteger  = regexp.MustCompile(`^[0-9]{1,2}$`)
)

func receiptAmount(lines []string, hasChannel bool) (int64, string, string) {
	var cents int64
	var expense, income, settled, bad, mixed bool
	var integerAmount bool
	var states, plain, labeled int
	var pending string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		// 金额的小数部分常用小字号，识别时可能另起一行，也可能丢失小数点。
		// 不能忽略它直接记成整元，也不能把相邻两行数字擅自拼起来。
		if fractionLine.MatchString(line) || integerAmount && smallInteger.MatchString(line) {
			bad = true
		}
		integerAmount = false
		field := pending
		pending = ""
		if v := grossField.FindString(line); v != "" {
			if field != "" && field != "skip" {
				bad = true
			}
			if strings.Trim(line[len(v):], ": ") == "" {
				pending = "skip"
			}
			continue
		}
		if field == "skip" {
			if numericMoney.MatchString(line) {
				continue
			}
			field = ""
		}
		if field == "" && dateLine.MatchString(line) {
			continue
		}
		line = line[len(channelPrefix.FindString(line)):]
		if status := paidState.FindString(line); status != "" {
			expense, settled = true, true
			states++
			line = line[len(status):]
		} else if status := receivedState.FindString(line); status != "" {
			income, settled = true, true
			states++
			line = line[len(status):]
		}
		line = strings.Trim(line, " :")
		if m := detailAmount.FindStringSubmatch(line); m != nil {
			if field != "" {
				bad = true
			}
			field, line = m[1], line[len(m[0]):]
			switch field {
			case "实付", "实付款", "实际支付", "实际付款", "实际扣款":
				expense, settled = true, true
			case "支出", "支付金额", "付款金额", "扣款金额", "消费金额":
				expense = true
			case "实收", "实发", "实际到账":
				income, settled = true, true
			case "到账金额", "入账金额", "转账收入", "收入", "税后", "退款金额":
				income = true
			}
			if line == "" {
				pending = field
				continue
			}
		}
		m := numericMoney.FindStringSubmatch(line)
		if m == nil || m[1] != "" && m[3] != "" {
			if field != "" || moneyHint.MatchString(line) {
				bad = true
			}
			continue
		}
		sign := m[1] + m[3]
		// 没有单位、正负号或小数点的孤立整数可能是状态栏或尾号。
		if field == "" && sign == "" && m[2] == "" && m[5] == "" && m[6] == "" {
			continue
		}
		integerAmount = m[5] == ""
		if sign == "+" && m[4] == "86" && m[5] == "" && m[2]+m[6] == "" {
			bad = true
		}
		if sign != "" {
			expense = expense || sign == "-"
			income = income || sign == "+"
			settled = settled || hasChannel && m[2]+m[5]+m[6] != ""
		}
		if field == "" {
			plain++
		} else {
			labeled++
		}
		v, _ := strconv.ParseInt(strings.ReplaceAll(m[4], ",", "")+(m[5] + "00")[:2], 10, 64)
		bad = bad || v == 0 || v > maxLedgerCents
		mixed = mixed || cents != 0 && cents != v
		cents = v
	}
	kind := ""
	if expense != income {
		if expense {
			kind = "expense"
		} else {
			kind = "income"
		}
	}
	switch {
	case mixed || plain > 1 || labeled > 1 || states > 1:
		return 0, kind, "ambiguous"
	case bad || cents == 0 || pending != "" && pending != "skip":
		return 0, kind, "amount"
	case kind == "":
		return cents, "", "direction"
	case !settled:
		return cents, kind, "status"
	}
	return cents, kind, ""
}

var (
	dateLine    = regexp.MustCompile(`^[0-9]{4}[-年./][0-9]{1,2}[-月./][0-9]{1,2}日?(?: *[0-9]{1,2}:[0-9]{2}(?::[0-9]{2})?)?$`)
	shortDate   = regexp.MustCompile(`(?:支付|付款|收款|到账|交易|扣款|入账|消费)(?:时间|日期)[: \n]*[0-9]{1,4} *[-年/月.]`)
	receiptDay  = regexp.MustCompile(`(?:^|[^0-9])([0-9]{4}) *[-年./] *([0-9]{1,2}) *[-月./] *([0-9]{1,2})`)
	expenseDay  = regexp.MustCompile(`(?:支付|付款|交易|扣款|消费)(?:时间|日期)[: \n]*$`)
	incomeDay   = regexp.MustCompile(`(?:到账|入账|收款|收钱|转入|实发)(?:时间|日期)[: \n]*$`)
	relativeDay = regexp.MustCompile(`今天|昨天|前天`)
	tradeID     = regexp.MustCompile(`(?m)^ *(?:交易单号|交易号|交易流水号|流水号|转账单号|支付单号) *:? *\n? *([a-zA-Z0-9_-]{8,64}) *$`)
	orderID     = regexp.MustCompile(`(?m)^ *(?:订单号|商户单号|商户订单号) *:? *\n? *([a-zA-Z0-9_-]{8,64}) *$`)
)

func receiptDate(text string, today time.Time, income bool) string {
	label := expenseDay
	if income {
		label = incomeDay
	}
	day := today.Format(time.DateOnly)
	dates := map[string]bool{}
	preferred := map[string]bool{}
	for _, m := range receiptDay.FindAllStringSubmatchIndex(text, -1) {
		if m[7] < len(text) && text[m[7]] >= '0' && text[m[7]] <= '9' {
			return ""
		}
		y, _ := strconv.Atoi(text[m[2]:m[3]])
		month, _ := strconv.Atoi(text[m[4]:m[5]])
		d, _ := strconv.Atoi(text[m[6]:m[7]])
		date := fmt.Sprintf("%04d-%02d-%02d", y, month, d)
		dates[date] = true
		if label.MatchString(text[:m[2]]) {
			preferred[date] = true
		}
	}
	for _, word := range relativeDay.FindAllString(text, -1) {
		offset := map[string]int{"今天": 0, "昨天": -1, "前天": -2}[word]
		dates[today.AddDate(0, 0, offset).Format(time.DateOnly)] = true
	}
	if len(preferred) > 0 {
		dates = preferred
	}
	if len(dates) == 0 {
		if shortDate.MatchString(text) {
			return ""
		}
		return day
	}
	for date := range dates {
		if t, err := time.Parse(time.DateOnly, date); err == nil && t.Year() > 0 && date <= day && len(dates) == 1 {
			return date
		}
	}
	return ""
}

func receiptReference(text string) (string, bool) {
	var first string
	for _, pattern := range []*regexp.Regexp{tradeID, orderID} {
		ids := pattern.FindAllStringSubmatch(text, 2)
		if len(ids) > 1 {
			return "", true
		}
		if first == "" && len(ids) == 1 && strings.ContainsAny(ids[0][1], "0123456789") {
			first = ids[0][1]
		}
	}
	return first, false
}

var (
	receiptContext  = regexp.MustCompile(`(?im)^(?:微信支付|支付宝|银行卡|转账收入|(?:入账|到账|收款|支付|付款|扣款)(?:账户|方式|时间)|交易单号|账单详情|paypal|alipay|wechat pay)`)
	senderMethod    = regexp.MustCompile(`^(?:付款方式|付款方账户|付款账户|对方账户|付款方银行) *:? *`)
	receiptMethod   = regexp.MustCompile(`^(?:付款方式|支付方式|扣款方式|收款方式|到账账户|收款账户|支付渠道|入账账户|退款去向) *:? *`)
	receiptAds      = regexp.MustCompile(`推荐|申请|开通|广告|邀请|试试`)
	accountDebit    = regexp.MustCompile(`借记卡|储蓄卡|debit card`)
	accountCredit   = regexp.MustCompile(`信用卡|贷记卡|credit card`)
	accountBalance  = regexp.MustCompile(`零钱|余额宝|^余额$`)
	channelWechat   = regexp.MustCompile(`微信|零钱|wechat`)
	channelAlipay   = regexp.MustCompile(`支付宝|花呗|余额宝|alipay`)
	channelTransfer = regexp.MustCompile(`银行|银联|借记卡|储蓄卡`)
	receiptShop     = regexp.MustCompile(`^(?:商户名称|商家名称|商户全称|商家全称|收款方|交易对方|商户|商家) *:? *`)
	receiptPayer    = regexp.MustCompile(`^(?:付款方名称|付款方|付款人|交易对方|对方户名|发放单位|付款单位|转账方|汇款人) *:? *`)
	nameAllowed     = regexp.MustCompile(`^[\p{Han}A-Za-z][\p{Han}A-Za-z ·()&-]{0,39}$`)
	nameDenied      = regexp.MustCompile(`支付|银行|信用卡|借记卡|储蓄卡|收款|付款|账号|账户|卡号|交易|订单|金额|时间|二维码|商品|优惠|成功|状态|扣款|单号|编号|余额|实付|微信|尾号|手机|转账|退款|地址`)
	shopSuffix      = regexp.MustCompile(`咖啡|饭店|餐厅|面馆|超市|便利店|奶茶|地铁|药房|电影院|书店|便利商店|茶饮|公司|商行`)
)

func receiptFunding(lines []string, income bool) (payment, account string) {
	var details, fields []string
	skipSender := false
	for i, line := range lines {
		line = strings.ToLower(strings.TrimSpace(line))
		// 收款凭证里付款方用的卡不能记作自己的入账账户。
		if skipSender {
			skipSender = false
			if !receiptMethod.MatchString(line) {
				continue
			}
		}
		if m := senderMethod.FindString(line); income && m != "" {
			skipSender = line == m
			continue
		}
		if receiptAds.MatchString(line) {
			continue
		}
		details = append(details, line)
		if m := receiptMethod.FindString(line); m != "" {
			s := line[len(m):]
			if s == "" && i+1 < len(lines) {
				s = strings.TrimSpace(lines[i+1])
			}
			fields = append(fields, s)
		}
	}
	text := strings.Join(details, "\n")
	s := strings.Join(fields, "\n")
	if s == "" {
		s = text
	}
	account = "unknown"
	debit, credit, balance := accountDebit.MatchString(s), accountCredit.MatchString(s), accountBalance.MatchString(s)
	switch {
	case debit && !credit && !balance:
		account = "debit"
	case credit && !debit && !balance:
		account = "credit"
	case balance && !debit && !credit:
		account = "balance"
	case strings.Contains(s, "花呗"):
		account = "other"
	}
	for _, source := range []string{s, text} {
		switch {
		case channelWechat.MatchString(source):
			return "wechat", account
		case channelAlipay.MatchString(source):
			return "alipay", account
		case strings.Contains(source, "paypal"):
			return "paypal", account
		}
	}
	switch {
	case strings.Contains(text, "现金"):
		return "cash", account
	case channelTransfer.MatchString(text) || debit || credit:
		return "card", account
	}
	return "other", account
}

func receiptMerchant(lines []string, income bool) string {
	pattern := receiptShop
	if income {
		pattern = receiptPayer
	}
	name := ""
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if receiptMethod.MatchString(line) || grossField.MatchString(line) || receiptAds.MatchString(line) {
			continue
		}
		match := pattern.FindString(line)
		if match != "" {
			line = line[len(match):]
			if line == "" && i+1 < len(lines) {
				line = strings.TrimSpace(lines[i+1])
			}
		}
		if !nameAllowed.MatchString(line) || nameDenied.MatchString(line) {
			continue
		}
		if match != "" {
			return line
		}
		if !income && name == "" && shopSuffix.MatchString(line) {
			name = line
		}
	}
	return name
}

type receiptClass struct {
	category string
	match    *regexp.Regexp
}

var billExpenseKinds = []receiptClass{
	{"health", regexp.MustCompile(`药|医院|诊所|医疗|挂号|牙科|体检`)},
	{"transport", regexp.MustCompile(`打车|地铁|公交|出租|停车|加油|机票|车票|高铁|滴滴|骑行`)},
	{"food", regexp.MustCompile(`餐|咖啡|饭|面馆|面包|奶茶|茶饮|外卖|火锅|烧烤|食堂|饮品|午饭|美团|饿了么`)},
	{"home", regexp.MustCompile(`电费|房租|水费|燃气|物业|居家|家居|宽带|话费`)},
	{"fun", regexp.MustCompile(`电影|游戏|娱乐|门票|演唱会|音乐|健身|影院`)},
	{"shopping", regexp.MustCompile(`购物|淘宝|京东|超市|便利店|商场|商店`)},
}
var billIncomeKinds = []receiptClass{
	{"refund", regexp.MustCompile(`退款|退货|退回`)},
	{"bonus", regexp.MustCompile(`奖金|年终奖|绩效奖`)},
	{"salary", regexp.MustCompile(`工资|薪资|薪水|代发薪|月薪|实发`)},
	{"freelance", regexp.MustCompile(`兼职|副业|稿费|劳务费|接单收入`)},
	{"business", regexp.MustCompile(`营业收入|经营收入|销售收入|商家收款`)},
	{"investment", regexp.MustCompile(`投资收益|理财收益|利息|股息|分红`)},
	{"gift", regexp.MustCompile(`礼金|压岁钱|红包`)},
	{"transfer", regexp.MustCompile(`转入|汇入|汇款收入|转账收入|转账到账`)},
}

func receiptCategory(text string, income bool) string {
	kinds := billExpenseKinds
	if income {
		kinds = billIncomeKinds
	}
	for _, c := range kinds {
		if c.match.MatchString(text) {
			return c.category
		}
	}
	return "other"
}
