import { useEffect, useEffectEvent, useRef, useState } from "react";
import { get, send, type MediaData } from "../../api";
import { t } from "../../i18n";
import type { BookSource } from "./BookAccountSheet";
import { normalized, type Edition, type Results } from "./bookEditions";

export const shelfId = "@shelf";
interface Page { title: string; number: number; rows: Results }
interface Attempt { query: string; cursor?: string; folder?: string }
interface Branch {
  source: BookSource;
  pages: Page[];
  busy: boolean;
  error?: Error & { code?: string };
  retry?: Attempt;
}

async function shelf(query: string, signal: AbortSignal): Promise<Results> {
  const all = await Promise.allSettled(["comic", "novel"].map(kind => get<MediaData>("/media?kind=" + kind, signal)));
  const items: Edition[] = [];
  const terms = query.trim().split(/\s+/).map(normalized);
  let ok = false;
  for (const page of all) {
    if (page.status !== "fulfilled") continue;
    ok = true;
    for (const row of page.value.items ?? []) {
      if (row.kind !== "comic" && row.kind !== "novel") continue;
      const text = normalized([row.book_title, ...(row.book_volumes ?? []), row.title, row.subtitle, row.id].join(" "));
      if (!terms.every(term => text.includes(term))) continue;
      items.push({ id: "", title: row.custom_title ? row.title : row.book_title || row.title, shelf: row, name: row.id, author: "", language: "", size: "", year: "",
        format: row.folder ? "" : row.id.match(/\.([a-z\d]{2,5})$/i)?.[1].toUpperCase() ?? "" });
    }
  }
  if (!ok) throw new Error(t("读不到书库。"));
  return { items, folders: null, next: "", root: "", comic: null, novel: null };
}

// 每个来源独立保留游标、访问栈和重试参数。取消后到达的响应不得重置其他来源或更新查询。
export function useBookResults(sources: BookSource[], shelfRev: number) {
  const [branches, setBranches] = useState<Map<string, Branch>>(new Map());
  const pending = useRef(new Map<string, AbortController>());
  const queue = useRef<(() => Promise<void>)[]>([]);
  const active = useRef(0);
  const query = useRef("");
  function drain() {
    while (active.current < 3 && queue.current.length) {
      active.current++;
      void queue.current.shift()!().finally(() => { active.current--; drain(); });
    }
  }
  function stop() {
    queue.current = [];
    for (const ctl of pending.current.values()) ctl.abort();
    pending.current.clear();
  }
  useEffect(() => stop, []);
  function drop(id: string) {
    pending.current.get(id)?.abort();
    pending.current.delete(id);
    setBranches(prev => { const next = new Map(prev); next.delete(id); return next; });
  }
  const signature = JSON.stringify(sources.map(s => [s.id, s.revision]));
  const discardOld = useEffectEvent(() => {
    for (const [id, branch] of branches) {
      if (!sources.some(s => s.id === id && s.revision === branch.source.revision)) drop(id);
    }
  });
  useEffect(() => { discardOld(); }, [signature]);

  function request(source: BookSource, attempt: Attempt) {
    const { query, cursor = "", folder } = attempt;
    const { id, revision } = source;
    const ctl = new AbortController();
    pending.current.get(id)?.abort();
    pending.current.set(id, ctl);
    const pages = cursor ? branches.get(id)?.pages ?? [] : [];
    const before = pages.at(-1);
    const number = !before || folder !== undefined ? 1 : before.number + 1;
    const title = folder ?? before?.title ?? query;
    const patch = (branch: Branch) => setBranches(prev => new Map(prev).set(id, branch));
    patch({ source, pages, busy: true });
    queue.current.push(async () => {
      if (ctl.signal.aborted) return;
      try {
        const rows = id === shelfId ? await shelf(query, ctl.signal) :
          await send<Results>("POST", "/books/search", { source_id: id, revision, query, cursor }, ctl.signal);
        if (!ctl.signal.aborted) patch({ source, pages: [...pages, { title, number, rows }], busy: false });
      } catch (e) {
        if (!ctl.signal.aborted) patch({ source, pages, busy: false, error: e as Error, retry: attempt });
      } finally {
        if (pending.current.get(id) === ctl) pending.current.delete(id);
      }
    });
    drain();
  }
  function search(text: string, selected: BookSource[]) {
    stop();
    setBranches(new Map());
    query.current = text;
    for (const source of selected) request(source, { query: text });
  }
  function back(id: string) {
    setBranches(prev => {
      const state = prev.get(id);
      if (!state || state.busy || state.pages.length < 2) return prev;
      return new Map(prev).set(id, { ...state, pages: state.pages.slice(0, -1), error: undefined, retry: undefined });
    });
  }
  const reloadShelf = useEffectEvent(() => {
    const entry = branches.get(shelfId);
    if (entry) request(entry.source, { query: query.current });
  });
  useEffect(() => { if (shelfRev > 0) reloadShelf(); }, [shelfRev]);
  const current = [...branches.values()].filter(b => sources.some(s => s.id === b.source.id && s.revision === b.source.revision));
  return { current, request, search, back, drop };
}
