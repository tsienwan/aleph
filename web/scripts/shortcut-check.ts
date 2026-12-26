import assert from "node:assert/strict";
import { peerQuery, samePeer } from "../src/pages/agent/hochat.ts";
import { readTemplate, specialistBlock, suggestionOf } from "../src/pages/agent/specialistData.ts";
import { applePlatform, shortcutLink, actionOf, iCloudLink } from "../src/shortcuts.ts";

function device(userAgent: string, platform: string, maxTouchPoints = 0, version?: string) {
  return applePlatform({ userAgent, platform, maxTouchPoints }, version);
}
assert.equal(device("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)", "iPhone", 5), "ios");
assert.equal(device("Mozilla/5.0 (iPhone; CPU iPhone OS 12_0 like Mac OS X)", "iPhone", 5), null);
assert.equal(device("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "MacIntel", 5), "ios");
assert.equal(device("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "MacIntel"), "mac");
assert.equal(device("Macintosh; Intel Mac OS X 10_15_7", "MacIntel", 0, "11.1.0"), null);
assert.equal(device("Macintosh; Intel Mac OS X 11_5", "MacIntel"), null);
assert.equal(device("Macintosh; Intel Mac OS X 11_5", "MacIntel", 10), null);
assert.equal(device("Macintosh; Intel Mac OS X 10_15_7", "MacIntel", 0, "10.15.7"), null);
assert.equal(device("Macintosh; Intel Mac OS X 10_15_7", "MacIntel", 0, "15.2.0"), "mac");
assert.equal(device("Macintosh; Intel Mac OS X 10_15", "MacIntel", 0, "0.0.0"), "mac");
assert.equal(device("Macintosh; Intel Mac OS X 10_15_7 Version/14.1 Safari/605", "MacIntel"), null);
for (const s of ["Android", "Windows", "CrOS", "Linux", ""]) assert.equal(device(s, "Win32", 2), null);
assert.equal(actionOf("constructor"), undefined);
assert.equal(actionOf("bill"), "bill");
assert.equal(actionOf("chat"), "chat");
assert.equal(shortcutLink("chat", "https://example.com"), "https://example.com/settings/shortcuts?run=chat");
assert.equal(shortcutLink("bill", "https://example.com"), "https://example.com/settings/shortcuts?run=bill");
const url = "https://www.icloud.com/shortcuts/" + "a".repeat(32);
assert.equal(iCloudLink(url), url);
assert.equal(iCloudLink("  " + url.replace("icloud", "iCloud") + "\n"), url);
for (const s of [
  "", url.slice(0, -1), url + "0", url + "/more", url + "?q=a", url + "#note",
  url.replace(".com", ".com.example.com"), url.replace(".com", ".com@example.com"),
  url.replace("https:", "http:"), "shortcuts://run-shortcut?name=example", "javascript:alert(0)",
]) assert.equal(iCloudLink(s), "");

// 接收智能体的名称和头像用于显示。即使两台主机上设置完全一样，也只按选中的主机和智能体寻址。
const recipient = { host: "a", kind: "hermes", profile: "assistant", name: "小禾", face: "ball.ink" };
assert.deepEqual(peerQuery(recipient), { host: "a", kind: "hermes", profile: "assistant" });
assert.equal(samePeer(recipient, { ...recipient, host: "b" }), false);
assert.equal(samePeer(recipient, { ...recipient, face: "cloud.teal" }), true);

// 只有完整提问才可以折叠模板，单独的标记、缺少正文或另一项任务均不能匹配。
const note = "只有需要长期分工时才建议新建。\n[aleph-task:bill]";
const body = "随手记账\n整理上周的账单";
const question = body + "\n\n" + note;
assert.deepEqual(readTemplate(question, "随手记账", note, "bill"), { body, note, task: "bill" });
for (const text of [body + "\n[aleph-task:bill]", "随手记账\n\n\n" + note, question + "!", question.replace("bill", "today"), question.replace("随手记账", "今日安排")]) {
  assert.equal(readTemplate(text, "随手记账", note, "bill"), undefined);
}
const proposal = { task: "bill", name: "禾苗", duty: "记账", reason: "每周重复整理账单", persona: "先核对金额。\n有疑问先问我。" };
const json = JSON.stringify(proposal);
const block = "```aleph-specialist\n" + json + "\n```";
assert.equal(specialistBlock("建议如下。\r\n" + block.replaceAll("\n", "\r\n")), json);
for (const invalid of [json, block.slice(0, -1), block.replace("specialist", "specialist json"), block + "\n" + block]) {
  assert.equal(specialistBlock(invalid), undefined);
}
assert.deepEqual(suggestionOf("bill", json), proposal);
assert.equal(suggestionOf(undefined, json), undefined);
assert.equal(suggestionOf("today", json), undefined);
for (const change of [{ host: "other" }, { write: true }, { task: "constructor" }, { duty: 1 }, { name: "" }, { name: "一".repeat(41) },
  { name: "甲\n乙" }, { name: "甲\u202e乙" }, { reason: undefined }, { persona: "一".repeat(4001) }, { duty: "一".repeat(301) }]) {
  assert.equal(suggestionOf("bill", JSON.stringify({ ...proposal, ...change })), undefined);
}
for (const invalid of ["null", "[]", json.slice(1), json + " more", '{"name":"重复",' + json.slice(1)]) {
  assert.equal(suggestionOf("bill", invalid), undefined);
}

// 模拟“从图像提取文本”的结果，解析只给出核对草稿，不保存原图、订单号或卡尾号。
import { parseEntry, parseExpense } from "../src/pages/shortcuts/ledgerData.ts";
const receipt = (text: string) => parseExpense(text, "2026-12-26");
assert.deepEqual(receipt("微信支付\n白桦咖啡\n－32.00\n商品金额\n48.00\n商家优惠\n－16.00\n支付成功\n支付时间 2026 年 7 月 23 日\n付款方式\n储蓄卡(1234)"), {
  type: "expense", merchant: "白桦咖啡", date: "2026-07-23", cents: 3200, category: "food", payment: "wechat", account: "debit",
});
assert.deepEqual(receipt("支付宝\n商家订单号\n1234\n商户名称\n城南地铁\n实付款\n— ２１． ０３\n支付时间\n2026. 05. 18\n支付方式\n花呗"), {
  type: "expense", merchant: "城南地铁", date: "2026-05-18", cents: 2103, category: "transport", payment: "alipay", account: "other",
});
assert.deepEqual(receipt("10:17\n付款成功\n-39.00\n收款方全称\n北海餐厅\n支付方式\n微信支付 零钱通\n推荐开通信用卡"), {
  type: "expense", merchant: "北海餐厅", date: "2026-12-26", cents: 3900, category: "food", payment: "wechat", account: "balance",
});
assert.deepEqual(receipt("小荷药店\n—\n￥\n25.91\n优惠券\n－￥2.00\n交易成功\n支付宝\n付款方式\n余额宝\n申请退款"), {
  type: "expense", merchant: "小荷药店", date: "2026-12-26", cents: 2591, category: "health", payment: "alipay", account: "balance",
});
assert.deepEqual(receipt("账单详情\n支付成功\n－24.10\n商户名称\n城北便利店\n支付方式\n交通银行借记卡(1234)"), {
  type: "expense", merchant: "城北便利店", date: "2026-12-26", cents: 2410, category: "shopping", payment: "card", account: "debit",
});
assert.deepEqual(receipt("交易时间 2026—05—18 12:14:53\n支付方式 微信支付\n扣款账户 交通银行信用卡(0000)\n收款商户 旧巷面包\n实付 ￥25.90"), {
  type: "expense", merchant: "旧巷面包", date: "2026-05-18", cents: 2590, category: "food", payment: "wechat", account: "credit",
});
assert.equal(receipt("实 付 金 额\n¥\n—\n9.\n92元").cents, 992);
assert.equal(receipt("实 付 金 额\n¥\n—\n9.\n92元").merchant, "");
assert.equal(receipt("支付宝\n商品金额\n￥88.00\n抵扣\n￥8.00\n实际支付\n¥80.00\n申请退款").cents, 8000);
assert.equal(receipt("微信支付\n支付方式 微信\n储蓄卡(1234)\n推荐申请信用卡\n实付 20.30").account, "debit");
assert.equal(receipt("支付方式：信用卡+借记卡\n实付 58.20").account, "unknown");
assert.equal(receipt("账单详情\n交易单号\nABCDEFGHJKL9876\n实付金额 25.03\n优惠金额 1.02").merchant, "");
assert.equal(receipt("2026年1月1日 09:00\n支付时间：2025年12月31日 23:59\n实付：￥ 260.23").date, "2025-12-31");
assert.equal(receipt("付款时间 2026-06-09\n付款时间 2026-06-10\n实付 20.30").date, "");
for (const example of [
  "微信支付\n零钱\n钱包余额\n¥34.23", "商品金额\n￥88.00\n抵扣\n￥8.00", "实付\n2026 年 6 月 1 日", "实付 12:39",
  "支付宝\n已全额退款\n实付 58.99", "支付成功\n退款中\n-18.80", "已取消\n－35.80", "待支付\n¥123.00",
  "实付 20.00\n实付 50.00", "支付宝\n信用卡(1234)\n交易单号\n1234567890", "节省\n￥5.00\n积分抵扣\n￥1.00",
]) assert.equal(receipt(example).cents, 0, example);
assert.equal(receipt("借记卡 1234\n-26.00\n交易说明\n午餐").date, "2026-12-26");
assert.equal(receipt("支付成功\n交通银行借记卡\n— 10.5元\n商品名\n茶饮店").cents, 1050);
assert.equal(receipt("微信支付\n¥-25.80\n完成").cents, 2580);
for (const example of ["支付宝\n应付金额 ¥120.00\n折扣 -¥30.00", "交易关闭\n¥12.30", "收款金额 ￥125.90", "退款明细\n支付宝\n10.00"]) {
  assert.equal(receipt(example).cents, 0, example);
}
console.log("✓ 支付截图文字核对、实付与抵扣、商户、扣款账户和日期");

const bankNotice = (text: string) => parseEntry(text, "2026-12-26");
assert.deepEqual(bankNotice("城中银行\n您尾号1234储蓄卡转账收入人民币3,000.00元，余额4600.00元\n付款方：小禾工作室\n到账时间：2026 年 12 月 23 日 20:30"), {
  type: "income", date: "2026-12-23", cents: 300000, category: "transfer", merchant: "小禾工作室", payment: "bank_transfer", account: "debit",
});
assert.equal(bankNotice("微信支付\n收款成功\n＋￥88.99\n到账账户\n1234").cents, 8899);
assert.equal(bankNotice("支付宝\n退款到账\n￥9.99\n原订单金额 69.99").cents, 999);
for (const item of ["收款成功\n到账账户\n1234", "工资到账\n交易编号 1234", "银行卡转账收入\n尾号 5555", "支付宝退款成功\n￥15.20"]) {
  assert.equal(bankNotice(item).cents, 0, item);
}
for (const item of ["付款方：林**", "付款人：小禾 123456", "对方户名：流水号", "备注：账号已隐藏"]) {
  assert.equal(bankNotice("微信支付\n收款成功\n＋28.00\n" + item).merchant, "", item);
}
console.log("✓ 收款截图核对、净额与余额、到账时间及账号隐私");
