import { Bot, Check, ChevronRight, CloudDownload, Inbox, KeyRound, Plus, Search, ShieldCheck, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import { noBox, send, useBoot } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { Sheet, ask, toast } from "../../components/Sheet";
import { day, k, t } from "../../i18n";
import { grantInput, maxDirs, maxSaves, reviewChanged, reviewPath } from "../../resourceAccess";
import type { Grant, GrantInput, GrantMode } from "../../resourceAccess";
import type { IndexerConf } from "./IndexerPane";
import { KeySheet } from "./KeySheet";
import { DirList, ErrorLine, FormActions, Label, RadioCards, Tile } from "./parts";

const path = "/settings/indexer/grants";
const modes = [
  { key: "search", label: k("只搜索"), icon: Search, hint: k("只查候选，不能保存或查看任务。") },
  { key: "confirm", label: k("逐次确认"), icon: ShieldCheck, hint: k("你在 Aleph 确认后才提交下载。") },
  { key: "auto", label: k("自动保存"), icon: CloudDownload, hint: k("无需你确认，可直接提交下载。") },
] as const;
const describe = (mode: GrantMode) => modes.find((x) => x.key === mode)!;
const grantName = (g: Grant) => g.id === "legacy" && g.name === "原有授权" ? t("原有授权") : g.name || t("原有授权");

type Editor = { grant?: Grant };
type Action = "POST" | "PUT" | "DELETE" | "rotate";

// 一位助手一份授权。密钥只传给一次性的配对窗口，不放进设置或浏览器缓存。
export function AgentAccess({ conf, onChange }: { conf: IndexerConf; onChange: (c: IndexerConf) => void }) {
  const grants = conf.grants ?? [];
  const [editor, setEditor] = useState<Editor | null>(null);
  const [secret, setSecret] = useState<{ key: string; title: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const lock = useRef(false);
  const open = (grant?: Grant) => {
    setError(null);
    setEditor({ grant });
  };
  const run = async (action: Action, grant?: Grant, input?: GrantInput) => {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError(null);
    try {
      const endpoint = grant ? path + "/" + encodeURIComponent(grant.id) : path;
      const rotate = action === "rotate";
      const { key, grant_id, ...next } = await send<IndexerConf & { key?: string; grant_id?: string }>(rotate ? "POST" : action, rotate ? endpoint + "/rotate" : endpoint, input);
      onChange(next);
      setEditor(null);
      window.dispatchEvent(new Event(reviewChanged));
      if (key) {
        const g = next.grants.find((x) => x.id === grant_id);
        setSecret({ key, title: g ? grantName(g) : t("助手授权") });
      }
    } catch (e) {
      if (editor) setError((e as Error).message);
      else toast.error((e as Error).message);
    } finally {
      lock.current = false;
      setBusy(false);
    }
  };

  return (
    <>
      <div className="grant-head">
        <Label>{t("助手授权")}</Label>
        <Link to={reviewPath}><Inbox size={17} aria-hidden />{t("保存请求")}</Link>
      </div>
      <div className="set-group grant-group">
        {grants.map((grant) => (
          <div key={grant.id}>
            <button type="button" className="set-row set-row-btn" disabled={busy} onClick={() => open(grant)} aria-haspopup="dialog">
              <Tile icon={Bot} />
              <span className="row-text">
                <strong>{grantName(grant)}</strong>
                <span>{t(describe(grant.mode).label)}{grant.mode !== "search" && " · " + t("{n} 个目录 · 每小时最多 {limit} 次", { n: grant.dirs.length, limit: grant.limit })}</span>
              </span>
              <ChevronRight className="set-chev" size={18} aria-hidden />
            </button>
            {grant.id === "legacy" && grant.mode === "auto" && (
              <div className="grant-legacy">
                <p>{t("原有密钥允许助手直接保存。改为逐次确认后，每次下载都要由你批准。")}</p>
                <button type="button" className="btn btn-soft btn-sm" disabled={busy} onClick={() => run("PUT", grant, { name: grant.name || grantName(grant), mode: "confirm", dirs: grant.dirs, limit: grant.limit })}>
                  {t("改为逐次确认")}
                </button>
              </div>
            )}
          </div>
        ))}
        <button type="button" className="set-row set-row-btn grant-add" disabled={busy} onClick={() => open()} aria-haspopup="dialog">
          <Plus size={20} aria-hidden />{t("添加授权")}
        </button>
      </div>
      <p className="set-foot">{t("每位助手单独授权。只能在你的索引里搜索，只能查看自己提交的下载。所有助手合计每小时最多保存 10 次。")}</p>
      {editor && <GrantEditor {...editor} busy={busy} error={error} onClose={() => !lock.current && setEditor(null)} run={run} />}
      {secret && <KeySheet pairing title={secret.title} name="aleph_resources" path="/agent-resources" secret={secret.key} onClose={() => setSecret(null)} />}
    </>
  );
}

function GrantEditor({ grant, busy, error, onClose, run }: Editor & {
  busy: boolean;
  error: string | null;
  onClose: () => void;
  run: (action: Action, grant?: Grant, input?: GrantInput) => Promise<void>;
}) {
  const { boot } = useBoot();
  const [picking, setPicking] = useState(false);
  const [name, setName] = useState(grant ? grantName(grant) : "");
  const [mode, setMode] = useState<GrantMode>(grant?.mode ?? "search");
  const [limit, setLimit] = useState(grant?.limit ?? maxSaves);
  const [dirs, setDirs] = useState(grant?.dirs ?? []);
  const [invalid, setInvalid] = useState(false);
  const needsBox = mode !== "search" && noBox(boot);
  const input = grantInput({ name, mode, dirs, limit });
  const initial = grant?.dirs ?? [];
  const dirty = grant && (name !== grantName(grant) || mode !== grant.mode || (mode !== "search" &&
    (limit !== grant.limit || dirs.length !== initial.length || dirs.some((dir, i) => dir !== initial[i]))));

  const save = async () => {
    if (busy || needsBox) return;
    if (!input) return setInvalid(true);
    if (mode === "auto" && grant?.mode !== mode && !(await ask(t("允许“{name}”无需你确认就保存到选好的目录？", { name: input.name }), t("自动保存")))) return;
    await run(grant ? "PUT" : "POST", grant, input);
  };

  return (
    <Sheet title={grant ? t("助手授权") : t("添加授权")} sub={grant && day(grant.created)} keep quiet onClose={onClose}>
      <form className="set-form grant-form" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <fieldset disabled={busy}>
          <label className="field">
            <span>{t("助手名称")}</span>
            <input required pattern=".*\S.*" maxLength={40} value={name} autoComplete="off" onChange={(e) => setName(e.target.value)} />
          </label>
          <RadioCards<GrantMode> label={t("助手授权")} className="grant-modes" item="grant-mode" items={[...modes]} value={mode} onPick={setMode}>
            {(key, on, label) => {
              const { icon: Icon, hint } = describe(key);
              return (
                <>
                  <Icon size={20} aria-hidden />
                  <span><strong>{label}</strong><small>{t(hint)}</small></span>
                  <span className="grant-check">{on && <Check size={14} strokeWidth={3} aria-hidden />}</span>
                </>
              );
            }}
          </RadioCards>
          {needsBox ? (
            <Link className="link" to="/settings/lumibox">{t("还没有连接 Lumibox")}</Link>
          ) : mode !== "search" && (
            <>
              <label className="grant-limit">
                {t("每小时最多保存次数")}
                <select value={limit} onChange={(e) => setLimit(Number(e.target.value))}>
                  {Array.from({ length: maxSaves }, (_, i) => <option key={i} value={i + 1}>{i + 1}</option>)}
                </select>
              </label>
              <div>
                <div className="grant-limit">{t("可以存到的目录")}<span>{dirs.length} / {maxDirs}</span></div>
                <DirList dirs={dirs} onRemove={(d) => setDirs(dirs.filter((x) => x !== d))} onAdd={dirs.length < maxDirs ? () => setPicking(true) : undefined} addLabel={t("选 Agent 可以存到的目录")} />
              </div>
            </>
          )}
          {invalid && !input && <ErrorLine error={!name.trim() ? t("助手名称") : t("至少选一个才能打开")} />}
          <ErrorLine error={error} />
          {grant && (
            <div className="grant-tools">
              <button type="button" disabled={dirty} onClick={async () => (await ask(t("旧密钥和未使用的结果将失效，已提交的任务记录保留。"), t("换一把"))) && run("rotate", grant)}>
                <KeyRound size={16} aria-hidden />{t("换一把密钥")}
              </button>
              <button type="button" className="grant-revoke" onClick={async () => (await ask(t("撤销“{name}”的授权？已提交的下载不会取消。", { name: grantName(grant) }), t("撤销授权"), { danger: true })) && run("DELETE", grant)}>
                <Trash2 size={16} aria-hidden />{t("撤销授权")}
              </button>
            </div>
          )}
        </fieldset>
        <FormActions busy={busy || needsBox} busyLabel={busy ? t("正在保存…") : t("保存")} label={grant ? t("保存") : t("添加授权")} onCancel={onClose} />
      </form>
      {picking && <DirPicker title={t("选 Agent 可以存到的目录")} initial="/" onClose={() => setPicking(false)} onPick={(dir) => {
        setPicking(false);
        if (!dirs.includes(dir)) setDirs([...dirs, dir]);
      }} />}
    </Sheet>
  );
}
