import { Bot, Check, ChevronRight, CloudDownload, Inbox, KeyRound, Link2, Plus, Search, ShieldCheck, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { get, noBox, send, useBoot } from "../../api";
import { AssistantFace } from "./AssistantFace";
import { FolderRules, FolderSummary, SaveFolders } from "../../components/SaveFolders";
import { Sheet, ask, toast } from "../../components/Sheet";
import { day, k, t, tError } from "../../i18n";
import { defaultSaves, destinationTypes, grantInput, maxDirs, maxSaves, reviewChanged, reviewPath } from "../../resourceAccess";
import type { Grant, GrantInput, GrantMode, PreferredDirs } from "../../resourceAccess";
import type { IndexerConf } from "./IndexerPane";
import { pairResource, placeOf, sameTarget, type ResourceTarget } from "../../resourcePair";
import { GrantPicker, useGrantPanel, type Choice } from "./GrantPicker";
import { KeySheet } from "./KeySheet";
import { ErrorLine, FormActions, Label, RadioCards, Tile } from "./parts";

const path = "/settings/indexer/grants";
const modes = [
  { key: "search", label: k("只搜索"), icon: Search, hint: k("只查候选，不能保存或查看任务。") },
  { key: "confirm", label: k("逐次确认"), icon: ShieldCheck, hint: k("你在 Aleph 确认后才提交下载。") },
  { key: "auto", label: k("自动保存"), icon: CloudDownload, hint: k("无需你确认，可直接提交下载。") },
] as const;
const describe = (mode: GrantMode) => modes.find((x) => x.key === mode)!;
const grantName = (g: Grant) => g.id === "legacy" && g.name === "原有授权" ? t("原有授权") : g.name || t("原有授权");

type Editor = { grant?: Grant; choice?: Choice };
type FocusedGrant = { editor: Editor; face?: string; onClose: () => void };
type Action = "POST" | "PUT" | "DELETE" | "rotate";

// 一位助手一份授权。密钥只传给一次性的配对窗口，不放进设置或浏览器缓存。
export function AgentAccess({ conf, onChange, focused }: { conf: IndexerConf; onChange: (c: IndexerConf) => void; focused?: FocusedGrant }) {
  const grants = conf.grants ?? [];
  const [selecting, setSelecting] = useState(false);
  const pairing = useRef<AbortController | null>(null);
  useEffect(() => () => pairing.current?.abort(), []);
  const [editor, setEditor] = useState<Editor | null>(focused?.editor ?? null);
  const panel = useGrantPanel(!focused && (selecting || !!editor?.choice?.target || grants.some((g) => !!g.target?.profile)));
  const [secret, setSecret] = useState<{ key: string; title: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const lock = useRef(false);
  const closeEditor = () => { setEditor(null); focused?.onClose(); };
  const open = (grant?: Grant) => {
    setError(null);
    if (!grant) setSelecting(true);
    else setEditor({ grant });
  };
  const run = async (action: Action, grant?: Grant, input?: GrantInput, target?: ResourceTarget, pair = false) => {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError(null);
    try {
      const endpoint = grant ? path + "/" + encodeURIComponent(grant.id) : path;
      const rotate = action === "rotate";
      const update = async (signal?: AbortSignal) => {
        const body = action === "PUT" ? { ...input, stamp: grant?.stamp, ...(target && { rekey: true }) }
          : action === "POST" && target ? { ...input, target } : input;
        const { key, grant_id, reload, cleanup, ...next } = await send<IndexerConf & { key?: string; grant_id?: string; reload?: boolean; cleanup?: boolean }>(rotate ? "POST" : action, rotate ? endpoint + "/rotate" : endpoint, body, signal);
        onChange(next);
        window.dispatchEvent(new Event(reviewChanged));
        const g = next.grants.find((x) => x.id === grant_id);
        if (target && (!g || !sameTarget(g.target, target) || g.mode !== (input?.mode ?? grant?.mode))) throw new Error(tError("resource_target_invalid", "这个助手不可用或连接已变更，请刷新后重新选择。"));
        if (cleanup) toast.error(t("授权已撤销，Hermes 中的旧配置未移除。"));
        else if (target?.kind) toast.ok(reload ? t("已接入。请等待一两分钟后新建会话，若工具未出现，请重启 Hermes。") : t("配对成功。请在新的会话里试搜。"));
        else if (!pair && key) setSecret({ key, title: g ? grantName(g) : t("助手授权") });
        return key ?? "";
      };
      if (target && !target.kind && pair) {
        const ctl = new AbortController();
        pairing.current = ctl;
        let issuing = false, issued = false;
        const ok = await pairResource(target, input?.mode ?? grant!.mode, async (signal) => {
          issuing = true;
          const key = await update(signal);
          issued = true;
          return key;
        }, ctl.signal);
        // 取消发生在签发请求途中时，服务器可能已完成写入。重新读列表，不再尝试发送密钥。
        if (issuing && !issued) {
          closeEditor();
          toast.error(t("配对中断，旧权限可能仍有效。请核对当前授权，必要时重新配对。"));
          const fresh = await get<IndexerConf>("/settings/indexer").catch(() => null);
          if (fresh) onChange(fresh);
          return;
        }
        if (ctl.signal.aborted && !issued) return;
        if (!ok && !issued) {
          setError(t("未配对。请允许弹窗，在 Hostower 登录后重试。"));
          return;
        }
        if (ok) toast.ok(t("配对成功。请在新的会话里试搜。"));
        else toast.error(t("授权已保存，配对尚未确认。请在 Hostower 检查请求，必要时重新配对。"));
      } else await update();
      closeEditor();
    } catch (e) {
      if ((e as { code?: string }).code === "resource_grant_stale") {
        closeEditor();
        toast.error((e as Error).message);
        const fresh = await get<IndexerConf>("/settings/indexer").catch(() => null);
        if (fresh) onChange(fresh);
      } else if (editor) setError((e as Error).message);
      else toast.error((e as Error).message);
    } finally {
      pairing.current = null;
      lock.current = false;
      setBusy(false);
    }
  };

  const form = editor && <GrantEditor {...editor}
    face={focused?.face ?? panel.faceOf(editor.choice?.target ?? editor.grant?.target) ?? editor.choice?.face}
    busy={busy} error={error} onClose={() => { if (!lock.current || pairing.current) { pairing.current?.abort(); closeEditor(); } }} run={run}
    onBack={!focused && !editor.grant ? () => { closeEditor(); setError(null); setSelecting(true); } : undefined} />;
  // 技能库已经选定实例和智能体，关闭表单时留在原处，不能在编辑途中切换目标。
  if (focused) return form;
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
              {grant.target
                ? <AssistantFace profile={grant.target.profile} face={panel.faceOf(grant.target)} size={32} />
                : <Tile icon={Bot} />}
              <span className="row-text">
                <strong>{grantName(grant)}</strong>
                {grant.target && <span>{placeOf(grant.target)} · {grant.target.profile || t("默认助手")}</span>}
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
      <p className="set-foot">{t("每位助手单独授权。只能在你的索引里搜索，只能查看自己提交的下载。所有助手合计每小时最多保存 20 次。")}</p>
      {selecting && <GrantPicker grants={grants} panel={panel} onClose={() => setSelecting(false)} onPick={(choice) => {
        setSelecting(false);
        setEditor({ choice });
      }} />}
      {form}
      {secret && <KeySheet pairing title={secret.title} name="aleph_resources" path="/agent-resources" secret={secret.key} onClose={() => setSecret(null)} />}
    </>
  );
}

function GrantEditor({ grant, choice, face, busy, error, onClose, onBack, run }: Editor & {
  face?: string;
  onBack?: () => void;
  busy: boolean;
  error: string | null;
  onClose: () => void;
  run: (action: Action, grant?: Grant, input?: GrantInput, target?: ResourceTarget, pair?: boolean) => Promise<void>;
}) {
  const { boot } = useBoot();
  const [picking, setPicking] = useState(false);
  const [name, setName] = useState(grant ? grantName(grant) : choice?.name ?? "");
  const [mode, setMode] = useState<GrantMode>(grant?.mode ?? "search");
  const [limit, setLimit] = useState(grant?.limit ?? defaultSaves);
  const [dirs, setDirs] = useState(grant?.dirs ?? []);
  const [preferred, setPreferred] = useState<PreferredDirs>(grant?.preferred ?? {});
  const [invalid, setInvalid] = useState(false);
  const needsBox = mode !== "search" && noBox(boot);
  const input = grantInput({ name, mode, dirs, limit, preferred });
  const initial = grant?.dirs ?? [];
  const dirty = grant && (name !== grantName(grant) || mode !== grant.mode || (mode !== "search" &&
    (limit !== grant.limit || dirs.length !== initial.length || dirs.some((dir, i) => dir !== initial[i]) ||
      destinationTypes.some((type) => (preferred[type] || "") !== (grant.preferred?.[type] || "")))));

  const target = choice?.target ?? grant?.target;
  const changing = !!grant && !!target && grant.mode !== mode;
  const direct = !!target?.kind;
  const save = async (pair = false) => {
    if (busy || needsBox) return;
    if (!input) return setInvalid(true);
    if (mode === "auto" && grant?.mode !== mode && !(await ask(t("允许“{name}”无需你确认就保存到选好的目录？", { name: input.name }), t("自动保存")))) return;
    if (changing && !(await ask(t("旧密钥和未使用的结果将失效，已提交的任务记录保留。"), t("重新配对")))) return;
    await run(grant ? "PUT" : "POST", grant, input, !grant || changing ? target : undefined, pair || (changing && !direct));
  };

  return (
    <Sheet title={grant ? t("助手授权") : t("添加授权")} sub={grant && day(grant.created)} keep quiet onClose={onClose}>
      <form className="set-form grant-form grant-access" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <fieldset disabled={busy}>
          {target && <div className="grant-dest">
            <AssistantFace profile={target.profile} face={face} size={36} />
            <span className="grant-caption"><b>{choice?.name || grant?.name || t("默认助手")}</b><small>{placeOf(target)} · {target.profile || t("默认助手")}</small></span>
            {onBack && <button type="button" onClick={onBack}>{t("更改")}</button>}
          </div>}
          {grant?.target_hidden && <p className="set-note">{tError("resource_target_invalid", "这个助手不可用或连接已变更，请刷新后重新选择。")}</p>}
          <label className="field">
            <span>{t("助手名称")}</span>
            <input required pattern=".*\S.*" maxLength={40} value={name} autoComplete="off" onChange={(e) => setName(e.target.value)} />
          </label>
          {!grant?.target_hidden && <RadioCards<GrantMode> label={t("助手授权")} className="grant-modes" item="grant-mode" items={[...modes]} value={mode} onPick={setMode}>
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
          </RadioCards>}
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
                <div className="grant-limit">{t("授权目录")}<span>{dirs.length} / {maxDirs}</span></div>
                <FolderSummary dirs={dirs} onClick={() => setPicking(true)} />
                {!!dirs.length && <FolderRules dirs={dirs} preferred={preferred} onChange={setPreferred} />}
              </div>
            </>
          )}
          {!grant && target && !direct && <p className="set-note">{t("这位助手仅在 Hostower 中可见。可以手动接入，或使用原有配对方式。")}</p>}
          {invalid && !input && <ErrorLine error={!name.trim() ? t("助手名称") : t("至少选一个目录")} />}
          <ErrorLine error={error} />
          {grant && (
            <div className="grant-tools">
              {!grant.target_hidden && <button type="button" disabled={dirty} onClick={async () => (await ask(t("旧密钥和未使用的结果将失效，已提交的任务记录保留。"), t("换一把"))) && run("rotate", grant, undefined, target, !!target)}>
                {target ? <><Link2 size={16} aria-hidden />{t("重新配对")}</> : <><KeyRound size={16} aria-hidden />{t("换一把密钥")}</>}
              </button>}
              <button type="button" className="grant-revoke" onClick={async () => (await ask(t("撤销“{name}”的授权？已提交的下载不会取消。", { name: grantName(grant) }), t("撤销授权"), { danger: true })) && run("DELETE", grant)}>
                <Trash2 size={16} aria-hidden />{t("撤销授权")}
              </button>
            </div>
          )}
        </fieldset>
        <FormActions busy={busy || needsBox} busyLabel={busy ? (direct ? t("正在接入…") : t("正在保存…")) : t("保存")}
          label={direct && (!grant || changing) ? t("授权并接入") : changing ? t("授权并配对") : grant ? t("保存") : t("生成密钥")} onCancel={onClose}
          extra={!grant && target && !direct ? <button className="link" type="button" disabled={busy} onClick={() => void save(true)}>{t("在 Hostower 配对")}</button>
            : onBack && !target && <button className="link" type="button" disabled={busy} onClick={onBack}>{t("选择助手")}</button>} />
      </form>
      {picking && <SaveFolders selected={dirs} onClose={() => setPicking(false)} onPick={(next) => {
        setPicking(false);
        setDirs(next);
        setPreferred(Object.fromEntries(Object.entries(preferred).filter(([, dir]) => next.includes(dir))));
      }} />}
    </Sheet>
  );
}
