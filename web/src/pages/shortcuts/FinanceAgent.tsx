import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Bot, ChevronDown, Send } from "lucide-react";
import { PickMenu } from "../../components/PickMenu";
import { toast } from "../../components/Sheet";
import { t } from "../../i18n";
import type { Action } from "../../shortcuts";
import { PeerFace } from "../agent/PersonFace";
import { instruction } from "../agent/proposal";
import { deliver, resolveReceiver, roster, unavailable, type Receiver, type Roster } from "./receivers";
import { taskNames } from "./tasks";
import type { Entry } from "./ledgerData";
import { categoryNames, entryTypes, paymentNames, accountNames } from "./ledgerLabels";

function useRoster() {
  const [list, setList] = useState<Roster | null>(null);
  const [rev, setRev] = useState(0);
  useEffect(() => {
    const ctl = new AbortController();
    roster(ctl.signal).then((result) => {
      if (!ctl.signal.aborted) setList(result);
    }, () => {
      if (!ctl.signal.aborted) setList({ bots: [] });
    });
    return () => ctl.abort();
  }, [rev]);
  return { list, refresh: () => { setList(null); setRev((v) => v + 1); } };
}

function ReceiverFace({ target }: { target?: Receiver }) {
  if (!target) return <Bot size={24} aria-hidden />;
  return <PeerFace kind={target.peer?.kind ?? "hermes"} bot={target.peer?.profile ? target : undefined} size={32} />;
}

function ReceiverLabel({ label, sub }: { label: string; sub?: string }) {
  return <span className="sc-recipient">{label}{sub && <small>{sub}</small>}</span>;
}

export function FinancePicker({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const { list } = useRoster();
  const label = t("接收智能体");
  const selected = resolveReceiver(list, value);
  const main = list?.main;
  const options = [
    { key: "", label: t("跟随主智能体"), sub: main && [main.name, main.location].filter(Boolean).join(" · "), leading: <ReceiverFace target={main} /> },
    ...(list?.bots ?? []).filter((b) => b.online).map((b) => ({ key: b.id, label: b.name, sub: b.location, leading: <ReceiverFace target={b} /> })),
  ];
  const choice = options.find((o) => o.key === value);
  return <div className="sc-picker">
    <span>{label}</span>
    <PickMenu title={label} label={label} className="sc-choice" value={value} onPick={onChange} options={options}>
      <ReceiverFace target={selected} />
      <ReceiverLabel label={choice?.label ?? (list ? t("不可用") : "…")} sub={choice?.sub} />
      <ChevronDown size={16} aria-hidden />
    </PickMenu>
    {list && !selected?.online && <small>{unavailable()}</small>}
  </div>;
}

// 不把账本、提问或剪贴板内容放进 URL、本地草稿或未确认的外发请求。
export function Dispatch({ agent, task, text, disabled }: { agent: string; task: Action; text: string; disabled?: boolean }) {
  const navigate = useNavigate();
  const { list, refresh } = useRoster();
  const target = resolveReceiver(list, agent);
  const [busy, setBusy] = useState(false);
  const running = useRef(false);
  const last = useRef({ hash: "", id: "" });
  const [suggest, setSuggest] = useState(true);
  const maySuggest = task !== "chat" && !agent && target?.online && list?.canCreate;
  const body = task === "chat" ? text.trim() : t(taskNames[task]) + "\n" + text.trim() + (maySuggest && suggest ? "\n\n" + instruction(task) : "");
  const submit = async () => {
    if (running.current || !target?.online || !text.trim() || disabled) return;
    if ([...body].length > 4000) return toast.error(t("内容过长，请缩小范围后重试。"));
    const hash = JSON.stringify([target.id, body]);
    if (last.current.hash !== hash) last.current = { hash, id: "m_" + [...crypto.getRandomValues(new Uint8Array(12))].map((n) => n.toString(16).padStart(2, "0")).join("") };
    running.current = true;
    setBusy(true);
    try {
      const chat = await deliver(task, agent, target, body, last.current.id);
      navigate("/agent?c=" + encodeURIComponent(chat));
    } catch (e) {
      toast.error((e as Error).message);
      refresh();
    } finally { running.current = false; setBusy(false); }
  };
  return <div className="sc-dispatch">
    {maySuggest && <label className="sc-check"><input type="checkbox" checked={suggest} onChange={(e) => setSuggest(e.target.checked)} />{t("允许主智能体建议分工")}</label>}
    {task !== "chat" && text.trim() && <details className="sc-preview">
      <summary>{t("发送前预览")}</summary>
      <pre>{body}</pre>
    </details>}
    <div>
      {target?.online ? <div className="sc-receiver">
        <ReceiverFace target={target} />
        <ReceiverLabel label={agent ? target.name : t("主智能体 · {name}", { name: target.name })} sub={target.location} />
      </div> : <span>{list ? unavailable() : "…"}</span>}
      {list && !target?.online ? <button type="button" className="btn btn-soft" onClick={refresh}>{t("刷新")}</button> :
      <button type="button" className="btn btn-primary" disabled={busy || !target?.online || disabled || !text.trim()} onClick={submit}><Send size={15} />{t("发送")}</button>}
    </div>
  </div>;
}

export function FinanceAsk({ agent, entries, single, from, to }: { agent: string; entries: Entry[]; single?: boolean; from?: string; to?: string }) {
  const [question, setQuestion] = useState("");
  const [detail, setDetail] = useState(false);
  if (!entries.length) return null;
  const sum = new Map<string, number>();
  let income = 0, expense = 0;
  for (const row of entries) {
    const key = [t(entryTypes[row.type]), t(categoryNames[row.category]), t(paymentNames[row.payment]), t(accountNames[row.account])].join(" · ");
    sum.set(key, (sum.get(key) ?? 0) + row.cents);
    if (row.type === "income") income += row.cents;
    else expense += row.cents;
  }
  const money = (n: number) => (n < 0 ? "−¥" : "¥") + (Math.abs(n) / 100).toFixed(2);
  const lines = [...sum].map(([k, cents]) => k + " " + money(cents));
  const range = [from, to !== from ? to : ""].filter(Boolean).join(" – ");
  const header = [range, t("{n} 笔", { n: entries.length })].filter(Boolean).join(" · ");
  const totals = [t("收入") + " " + money(income), t("支出") + " " + money(expense), t("结余") + " " + money(income - expense)].join("\n");
  const purpose = single
    ? entries[0].type === "income" ? t("这笔收入已入账，请帮我核对，不要重复记账。") : t("这笔支出已入账，请帮我核对，不要重复记账。")
    : t("请根据以下账单汇总分析收支情况。");
  const details = !single && entries.length <= 50 && detail
    ? entries.map((e) => [e.date, t(entryTypes[e.type]), JSON.stringify(e.merchant), money(e.cents)].join(" ")) : [];
  const message = [purpose, question.trim(), [header, !single && totals].filter(Boolean).join("\n"), lines.join("\n"), details.join("\n")].filter(Boolean).join("\n\n");
  return <details className="sc-ask">
    <summary><Bot size={18} />{t("问问智能体")}<ChevronDown size={15} /></summary>
    <div>
      <textarea rows={2} maxLength={700} value={question} onChange={(e) => setQuestion(e.target.value)} aria-label={t("问问智能体")} placeholder={purpose} />
      {!single && entries.length <= 50 && <label className="sc-check"><input type="checkbox" checked={detail} onChange={(e) => setDetail(e.target.checked)} />{t("附上交易方和日期")}</label>}
      <Dispatch agent={agent} task="bill" text={message} />
    </div>
  </details>;
}
