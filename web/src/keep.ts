import { useCallback, useEffect, useRef, useState } from "react";

// 切到别的页签再回来时，先画上次读到的，同时照常重新读，页面不会从空白开始一样一样冒出来。
// 只放在内存里，关掉页面就没了；改了设置（可能换了连接）、登录状态变了就全部忘掉（见 api.ts）。
const kept = new Map<string, unknown>();

export const keep = (key: string, value: unknown) => void kept.set(key, value);
export const last = <T>(key: string) => (kept.get(key) as T | undefined) ?? null;
export const forget = (key?: string) => (key === undefined ? kept.clear() : void kept.delete(key));

// useKept 和 useState 一样用，一开始是上次留下的值。第三项是这次进来以后重新读到了没有：
// 打开哪个话题、标没标已读这类会留下结果的事，要等它，不能照着旧的名单做。
export function useKept<T>(key: string, first: T): [T, (next: T | ((old: T) => T)) => void, boolean] {
  const [state, setState] = useState(() => ({ value: kept.has(key) ? (kept.get(key) as T) : first, read: false }));
  const now = useRef(state);
  const put = useCallback(
    (next: T | ((old: T) => T)) => {
      const change = typeof next === "function";
      const value = change ? (next as (old: T) => T)(now.current.value) : next;
      now.current = { value, read: now.current.read || !change };
      kept.set(key, value);
      setState(now.current);
    },
    [key],
  );
  return [state.value, put, state.read];
}

// usePatient 是还要不要等：几样东西会互相推来推去时，等都读到了再一起画；最多等 1.5 秒，之后先画到手的，不会一直空着。
// key 变了（换了话题、刚知道要读什么）重新开始等。
export function usePatient(key: unknown = null): boolean {
  const [tired, setTired] = useState<{ key: unknown } | null>(null);
  useEffect(() => {
    const timer = window.setTimeout(() => setTired({ key }), 1500);
    return () => window.clearTimeout(timer);
  }, [key]);
  return !tired || tired.key !== key;
}

// useLastKnown 给“是哪一个”这种要读到才知道的事先用着上次读到的：记在这台设备上，刚打开页面时也用得上。
// known 是读到的结果，还没读到时是 undefined；sure 为假的（没读成，先凑合着用的）不记。
export function useLastKnown(key: string, known: string | undefined, sure: boolean): string {
  useEffect(() => {
    if (known !== undefined && sure) localStorage.setItem(key, known);
  }, [key, known, sure]);
  return known ?? localStorage.getItem(key) ?? "";
}

// useHunch 给“有没有这个按钮”这种要读到才知道的事一个先用着的答案：以前读到过就照上次的，没有就照 usual。
// known 是读到的结果，还没读到时是 undefined。记在这台设备上，刚打开页面时也用得上。
export function useHunch(key: string, known: boolean | undefined, usual: boolean): boolean {
  useEffect(() => {
    if (known === undefined) return;
    if (known === usual) localStorage.removeItem(key);
    else localStorage.setItem(key, "1");
  }, [key, known, usual]);
  return known ?? (localStorage.getItem(key) ? !usual : usual);
}
