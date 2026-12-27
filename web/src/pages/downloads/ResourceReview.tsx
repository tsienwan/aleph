import { ArrowUpRight, Clock3, FolderPen, Pencil, RotateCcw, TriangleAlert } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { send } from "../../api";
import { Cover } from "../../components/Cover";
import { sourceName } from "../../components/MetaPick";
import { PickSheet } from "../../components/PickSheet";
import { DestinationRow } from "../../components/SaveFolders";
import { breakable } from "../../components/SaveSheet";
import { Sheet, ask, toast } from "../../components/Sheet";
import { humanSize } from "../../files";
import { t, tError, useLang } from "../../i18n";
import { reviewPath, reviewState, type ResourceRequest, type ReviewEdit } from "../../resourceAccess";
import { kindLabel, mediaOf } from "../../saving";
import { FollowButton } from "./FollowButton";
import { reviewFollowSeed } from "./followNaming";
import { announceReview } from "./reviewFeed";

export const requestsPath = "/resources/requests";
export const seconds = () => Math.floor(Date.now() / 1000);
export const who = (item: Pick<ResourceRequest, "grant_id" | "name">) => item.grant_id === "legacy" && (!item.name || item.name === "原有授权") ? t("原有授权") : item.name || t("助手授权");
const deadline = (at: number) => new Intl.DateTimeFormat(document.documentElement.lang || undefined, { dateStyle: "short", timeStyle: "short" }).format(new Date(at * 1000));

export function status(state: ReturnType<typeof reviewState>) {
  switch (state) {
    case "pending": return t("待确认");
    case "uncertain": return t("待核对");
    case "submitting": return t("正在提交…");
    case "stale": return t("已失效");
  }
}

export function CardHead({ icon, label, name, review = false }: { icon: ReactNode; label: string; name: string; review?: boolean }) {
  return <div className="save-card-head">
    <span className="save-card-status" role="status">{icon}{label}</span>
    <bdi>{name}</bdi>
    <Link to={review ? reviewPath : "/downloads"} aria-label={t("看下载任务")} title={t("看下载任务")}><ArrowUpRight size={18} aria-hidden /></Link>
  </div>;
}

export function ResourceTitle({ item }: { item: Pick<ResourceRequest, "title" | "source" | "size"> }) {
  return <div className="review-summary">
    <strong><bdi>{breakable(item.title)}</bdi></strong>
    <span><bdi title={t("来源")}>{item.source || t("来源不明")}</bdi><span title={t("大小")}>{item.size > 0 ? humanSize(item.size) : t("大小不明")}</span></span>
  </div>;
}

function ReviewFolder({ item, busy, error, apply, close }: {
  item: ResourceRequest; busy: boolean; error: string; apply: (child: string) => void; close: () => void;
}) {
  const [child, setChild] = useState(item.naming?.save.folder ?? "");
  return <Sheet title={t("作品子目录")} sub={item.dst} cover keep onClose={close}>
    <form onSubmit={(e) => { e.preventDefault(); apply(child.trim()); }}>
      <label className="field">
        <span>{t("文件夹名称")}</span>
        <input autoComplete="off" maxLength={90} value={child} onChange={(e) => setChild(e.target.value)} disabled={busy} />
      </label>
      <p className={error ? "form-error" : "form-hint"} role="status">{error || (item.naming?.save.folder_style
        ? t("自定义子目录优先，留空使用所选目录格式。") : t("只填一层子目录名，留空按作品自动命名。"))}</p>
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" disabled={busy} onClick={close}>{t("取消")}</button>
        <button type="submit" className="btn btn-primary" disabled={busy} aria-busy={busy}>{t("更新预览")}</button>
      </div>
    </form>
  </Sheet>;
}

// 弹窗和会话内卡片共用一套审批。即使其他页面正在替换目录，也只对眼前核对过的编号操作。
export function ResourceReview({ item, current, now, onClose, refresh, replace }: {
  item: ResourceRequest;
  current?: ResourceRequest;
  now: number;
  onClose?: () => void;
  refresh: () => void;
  replace: (next: ResourceRequest) => void;
}) {
  const lang = useLang();
  const [working, setWorking] = useState<"folder" | "approve" | "reject" | "edit" | null>(null);
  const [editor, setEditor] = useState<"name" | "child" | null>(null);
  const [folderError, setFolderError] = useState("");
  const [picking, setPicking] = useState<string | null>(null);
  const [checkAgain, setCheckAgain] = useState(false);
  const [updated, setUpdated] = useState("");
  const lock = useRef(false);
  const actions = useRef<HTMLDivElement>(null);
  const changing = working === "folder";
  const busy = working !== null;
  // 改选会换审批编号。轮询可能先看到新编号，等改选接口返回再整体替换预览。
  const state = busy ? item.state : checkAgain ? "stale" : reviewState(item, current, now);
  const changed = state === "stale" && current && !onClose && reviewState(current, current, now) === "pending";
  // 别页改选时展示新的预览信息，但移除原确认按钮，直到手动核对这一份。
  const preview = changed ? current : item;
  const uncertain = state === "uncertain";
  const canPick = state === "pending" && !!item.dirs?.length;
  const needsFolder = canPick && !item.dirs?.includes(item.dst ?? "");
  const needsChange = needsFolder || !!item.naming?.taken;
  const changeFolder = async (dst: string, edit?: ReviewEdit) => {
    if (lock.current || (!edit && dst === item.dst) || !item.dirs?.includes(dst)) return;
    if (reviewState(item, current, seconds()) !== "pending") {
      refresh();
      return;
    }
    lock.current = true;
    setWorking(edit ? "edit" : "folder");
    setPicking(edit && "pick" in edit ? edit.pick.id : "own");
    setUpdated("");
    setFolderError("");
    try {
      const next = await send<ResourceRequest>("POST", requestsPath + "/" + encodeURIComponent(item.id) + "/folder", { dst, edit });
      if (!next?.id || next.id === item.id || next.grant_id !== item.grant_id || next.dst !== dst || next.state !== "pending") {
        throw new Error(t("请求已过期或内容已变，请重新核对。"));
      }
      replace(next);
      setUpdated(edit ? t("保存请求已更新，请重新核对。") : t("目录已更新，请重新确认。"));
      setEditor(null);
      // 关闭输入框后，确认按钮可能还在手机的会话输入栏下面。
      if (!onClose) requestAnimationFrame(() => actions.current?.scrollIntoView({ block: "nearest" }));
    } catch (e) {
      const err = e as Error & { code?: string };
      if (editor === "child" && err.code && err.code !== "agent_request_stale") setFolderError(err.message);
      else toast.error(err.message);
      // 手写出错或资料库暂时不可用，保留输入；审批失效时不能回到原预览继续确认。
      if (!edit || !err.code || err.code === "agent_request_stale") {
        setCheckAgain(true);
        setEditor(null);
        onClose?.();
      }
    } finally {
      lock.current = false;
      setPicking(null);
      setWorking(null);
      announceReview();
    }
  };
  const handle = async (action: "approve" | "reject") => {
    if (lock.current || (action === "approve" && needsChange) || (state !== "pending" && !(uncertain && action === "reject"))) return;
    if (uncertain && !(await ask(t("已在下载任务中核对？这里只移除提示，不会重发或取消下载。"), t("已核对")))) return;
    if (reviewState(item, current, seconds()) !== state) {
      refresh();
      return;
    }
    if (lock.current) return;
    lock.current = true;
    setWorking(action);
    try {
      await send("POST", requestsPath + "/" + encodeURIComponent(item.id) + "/" + action);
      if (action === "approve" && onClose) toast.ok(t("已交给 Lumibox"), { label: t("看下载任务"), to: "/downloads" });
      // 成功后保留锁，等新状态替换掉这组操作。慢回读期间不能重复提交。
    } catch (e) {
      toast.error((e as Error).message);
      lock.current = false;
      setWorking(null);
      setCheckAgain(true);
    } finally {
      onClose?.();
      announceReview();
    }
  };

  // 选择器已经显示了主目录和上级路径，只在最终目录有变化时再展示完整的落盘位置。
  const showFolder = !!preview.folder && !needsFolder && (!canPick || preview.folder !== preview.dst);
  const showName = !!preview.filename && preview.filename !== preview.title;
  const naming = canPick && !needsFolder ? item.naming : undefined;
  const follow = naming && reviewFollowSeed(item);
  const apply = (edit: ReviewEdit) => changeFolder(item.dst ?? "", edit);
  const closeEditor = () => {
    if (!lock.current) {
      setEditor(null);
      setFolderError("");
    }
  };
  const expires = state === "pending" && item.expires > 0;
  const body = (
    <div className="review-detail">
      <ResourceTitle item={preview} />
      {canPick && item.dirs && (
        <div className="review-folder" aria-busy={changing}>
          <DestinationRow current={item.dst ?? ""} dirs={item.dirs} recommended={item.recommended} onChange={changeFolder} disabled={busy} />
          {(changing || updated) && <p className="folder-explain" role="status">{changing ? t("正在核对新目录…") : updated}</p>}
        </div>
      )}
      {naming && <div className="review-edit" aria-busy={working === "edit"}>
        <button type="button" className="review-work" aria-haspopup="dialog" disabled={busy} onClick={() => setEditor("name")}>
          <Cover item={{ id: "", dir: "", kind: mediaOf(naming.save.kind), title: naming.save.title, subtitle: "", cover: naming.poster ?? "", progress: 0 }} />
          <span>
            <small>{t("预计名称")} · {t(kindLabel[naming.save.kind])}{naming.existing ? " · " + t("沿用已有资料") : naming.save.source && " · " + sourceName[naming.save.source]}</small>
            <strong><bdi>{breakable(naming.file || item.filename || item.title)}</bdi></strong>
            {naming.overview && <small className="review-overview"><bdi>{naming.overview}</bdi></small>}
            <span><Pencil size={14} aria-hidden />{naming.save.kind === "movie" || naming.save.kind === "series" ? t("修改片名、年份和封面") : t("修改名称和封面")}</span>
          </span>
        </button>
        <button type="button" className="review-target" aria-haspopup="dialog" aria-label={t("作品子目录") + " " + item.folder} disabled={busy} onClick={() => setEditor("child")}>
          <span>{t("保存到")}</span><bdi>{breakable(item.folder)}{naming.season_dir && <>/<wbr /><span>{naming.season_dir}</span></>}</bdi><FolderPen size={17} aria-hidden />
        </button>
        {naming.edited && <button type="button" className="review-reset" disabled={busy} onClick={() => apply({ reset: true })}>
          <RotateCcw size={14} aria-hidden />{t("恢复默认命名")}
        </button>}
      </div>}
      <div className={follow ? "review-subscribe" : undefined}>
        {(!naming && (showFolder || showName) || expires) && <dl>
          {!naming && showFolder && <><dt>{t("保存到")}</dt><dd><bdi>{breakable(preview.folder)}</bdi></dd></>}
          {!naming && showName && <><dt>{t("预计名称")}</dt><dd><bdi>{breakable(preview.filename)}</bdi></dd></>}
          {expires && <><dt>{t("有效期至")}</dt><dd>{deadline(item.expires)}</dd></>}
        </dl>}
        {follow && <FollowButton {...follow} className="review-follow" disabled={busy} />}
      </div>
      {state === "pending" && item.naming?.taken && <p className="review-note" role="alert"><TriangleAlert size={18} aria-hidden />
        {tError("title_taken", "这个文件夹已有其他作品，请换个名字。")}
      </p>}
      {state === "pending" && item.similar && <p className="review-note"><TriangleAlert size={18} aria-hidden />{t("发现相似的下载。请核对来源和版本，确认后将提交新任务。")}</p>}
      {state === "stale" && <p className="review-note" role="status">{changed && !checkAgain ? t("保存请求已更新，请重新核对。") : t("请求已过期或内容已变，请重新核对。")}</p>}
      {uncertain && <p className="review-note"><TriangleAlert size={18} aria-hidden />{t("Lumibox 可能已经收到请求。请先核对下载任务，避免重复下载。")}</p>}
      <div className="sheet-actions" ref={actions}>
        {state === "pending" ? (
          <>
            <button type="button" className="btn btn-soft" disabled={busy} onClick={() => handle("reject")}>{t("拒绝")}</button>
            <button type="button" className="btn btn-primary" disabled={busy || needsChange} onClick={() => handle("approve")}>
              {working === "approve" ? t("正在提交…") : item.similar ? t("确认另存") : t("确认下载")}
            </button>
          </>
        ) : uncertain ? (
          <>
            <button type="button" className="btn btn-soft" disabled={busy} onClick={() => handle("reject")}>{t("已核对")}</button>
            <Link to="/downloads" className="btn btn-primary">{t("看下载任务")}</Link>
          </>
        ) : onClose ? (
          <button type="button" className="btn btn-soft" onClick={onClose}>{t("返回")}</button>
        ) : state === "stale" && (
          <button type="button" className="btn btn-soft" onClick={() => { setCheckAgain(false); setUpdated(""); setEditor(null); refresh(); }}>{t("刷新")}</button>
        )}
      </div>
      {naming && editor === "child" && <ReviewFolder item={item} busy={busy} error={folderError} apply={(child) => apply({ child })} close={closeEditor} />}
      {naming && editor === "name" && <PickSheet
        review manual save={naming.save} guess={{ kind: naming.save.kind, pack: naming.pack }}
        child={naming.child} existing={naming.existing}
        from={naming.save.source || undefined} busy={picking}
        onPick={({ source, id }, kind) => apply({ pick: { source, id }, kind, lang })}
        onWrite={(save) => apply({ save, lang })}
        onClose={closeEditor}
      />}
    </div>
  );
  if (onClose) return <Sheet title={status(state)} sub={who(item)} keep={busy} quiet onClose={() => !lock.current && onClose()}>{body}</Sheet>;
  const Flag = state === "uncertain" || state === "stale" ? TriangleAlert : Clock3;
  return <section className="save-card" data-state={state} aria-label={t("保存请求")}>
    <CardHead icon={<Flag size={16} aria-hidden />} label={changed ? t("待核对") : status(state)} name={who(item)} review />
    {body}
  </section>;
}
