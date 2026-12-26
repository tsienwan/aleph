import { ChevronRight, Clock3, FileCheck2, Inbox, TriangleAlert } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { breakable } from "../../components/SaveSheet";
import { Empty } from "../../components/ui";
import { Loading } from "../../components/Loading";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import { reviewPath, reviewState, type ResourceRequest } from "../../resourceAccess";
import { ResourceReview, requestsPath, seconds, status, who } from "./ResourceReview";
import { useReviewFeed } from "./reviewFeed";

// 弹窗保留点开时的内容，不把后到的新请求悄悄换到确认按钮下面。
export function ResourceRequests({ onChange }: { onChange: () => void }) {
  const [query] = useSearchParams();
  const reviewing = query.get("review") === "1";
  const [now, setNow] = useState(seconds);
  const [shown, setShown] = useState<ResourceRequest | null>(null);
  const { items: data, error, refresh, replace } = useReviewFeed<ResourceRequest>(
    requestsPath, false, (rows) => reviewing || rows.length ? 3000 : 8000, onChange,
  );
  const items = data ?? [];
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
      {error && <p role="alert" className="form-error">{error} <button type="button" className="link" onClick={refresh}>{t("重试")}</button></p>}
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
      {shown && <ResourceReview
        item={shown}
        current={error ? undefined : items.find((x) => x.id === shown.id)}
        now={now}
        onClose={() => setShown((old) => old?.id === shown.id ? null : old)}
        replace={(next) => {
          replace(shown.id, next);
          setShown((old) => old?.id === shown.id ? next : old);
        }}
        refresh={refresh}
      />}
    </section>
  );
}
