import { CalendarRange, ChartNoAxesColumn, ChevronDown, Download, Plus, Settings2, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { ask } from "../../components/Sheet";
import { t } from "../../i18n";
import { FinanceAsk } from "./FinanceAgent";
import { ledgerDay, summarize } from "./ledgerData";
import type { Entry, Prefs, Report } from "./ledgerData";
import { accountNames, categoryNames, entryTypes, paymentNames } from "./ledgerLabels";

export function money(cents: number): string {
  return (cents < 0 ? "−¥ " : "¥ ") + (Math.abs(cents) / 100).toLocaleString(document.documentElement.lang, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

function Categories({ title, categories, total }: { title: string; categories: Report["categories"]; total: number }) {
  if (!total) return null;
  return (
    <div className="ledger-categories">
      <h4>{title}</h4>
      {Object.entries(categories).sort((a, b) => b[1] - a[1]).map(([key, cents]) => (
        <div key={key} className="ledger-category">
          <span>{t(categoryNames[key as Entry["category"]])}</span>
          <div aria-hidden><i style={{ width: (100 * cents / total) + "%" }} /></div>
          <span>{money(cents)}</span>
        </div>
      ))}
    </div>
  );
}

function Summary({ report }: { report: Report }) {
  return (
    <div className="ledger-summary">
      <div className="ledger-info">
        <span>{t("结余")}</span>
        <span>{t("{n} 笔", { n: report.count + report.income_count })}</span>
      </div>
      <strong>{money(report.income_cents - report.cents)}</strong>
      <div className="ledger-totals">
        <div><span>{t("收入")}</span><b>{money(report.income_cents)}</b></div>
        <div><span>{t("支出")}</span><b>{money(report.cents)}</b></div>
      </div>
      <div className="ledger-breakdown">
        <Categories title={t("收入来源")} categories={report.income_categories} total={report.income_cents} />
        <Categories title={t("支出分类")} categories={report.categories} total={report.cents} />
      </div>
    </div>
  );
}

// 明细按用户选择的范围导出，不带智能体、原文或其他配置。
function exportEntries(entries: Entry[]) {
  const url = URL.createObjectURL(new Blob([JSON.stringify({ version: 2, currency: "CNY", entries }, null, 2)], { type: "application/json" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = "aleph-ledger-" + entries.at(-1)!.date + "_" + entries[0].date + ".json";
  a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 30000);
}

function Details({ entries, busy, onDelete }: { entries: Entry[]; busy: boolean; onDelete: (id: string) => void }) {
  const [limit, setLimit] = useState(30);
  const remove = async (e: Entry) => {
    const item = [e.date, t(entryTypes[e.type]), e.merchant || t(categoryNames[e.category]), money(e.cents)].join(" · ");
    if (await ask(t("删除这笔记录？{item}", { item }), t("删除"), { danger: true })) onDelete(e.id);
  };
  return (
    <section className="ledger-details">
      <div className="ledger-info">
        <h3>{t("收支明细")}</h3>
        <button type="button" className="btn btn-soft btn-sm" onClick={() => exportEntries(entries)}>
          <Download size={16} aria-hidden />{t("导出明细")}
        </button>
      </div>
      {entries.slice(0, limit).map((entry) => {
        const { id, date, merchant, category, payment, account, cents } = entry;
        const label = merchant || t(categoryNames[category]);
        const info = [payment !== "other" && t(paymentNames[payment]), account !== "unknown" && t(accountNames[account])].filter(Boolean);
        return (
          <div className="ledger-item" key={id}>
            <div className="ledger-line">
              <strong>{label}</strong>
              <b data-type={entry.type}>{entry.type === "income" ? "+" : "−"}{money(cents)}</b>
            </div>
            <small>
              <span>{[date, merchant && t(categoryNames[category])].filter(Boolean).join(" · ")}</span>
              {!!info.length && <span>{info.join(" · ")}</span>}
            </small>
            <button type="button" disabled={busy} aria-label={t("删除") + " · " + t(entryTypes[entry.type]) + " · " + label + " · " + money(cents)} onClick={() => remove(entry)}>
              <Trash2 size={16} aria-hidden />
            </button>
          </div>
        );
      })}
      {limit < entries.length && <button type="button" className="btn btn-soft" onClick={() => setLimit(limit + 30)}>{t("显示更多")}</button>}
    </section>
  );
}

export function LedgerBook({ entries, reports, prefs, busy, onDelete, onAdd, onPrefs }: {
  entries: Entry[]; reports: Report[]; prefs: Prefs; busy: boolean; onDelete: (id: string) => void; onAdd: () => void; onPrefs: () => void;
}) {
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const today = ledgerDay(prefs.zone);
  const valid = !from || !to || from <= to;
  const filtered = useMemo(() => entries.filter((e) => (!from || e.date >= from) && (!to || e.date <= to)), [entries, from, to]);
  const range = (begin: string, end: string) => {
    setFrom(begin);
    setTo(end);
  };
  return (
    <>
      <div className="ledger-range">
        <div className="ledger-info">
          <h3><CalendarRange size={18} aria-hidden />{t("统计区间")}</h3>
          <div>
            <button type="button" onClick={() => range(today.slice(0, 8) + "01", today)}>{t("本月")}</button>
            <button type="button" onClick={() => range("", "")}>{t("全部")}</button>
          </div>
        </div>
        <div className="ledger-grid">
          <label className="field"><span>{t("开始日期")}</span><input type="date" min="0001-01-01" max="9999-12-31" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label className="field"><span>{t("结束日期")}</span><input type="date" min="0001-01-01" max="9999-12-31" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        </div>
      </div>
      {!valid ? <p className="ledger-note" role="alert">{t("结束日期不能早于开始日期。")}</p> :
        filtered.length ? (
          <>
            <Summary report={summarize(filtered, from, to)} />
            <FinanceAsk key={JSON.stringify([prefs.agent, from, to])} agent={prefs.agent} entries={filtered}
              from={from || filtered.at(-1)?.date} to={to || filtered[0].date} />
          </>
        ) : <p className="ledger-note">{t("这段时间还没有收支记录。")}</p>}
      {!!reports.length && (
        <details className="ledger-reports">
          <summary><ChartNoAxesColumn size={18} aria-hidden />{t("定期报表")}<ChevronDown size={16} aria-hidden /></summary>
          {reports.map((report) => (
            <details key={report.from}>
              <summary>
                <span>{report.from} – {report.to}</span>
                <b>{t("结余")} <span>{money(report.income_cents - report.cents)}</span></b>
                <ChevronDown size={16} aria-hidden />
              </summary>
              <Summary report={report} />
            </details>
          ))}
        </details>
      )}
      {valid && !!filtered.length && <Details key={from + "/" + to} entries={filtered} busy={busy} onDelete={onDelete} />}
      <div className="sheet-actions ledger-actions">
        <button type="button" className="btn btn-soft" disabled={busy} onClick={onPrefs}><Settings2 size={16} aria-hidden />{t("设置")}</button>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={onAdd}><Plus size={16} aria-hidden />{t("记一笔")}</button>
      </div>
    </>
  );
}
