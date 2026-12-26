import { ArrowUpRight, Clock3, TriangleAlert } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { send } from "../../api";
import { DestinationRow } from "../../components/SaveFolders";
import { breakable } from "../../components/SaveSheet";
import { Sheet, ask, toast } from "../../components/Sheet";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import { reviewPath, reviewState, type ResourceRequest } from "../../resourceAccess";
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

// 弹窗和会话内卡片共用一套审批。即使其他页面正在替换目录，也只对眼前核对过的编号操作。
export function ResourceReview({ item, current, now, onClose, refresh, replace }: {
  item: ResourceRequest;
  current?: ResourceRequest;
  now: number;
  onClose?: () => void;
  refresh: () => void;
  replace: (next: ResourceRequest) => void;
}) {
  const [working, setWorking] = useState<"folder" | "approve" | "reject" | null>(null);
  const [checkAgain, setCheckAgain] = useState(false);
  const [updated, setUpdated] = useState(false);
  const lock = useRef(false);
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
  const changeFolder = async (dst: string) => {
    if (lock.current || dst === item.dst || !item.dirs?.includes(dst)) return;
    if (reviewState(item, current, seconds()) !== "pending") {
      refresh();
      return;
    }
    lock.current = true;
    setWorking("folder");
    try {
      const next = await send<ResourceRequest>("POST", requestsPath + "/" + encodeURIComponent(item.id) + "/folder", { dst });
      if (!next?.id || next.id === item.id || next.grant_id !== item.grant_id || next.dst !== dst || next.state !== "pending") {
        throw new Error(t("请求已过期或内容已变，请重新核对。"));
      }
      replace(next);
      setUpdated(true);
    } catch (e) {
      toast.error((e as Error).message);
      setCheckAgain(true);
      onClose?.();
    } finally {
      lock.current = false;
      setWorking(null);
      announceReview();
    }
  };
  const handle = async (action: "approve" | "reject") => {
    if (lock.current || (action === "approve" && needsFolder) || (state !== "pending" && !(uncertain && action === "reject"))) return;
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
  const expires = state === "pending" && item.expires > 0;
  const body = (
    <div className="review-detail">
      <ResourceTitle item={preview} />
      {canPick && item.dirs && (
        <div className="review-folder" aria-busy={changing}>
          <DestinationRow current={item.dst ?? ""} dirs={item.dirs} recommended={item.recommended} onChange={changeFolder} disabled={busy} />
          {(changing || updated) && <p className="folder-explain" role="status">{changing ? t("正在核对新目录…") : t("目录已更新，请重新确认。")}</p>}
        </div>
      )}
      {(showFolder || showName || expires) && <dl>
        {showFolder && <><dt>{t("保存到")}</dt><dd><bdi>{breakable(preview.folder)}</bdi></dd></>}
        {showName && <><dt>{t("预计名称")}</dt><dd><bdi>{breakable(preview.filename)}</bdi></dd></>}
        {expires && <><dt>{t("有效期至")}</dt><dd>{deadline(item.expires)}</dd></>}
      </dl>}
      {state === "pending" && item.similar && <p className="review-note"><TriangleAlert size={18} aria-hidden />{t("发现相似的下载。请核对来源和版本，确认后将提交新任务。")}</p>}
      {state === "stale" && <p className="review-note" role="status">{changed && !checkAgain ? t("保存请求已更新，请重新核对。") : t("请求已过期或内容已变，请重新核对。")}</p>}
      {uncertain && <p className="review-note"><TriangleAlert size={18} aria-hidden />{t("Lumibox 可能已经收到请求。请先核对下载任务，避免重复下载。")}</p>}
      <div className="sheet-actions">
        {state === "pending" ? (
          <>
            <button type="button" className="btn btn-soft" disabled={busy} onClick={() => handle("reject")}>{t("拒绝")}</button>
            <button type="button" className="btn btn-primary" disabled={busy || needsFolder} onClick={() => handle("approve")}>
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
          <button type="button" className="btn btn-soft" onClick={() => { setCheckAgain(false); setUpdated(false); refresh(); }}>{t("刷新")}</button>
        )}
      </div>
    </div>
  );
  if (onClose) return <Sheet title={status(state)} sub={who(item)} keep={busy} quiet onClose={() => !lock.current && onClose()}>{body}</Sheet>;
  const Flag = state === "uncertain" || state === "stale" ? TriangleAlert : Clock3;
  return <section className="save-card" data-state={state} aria-label={t("保存请求")}>
    <CardHead icon={<Flag size={16} aria-hidden />} label={changed ? t("待核对") : status(state)} name={who(item)} review />
    {body}
  </section>;
}
