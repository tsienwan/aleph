import { Ban, CheckCircle2, CircleAlert, CloudDownload, Clock3, LoaderCircle, XCircle } from "lucide-react";
import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { breakable } from "../../components/SaveSheet";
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
  if (items.some((x) => ["pending", "submitting", "submitted", "waiting", "running"].includes(x.state))) return 3000;
  if (items.some((x) => x.state === "uncertain" || x.state === "unavailable")) return 12000;
  return items.length ? 30000 : 0;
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
  const { items, candidates, follows, routed, error, refresh, replace } = useReviewFeed<DownloadCard, Candidate>(
    url, active, (rows, elapsed) => {
      const ms = interval(rows);
      if (elapsed < 120000) return Math.min(ms || 10000, 10000);
      return ms || (hostower ? 10000 : 0);
    },
  );
  const [focus, setFocus] = useState("");
  const results = useMemo(() => ({
    turns: groupTurns(candidates), url, review: (card: string) => { setFocus(card); announceReview(); },
    routed: new Set([...(routed ?? []), ...(items ?? []).map((x) => x.turn)]), ready: !url || (!!items && !error),
    done: (items ?? []).filter((x) => ["submitted", "running", "waiting", "succeeded", "uncertain", "submitting", "unavailable"].includes(x.state)),
  }), [candidates, url, routed, items, error]);
  useEffect(() => {
    if (!focus || !items?.some((row) => row.card === focus)) return;
    const target = document.getElementById("review-" + focus);
    target?.focus({ preventScroll: true });
    target?.scrollIntoView({ block: "center" });
    setFocus("");
  }, [items, focus]);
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
  useLayoutEffect(() => {
    if (count > 0) onGrow?.();
  }, [count, onGrow]);
  const feed = useMemo(() => ({ byTurn, proposals, error, refresh, replace }), [byTurn, proposals, error, refresh, replace]);
  return <FeedContext.Provider value={feed}><CandidateContext.Provider value={results}>{children}</CandidateContext.Provider></FeedContext.Provider>;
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
        {state === "running" && <Transfer item={item} />}
        {item.folder && <p className="save-card-place"><span>{t("保存到")}</span><bdi>{breakable(item.folder)}</bdi></p>}
        {item.error && <p className="save-card-error"><bdi>{item.error}</bdi></p>}
      </section>;
    })}
    {feed.error && <p className="form-error" role="alert">{feed.error} <button type="button" className="link" onClick={feed.refresh}>{t("重试")}</button></p>}
    </div>
  </>;
}

// 外部改选后保留原预览并锁定，手动核对新快照后才可以批准。
function Confirmation({ item, feed, replace }: { item: ResourceRequest; feed: Feed; replace: (next: ResourceRequest) => void }) {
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
  return <ResourceReview item={shown} current={feed.error ? undefined : item} now={Math.max(now, seconds())}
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
