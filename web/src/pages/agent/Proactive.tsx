import { Check, MessageCircleMore, Moon } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { send, useGet } from "../../api";
import { Loading } from "../../components/Loading";
import { PickRow } from "../../components/PickMenu";
import { Sheet, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { ErrorLine, Switch } from "../settings/parts";
import { hostName } from "./hochat";
import { dayTime, stampOf, type Person } from "./people";
import { PersonFace } from "./PersonFace";

interface Preferences {
  binding: string;
  enabled: boolean;
  interval: number;
  dailyLimit: number;
  quietStart: string;
  quietEnd: string;
  timezone: string;
  followup: boolean;
  recommend: boolean;
  chat: boolean;
}

type Settings = Preferences & { available: boolean; nextAt?: string; sessionMissing?: boolean };

// 只提交表单字段，保留原绑定。换设备后除非明确选择，不移动已保存的免打扰时段。
function preferences(data: Settings, zone: string): Preferences {
  const { binding, enabled, interval, dailyLimit, quietStart, quietEnd, timezone, followup, recommend, chat } = data;
  return { binding, enabled, interval, dailyLimit, quietStart, quietEnd, timezone: timezone || zone, followup, recommend, chat };
}

export function ProactiveStamp({ at }: { at: number }) {
  return (
    <span className="stamp proactive-stamp" data-nofind>
      <MessageCircleMore size={14} aria-hidden />
      {t("主动消息")}{at > 0 && " · " + stampOf(at)}
    </span>
  );
}

export function ProactiveSheet({ path, p, onClose, onNew }: { path: string; p: Person; onClose: () => void; onNew: () => void }) {
  const [rev, reload] = useState(0);
  const { data, error, errorCode } = useGet<Settings>(path, rev);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<(Error & { code?: string }) | null>(null);
  const pending = useRef<AbortController | null>(null);
  useLayoutEffect(() => () => pending.current?.abort(), []);
  const save = async (prefs: Preferences) => {
    if (pending.current) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setProblem(null);
    try {
      await send("PUT", path, prefs, ctl.signal);
      if (ctl.signal.aborted) return;
      onClose();
      toast.ok(t("已保存"));
    } catch (e) {
      if (ctl.signal.aborted) return;
      pending.current = null;
      setBusy(false);
      setProblem(e as Error);
    }
  };
  const missing = errorCode === "proactive_session" || (!error && problem?.code === "proactive_session");
  const peer = p.peers[0];
  const sub = [p.name, p.agent ? t("直接连接") : t("经 Hostower"), peer && hostName(peer, p.cards), p.bot?.profile ?? peer?.profile].filter(Boolean).join(" · ");
  const unavailable = data?.sessionMissing
    ? t("无法核对原话题。你仍可关闭这位智能体的主动沟通。")
    : p.agent ? t("请先更新 Hermes 的 aleph-link 插件并确认双向绑定。") : t("请确认 Hostower 已更新。仅受管的 Hermes 且主机允许无人值守自动执行时可用。需要审批或主机敏感度高时不会主动联系。");
  return (
    <Sheet quiet title={t("主动沟通")} sub={sub} icon={<PersonFace p={p} size={40} />} onClose={() => !busy && onClose()}>
      {!data && !error && <Loading />}
      <ErrorLine error={error ?? (missing ? problem?.message ?? null : null)} />
      {data && !data.available && <p className="form-hint">{unavailable}</p>}
      {error || missing || (data && !data.available && !data.enabled) ? (
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={() => { setProblem(null); reload(rev + 1); }}>{t("再试一次")}</button>
          {missing && <button type="button" className="btn btn-primary" onClick={onNew}>{t("新话题")}</button>}
        </div>
      ) : data && (
        <PreferencesForm key={data.binding} initial={data} busy={busy} error={problem?.message ?? null} onSave={save} onCancel={onClose} />
      )}
    </Sheet>
  );
}

function PreferencesForm({ initial, busy, error, onSave, onCancel }: {
  initial: Settings;
  busy: boolean;
  error: string | null;
  onSave: (prefs: Preferences) => void;
  onCancel: () => void;
}) {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  const [original] = useState(() => preferences(initial, zone));
  const [prefs, set] = useState(original);
  const [quiet, setQuiet] = useState(!!prefs.quietStart);
  const change = (next: Partial<Preferences>) => set((old) => ({ ...old, ...next }));
  const { enabled, timezone, quietStart, quietEnd } = prefs;
  const topics = [
    ["followup", t("话题跟进")],
    ["recommend", t("分享推荐")],
    ["chat", t("日常闲聊")],
  ] as const;
  const invalid = !enabled ? null
    : !topics.some(([key]) => prefs[key]) ? t("请至少选择一种话题。")
    : quiet && (!quietStart || !quietEnd || quietStart === quietEnd) ? t("请填写两个不同的时间。") : null;
  // 关闭时不要提交改到一半的时间。没有变化时不重复保存，以免推迟下一次检查。
  const next = !enabled ? { ...original, enabled } : quiet ? prefs : { ...prefs, quietStart: "", quietEnd: "" };
  const changed = (Object.keys(original) as (keyof Preferences)[]).some((key) => next[key] !== original[key]);
  const blocked = busy || !changed || !!invalid || (enabled && !initial.available);
  const when = initial.nextAt ? Date.parse(initial.nextAt) : 0;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!blocked) onSave(next);
  };
  return (
    <form className="proactive sheet-set" onSubmit={submit}>
      <div className="set-group">
        <label className="set-row">
          <span className="row-text">
            <strong>{t("允许主动联系我")}</strong>
            <span>{t("聊过才会联系。有合适的话题才发消息，你没回复就不再追问。每次检查都可能消耗模型用量。")}</span>
          </span>
          <Switch label={t("允许主动联系我")} on={enabled} onChange={(enabled) => change({ enabled })} disabled={busy || (!initial.available && !enabled)} />
        </label>
      </div>
      {enabled && initial.available && (
        <>
          <div className="set-group">
            <PickRow title={t("检查间隔")} value={String(prefs.interval)} options={[60, 180, 360, 720, 1440].map((n) => ({ key: String(n), label: t("{n} 小时", { n: n / 60 }) }))}
              disabled={busy} onPick={(n) => change({ interval: Number(n) })} />
            <PickRow title={t("每天最多发几条")} value={String(prefs.dailyLimit)} options={[1, 2, 3, 4, 5].map((n) => ({ key: String(n), label: String(n) }))}
              disabled={busy} onPick={(n) => change({ dailyLimit: Number(n) })} />
          </div>
          <div className="set-group">
            <label className="set-row">
              <Moon size={18} aria-hidden />
              <span className="row-text"><strong>{t("免打扰")}</strong></span>
              <Switch label={t("免打扰")} on={quiet} disabled={busy} onChange={(on) => {
                if (on && !quietStart && !quietEnd) change({ quietStart: "22:00", quietEnd: "08:00" });
                setQuiet(on);
              }} />
            </label>
            {quiet && (
              <div className="proactive-hours">
                <label className="field">
                  <span>{t("开始时间")}</span>
                  <input type="time" required disabled={busy} value={quietStart} onChange={(e) => change({ quietStart: e.target.value })} />
                </label>
                <label className="field">
                  <span>{quietEnd && quietEnd < quietStart ? t("结束时间（次日）") : t("结束时间")}</span>
                  <input type="time" required disabled={busy} value={quietEnd} onChange={(e) => change({ quietEnd: e.target.value })} />
                </label>
              </div>
            )}
          </div>
          <p className="set-foot">
            {t("按 {zone} 计算时间和每日上限。", { zone: timezone })}
            {timezone !== zone && <button className="proactive-zone" type="button" disabled={busy} onClick={() => change({ timezone: zone })}>{t("使用本机时区")}</button>}
            {!changed && when > 0 && <span className="proactive-next">{t("下次检查（本机时间）{time}", { time: dayTime(when / 1000) })}</span>}
          </p>
          <h3 className="set-label">{t("想聊的话题")}</h3>
          <div className="proactive-topics" role="group" aria-label={t("想聊的话题")}>
            {topics.map(([key, text]) => (
              <button key={key} type="button" aria-pressed={prefs[key]} disabled={busy} onClick={() => change({ [key]: !prefs[key] })}>
                <span>{prefs[key] && <Check size={13} strokeWidth={3} aria-hidden />}</span>{text}
              </button>
            ))}
          </div>
        </>
      )}
      <ErrorLine error={invalid || error} />
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" disabled={busy} onClick={onCancel}>{t("取消")}</button>
        <button type="submit" className="btn btn-primary" disabled={blocked}>{busy ? t("正在保存…") : t("保存")}</button>
      </div>
    </form>
  );
}
