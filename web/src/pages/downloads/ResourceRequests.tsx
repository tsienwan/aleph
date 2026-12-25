import { ChevronRight, Clock3, FileCheck2, Inbox, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { get, send } from "../../api";
import { DestinationRow } from "../../components/SaveFolders";
import { breakable } from "../../components/SaveSheet";
import { Sheet, ask, toast } from "../../components/Sheet";
import { Empty } from "../../components/ui";
import { Loading } from "../../components/Loading";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import { useNetRev } from "../../net";
import { reviewChanged, reviewPath, reviewState } from "../../resourceAccess";
import type { ResourceRequest } from "../../resourceAccess";

const path = "/resources/requests";
const seconds = () => Math.floor(Date.now() / 1000);
const who = (item: ResourceRequest) => item.grant_id === "legacy" && (!item.name || item.name === "原有授权") ? t("原有授权") : item.name || t("助手授权");
const deadline = (at: number) => new Intl.DateTimeFormat(document.documentElement.lang || undefined, { dateStyle: "short", timeStyle: "short" }).format(new Date(at * 1000));

function status(state: ReturnType<typeof reviewState>) {
  switch (state) {
    case "pending": return t("待确认");
    case "uncertain": return t("待核对");
    case "submitting": return t("正在提交…");
    case "stale": return t("已失效");
  }
}

function Details({ item, current, now, onClose, refresh, replace }: {
  item: ResourceRequest;
  current?: ResourceRequest;
  now: number;
  onClose: () => void;
  refresh: () => void;
  replace: (next: ResourceRequest) => void;
}) {
  const [working, setWorking] = useState<"folder" | "decision" | null>(null);
  const [updated, setUpdated] = useState(false);
  const lock = useRef(false);
  const changing = working === "folder";
  const busy = working !== null;
  // 改选会换审批编号。轮询可能先看到新编号，等改选接口返回再整体替换预览。
  const state = busy ? item.state : reviewState(item, current, now);
  const uncertain = state === "uncertain";
  // 旧版没有 dirs，仍按原预览确认。需要补选的请求绝不能用第一项代替用户选择。
  const needsFolder = !!item.dirs?.length && !item.dirs.includes(item.dst ?? "");
  const changeFolder = async (dst: string) => {
    if (lock.current || dst === item.dst || !item.dirs?.includes(dst)) return;
    if (reviewState(item, current, seconds()) !== "pending") {
      refresh();
      return;
    }
    lock.current = true;
    setWorking("folder");
    try {
      const next = await send<ResourceRequest>("POST", path + "/" + encodeURIComponent(item.id) + "/folder", { dst });
      if (!next?.id || next.id === item.id || next.grant_id !== item.grant_id || next.dst !== dst || next.state !== "pending") {
        throw new Error(t("请求已过期或内容已变，请重新核对。"));
      }
      replace(next);
      setUpdated(true);
    } catch (e) {
      toast.error((e as Error).message);
      // 回执丢失时不知道改选有没有生效，重新读取后再打开，不能继续操作原编号。
      onClose();
    } finally {
      lock.current = false;
      setWorking(null);
      refresh();
      window.dispatchEvent(new Event(reviewChanged));
    }
  };
  const handle = async (action: "approve" | "reject") => {
    if (lock.current || (action === "approve" && needsFolder) || (state !== "pending" && !(uncertain && action === "reject"))) return;
    if (uncertain && !(await ask(t("已在下载任务中核对？这里只移除提示，不会重发或取消下载。"), t("已核对")))) return;
    if (state === "pending" && reviewState(item, current, seconds()) !== "pending") {
      refresh();
      return;
    }
    if (lock.current) return;
    lock.current = true;
    setWorking("decision");
    try {
      await send("POST", path + "/" + encodeURIComponent(item.id) + "/" + action);
      if (action === "approve") toast.ok(t("已交给 Lumibox"), { label: t("看下载任务"), to: "/downloads" });
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      onClose();
      refresh();
      window.dispatchEvent(new Event(reviewChanged));
    }
  };

  return (
    <Sheet title={status(state)} sub={who(item)} keep={busy} quiet onClose={() => !lock.current && onClose()}>
      <div className="review-detail">
        <strong><bdi>{item.title}</bdi></strong>
        {state === "pending" && item.dirs && item.dirs.length > 0 && (
          <div className="review-folder" aria-busy={changing}>
            <DestinationRow current={item.dst ?? ""} dirs={item.dirs} recommended={item.recommended} onChange={changeFolder} disabled={busy} />
            <p className="folder-explain" role="status">{changing ? t("正在核对新目录…") : updated ? t("目录已更新，请重新确认。") : t("选好后，请核对保存位置和预计名称。")}</p>
          </div>
        )}
        <dl>
          <dt>{t("来源")}</dt><dd><bdi>{item.source || t("来源不明")}</bdi></dd>
          <dt>{t("大小")}</dt><dd>{item.size > 0 ? humanSize(item.size) : t("大小不明")}</dd>
          <dt>{t("保存到")}</dt><dd><bdi>{needsFolder ? t("选择保存目录") : item.folder}</bdi></dd>
          {item.filename && <><dt>{t("预计名称")}</dt><dd><bdi>{item.filename}</bdi></dd></>}
          {state === "pending" && item.expires > 0 && <><dt>{t("有效期至")}</dt><dd>{deadline(item.expires)}</dd></>}
        </dl>
        {state === "pending" && item.similar && <p className="review-note"><TriangleAlert size={18} aria-hidden />{t("发现相似的下载。请核对来源和版本，确认后将提交新任务。")}</p>}
        {state === "stale" && <p className="review-note" role="status">{t("请求已过期或内容已变，请重新核对。")}</p>}
        {uncertain && <p className="review-note"><TriangleAlert size={18} aria-hidden />{t("Lumibox 可能已经收到请求。请先核对下载任务，避免重复下载。")}</p>}
        <div className="sheet-actions">
          {state === "pending" ? (
            <>
              <button type="button" className="btn btn-soft" disabled={busy} onClick={() => handle("reject")}>{t("拒绝")}</button>
              <button type="button" className="btn btn-primary" disabled={busy || needsFolder} onClick={() => handle("approve")}>{item.similar ? t("确认另存") : t("确认下载")}</button>
            </>
          ) : uncertain ? (
            <>
              <button type="button" className="btn btn-soft" disabled={busy} onClick={() => handle("reject")}>{t("已核对")}</button>
              <Link to="/downloads" className="btn btn-primary">{t("看下载任务")}</Link>
            </>
          ) : (
            <button type="button" className="btn btn-soft" onClick={onClose}>{t("返回")}</button>
          )}
        </div>
      </div>
    </Sheet>
  );
}

// 只在下载页刷新请求。弹窗保留点开时的内容，不把后到的新请求悄悄换到确认按钮下面。
export function ResourceRequests({ onChange }: { onChange: () => void }) {
  const [query] = useSearchParams();
  const reviewing = query.get("review") === "1";
  const [rev, setRev] = useState(0);
  const [now, setNow] = useState(seconds);
  const [shown, setShown] = useState<ResourceRequest | null>(null);
  // 改选成功时立刻合入新审批，旧轮询即使晚到也不能把它换回去。
  const [data, setData] = useState<{ items: ResourceRequest[] } | null>(null);
  const [error, setError] = useState("");
  const poll = useRef<AbortController | null>(null);
  const net = useNetRev();
  useEffect(() => {
    const ctl = new AbortController();
    poll.current = ctl;
    get<{ items: ResourceRequest[] }>(path, ctl.signal).then(
      (next) => {
        if (ctl.signal.aborted) return;
        setData(next);
        setError("");
      },
      (e: Error) => {
        if (!ctl.signal.aborted) setError(e.message);
      },
    );
    return () => ctl.abort();
  }, [reviewing, rev, net]);
  const items = data?.items ?? [];
  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState !== "visible") return;
      setNow(seconds());
      setRev((x) => x + 1);
    };
    const timer = window.setInterval(refresh, reviewing ? 12_000 : 45_000);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [reviewing]);
  useEffect(() => {
    if (!reviewing) {
      setShown(null);
      return;
    }
    setNow(seconds());
    const timer = window.setInterval(() => setNow(seconds()), 1000);
    return () => window.clearInterval(timer);
  }, [reviewing]);

  if (!reviewing) return (
    <Link className="card review-entry" to={reviewPath}>
      <Inbox size={20} aria-hidden />
      <span aria-live="polite">{items.length ? t("助手的保存请求 · {n} 项待处理", { n: items.length }) : t("保存请求")}</span>
      <ChevronRight size={18} aria-hidden />
    </Link>
  );
  return (
    <section className="review-list" aria-label={t("保存请求")}>
      <div className="grant-head">
        <h2>{t("保存请求")}</h2>
        <Link to="/settings/indexer">{t("助手授权")}<ChevronRight size={17} aria-hidden /></Link>
      </div>
      {error && <p role="alert" className="form-error">{error} <button type="button" className="link" onClick={() => setRev((x) => x + 1)}>{t("重试")}</button></p>}
      {!data && !error && <Loading />}
      {data && !error && items.length === 0 && <Empty icon={FileCheck2} title={t("暂无保存请求")} hint={t("使用逐次确认的助手提交请求后，会在这里等你处理。")} to="/downloads" action={t("看下载任务")} />}
      {items.length > 0 && (
        <div className="card list">
          {items.map((item) => {
            const state = reviewState(item, item, now);
            const Flag = state === "uncertain" || item.similar ? TriangleAlert : Clock3;
            return (
              <button key={item.id} type="button" className="review-row" aria-haspopup="dialog" onClick={() => setShown(item)}>
                <Flag size={20} aria-hidden />
                <span>
                  <small>{who(item)} · {status(state)}{item.similar && state === "pending" && " · " + t("相似下载")}</small>
                  <strong><bdi>{breakable(item.title)}</bdi></strong>
                  <small>{[item.source, item.size > 0 && humanSize(item.size), item.folder || (state === "pending" && item.dirs?.length && t("选择保存目录"))].filter(Boolean).join(" · ")}</small>
                </span>
                <ChevronRight size={18} aria-hidden />
              </button>
            );
          })}
        </div>
      )}
      {shown && <Details
        item={shown}
        current={error ? undefined : items.find((x) => x.id === shown.id)}
        now={now}
        onClose={() => setShown((old) => old?.id === shown.id ? null : old)}
        replace={(next) => {
          poll.current?.abort();
          setError("");
          setData((old) => old && { items: old.items.map((row) => row.id === shown.id ? next : row) });
          setShown((old) => old?.id === shown.id ? next : old);
        }}
        refresh={() => {
          setRev((x) => x + 1);
          onChange();
        }}
      />}
    </section>
  );
}
