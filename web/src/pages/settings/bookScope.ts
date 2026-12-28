import { useSyncExternalStore } from "react";
import type { BookSource } from "./BookAccountSheet";

// 只保存这个浏览器上勾选的来源编号、连接版本和选择，不保存网址、搜索词或账号。
// 与同源其他页签同步。旧版本的勾选不能自动授权改过地址或换过账号的连接。
const key = "aleph.books.scope.v1";
const changed = "aleph:book-scope";
type Choice = Pick<BookSource, "id" | "revision" | "kind">;
let fallback: string | undefined;

function snapshot() {
  if (fallback !== undefined) return fallback;
  try { return localStorage.getItem(key) ?? ""; }
  catch { return ""; }
}

function subscribe(listener: () => void) {
  const storage = (e: StorageEvent) => { if (!e.key || e.key === key) { fallback = undefined; listener(); } };
  window.addEventListener("storage", storage);
  window.addEventListener(changed, listener);
  return () => {
    window.removeEventListener("storage", storage);
    window.removeEventListener(changed, listener);
  };
}

function decode(raw: string): Map<string, [string, boolean]> {
  try { return new Map(JSON.parse(raw)); }
  catch { return new Map(); }
}

export function useBookScope() {
  const scope = decode(useSyncExternalStore(subscribe, snapshot));
  return (source: Choice) => {
    const saved = scope.get(source.id);
    return saved ? saved[0] === source.revision && saved[1] === true : source.kind === "opds";
  };
}

export function selectSource(source: Choice, checked: boolean) {
  const scope = decode(snapshot());
  scope.set(source.id, [source.revision, checked]);
  const raw = JSON.stringify([...scope]);
  try { localStorage.setItem(key, raw); fallback = undefined; }
  catch { fallback = raw; }
  window.dispatchEvent(new Event(changed));
}
