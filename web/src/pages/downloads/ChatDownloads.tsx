import { Ban, CheckCircle2, CircleAlert, CirclePause, CloudDownload, Clock3, LoaderCircle, XCircle } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { send } from "../../api";
import { breakable } from "../../components/SaveSheet";
import { toast } from "../../components/Sheet";
import { humanSize } from "../../files";
import { k, t } from "../../i18n";
import type { ResourceRequest } from "../../resourceAccess";
import { CandidateContext, CandidateTable, type Candidate } from "../agent/ResourceTable";
import { ChatFollow } from "./ChatFollow";
import type { FollowProposal } from "./followData";
import { CardHead, ResourceReview, ResourceTitle, seconds, who } from "./ResourceReview";
import { announceReview, useReviewFeed } from "./reviewFeed";

const phases = {
  submitted: [CloudDownload, k("已交给 Lumibox")],
  waiting: [Clock3, k("排队中")],
  running: [CloudDownload, k("下载中")],
  paused: [CirclePause, k("已暂停")],
  succeeded: [CheckCircle2, k("已完成")],
  failed: [CircleAlert, k("下载失败")],
  canceled: [Ban, k("已取消")],
  rejected: [XCircle, k("已拒绝")],
  expired: [Clock3, k("已失效")],
  unavailable: [CircleAlert, k("暂时无法查看进度")],
} as const;

type DownloadCard = Omit<ResourceRequest, "state"> & {
  card: string;
  turn: string;
  state: ResourceRequest["state"] | keyof typeof phases;
  done_bytes?: number;
  total_bytes?: number;
  speed?: number;
  error?: string;
};

interface Feed {
  byTurn: Map<string, DownloadCard[]>;
  proposals: Map<string, FollowProposal[]>;
  error: string;
  replace: (id: string, next: DownloadCard) => void;
  refresh: () => void;
}
const FeedContext = createContext<Feed | null>(null);

function groupTurns<T extends { turn: string; card: string }>(items?: T[] | null) {
  const turns = new Map<string, T[]>();
  for (const row of items ?? []) {
    if (!row.turn || !row.card) continue;
    const list = turns.get(row.turn) ?? [];
    list.push(row);
    turns.set(row.turn, list);
  }
  return turns;
}

function interval(items: DownloadCard[]) {
  if (items.some((x) => ["pending", "submitting", "submitted", "waiting", "running", "paused"].includes(x.state))) return 3000;
  if (items.some((x) => x.state === "uncertain" || x.state === "unavailable")) return 12000;
  return items.length ? 30000 : 0;
}

// 点选只产生待确认请求。用服务端返回的卡片和当前会话的最新回执打开弹窗，不滚动聊天记录。
function useChatPick(url: string, items: DownloadCard[] | null, error: string, settled: number, lastStarted: () => number) {
  const request = useRef<AbortController | null>(null);
  const [pick, setPick] = useState<{
    url: string; turn: string; busy: string; card?: string; after: number;
  } | null>(null);
  useLayoutEffect(() => {
    setPick(null);
    return () => {
      request.current?.abort();
      request.current = null;
    };
  }, [url]);
  const select = useCallback(async ({ turn, card }: Candidate) => {
    if (!url || request.current) return;
    const ctl = new AbortController();
    request.current = ctl;
    const opening = { url, turn, busy: card, after: 0 };
    setPick(opening);
    try {
      const result = await send<{ card: string }>("POST", url.replace(/(?=\?|$)/, "/pick"), { card, turn }, ctl.signal);
      if (ctl.signal.aborted) return;
      if (!result?.card) throw new Error(t("请求已过期或内容已变，请重新核对。"));
      // 只用点选成功后发起的轮询判断结果，旧快照或旧错误均不能关闭新弹窗。
      setPick({ ...opening, card: result.card, after: lastStarted() });
      announceReview();
    } catch (e) {
      if (ctl.signal.aborted) return;
      setPick(null);
      toast.error((e as { code?: string }).code === "resource_gone" ? t("这轮检索结果已失效，请让助手重新搜索。") : (e as Error).message);
    } finally {
      if (request.current === ctl) request.current = null;
    }
  }, [url, lastStarted]);
  const current = pick?.url === url ? pick : null;
  // 轮询可能比审批回包先看到“正在提交”。旧弹窗的异步回调只能关闭那一次点选。
  const close = useCallback(() => setPick((active) => active === current ? null : active), [current]);
  const fresh = current?.card && settled > current.after;
  const receipt = fresh ? items?.find((x) => x.turn === current.turn && x.card === current.card) : undefined;
  const review = receipt?.state === "pending" ? receipt : undefined;
  useEffect(() => {
    if (!fresh || review) return;
    close();
    if (!receipt || receipt.state === "expired") toast.error(error || t("请求已过期或内容已变，请重新核对。"));
  }, [fresh, review, receipt, error, close]);
  return { select, close, busy: current?.busy, review };
}

// 只在服务端指定的轮次展示，绝不根据聊天内容、资源名或助手名称推断归属。
export function ChatDownloads({ chat, hostower, active, children, onGrow }: {
  chat?: string;
  hostower: boolean;
  active: boolean;
  children: ReactNode;
  onGrow?: () => void;
}) {
  const url = chat ? "/resources/chats/" + encodeURIComponent(chat) + (hostower ? "?hostower=1" : "") : "";
  // 主助手答完后，受托助手仍可能发起审批。直连的位置码最多再有效两分钟，之后空会话停止轮询。
  const { items, candidates, follows, routed, error, settled, lastStarted, refresh, replace } = useReviewFeed<DownloadCard, Candidate>(
    url, active, (rows, elapsed) => {
      const ms = interval(rows);
      if (elapsed < 120000) return Math.min(ms || 10000, 10000);
      return ms || (hostower ? 10000 : 0);
    },
  );
  const { select, close, busy, review } = useChatPick(url, items, error, settled, lastStarted);
  const loading = review ? undefined : busy;
  const results = useMemo(() => ({
    turns: groupTurns(candidates), url, select, busy: loading, settled, lastStarted, refresh, error,
    routed: new Set([...(routed ?? []), ...(items ?? []).map((x) => x.turn)]), ready: !url || (!!items && !error),
    done: (items ?? []).filter((x) => ["submitted", "running", "paused", "waiting", "succeeded", "uncertain", "submitting", "unavailable"].includes(x.state)),
  }), [candidates, url, select, loading, routed, items, error, settled, lastStarted, refresh]);
  const byTurn = useMemo(() => groupTurns(items), [items]);
  const proposals = useMemo(() => groupTurns(follows), [follows]);
  // 新请求可能由远端助手提交，没有本地点击事件。只在首次看到新增卡片时提醒任务页和铃铛。
  const previous = useRef<{ url: string; cards: Set<string> } | null>(null);
  useEffect(() => {
    if (!items) {
      previous.current = null;
      return;
    }
    const last = previous.current;
    previous.current = { url, cards: new Set(items.map((x) => x.card)) };
    if (last?.url === url && items.some((x) => !last.cards.has(x.card))) announceReview();
  }, [url, items]);
  const count = (items?.length ?? 0) + results.turns.size + (follows?.length ?? 0);
  // 卡片插入会触发浏览器的滚动锚定，在那之前用父级记住的原位置决定是否跟到底部。
  const lastCount = useRef(0);
  useLayoutEffect(() => {
    if (count > lastCount.current && !busy) onGrow?.();
    lastCount.current = count;
  }, [count, onGrow, busy]);
  const feed = useMemo(() => ({ byTurn, proposals, error, refresh, replace }), [byTurn, proposals, error, refresh, replace]);
  return <FeedContext.Provider value={feed}><CandidateContext.Provider value={results}>
    {children}
    {review && createPortal(<Confirmation key={review.card} item={{ ...review, state: "pending" }} feed={feed} onClose={close}
      replace={(next) => replace(review.id, { ...next, turn: review.turn, card: review.card })} />, document.body)}
  </CandidateContext.Provider></FeedContext.Provider>;
}

export function DownloadSlot({ turn }: { turn?: string }) {
  const feed = useContext(FeedContext);
  const results = useContext(CandidateContext);
  const cards = turn && feed?.byTurn.get(turn);
  if (!turn || !feed) return null;
  const candidates = results?.turns.get(turn);
  const proposals = feed.proposals.get(turn);
  if (!candidates && !cards && !proposals) return null;
  return <>
    {candidates && <CandidateTable key={turn} items={candidates} />}
    <div className="save-cards" data-nofind>
    {proposals?.map((item) => <ChatFollow key={results?.url + ":" + item.card} item={item} feedError={feed.error} />)}
    {cards && cards.map((item) => {
      const { card, turn, state, ...fields } = item;
      if (state === "pending" || state === "uncertain" || state === "submitting") {
        return <div id={"review-" + card} tabIndex={-1} key={card + ":" + state}>
          <Confirmation item={{ ...fields, state }} feed={feed}
            replace={(next) => feed.replace(item.id, { ...next, turn, card })} />
        </div>;
      }
      const phase = phases[state];
      if (!phase) return null;
      const [Icon, label] = phase;
      return <section className="save-card" data-state={state} key={card} aria-label={t("下载任务")}>
        <CardHead icon={<Icon size={16} aria-hidden />} label={t(label)} name={who(item)} />
        <ResourceTitle item={item} />
        {(state === "running" || (state === "paused" && !!item.total_bytes)) && <Transfer item={item} />}
        {item.folder && <p className="save-card-place"><span>{t("保存到")}</span><bdi>{breakable(item.folder)}</bdi></p>}
        {item.error && <p className="save-card-error"><bdi>{item.error}</bdi></p>}
      </section>;
    })}
    {feed.error && <p className="form-error" role="alert">{feed.error} <button type="button" className="link" onClick={feed.refresh}>{t("重试")}</button></p>}
    </div>
  </>;
}

// 外部改选后保留原预览并锁定，手动核对新快照后才可以批准。
function Confirmation({ item, feed, replace, onClose }: { item: ResourceRequest; feed: Feed; replace: (next: ResourceRequest) => void; onClose?: () => void }) {
  const [shown, setShown] = useState(item);
  const [now, setNow] = useState(seconds);
  useEffect(() => {
    if (item.state !== "pending" || !item.expires) return;
    const ms = item.expires * 1000 - Date.now();
    const timer = window.setTimeout(() => setNow(seconds()), Math.max(0, ms + 50));
    return () => window.clearTimeout(timer);
  }, [item.expires, item.state]);
  if (item.state === "submitting") return <section className="save-card" data-state="submitting">
    <CardHead icon={<LoaderCircle size={16} aria-hidden />} label={t("正在提交…")} name={who(item)} />
    <ResourceTitle item={item} />
  </section>;
  return <ResourceReview item={shown} current={feed.error ? undefined : item} now={Math.max(now, seconds())} onClose={onClose}
    refresh={() => { setShown(item); feed.refresh(); }}
    replace={(next) => { setShown(next); replace(next); }} />;
}

function Transfer({ item }: { item: DownloadCard }) {
  const { done_bytes: done = 0, total_bytes: total = 0, speed = 0 } = item;
  const fraction = total > 0 ? Math.max(0, Math.min(1, done / total)) : undefined;
  return <div className="save-transfer">
    <progress aria-label={t("下载进度")} value={fraction} max={1} />
    <span>{fraction !== undefined ? Math.floor(fraction * 100) + "%" : humanSize(done)}</span>
    <small>{fraction !== undefined && humanSize(done) + " / " + humanSize(total)}</small>
    {speed > 0 && <span>{humanSize(speed)}/s</span>}
  </div>;
}
