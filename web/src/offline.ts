// 存到本机：把一部作品要用到的每个接口响应（详情、封面、视频文件、漫画的每一页、小说正文）原样存进浏览器的缓存，
// 没网时由 service worker（public/sw.js）从缓存里取，播放页和阅读页照常工作，不用改它们。
// 存了哪些作品记在 localStorage 里；缓存里的内容只在这台设备上，退出登录时一起删掉。
import { useSyncExternalStore } from "react";
import type { MediaKind, Part } from "./api";
import { get } from "./api";
import type { Boot } from "./api";
import { needsConvert, remuxReady, streamQuery } from "./playSource";
import { filePositionsKey } from "./filePosition";

const CACHE = "aleph-saved-v1";
const LIST = "aleph.saved.v1";

export interface Saved {
  key: string;
  kind: MediaKind;
  dir: string;
  name: string;
  title: string;
  cover: string;
  parts: number;
  urls: string[]; // 存进缓存的地址，删的时候用
  bytes: number;
  at: number;
  state: "saving" | "done" | "failed";
  done: number; // 存好了几个文件
  total: number; // 一共几个文件（漫画要先读到页数才知道）
  error?: string;
}

const savedKey = (kind: string, dir: string, name: string) => `${kind}\x00${dir}\x00${name}`;

let list: Saved[] = load();
const running = new Map<string, AbortController>();
const listeners = new Set<() => void>();

function load(): Saved[] {
  try {
    const v = JSON.parse(localStorage.getItem(LIST) ?? "[]") as Saved[];
    // 上次没存完就关了页面的，算失败（缓存里存了一半的会在重试或删除时清掉）
    return Array.isArray(v) ? v.map((s) => (s.state === "saving" ? { ...s, state: "failed" } : s)) : [];
  } catch {
    return [];
  }
}

function commit(next: Saved[]) {
  list = next;
  localStorage.setItem(LIST, JSON.stringify(list));
  listeners.forEach((fn) => fn());
}

function patch(key: string, change: Partial<Saved>) {
  commit(list.map((s) => (s.key === key ? { ...s, ...change } : s)));
}

export function useSaved(): Saved[] {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => list,
  );
}

export function findSaved(kind: string, dir: string, name: string): Saved | undefined {
  return list.find((s) => s.key === savedKey(kind, dir, name));
}

// supported 说明这个浏览器能不能存到本机：要有 service worker 和缓存（只在 https 或本机地址上有）。
export const offlineSupported = () => "serviceWorker" in navigator && "caches" in window && window.isSecureContext;

// put 取一个地址并存进缓存；onBytes 报告读了多少字节。返回这个响应的字节数。from 不为空时从那个地址取，存在 url 名下。
async function put(cache: Cache, url: string, signal: AbortSignal, onBytes: (n: number) => void, from = url): Promise<number> {
  const res = await fetch(from, { credentials: "same-origin", signal });
  if (!res.ok || !res.body) throw new Error(`${res.status}`);
  let n = 0;
  const counted = res.body.pipeThrough(
    new TransformStream<Uint8Array, Uint8Array>({
      transform(chunk, ctl) {
        n += chunk.byteLength;
        onBytes(chunk.byteLength);
        ctl.enqueue(chunk);
      },
    }),
  );
  // 浏览器已经解开了压缩，存的时候只留内容类型，免得取出来时又按压缩的去解。
  const headers = new Headers({ "Content-Type": res.headers.get("Content-Type") ?? "application/octet-stream" });
  await cache.put(url, new Response(counted, { status: 200, headers }));
  return n;
}

// save 把一部作品存到本机。已经在存的不会重复开始。
export async function save(item: { kind: MediaKind; dir: string; name: string; title: string; cover: string; parts: Part[] }) {
  const key = savedKey(item.kind, item.dir, item.name);
  if (running.has(key)) return;
  const ctl = new AbortController();
  running.set(key, ctl);
  navigator.storage?.persist?.().catch(() => null); // 请浏览器别在空间紧张时自动清掉
  const base = `kind=${encodeURIComponent(item.kind)}&dir=${encodeURIComponent(item.dir)}&name=${encodeURIComponent(item.name)}`;
  const urls = [`/api/v1/item?${base}`, ...(item.cover ? [item.cover] : [])];
  const old = list.find((s) => s.key === key);
  const entry: Saved = {
    key,
    kind: item.kind,
    dir: item.dir,
    name: item.name,
    title: item.title,
    cover: item.cover,
    parts: item.parts.length,
    urls: [...new Set([...(old?.urls ?? []), ...urls])],
    bytes: 0,
    at: Date.now(),
    state: "saving",
    done: 0,
    total: urls.length + item.parts.length,
  };
  commit([entry, ...list.filter((s) => s.key !== key)]);
  let bytes = 0;
  let lastTick = 0;
  const onBytes = (n: number) => {
    bytes += n;
    if (Date.now() - lastTick > 500) {
      lastTick = Date.now();
      patch(key, { bytes });
    }
  };
  try {
    const cache = await caches.open(CACHE);
    const all = [...urls];
    const store = async (url: string, from = url) => {
      if (!all.includes(url)) all.push(url);
      patch(key, { urls: [...new Set([...entry.urls, ...all])] });
      await put(cache, url, ctl.signal, onBytes, from);
    };
    const canConvert = item.kind === "video" && !!(await get<Boot>("/boot").catch(() => null))?.remux;
    let done = 0;
    for (const url of urls) {
      await store(url);
      patch(key, { done: ++done, bytes });
    }
    let total = urls.length + item.parts.length;
    for (const p of item.parts) {
      const q = `${base}&part=${encodeURIComponent(p.id)}`;
      if (item.kind === "video") {
        // 浏览器多半放不了的格式先让服务器转成 mp4，存在原来的地址名下，没网时播放页照常取得到
        const n = { kind: "video" as const, dir: item.dir, name: item.name, part: p.id };
        const from = canConvert && needsConvert(p.id || item.name) ? await remuxReady(n, () => null, ctl.signal) : undefined;
        await store(`/api/v1/stream?${streamQuery(n)}`, from);
      } else if (item.kind === "novel") {
        await store(`/api/v1/text?${q}`);
      } else {
        const pagesUrl = `/api/v1/pages?${q}`;
        await store(pagesUrl);
        const res = await cache.match(pagesUrl);
        const { count, version } = ((await res?.json()) ?? { count: 0 }) as { count: number; version?: string };
        total += count;
        patch(key, { total });
        for (let n = 0; n < count; n++) {
          // 与阅读器使用同一个版本的页地址，既能命中离线副本，也避免保存途中混入新版本。
          await store(`/api/v1/page?${q}&n=${n}&v=${encodeURIComponent(version ?? "")}`);
          patch(key, { done: ++done, bytes });
        }
      }
      patch(key, { done: ++done, bytes });
    }
    patch(key, { state: "done", bytes, done: total, total, error: undefined });
  } catch (err) {
    const aborted = (err as Error).name === "AbortError";
    if (aborted) await remove(key);
    else patch(key, { state: "failed", bytes, error: (err as Error).message });
  } finally {
    running.delete(key);
  }
}

// remove 删掉一部作品存在本机的内容（正在存的先停下）。
export async function remove(key: string) {
  running.get(key)?.abort();
  const s = list.find((x) => x.key === key);
  commit(list.filter((x) => x.key !== key));
  if (!s) return;
  const cache = await caches.open(CACHE);
  await Promise.all(s.urls.map((u) => cache.delete(u)));
}

// clearAll 删掉所有存到本机的内容，退出登录时调用。
export async function clearAll() {
  running.forEach((c) => c.abort());
  commit([]);
  localStorage.removeItem("aleph.progress.late"); // 没来得及补报的进度（player.tsx）
  localStorage.removeItem(filePositionsKey);
  localStorage.removeItem("aleph.chat.draft"); // 写了一半的话（pages/agent/Composer.tsx）
  localStorage.removeItem("aleph.hunch.new"); // 能不能新建、能不能上传，上次读到的（keep.ts）
  localStorage.removeItem("aleph.hunch.write");
  localStorage.removeItem("aleph.hunch.tune");
  localStorage.removeItem("aleph.bot.form"); // 新建、修改智能体时填的（pages/agent/botform.ts、botedit.ts）
  localStorage.removeItem("aleph.bot.edit");
  navigator.serviceWorker?.controller?.postMessage("clear");
  if ("caches" in window) await caches.delete(CACHE);
}

// registerWorker 在页面加载后注册 service worker。
export function registerWorker() {
  if (!("serviceWorker" in navigator) || !window.isSecureContext) return;
  const register = () => navigator.serviceWorker.register("/sw.js", { updateViaCache: "none" }).catch(() => null);
  if (document.readyState === "complete") void register();
  else window.addEventListener("load", register, { once: true });
}
