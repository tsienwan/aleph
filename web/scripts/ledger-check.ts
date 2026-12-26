import assert from "node:assert/strict";
import { ledgerDay, parseEntry, parseExpense, readCents, sameExpense, summarize } from "../src/pages/shortcuts/ledgerData.ts";

const today = "2026-01-01";
const parse = (text: string) => parseExpense(text, today);

assert.equal(readCents("９９９９９９９９９．９９"), 99_999_999_999);
assert.equal(readCents("0,01"), 1);
assert.equal(readCents("1.1"), 110);
for (const amount of ["0", "-1", "1.", "1.003", "1,000", "1e4", "0x10", "1000000000", "1\n2"]) assert.equal(readCents(amount), 0);

assert.deepEqual(parse("昨天午餐 36 元 微信支付"), {
  type: "expense", merchant: "午餐", date: "2025-12-31", category: "food", cents: 3600, payment: "wechat", account: "unknown",
});
assert.deepEqual(parse("微信支付\n商户名称：白桦咖啡\n支付成功\n商品金额 ￥30.00\n优惠 -￥4.00\n实付金额：￥26.00\n支付方式\n储蓄卡(1234)\n2024年2月29日 10:06"), {
  type: "expense", merchant: "白桦咖啡", date: "2024-02-29", category: "food", cents: 2600, payment: "wechat", account: "debit",
});
assert.deepEqual(parse("支付宝\n地铁\n-4.00\n信用卡(1234)\n2025/6/9 13:20"), {
  type: "expense", merchant: "地铁", date: "2025-06-09", category: "transport", cents: 400, payment: "alipay", account: "credit",
});
assert.equal(parse("支付成功\n白桦咖啡\n¥ 26.00\n商品 ¥ 30.00\n优惠 −¥ 4.00").cents, 2600);
assert.equal(parse("支付金额 ¥20\n实际扣款\n¥16").cents, 1600);
assert.equal(parse("实付￥1,200.00，原价￥1,300.00").cents, 120000);
assert.equal(parse("支付金额：￥８０.００\n优惠：￥１０.００\n实付金额（元） 70.00").cents, 7000);
assert.equal(parse("支出：-35.00\n支付宝").cents, 3500);
assert.equal(parse("00:17\n支付成功\n-26.50\n支付方式\n储蓄卡\n商品\n白桦咖啡").merchant, "白桦咖啡");
assert.equal(parse("昨天午餐花了36块，用支付宝储蓄卡").merchant, "午餐");
assert.equal(parse("实付\n￥ 1,234.56").cents, 123456);
assert.equal(parse("实付" + " ".repeat(3000) + "待核对").cents, 0);
assert.equal(parse("前天打车 23.5").cents, 2350);
assert.equal(parse("36 元 午餐").merchant, "午餐");
assert.equal(parse("微信支付\n付款方式：零钱\n实付 3 元").account, "balance");
assert.equal(parse("超市 25 元").category, "shopping");
assert.equal(parse("电影 50 元").category, "fun");
assert.equal(parse("医院 3 元").category, "health");
assert.equal(parse("电费 50 元").category, "home");
assert.equal(parse("2025-02-29\n实付 50").date, "");
for (const text of [
  "信用卡(1234)", "订单号 987654", "尾号 6789", "余额 123.20", "原价 ¥25\n优惠 ¥5", "2026-01-01 13:59",
  "¥30.00\n¥4.00", "实付 16 元\n实付 25 元", "退款成功\n实付 50", "已关闭\n实付 50", "收款成功 +¥12",
  "实付 USD 50.00", "实付 100 美元", "实付 100.001", "实付 1000000000", "实付 0.00\n原价 ¥12",
  "到账 ¥36.00", "支付金额 ¥80\n实付金额 ——", "验证码 4321", "取件码 231",
]) assert.equal(parse(text).cents, 0, text);

const a = { ...parse("Coffee 0.1"), id: "a" };
const b = { ...parse("打车 0.2"), id: "b" };
assert.ok(sameExpense(a, parse("ＣＯＦＦＥＥ 0.10")));
assert.ok(!sameExpense(a, parse("昨天Coffee 0.10")));
assert.ok(!sameExpense(a, parse("Coffee 0.11")));
assert.deepEqual(summarize([a, b], today, today), {
  from: today, to: today, count: 2, cents: 30, categories: { food: 10, transport: 20 }, income_count: 0, income_cents: 0, income_categories: {},
});
assert.equal(ledgerDay("Asia/Shanghai", new Date("2025-12-31T16:10:00Z")), today);
console.log("✓ 记账金额、支付方式、扣款账户、日期、去重提示和分类统计");

const auto = (text: string) => parseEntry(text, today);
for (const [text, category, cents] of [
  ["工资到账 12,345.67 元", "salary", 1234567],
  ["年终奖 8000", "bonus", 800000],
  ["兼职收入 256.39", "freelance", 25639],
  ["商家收款 680 元", "business", 68000],
  ["理财收益 12.50 元", "investment", 1250],
  ["收到微信红包 88.88 元", "gift", 8888],
  ["支付宝退款已到账 16.99 元", "refund", 1699],
  ["银行卡转账收入 260 元", "transfer", 26000],
  ["微信支付\n收款成功\n＋￥５６．１０", "other", 5610],
] as const) {
  const draft = auto(text);
  assert.deepEqual([draft.type, draft.category, draft.cents], ["income", category, cents], text);
  assert.equal(parse(text).cents, 0, text);
}
assert.deepEqual(auto("转账收入\n＋￥1,000.10\n付款人：北湾书社\n到账账户：城中银行储蓄卡(1234)\n到账日期：2025年12月31日\n可用余额 12560.99 元"), {
  type: "income", date: "2025-12-31", category: "transfer", merchant: "北湾书社", cents: 100010, payment: "bank_transfer", account: "debit",
});
assert.equal(auto("工资\n应发 10,000.00 元\n实发\n￥8,999.97\n代扣税费 1000.03").cents, 899997);
assert.deepEqual(auto("补贴\n应发5000元\n实发4800\n发放单位 某司"), {
  type: "income", category: "salary", merchant: "某司", cents: 480000, account: "unknown", payment: "other", date: today,
});
assert.equal(auto("补贴 应发：5000元 实发：4800.00").cents, 480000);
for (const text of ["补贴 实发4800 应发5000", "补贴 税后4800 税前5000元", "补贴 税前5000元 税后4800"]) {
  assert.equal(auto(text).cents, 480000, text);
}
for (const text of ["补贴 应发5000元", "补贴 税前5000元", "工资 应发\n5000元", "预计明天收到200元"]) {
  assert.equal(auto(text).cents, 0, text);
  assert.equal(parseEntry(text, today, "income").cents, 0, text);
}
for (const text of ["已收到订单 实付38元", "预计12:30送达\n收款方 某店\n实付38元", "转账时间 12:30\n转账单号 12345\n实付38元"]) {
  const result = auto(text);
  assert.deepEqual([result.type, result.cents], ["expense", 3800], text);
}
assert.equal(auto("补贴\n应发5000元\n实发待查").cents, 0);
assert.equal(auto("外卖订单\n实付 38.20 元\n预计12:30送达").cents, 3820);
for (const text of ["预计\n到账 ¥88", "理财预期收益 30 元", "预计明天收到收入 200 元", "转账单号 12345"]) {
  assert.equal(auto(text).cents, 0, text);
  assert.equal(parseEntry(text, today, "income").cents, 0, text);
}
for (const [text, cents] of [["婚礼礼金500元", 50000], ["保姆工资6000元", 600000]] as const) {
  const spent = parseEntry(text, today, "expense");
  assert.equal(spent.cents, cents);
  assert.equal(spent.type, "expense");
  assert.equal(parse(text).cents, 0);
}
for (const text of ["工资到账 8000 元", "收到婚礼礼金 500 元", "实发：4600", "收款成功\n+200"]) {
  assert.equal(parseEntry(text, today, "expense").cents, 0, text);
}
assert.equal(auto("工资卡年费 -¥10").type, "expense");
assert.equal(auto("工资卡年费 -¥10").cents, 1000);
for (const text of ["工资账户年费 -¥10", "年终奖金账户年费 -¥10", "工资账户年费 -¥10\n手机 +86 138****1234"]) {
  const result = auto(text);
  assert.deepEqual([result.type, result.cents], ["expense", 1000], text);
  assert.equal(parseEntry(text, today, "income").cents, 0, text);
}
for (const text of ["工资卡年费 -¥10", "工资到账 -￥100", "收入－\n￥５０元", "兼职收入 ¥-78.10", "实发：-人民币200元"]) {
  assert.equal(parseEntry(text, today, "income").cents, 0, text);
}
for (const label of ["交易对方", "转账方", "汇款人", "付款人", "对方户名"]) {
  const result = auto("微信支付\n收款成功\n+200\n转账单号 12345\n转账时间 2025-12-28 12:30\n" + label + "：138****1234");
  assert.deepEqual([result.type, result.cents, result.merchant, result.date], ["income", 20000, "", "2025-12-28"], label);
}
assert.equal(auto("转账收入\n转账方\n138****1234\n＋200").cents, 20000);
for (const [field, name] of [["交易对方：张三", "张三"], ["发放单位 某司", "某司"], ["交易对方 张××", ""], ["转账方 +86 138****", ""]]) {
  const result = auto("收款成功\n" + field + "\n¥200");
  assert.deepEqual([result.cents, result.merchant], [20000, name], field);
}
for (const phone of ["138****", "+86 138****1234", "+86\n138××××1234", "+86 138****"]) {
  assert.equal(auto("收款成功\n" + phone).cents, 0, phone);
  assert.equal(auto("收款成功\n" + phone + "\n+200").cents, 20000, phone);
}
const transferDetails = "转账时间 2026-01-01 12:30\n转账单号 1234\n¥200";
assert.equal(auto(transferDetails).cents, 0);
assert.equal(parseEntry(transferDetails, today, "income").cents, 20000);
assert.equal(auto("收款成功\n+86.00").cents, 8600);
assert.equal(auto("工资到账 8200.00 元，账户余额 9900 元").cents, 820000);
assert.equal(auto("微信支付\n退款已到账\n退款金额 20元\n原订单金额 80元\n支付时间 2025-12-30\n到账时间 2025-12-31").cents, 2000);
assert.equal(auto("微信支付\n退款已到账\n退款金额 20元\n支付时间 2025-12-30\n到账时间 2025-12-31").date, "2025-12-31");
assert.equal(auto("微信支付\n商户名称：小禾超市\n实付 28 元\n商家红包抵扣 2 元\n申请退款").type, "expense");
assert.equal(auto("支付宝\n实付 38 元\n红包减免 2 元\n申请退款").cents, 3800);
assert.equal(parseEntry("23.05", today, "income").cents, 2305);
assert.equal(parseEntry("23.05", today, "income").type, "income");
for (const example of ["银行转账 300 元", "银行卡转账 300", "银行转账成功 ￥300.00"]) {
  const chosen = parseEntry(example, today, "income");
  assert.deepEqual([chosen.type, chosen.category, chosen.payment, chosen.cents], ["income", "transfer", "bank_transfer", 30000]);
  for (const item of [auto(example), parseEntry(example, today, "expense")]) {
    assert.equal(item.type, "expense");
    assert.equal(item.cents, 0);
    assert.equal(item.payment, "other");
  }
}
for (const example of ["银行卡转账待到账 300", "银行卡转账失败 300", "银行卡转账本金 300", "银行转账 300元 500元", "银行转账 300 500", "转账成功\n300\n500"]) {
  assert.equal(parseEntry(example, today, "income").cents, 0, example);
}
assert.equal(parseEntry("支付成功 ¥25", today, "income").cents, 0);
assert.equal(parseEntry("收入 35 元", today, "expense").cents, 0);
for (const example of [
  "转账成功 500元", "转账成功\n+300.00", "银行卡转账 88元", "已转出 230 元", "收到还款 99 元", "收回本金 400 元", "工资待到账 9200元",
  "预计明天到账 320 元", "微信支付\n退款成功\n+45.00", "支付宝退款处理中 50 元", "转给小李 30 元", "发红包 18 元",
]) {
  assert.notEqual(auto(example).type, "income", example);
  assert.equal(auto(example).cents, 0, example);
}
for (const example of ["工资 200 美元", "转账收入 50元\n转账收入 100元", "工资到账\n余额 3460.10", "收款成功\n流水号 1234567890123"]) {
  assert.equal(auto(example).cents, 0, example);
}
const c = { ...a, type: "income" as const, category: "gift" as const, id: "c" };
const d = { ...b, type: "income" as const, category: "other" as const, id: "d" };
assert.equal(sameExpense(a, c), false);
assert.equal(sameExpense(c, { ...c, merchant: "coffee" }), true);
assert.deepEqual(summarize([a, c, d], today, today), {
  from: today, to: today, count: 1, cents: 10, categories: { food: 10 }, income_count: 2, income_cents: 30, income_categories: { gift: 10, other: 20 },
});
console.log("✓ 收支方向、到账金额、退款与转账排歧、跨方向重复检测、分项汇总");
