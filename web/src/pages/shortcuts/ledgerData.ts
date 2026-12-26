export interface Entry {
  id: string;
  type: "expense" | "income";
  date: string;
  cents: number;
  category: "food" | "transport" | "shopping" | "home" | "fun" | "health" | "salary" | "bonus" | "freelance" | "business" | "investment" | "gift" | "refund" | "transfer" | "other";
  merchant: string;
  payment: "alipay" | "wechat" | "card" | "paypal" | "cash" | "bank_transfer" | "other";
  account: "debit" | "credit" | "balance" | "other" | "unknown";
}

export interface Prefs {
  agent: string;
  period: "off" | "weekly" | "monthly";
  zone: string;
}

export interface Report {
  from: string;
  to: string;
  cents: number;
  count: number;
  categories: Record<string, number>;
  income_cents: number;
  income_count: number;
  income_categories: Record<string, number>;
}

export function ledgerDay(zone: string, date = new Date()): string {
  try {
    return date.toLocaleDateString("sv-SE", { timeZone: zone });
  } catch {
    // 服务器的时区表可能比浏览器更新，仍允许在设置里切回本地时区。
    return date.toLocaleDateString("sv-SE");
  }
}

// 全程按分计算。手输允许小数逗号，识别截图时另外允许带千位分隔符的金额。
export function readCents(raw: string): number {
  const value = raw.normalize("NFKC").trim();
  const match = value.match(/^(\d{1,9})(?:[.,](\d{1,2}))?$/);
  if (!match) return 0;
  return Number(match[1]) * 100 + Number((match[2] || "").padEnd(2, "0"));
}

function receiptCents(raw: string): number {
  const value = raw.replace(/,$/, "");
  return readCents(/^\d{1,3}(?:,\d{3}){1,2}(?:\.\d\d?)?$/.test(value) ? value.replaceAll(",", "") : value);
}

// 只合并同一个字段断开的符号和小数，不把相邻两行的数字拼成一个大数。
function receiptText(raw: string): string {
  return raw.slice(0, 4096).normalize("NFKC")
    .replace(/[\u200b-\u200f\u202a-\u202e\u2060-\u2069\ufeff]/g, "")
    .replace(/[−–—‐‑‒]/g, "-")
    .split(/[\r\n\u2028\u2029]+/).map((line) => line.trim().replace(/\s+/g, " ")).filter(Boolean).join("\n")
    .replace(/(\d)\s*\.\s*(?=\d)/g, "$1.")
    .replace(/^([¥-]|CNY|人民币)\n(?=[¥\d-])/gim, "$1")
    .replace(/(^|[^\d])([¥-])\s*([¥-]?)\s*(?=\d)/g, "$1$2$3");
}

const foreign = /[€£$]|美元|日元|港币|港元|欧元|\b(?:HKD|USD|EUR|JPY|GBP)\b/i;

function paid(text: string): number {
  // 支付详情下方常有“申请退款”入口，只有明确的退款状态才排除。
  if (foreign.test(text)) return 0;
  if (/已(?:部分|全额)?退款|退款(?:成功|中|处理中|金额|明细)|收款(?:成功|金额)|已收款|转账收入|收入金额|到账|入账成功|\+\s*¥?\s*\d/.test(text)) return 0;
  if (/(?:交易|支付|付款|订单)(?:失败|关闭|取消)|已关闭|待支付|待付款|已取消/.test(text)) return 0;
  // 实付优先于支付金额，若出现实付标签但读不出数字，不回退到可能未减优惠的金额。
  const direct = /实\s*付(?:款)?(?:\s*金\s*额)?|实际(?:支付|付款|扣款)(?:金额)?|amount paid/gi;
  const label = text.match(direct) ? direct : /支付金额|付款金额|扣款金额|支出(?:金额)?/gi;
  const marked = new Set<number>();
  for (const match of text.matchAll(label)) {
    const value = text.slice(match.index! + match[0].length).match(/^\s*(?:\(元\))?\s*:?\s*-?\s*(?:¥|人民币|CNY)?\s*-?(\d[\d.,]*)(?![\d.,:/%-]| *(?:\d|[年月日时分秒折:/-]))/i);
    if (value) marked.add(receiptCents(value[1]));
    else if (label === direct) return 0;
  }
  if (marked.size) return marked.size === 1 ? [...marked][0] : 0;
  const candidates: number[] = [];
  let skipValue = false;
  for (const line of text.split("\n")) {
    // 原价、抵扣、余额等可能各自占两行，不能只跳过字段名。
    const skip = skipValue;
    skipValue = false;
    if (/优惠|折扣|红包|立减|抵扣|原价|应付|商品(?:金额|总价|价格|价|\s|:|¥)|订单(?:总额|金额|原价)|节省|已省|余额(?!宝)|订单号|交易号|流水号|尾号|退款|积分|(?:转账|汇款)(?:单号|编号|日期|时间)|discount/i.test(line)) {
      skipValue = !/\d/.test(line) && !/申请退款/.test(line);
      continue;
    }
    if (skip && /^(?:[-¥ ]|人民币|CNY)*\d/i.test(line)) continue;
    const amounts = [...line.matchAll(/(?:¥|人民币|CNY)\s*-?(\d[\d.,]*)(?![\d.,:/-])|(?<![\d./])-?(\d[\d.,]*)\s*(?:元|块|CNY)/gi)];
    if (amounts.length) candidates.push(...amounts.map((m) => receiptCents(m[1] || m[2])));
    else if (/^-?\d{1,9}[.,]\d{1,2}$/.test(line) || /^-\d{1,9}$/.test(line)) candidates.push(readCents(line.replace(/^-/, "")));
    else if (!/卡|余额|交易|账单|订单|支付方式/.test(line)) {
      const phrase = line.match(/^([^\d.,:/-]{1,120})\s+(\d{1,7}[.,]\d{1,2})$/);
      if (phrase) candidates.push(readCents(phrase[2]));
    }
  }
  if (candidates.length) return candidates.length === 1 ? candidates[0] : 0;
  if (text.includes("\n") || /优惠|原价|应付|订单|交易号|尾号|银行卡|信用卡|储蓄卡|借记卡|余额|退款|抵扣|流水号|折扣|立减|卡号|取件码|验证码|商品金额|转账|汇款|[年月日时分秒折%:/]|[+-]\d/.test(text)) return 0;
  const phrase = text.match(/^[^\d.,]*?(\d{1,5}(?:[.,]\d{1,2})?)[^\d.,]*$/);
  return phrase ? readCents(phrase[1]) : 0;
}

function receiptDay(text: string, today: string, income = false): string {
  // 截图中还可能有订单创建、账单生成、活动结束日期，先找支付时间。
  const dates = new Set<string>();
  const preferred = new Set<string>();
  for (const match of text.matchAll(/(?<!\d)(\d{4}) *[-年/.]\s*(\d{1,2}) *[-月/.]\s*(\d{1,2})(?!\d)/g)) {
    const day = [match[1], match[2].padStart(2, "0"), match[3].padStart(2, "0")].join("-");
    dates.add(day);
    const relevant = income ? /(?:到账|入账|收款|收钱|转入|实发)(?:时间|日期)\s*:?\s*$/ : /(?:支付|付款|交易|扣款|消费)(?:时间|日期)\s*:?\s*$/;
    if (relevant.test(text.slice(0, match.index))) preferred.add(day);
  }
  if (dates.size) {
    const options = preferred.size ? preferred : dates;
    const [day] = options;
    const date = new Date(day);
    return options.size === 1 && date.getUTCFullYear() > 0 && date.toISOString().slice(0, 10) === day ? day : "";
  }
  const days = text.includes("前天") ? 2 : text.includes("昨天") ? 1 : 0;
  return new Date(Date.parse(today) - days * 86400000).toISOString().slice(0, 10);
}

function category(text: string): Entry["category"] {
  if (/药|医院|诊所|医疗|挂号|牙科|体检|pharmacy/i.test(text)) return "health";
  if (/打车|地铁|公交|出租|交通|停车|加油|机票|车票|高铁|滴滴|骑行|taxi|metro|uber/i.test(text)) return "transport";
  if (/餐|咖啡|饭|面馆|面包|奶茶|茶饮|外卖|火锅|烧烤|食堂|饮品|早餐|午饭|宵夜|美团|饿了么|coffee|lunch|dinner/i.test(text)) return "food";
  if (/电费|房租|水费|燃气|物业|居家|家居|宽带|话费|rent\b/i.test(text)) return "home";
  if (/电影|游戏|娱乐|门票|演唱会|音乐|健身|影院|cinema/i.test(text)) return "fun";
  if (/购物|淘宝|京东|超市|便利店|商场|买|商店|market|shopping/i.test(text)) return "shopping";
  return "other";
}

function merchant(text: string): string {
  // 仅使用单行商户或短句，绝不把整张账单、卡号、交易流水拼进备注。
  const names = [...text.matchAll(/(?:商户全称|商户名称|收款方(?:全称|名称)?|交易对方|商家(?:全称|名称)|付款给|支付给|(?:收款商户|商户|商家|merchant)(?=[:\s]))[ :]*\n?([^\n]+)/gi)];
  for (const line of [...names.map((m) => m[1]), ...text.split("\n")]) {
    if (/^\d{4}[年./-]|(?:\d[ -]?){7}|[@*•]|订单号|交易单号|[a-z\d]{10}|^实\s*付/i.test(line)) continue;
    const label = line.slice(0, 256)
      .split(/\s*(?:实付|实际支付|支付时间|支付方式|付款方式|交易时间|商户单号|订单号|扣款账户)/)[0]
      .replace(/^(?:昨天|前天|今天)\s*/, "")
      .replace(/^(?:微信支付|支付宝|现金|银行卡|信用卡|储蓄卡|借记卡)\s*/, "")
      .replace(/^(?:¥|CNY)?\s*[\d,.]+\s*(?:元|块|CNY)\s*/i, "")
      .replace(/[, ]*用?(?:(?:微信支付|微信|支付宝|现金|银行卡|信用卡|储蓄卡|借记卡|零钱)\s*){1,3}$/, "")
      .replace(/(?:[-−]?\s*(?:¥|人民币|CNY)?\s*[\d,.]+\s*(?:元|块|CNY)?\s*)$/i, "")
      .replace(/\s*(?:支付成功|付款成功|实付|支付金额|支付|付款|消费|花了|花|:)\s*$/, "")
      .replace(/\s+/g, " ")
      .trim();
    if (!label || label.length > 120 || !/\p{L}/u.test(label) || /^\d|^(?:返回|详情|商品|支出|收入|成功|交易成功|更多|全称|当前状态|完成|转账|服务|零钱通?|花呗|白条|其他|查看|取消|手续费|扫一扫|商户|商家|[45]G)$/i.test(label)) continue;
    if (/订单|交易|账单|银行|卡号|尾号|信用卡|储蓄卡|借记卡|收款|微信|支付宝|支付|金额|扣款|时间|余额|流水|优惠|付款|实付|退款|抵扣|立减|单号|商户号|收单机构|商品说明|商品名|当前状态|折扣|原价|去商家|开通|推荐|[¥:/]/.test(label)) continue;
    return label;
  }
  return "";
}

function funding(text: string, income = false): Pick<Entry, "payment" | "account"> {
  // 卡种和支付渠道是两件事。优先看实际扣款字段，避免把页面推荐的另一张卡写入记录。
  const labels = income ? /(?:到账账户|收款账户|入账账户|收款方式|收款渠道|到账方式|退款去向|退回至)[ :]*\n?([^\n]+)/g
    : /(?:付款方式|支付方式|扣款方式|扣款账户|付款账户|支付账户|支付渠道)[ :]*\n?([^\n]+)/g;
  const fields = [...text.matchAll(labels)].map((m) => m[1]).join("\n");
  const method = (s: string) => {
    const first = s.match(/支付宝|花呗|余额宝|alipay|微信|零钱|wechat|paypal/i)?.[0];
    return !first ? null : /微信|零钱|wechat/i.test(first) ? "wechat" : /paypal/i.test(first) ? "paypal" : "alipay";
  };
  const type = (s: string): Entry["account"] => {
    const choices: Entry["account"][] = [];
    if (/信用卡|贷记卡|credit card/i.test(s)) choices.push("credit");
    if (/储蓄卡|借记卡|debit card/i.test(s)) choices.push("debit");
    if (/零钱|余额宝|账户余额|^余额$/m.test(s)) choices.push("balance");
    if (/花呗|白条/.test(s)) choices.push("other");
    return choices.length === 1 ? choices[0] : "unknown";
  };
  const details = text.split("\n").filter((line) => !/推荐|开通|广告|邀请|申请|试试/.test(line)
    && !(income && /(?:付款方|付款人|付款账户|付款方式|对方账号|对方账户)/.test(line))).join("\n");
  const picked = type(fields);
  const account = picked === "unknown" ? type(details) : picked;
  const transfer = /银行卡?转账|银行汇款|银行转入|银行代发|跨行转账|网银转账|银联转账/.test(details)
    || (/银行|借记卡|储蓄卡/.test(details) && /工资|薪资|代发|转账|汇款|转入/.test(details));
  const payment = method(fields) ?? method(details) ?? (transfer ? (income ? "bank_transfer" : "other") : /现金/.test(details) ? "cash" : /银行卡|信用卡|储蓄卡|借记卡|银联|贷记卡/.test(details) ? "card" : "other");
  return { payment, account };
}

// “礼金”“工资”等只能提示分类，既可能收到也可能付出。明确的收款状态则不能手选为支出。
const credited = /收入|收款成功|收钱成功|已收款|实收|应发|实发|到账|入账成功|收到.{0,16}(?:礼金|红包|压岁钱|工资|补贴|奖金|汇款|转账|退款|款项)|收到 *[+¥]?\d|转入|汇入|(?:^|\s)\+\s*¥?\s*\d/;
const negative = /(?:^|[^\d])-\s*(?:¥|人民币|CNY)?\s*\d/i;

// 未确认的转账、还款和返还本金不计收入。退款页面上的“退款成功”也可能只是商家已受理。
function incomeKind(text: string): Entry["category"] | undefined {
  if (/退款|退货|退回/.test(text)) {
    if (/退款(?:金额)?(?:已|成功)?到账|已收到退款|退款(?:已)?入账|收到(?:商家)?退款/.test(text)) return "refund";
    return undefined;
  }
  if (/转出|转给|向.{1,24}转账|给.{1,24}转账|支付成功|付款成功|实付|支出|扣款|消费支付|发(?:出|送)?红包/.test(text)) return undefined;
  if (negative.test(text) && !credited.test(text)) return undefined;
  if (/奖金|年终奖|绩效奖|分红奖/.test(text)) return "bonus";
  if (/工资(?!卡)|薪资|薪水|代发薪|月薪|实发|应发|税前|税后|salary\b/i.test(text)) return "salary";
  if (/兼职|副业|稿费|劳务费|自由职业|接单收入|外快/.test(text)) return "freelance";
  if (/营业收入|经营收入|销售收入|营业额|货款收入|销售款|商家收款|生意收入/.test(text)) return "business";
  if (/投资收益|理财收益|利息收入|利息到账|股息|分红|基金收益/.test(text)) return "investment";
  if (/礼金|压岁钱|收到.{0,20}红包|红包(?:收入|到账|已领取)|^(?:微信|支付宝)?红包\s*[+¥\d]/.test(text) && !/抵扣|优惠|立减/.test(text)) return "gift";
  if (/转入|汇入|汇款收入|转账收入|收到.{0,24}转账|转账(?:已)?到账|转账收款/.test(text)) return "transfer";
  if (/转账|汇款/.test(text)) return /收款成功|收钱成功|已收款/.test(text) ? "transfer" : undefined;
  if (credited.test(text)) return "other";
  return undefined;
}

function received(text: string, refund: boolean): number {
  if (foreign.test(text)) return 0;
  // 优先使用净额，费用、余额和原订单金额不能参与猜测。金额矛盾时保持空白。
  const net = new Set<number>();
  const values = new Set<number>();
  let skip = false;
  let marked = false;
  // OCR 可能把应发和实发挤在同一行，顺序也可能颠倒。先按字段分开再挑净额。
  const ignoredField = /应发|税前|原交易|原订单|原支付|交易编号|参考号|验证码|利率|到账账户|入账账户|收款账户|付款账户|对方账户|手机号|付款人|付款方|备注|可用余额|账户余额|余额(?!宝)|卡号|流水号|订单号|交易单号|手续费|税费|尾号|账号|(?:转账|汇款)(?:单号|编号|时间|日期|方|人)|交易对方|对方户名|发放单位|付款单位/;
  for (const raw of text.split(/\n|(?=应发|实发|税前|税后|到手|实际到账|到账金额|入账金额)/)) {
    const cleaned = raw.replace(/\d{4} *[-年/.] *\d{1,2} *[-月/.] *\d{1,2}日?|\d{1,2}:\d{2}(?::\d{2})?/g, " ")
      .replace(/尾号[为: ]*\d{4}(?!\d)/g, " ");
    const field = ignoredField.exec(cleaned);
    const line = cleaned.slice(0, field?.index).trim();
    const ignore = skip;
    skip = false;
    if (!line) {
      // 字段已有名称或日期时，下一行的金额属于新字段。
      skip = !!field && !/\d/.test(raw) && /^[ :]*$/.test(cleaned.slice(field.index + field[0].length));
      marked = false;
      continue;
    }
    if (ignore && /^[-¥\d]/.test(line)) continue;
    if (negative.test(line) || /\d[\d.,]* +\d/.test(line)) return 0;
    const exact = /实收|实发|实际到账|到账金额|入账金额|税后|到手|退款金额|退款(?:已)?到账/.test(line);
    const target = exact || marked ? net : values;
    marked = exact && !/\d/.test(line);
    if (refund && target !== net && !/退款|到账|\+/.test(line)) continue;
    for (const m of line.matchAll(/(?<![\d.,/-])\d[\d.,]*(?![\d.,:/%-])/g)) {
      const left = line.slice(0, m.index).trimEnd();
      const right = line.slice(m.index! + m[0].length).trimStart();
      if (/^[年月日时分秒%折)]/.test(right) || /[-(]$/.test(left)) continue;
      if (target === net || /[+¥]$|人民币$|CNY$/i.test(left) || /^(?:元|块|CNY)/i.test(right)
        || /(?:转账|汇款|工资|奖金|收入|到账|收款)(?:收入|成功|到账)?[ :]*$/.test(left)
        || (!left && !right) || (!right && !/卡|银行|编号|单号|账户|手机/.test(left))) {
        target.add(receiptCents(m[0]));
      }
    }
  }
  const candidates = net.size ? net : values;
  return candidates.size === 1 ? [...candidates][0] : 0;
}

function payer(text: string): string {
  // 不把完整银行通知、流水号、账号或脱敏的手机号码写进备注。
  const match = text.match(/(?:付款方(?:名称)?|付款人|转账方|汇款人|对方户名|交易对方|发放单位|付款单位|备注)[ :]*\n?([^\n]+)/);
  const label = match?.[1] ?? (text.includes("\n") ? "" : text.replace(/^(?:昨天|前天|今天)\s*/, "").replace(/[ +¥\d.,]+(?:元|块)?$/, ""));
  const name = label.split(/[,，;]|\s+(?:支付|账户|卡号|时间|到账|入账|金额|备注)/)[0].trim();
  if (!name || name.length > 120 || /[\d@*•×¥+:/]|账[户号]|银行|卡号|尾号|余额|收款成功|单号|流水|订单|信用卡|借记卡|储蓄卡|到账|入账|退款|转账成功/.test(name)) return "";
  return name;
}

function parseReceipt(raw: string, today: string, force?: Entry["type"] | "expense-only"): Omit<Entry, "id"> {
  const text = receiptText(raw);
  // 去掉脱敏号码及其区号，不能把 +86 当成到账 86 元。保留原字段供备注的隐私检查。
  const amounts = text.replace(/(?:\+86[ \n-]?)?\d{0,20}[*•×]+\d{0,20}|\+86[ \n-]?1\d{10}(?!\d)/g, "*");
  // 收款凭证上的转账信息只说明渠道，不足以判定金额方向。
  const direction = amounts.replace(/(?:转账|汇款)(?:单号|编号|流水号|时间|日期|方|人|备注|说明)/g, "");
  const blocked = /待到账|待入账|待收款|待领取|待确认|未到账|未入账|未收款|预[计期][ :]*\n?.{0,24}(?:到账|入账|收益|收入|收款(?!方)|收到(?!订单))|明天到账|处理中|到账中|失败|已取消|还款|本金|贷款|借款|提现|转出|转给|发(?:出|送)?红包/.test(direction);
  const manualTransfer = force === "income" && /转账|汇款/.test(direction) && !/退款|退回|向.{1,24}转账|给.{1,24}转账/.test(direction);
  const source = blocked ? undefined : incomeKind(direction) ?? (manualTransfer ? "transfer" : undefined);
  const type = force === "expense-only" ? "expense" : force ?? (source ? "income" : "expense");
  const ambiguous = !source && /转账|汇款|退款|已退回/.test(direction.replaceAll("申请退款", ""));
  if (type === "income") {
    const mismatch = /实付|付款成功|支付成功|支出|扣款/.test(text) && source !== "refund";
    const cents = blocked || ambiguous || mismatch ? 0 : received(amounts, source === "refund");
    return { type, date: receiptDay(text, today, true), cents, merchant: payer(text), category: source ?? "other", ...funding(text, true) };
  }
  const noDirection = direction !== amounts && !/实付|付款成功|支付成功|支出|扣款/.test(direction) && !negative.test(direction);
  const mismatch = noDirection || credited.test(direction) || (!!source && (force !== "expense" || /税前/.test(direction)));
  const name = ambiguous || blocked || mismatch ? "" : merchant(text);
  const primary = category(name);
  const kind = primary === "other" ? category(text.replaceAll("交通银行", "")) : primary;
  return { type, date: receiptDay(text, today), cents: blocked || ambiguous || mismatch ? 0 : paid(amounts), merchant: name, category: kind, ...funding(text) };
}

export function parseEntry(raw: string, today: string, force?: Entry["type"]): Omit<Entry, "id"> {
  return parseReceipt(raw, today, force);
}

export function parseExpense(raw: string, today: string): Omit<Entry, "id"> {
  return parseReceipt(raw, today, "expense-only");
}

export function sameExpense(a: Entry, b: Omit<Entry, "id">): boolean {
  const key = (name: string) => name.normalize("NFKC").replace(/\s+/g, "").toLowerCase();
  return a.type === b.type && a.date === b.date && a.cents === b.cents && key(a.merchant) === key(b.merchant);
}

export function summarize(entries: Entry[], from: string, to: string): Report {
  const report: Report = { from, to, cents: 0, count: 0, categories: {}, income_cents: 0, income_count: 0, income_categories: {} };
  for (const entry of entries) {
    const income = entry.type === "income";
    report[income ? "income_cents" : "cents"] += entry.cents;
    report[income ? "income_count" : "count"]++;
    const categories = income ? report.income_categories : report.categories;
    categories[entry.category] = (categories[entry.category] ?? 0) + entry.cents;
  }
  return report;
}
