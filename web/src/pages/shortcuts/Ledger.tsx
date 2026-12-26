import { BookOpen, Check, ChevronDown, CircleCheck, Plus, ReceiptText, Settings2, TriangleAlert } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { send, useGet } from "../../api";
import { Loading } from "../../components/Loading";
import { PickMenu } from "../../components/PickMenu";
import { ask, Sheet, toast } from "../../components/Sheet";
import { k, t } from "../../i18n";
import { FinanceAsk, FinancePicker } from "./FinanceAgent";
import { LedgerBook, money } from "./LedgerBook";
import { ledgerDay, parseEntry, readCents, sameExpense } from "./ledgerData";
import type { Entry, Prefs, Report } from "./ledgerData";
import { accountNames, categoryNames, entryTypes, expenseCategories, expensePayments, incomeCategories, paymentNames } from "./ledgerLabels";

interface Data {
  entries: Entry[];
  prefs: Prefs;
  reports: Report[];
}

type Start = "new" | "book" | "prefs";

export function Ledger({ start, text, onClose }: { start: Start; text: string; onClose: () => void }) {
  const [page, setPage] = useState<Start | "saved">(start);
  const [saved, setSaved] = useState<Entry>();
  const [rev, setRev] = useState(0);
  const [busy, setBusy] = useState(false);
  const { data, error } = useGet<Data>("/ledger", rev);
  const reload = () => setRev((r) => r + 1);
  // 从交易详情页切回时，带回快捷指令刚记下的账。不打断编辑中的表单。
  useEffect(() => {
    if (page !== "book") return;
    const refresh = () => {
      if (document.visibilityState === "visible") setRev((r) => r + 1);
    };
    document.addEventListener("visibilitychange", refresh);
    return () => document.removeEventListener("visibilitychange", refresh);
  }, [page]);
  const write = async (fn: () => Promise<unknown>, done?: () => void) => {
    if (busy) return;
    setBusy(true);
    try {
      await fn();
      reload();
      done?.();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const book = () => setPage("book");
  const close = () => {
    if (!busy) onClose();
  };
  const title = { new: t("随手记账"), book: t("我的账本"), prefs: t("记账设置"), saved: t("已入账") }[page];
  const Icon = { new: ReceiptText, book: BookOpen, prefs: Settings2, saved: CircleCheck }[page];
  return (
    <Sheet key={page} title={title} icon={<Icon size={22} aria-hidden />} onClose={close} quiet keep={page === "new" || page === "prefs" || busy} wide={page === "book"}>
      {error && (
        <div className="ledger-info" role="alert">
          {error}
          <button type="button" className="btn btn-soft" onClick={reload}>{t("重试")}</button>
        </div>
      )}
      {!data && !error && <Loading />}
      {data && page === "new" && (
        <LedgerForm text={saved ? "" : text} today={ledgerDay(data.prefs.zone)} entries={data.entries} busy={busy || !!error} onCancel={start === "book" || saved ? book : close}
          onSave={(entry) => write(() => send("POST", "/ledger", entry), () => {
            setSaved(entry);
            setPage("saved");
          })} />
      )}
      {data && page === "book" && (
        <LedgerBook entries={data.entries} reports={data.reports} prefs={data.prefs} busy={busy || !!error}
          onDelete={(id) => write(() => send("DELETE", "/ledger/" + encodeURIComponent(id)))}
          onAdd={() => setPage("new")} onPrefs={() => setPage("prefs")} />
      )}
      {data && page === "prefs" && (
        <LedgerPrefs initial={data.prefs} busy={busy || !!error} onCancel={start === "prefs" ? close : book}
          onSave={(prefs) => write(() => send("PUT", "/ledger/prefs", prefs), () => {
            toast.ok(t("已保存"));
            book();
          })} />
      )}
      {data && page === "saved" && saved && (
        <>
          <div className="ledger-summary ledger-saved">
            <div className="ledger-info"><span>{t(entryTypes[saved.type])}</span><span>{saved.date}</span></div>
            <strong>{money(saved.cents)}</strong>
            {saved.merchant && <div>{saved.merchant}</div>}
            <span>{[t(categoryNames[saved.category]), saved.payment !== "other" && t(paymentNames[saved.payment]), saved.account !== "unknown" && t(accountNames[saved.account])].filter(Boolean).join(" · ")}</span>
          </div>
          <FinanceAsk agent={data.prefs.agent} entries={[saved]} single from={saved.date} to={saved.date} />
          <div className="sheet-actions ledger-actions">
            <button type="button" className="btn btn-soft" onClick={() => setPage("new")}><Plus size={16} aria-hidden />{t("再记一笔")}</button>
            <button type="button" className="btn btn-primary" onClick={book}>{t("查看账本")}</button>
          </div>
        </>
      )}
    </Sheet>
  );
}

function Choice<K extends string>({ label, value, names, onChange }: { label: string; value: K; names: Partial<Record<K, string>>; onChange: (v: K) => void }) {
  const options = (Object.entries(names) as [K, string][]).map(([key, name]) => ({ key, label: t(name) }));
  const selected = t(names[value] ?? "");
  return (
    <div className="field">
      <span>{label}</span>
      <PickMenu title={label} className="ledger-choice" label={label + " · " + selected} value={value} options={options} onPick={onChange}>
        <span>{selected}</span><ChevronDown size={16} aria-hidden />
      </PickMenu>
    </div>
  );
}

// 局域网通过 HTTP 打开时没有 randomUUID，仍用浏览器随机源生成同样格式的编号。
function entryID(): string {
  if (crypto.randomUUID) return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  return Array.from(bytes, (b, i) => ([4, 6, 8, 10].includes(i) ? "-" : "") + b.toString(16).padStart(2, "0")).join("");
}

function draft(text: string, today: string, type?: Entry["type"]) {
  const { cents, ...fields } = parseEntry(text, today, type);
  return { ...fields, amount: cents ? (cents / 100).toFixed(2) : "" };
}

function LedgerForm({ text, today, entries, busy, onSave, onCancel }: {
  text: string; today: string; entries: Entry[]; busy: boolean; onSave: (entry: Entry) => void; onCancel: () => void;
}) {
  const [source, setSource] = useState(text.slice(0, 4096));
  // 只有手工改过的字段才覆盖识别值。换方向时重新识别净额、日期和交易方。
  type Changes = Partial<ReturnType<typeof draft>>;
  const [changes, setChanges] = useState<Changes>({});
  const inferred = useMemo(() => draft(source, today, changes.type), [source, today, changes.type]);
  const form = { ...inferred, ...changes };
  const income = form.type === "income";
  const update = (patch: Changes) => setChanges((old) => ({ ...old, ...patch }));
  const chooseType = (type: Entry["type"]) => {
    const next = { ...changes, type };
    if (type !== form.type) delete next.category;
    if (type === "expense" && next.payment === "bank_transfer") delete next.payment;
    setChanges(next);
  };
  // 写入超时后重试时保留同一编号，防止服务端已成功却又记了一笔。
  const [id] = useState(entryID);
  const { amount, ...fields } = form;
  const entry = { ...fields, id, merchant: form.merchant.trim(), cents: readCents(amount) };
  const duplicate = entry.cents > 0 && entries.some((e) => sameExpense(e, entry));
  const valid = entry.cents > 0 && /^\d{4}-\d{2}-\d{2}$/.test(entry.date) && !busy;
  const save = async () => {
    if (!valid) return;
    if (duplicate && !(await ask(t("这天已经有一笔相同的记录，还要再记一笔吗？"), t("仍然入账")))) return;
    onSave(entry);
  };
  return (
    <>
      <div className="ledger-grid">
        <label className="field ledger-wide">
          <span>{t("输入一句话或粘贴截图文字")}</span>
          <textarea value={source} rows={2} autoComplete="off" maxLength={4096} placeholder={t("例如，午餐 36 元，或工资到账 8000 元")} onChange={(e) => {
            const value = e.target.value;
            // 先点收支再打字时沿用选择，粘贴替换整笔凭证时重新识别。
            const incremental = !source.trim() || ((e.nativeEvent as InputEvent).inputType !== "insertFromPaste"
              && (value.startsWith(source) || source.startsWith(value)));
            setSource(value);
            setChanges(incremental && value.trim() && changes.type ? { type: changes.type } : {});
          }} />
        </label>
        <div className="ledger-type ledger-wide">
          <button type="button" aria-pressed={!income} onClick={() => chooseType("expense")}>{t("支出")}</button>
          <button type="button" aria-pressed={income} onClick={() => chooseType("income")}>{t("收入")}</button>
        </div>
        <label className="field">
          <span>{income ? t("到账金额（元）") : t("实付金额（元）")}</span>
          <input inputMode="decimal" autoComplete="off" maxLength={12} value={amount} placeholder="0.00" aria-invalid={!!amount && !entry.cents} onChange={(e) => update({ amount: e.target.value })} />
        </label>
        <label className="field">
          <span>{t("日期")}</span>
          <input type="date" min="0001-01-01" max="9999-12-31" value={form.date} onChange={(e) => update({ date: e.target.value })} />
        </label>
        <label className="field ledger-wide">
          <span>{income ? t("付款方或备注") : t("商户或备注")}</span>
          <textarea autoComplete="off" rows={1} value={form.merchant} maxLength={120} placeholder={t("可以不填")}
            onChange={(e) => update({ merchant: e.target.value.replace(/[\r\n\t]+/g, " ") })} />
        </label>
        <div className="ledger-wide">
          <Choice label={income ? t("收入来源") : t("分类")} names={income ? incomeCategories : expenseCategories} value={form.category} onChange={(category) => update({ category })} />
        </div>
        <Choice label={income ? t("收款方式") : t("支付方式")} names={income ? paymentNames : expensePayments} value={form.payment} onChange={(payment) => update({ payment })} />
        <Choice label={income ? t("收款账户") : t("扣款账户")} names={accountNames} value={form.account} onChange={(account) => update({ account })} />
      </div>
      {duplicate ? <p className="sheet-warn" role="status"><TriangleAlert size={18} aria-hidden /><span>{t("当天已有一笔相似的记录，请核对。")}</span></p>
        : <p className="ledger-note" role="status">{!entry.cents && (amount || source) ? t("请核对收支方向和金额，最多两位小数。") : t("仅记录人民币收支。核对后再入账，原文不会保存。")}</p>}
      <div className="sheet-actions ledger-actions">
        <button type="button" className="btn btn-soft" onClick={onCancel}>{t("取消")}</button>
        <button type="button" className="btn btn-primary" disabled={!valid} onClick={save}><Check size={16} aria-hidden />{t("确认入账")}</button>
      </div>
    </>
  );
}

function LedgerPrefs({ initial, busy, onCancel, onSave }: { initial: Prefs; busy: boolean; onCancel: () => void; onSave: (p: Prefs) => void }) {
  const [prefs, setPrefs] = useState(initial);
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return (
    <>
      <FinancePicker value={prefs.agent} onChange={(agent) => setPrefs({ ...prefs, agent })} />
      <div className="ledger-period">
        <Choice<Prefs["period"]> label={t("定期报表")} value={prefs.period} names={{ off: k("关闭"), weekly: k("每周"), monthly: k("每月") }} onChange={(period) => setPrefs({ ...prefs, period })} />
        <p className="ledger-note">{t("开启后，账本最多列出最近 12 个完整周期的统计。")}</p>
      </div>
      <div className="ledger-info">
        <span>{t("账本时区")} · {prefs.zone}</span>
        {prefs.zone !== local && <button type="button" className="btn btn-soft" onClick={() => setPrefs({ ...prefs, zone: local })}>{t("使用本机时区")}</button>}
      </div>
      <div className="sheet-actions ledger-actions">
        <button type="button" className="btn btn-soft" onClick={onCancel}>{t("取消")}</button>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={() => onSave(prefs)}>{t("保存")}</button>
      </div>
    </>
  );
}
