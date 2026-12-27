import { BellPlus, Pencil, TriangleAlert } from "lucide-react";
import { useRef, useState, type FormEvent } from "react";
import { createPortal } from "react-dom";
import { Link } from "react-router-dom";
import { send, useGet } from "../../api";
import { Loading } from "../../components/Loading";
import { DestinationRow } from "../../components/SaveFolders";
import { Sheet, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { isBook, kindLabel, mediaOf } from "../../saving";
import { useDst } from "../search/dst";
import { Switch } from "../settings/parts";
import { bindingWarning, followApi, followsApi, followsPath, grantLabel, localLabel, namingSummary, needsReview, reviewHint, type Follow, type FollowInput, type FollowProposal, type FollowsData } from "./followData";
import { followNaming, reviewGrantMatches, type FollowSeed } from "./followNaming";
import { FollowNameSheet } from "./FollowNameSheet";

type Editor = {
  seed?: FollowSeed; item?: Follow; proposal?: FollowProposal; snapshot?: FollowsData; feedError?: string;
  onClose: () => void; onSaved: (input: FollowInput) => void;
};
const kinds = ["series", "movie", "comic", "novel"] as const;

// 普通搜索没有结果时也能先订阅。下载预览还会带来用户核对过的类型、片名和目录。
export function FollowButton({ className = "btn btn-soft", disabled, ...seed }: FollowSeed & { className?: string; disabled?: boolean }) {
  const [open, setOpen] = useState(false);
  return <>
    <button className={className} type="button" disabled={disabled} aria-haspopup="dialog" onClick={() => setOpen(true)}>
      <BellPlus size={17} aria-hidden />{t("订阅")}
    </button>
    {open && createPortal(<FollowEditor seed={seed} onClose={() => setOpen(false)} onSaved={() => {
      setOpen(false);
      toast.ok(t("已订阅"), { label: t("资源订阅"), to: followsPath });
    }} />, document.body)}
  </>;
}

export function FollowEditor({ snapshot, seed, item, proposal, feedError, onClose, onSaved }: Editor) {
  const [rev, retry] = useState(0);
  const loaded = useGet<FollowsData>(snapshot ? null : followsApi, rev);
  const data = snapshot ?? loaded.data;
  const [busy, setBusy] = useState(false);
  const stale = proposal && data && (!proposal.scope || !proposal.rule.grant ||
    !data.grants.some((g) => g.id === proposal.rule.grant && g.scope === proposal.scope) ||
    (proposal.action === "edit" && !data.items.some((x) => x.id === proposal.id && x.rev === proposal.rev && x.grant === proposal.rule.grant && !x.stale)));
  return <Sheet title={item || proposal?.action === "edit" ? t("编辑订阅") : t("新建订阅")} keep quiet cover onClose={() => !busy && onClose()}>
    {loaded.error ? <p className="form-error" role="alert">{loaded.error} <button type="button" className="link" onClick={() => retry(rev + 1)}>{t("重试")}</button></p>
      : !data ? <Loading />
      : stale ? <p role="alert" className="form-error">{t("订阅或授权已变，请让助手重新确认。")}</p>
      : !data.ready && !item ? <FollowSetup />
      : <FollowForm initial={data} seed={seed} item={item} proposal={proposal} feedError={feedError} busy={busy} setBusy={setBusy} onClose={onClose} onSaved={onSaved} />}
  </Sheet>;
}

export function FollowSetup() {
  return <p className="form-hint">{t("请先连接资源搜索和 Lumibox。")} <Link className="link" to="/settings/indexer">{t("资源搜索")}</Link> · <Link className="link" to="/settings/lumibox">Lumibox</Link></p>;
}

// 编辑期间固定授权快照。服务或目录变更交给后端按 scope 拒绝，绝不默认换成本机。
function FollowForm({ initial, seed, item, proposal, feedError, busy, setBusy, onClose, onSaved }: Editor & {
  initial: FollowsData; busy: boolean; setBusy: (busy: boolean) => void;
}) {
  const [data] = useState(initial);
  const rule = proposal?.rule ?? item;
  const [title, setTitle] = useState(rule?.title ?? seed?.title ?? "");
  const [kind, setKind] = useState<FollowInput["kind"]>(rule?.kind ?? (seed?.kind && seed.kind !== "other" ? seed.kind : "series"));
  const [year, setYear] = useState(String(rule?.year || seed?.year || ""));
  const [season, setSeason] = useState(String(rule?.season || seed?.season || ""));
  const [continuous, setContinuous] = useState(!!rule?.continuous);
  const [from, setFrom] = useState(proposal?.needs_episode ? "" : String(rule?.from || ""));
  const [interval, setIntervalHours] = useState(rule?.interval || 12);
  const [naming, setNaming] = useState(() => followNaming(rule ?? seed));
  const [editingName, setEditingName] = useState(false);
  const [quality, setQuality] = useState(rule?.quality || 0);
  const [keyword, setKeyword] = useState(rule?.keyword || "");
  const grants = data.grants ?? [];
  const reselect = item?.stale || (seed?.review && !reviewGrantMatches(seed.review, grants));
  const [owner, setOwner] = useState<string | null>(reselect ? null : rule?.grant || seed?.review?.grant || "");
  const [chosen, setChosen] = useState(reselect ? "" : rule?.folder || (seed?.review && seed.dst) || "");
  const [auto, setAuto] = useState(!!rule?.auto && !item?.stale);
  const [error, setError] = useState("");
  const lock = useRef(false);
  const series = kind === "series";
  const video = !isBook(kind);
  const grant = grants.find((g) => g.id === owner);
  const local = !proposal && owner === "";
  const validOwner = local || (!!grant && (!proposal || (grant.id === proposal.rule.grant && grant.scope === proposal.scope)));
  const suggested = !reselect && kind === seed?.kind ? seed.dst : undefined;
  const dst = useDst(mediaOf(kind), suggested);
  const dirs = (local ? dst.dirs : grant?.dirs ?? []).filter((dir) => dir !== "/");
  const suggestedDir = suggested && dirs.includes(suggested) ? suggested : undefined;
  const folder = local ? chosen || (!reselect && dst.ready ? suggested || dst.dst : "") : dirs.includes(chosen) ? chosen : "";
  const canAuto = grant?.mode === "auto" && series && Number(season) > 0;
  const canContinue = series && Number(season) === 1;
  const requireFrom = !!proposal && (proposal.needs_episode || (auto && canAuto));
  const editing = item?.id || (proposal?.action === "edit" && proposal.id);
  const ready = !feedError && data.ready && validOwner && !!folder && folder !== "/" && !!title.trim() && (!local || dst.ready)
    && (!requireFrom || (series && Number(from) > 0));

  const save = async (e: FormEvent) => {
    e.preventDefault();
    e.stopPropagation();
    if (!ready || lock.current) return;
    lock.current = true;
    setBusy(true);
    setError("");
    const input: FollowInput = {
      ...(video ? naming : followNaming()),
      title: title.trim(), kind, season: series ? Number(season) : 0, from: series ? Number(from) : 0,
      year: video ? Number(year) : 0, quality: video ? quality : 0, keyword: keyword.trim(),
      interval, folder, grant: grant?.id ?? "", auto: auto && canAuto, continuous: continuous && canContinue,
    };
    try {
      if (proposal && proposal.expires * 1000 <= Date.now()) throw new Error(t("已失效"));
      await send("POST", editing ? followApi({ id: editing }) : followsApi,
        { ...input, rev: proposal?.rev ?? item?.rev, scope: grant?.scope ?? data.scope, proposal: proposal?.card });
      onSaved(input);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      lock.current = false;
      setBusy(false);
    }
  };
  return <><form className="follow-form" onSubmit={save}>
    <fieldset disabled={busy}>
      <label className="field">
        <span>{t("搜索的名字")}</span>
        <input required maxLength={100} value={title} autoComplete="off" onChange={(e) => setTitle(e.target.value)} />
      </label>
      <div className="follow-fields">
        <label className="field">
          <span>{t("类型")}</span>
          <select value={kind} disabled={proposal?.needs_episode} onChange={(e) => { setKind(e.target.value as FollowInput["kind"]); setAuto(false); setContinuous(false); }}>
            {kinds.map((k) => <option key={k} value={k}>{t(kindLabel[k])}</option>)}
          </select>
        </label>
        <label className="field">
          <span>{t("检查间隔")}</span>
          <select value={interval} onChange={(e) => setIntervalHours(Number(e.target.value))}>
            {[6, 12, 24, 72].map((n) => <option key={n} value={n}>{t("{n} 小时", { n })}</option>)}
          </select>
        </label>
      </div>
      {video && <div className="follow-fields">
        <label className="field">
          <span>{t("搜索年份")}</span>
          <input inputMode="numeric" type="number" min={1888} max={2100} placeholder={t("不限")} value={year} onChange={(e) => setYear(e.target.value)} />
        </label>
        {series && <>
          <label className="field">
            <span>{t("第几季")}</span>
            <input inputMode="numeric" type="number" min={1} max={999} placeholder={t("不限")} value={season}
              onChange={(e) => { setSeason(e.target.value); setAuto(false); setContinuous(false); }} />
          </label>
          <label className="field">
            <span>{t("起始集")}{requireFrom && " *"}</span>
            <input inputMode="numeric" type="number" min={1} max={99999} required={requireFrom}
              placeholder={requireFrom ? t("必填") : t("不限")} value={from} onChange={(e) => setFrom(e.target.value)} />
          </label>
        </>}
      </div>}
      {canContinue && <label className="follow-continuous">
        <input type="checkbox" checked={continuous} onChange={(e) => setContinuous(e.target.checked)} />
        <span>{t("连续编号，也匹配未写季数的单集（如 EP288）")}</span>
      </label>}
      <div className="follow-fields">
        {video && <label className="field">
          <span>{t("最低画质")}</span>
          <select value={quality} onChange={(e) => setQuality(Number(e.target.value))}>
            {[0, 720, 1080, 2160].map((n) => <option key={n} value={n}>{n ? n + "p" : t("不限")}</option>)}
          </select>
        </label>}
        <label className="field">
          <span>{t("资源名须包含")}</span>
          <input maxLength={40} autoComplete="off" placeholder={video ? t("如中文字幕") : t("不限")} value={keyword} onChange={(e) => setKeyword(e.target.value)} />
        </label>
      </div>
      {!data.ready ? <FollowSetup /> : reselect && (!validOwner || !folder) && <p role="alert" className="review-note"><TriangleAlert size={18} aria-hidden />{bindingWarning()}</p>}
      {proposal && grant ? <div className="follow-owner">
        <span>{t("由谁跟进")}</span><bdi>{grantLabel(grant)}</bdi>
      </div> : <label className="field">
        <span className="follow-grant-label">{t("由谁跟进")}
          {grant && <small>{t("授权")} · {grant.mode === "auto" ? t("自动保存") : t("逐次确认")}</small>}
        </span>
        <select value={validOwner ? owner ?? "" : "-"} onChange={(e) => {
          const id = e.target.value;
          const options = grants.find((g) => g.id === id)?.dirs.filter((dir) => dir !== "/") ?? [];
          setOwner(id);
          setChosen(reselect ? "" : options.includes(folder) ? folder : options.length === 1 ? options[0] : "");
          setAuto(false);
        }}>
          {!validOwner && <option disabled value="-">{t("选择助手")}</option>}
          <option value="">{localLabel()} · {t("提醒我确认")}</option>
          {grants.map((g) => <option key={g.id} value={g.id}>{grantLabel(g)}{g.id !== owner && " · " + (g.mode === "auto" ? t("自动保存") : t("逐次确认"))}</option>)}
        </select>
      </label>}
      {validOwner && <div className="dst-row">
        <strong>{t("保存到")}</strong>
        <DestinationRow key={owner} current={folder || (local && !dirs.length ? "/" : "")} disabled={busy || (local && !dst.ready)}
          dirs={dirs} recommended={suggestedDir} onChange={setChosen} browsing={local} />
        {local && dst.ready && (folder === "/" || !dirs.length && !folder) && <p className="form-hint">{t("请选择根目录下的文件夹。")}</p>}
      </div>}
      {video && <button type="button" className="follow-name-row" aria-haspopup="dialog" onClick={() => setEditingName(true)}>
        <strong>{t("保存命名")}</strong>
        <bdi>{namingSummary(naming)}</bdi>
        <Pencil size={16} aria-hidden />
      </button>}
      <div className="follow-mode">
        <div>
          <strong>{series ? t("自动保存") : t("提醒我确认")}</strong>
          <p className="form-hint">{auto && canAuto ? t("仅自动保存能确认匹配的单集，其余等你确认。")
            : proposal && needsReview(proposal) ? reviewHint()
            : series && !canAuto ? t("指定季数并选择允许自动保存的助手，才能自动下载单集。") : t("找到新资源后，由你确认下载。")}
            {!grants.length && data.ready && <> <Link to="/settings/indexer" className="link">{t("助手授权")}</Link></>}
          </p>
        </div>
        {series && <Switch label={t("自动保存")} on={auto && canAuto} disabled={!canAuto || busy} onChange={setAuto} />}
      </div>
    </fieldset>
    <div className="sheet-actions">
      {(feedError || error) && <p role="alert" className="form-error">{feedError || error}</p>}
      <button type="button" className="btn btn-soft" disabled={busy} onClick={onClose}>{t("取消")}</button>
      <button type="submit" className="btn btn-primary" disabled={!ready || busy} aria-busy={busy}>{busy ? t("正在提交…") : editing ? t("保存") : t("订阅")}</button>
    </div>
  </form>
  {editingName && <FollowNameSheet title={title} year={year} value={naming} onClose={() => setEditingName(false)}
    onApply={(next) => { setNaming(next); setEditingName(false); }} />}
  </>;
}
