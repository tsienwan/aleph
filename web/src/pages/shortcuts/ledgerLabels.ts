import { k } from "../../i18n";
import type { Entry } from "./ledgerData";

export const expenseCategories = {
  food: k("餐饮"),
  transport: k("交通"),
  shopping: k("购物"),
  home: k("居家"),
  fun: k("娱乐"),
  health: k("医疗"),
  other: k("其他"),
};

export const incomeCategories = {
  salary: k("工资"),
  bonus: k("奖金"),
  freelance: k("兼职劳务"),
  business: k("经营收入"),
  investment: k("投资收益"),
  gift: k("礼金红包"),
  refund: k("退款"),
  transfer: k("转账"),
  other: k("其他"),
};

export const categoryNames: Record<Entry["category"], string> = { ...expenseCategories, ...incomeCategories };
export const entryTypes = { expense: k("支出"), income: k("收入") };

export const expensePayments = {
  alipay: k("支付宝"),
  wechat: k("微信支付"),
  card: k("银行卡"),
  paypal: "PayPal",
  cash: k("现金"),
  other: k("其他"),
};

export const paymentNames: Record<Entry["payment"], string> = {
  bank_transfer: k("银行转账"),
  ...expensePayments,
};

export const accountNames: Record<Entry["account"], string> = {
  debit: k("储蓄卡"),
  credit: k("信用卡"),
  balance: k("余额"),
  other: k("其他"),
  unknown: k("未指定"),
};
