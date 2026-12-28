import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import { get } from "../../api";
import { useNetRev } from "../../net";
import { reviewChanged } from "../../resourceAccess";
import type { FollowProposal } from "./followData";

// 只广播「重新读取」。不传会话、目录、审批编号或其他主机上的内容，每个窗口都从自己的接口重新核对。
function openChannel() {
  try {
    return new BroadcastChannel(reviewChanged);
  } catch {
    return null; // 不支持跨页通知时仍会轮询。
  }
}
const channel = openChannel();
const invalidate = () => window.dispatchEvent(new Event(reviewChanged));
channel?.addEventListener("message", invalidate);

export function announceReview() {
  invalidate();
  channel?.postMessage(null);
}

interface Feed<T, C> {
  path: string;
  settled: number;
  items: T[] | null;
  candidates?: C[];
  follows?: FollowProposal[];
  routed?: string[];
  error: string;
}

// 每个页面只维持一个请求。上一轮结束再计时，慢连接不会因为轮询被反复中止。
export function useReviewFeed<T extends { id: string }, C = never>(path: string, active: boolean, delay: (items: T[], elapsed: number) => number, onChange?: () => void) {
  const [feed, setFeed] = useState<Feed<T, C>>({ path: "", settled: 0, items: null, error: "" });
  // 按发起顺序标记每次读取，包括失败。改目录等本地替换不算重新取过列表。
  const started = useRef(0);
  const lastStarted = useCallback(() => started.current, []);
  const [rev, setRev] = useState(0);
  const net = useNetRev();
  const interval = useEffectEvent(delay);
  const changed = useEffectEvent(() => onChange?.());
  useEffect(() => {
    if (!path) {
      setFeed({ path: "", settled: 0, items: null, error: "" });
      return;
    }
    const start = Date.now();
    let poll: AbortController | undefined;
    let timer = 0;
    let previous: string[] | null = null;
    const load = async () => {
      window.clearTimeout(timer);
      poll?.abort();
      if (document.visibilityState === "hidden") return;
      const seq = ++started.current;
      poll = new AbortController();
      const { signal } = poll;
      try {
        const data = await get<Pick<Feed<T, C>, "items" | "candidates" | "follows" | "routed">>(path, signal);
        if (signal.aborted) return;
        const items = data.items ?? [];
        // 另一台设备批准后，下载页原先没有活跃任务，也得补读一次任务列表。
        const ids = new Set(items.map((row) => row.id));
        if (previous?.some((id) => !ids.has(id))) changed();
        previous = [...ids];
        setFeed({ path, settled: seq, items, candidates: data.candidates, follows: data.follows, routed: data.routed, error: "" });
        const ms = active ? 1600 : interval(items, Date.now() - start);
        if (ms) timer = window.setTimeout(load, ms);
      } catch (e) {
        if (signal.aborted) return;
        setFeed((old) => ({ path, settled: seq, items: old.path === path ? old.items : null,
          follows: old.path === path ? old.follows : undefined, error: (e as Error).message }));
        timer = window.setTimeout(load, 6000);
      }
    };
    const notify = () => {
      previous = null;
      changed();
      void load();
    };
    void load();
    window.addEventListener(reviewChanged, notify);
    window.addEventListener("focus", load);
    document.addEventListener("visibilitychange", load);
    return () => {
      poll?.abort();
      window.clearTimeout(timer);
      window.removeEventListener(reviewChanged, notify);
      window.removeEventListener("focus", load);
      document.removeEventListener("visibilitychange", load);
    };
  }, [path, active, rev, net]);

  const refresh = useCallback(() => setRev((n) => n + 1), []);
  const replace = useCallback((id: string, next: T) => setFeed((old) => old.path === path && old.items
    ? { ...old, items: old.items.map((x) => x.id === id ? next : x), error: "" } : old), [path]);
  // 跨主机或会话切换时，连第一次渲染也不能显示上一页的卡片。
  return { items: feed.path === path ? feed.items : null, candidates: feed.path === path ? feed.candidates : undefined,
    routed: feed.path === path ? feed.routed : undefined, follows: feed.path === path ? feed.follows : undefined,
    error: feed.path === path ? feed.error : "", settled: feed.path === path ? feed.settled : 0, lastStarted, replace, refresh };
}
