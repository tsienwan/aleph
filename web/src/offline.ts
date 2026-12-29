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
  done: number; // 漫画只计实际页数，其他作品只计正片和正文
  total: number; // 漫画的页数由每一话的清单累加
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

function commit(next: Saved[], persist = true) {
  if (persist) localStorage.setItem(LIST, JSON.stringify(next));
  list = next;
  listeners.forEach((fn) => fn());
}

function patch(key: string, change: Partial<Saved>, persist = true) {
  if (list.some(s => s.key === key)) commit(list.map((s) => (s.key === key ? { ...s, ...change } : s)), persist);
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

// 只在清单中记每一话的地址。几千页长文件名的漫画不能把同一个路径写进 localStorage 几千遍。
function comicPage(manifest: string, n: number, version: string) {
  return manifest.replace("/pages?", "/page?") + `&n=${n}&v=${encodeURIComponent(version)}`;
}

async function discard(cache: Cache, urls: string[]) {
  const keys = new Set(urls);
  for (const url of urls) {
    if (!url.startsWith("/api/v1/pages?")) continue;
    const res = await cache.match(url);
    const meta = await res?.json().catch(() => null);
    if (!Number.isSafeInteger(meta?.count) || meta.count > 100000) continue;
    for (let i = 0; i < meta.count; i++) keys.add(comicPage(url, i, meta.version ?? ""));
  }
  const paths = [...keys];
  for (let i = 0; i < paths.length; i += 12) await Promise.all(paths.slice(i, i + 12).map(url => cache.delete(url)));
}

// 仅在主动离线保存时补齐启动需要的内容。普通下载始终交给浏览器，不触发预取。
async function prepareOffline(signal: AbortSignal) {
  const entry = document.querySelector<HTMLScriptElement>('script[type="module"][src^="/assets/index-"]')?.src;
  if (!entry) throw new Error("offline");
  const channel = new MessageChannel();
  const timeout = AbortSignal.any([signal, AbortSignal.timeout(45000)]);
  try {
    await new Promise<void>((resolve, reject) => {
      const fail = () => reject(timeout.reason ?? new Error("offline"));
      timeout.addEventListener("abort", fail, { once: true });
      channel.port1.onmessage = e => e.data === true ? resolve() : fail();
      navigator.serviceWorker.ready.then(reg => {
        if (timeout.aborted || !reg.active) return fail();
        reg.active.postMessage({ type: "prepare-offline", entry: new URL(entry).pathname }, [channel.port2]);
      }).catch(fail);
    });
  } finally {
    channel.port1.close();
  }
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
    total: item.kind === "comic" ? 0 : item.parts.length,
  };
  let bytes = 0;
  let done = 0;
  let total = entry.total;
  let lastTick = 0;
  const onBytes = (n: number) => {
    bytes += n;
    if (Date.now() - lastTick > 400) {
      lastTick = Date.now();
      patch(key, { bytes, done, total }, false);
    }
  };
  try {
    commit([entry, ...list.filter((s) => s.key !== key)]);
    await prepareOffline(ctl.signal);
    const cache = await caches.open(CACHE);
    if (old) await discard(cache, old.urls);
    const all = new Set(urls);
    const store = async (url: string, from = url) => {
      ctl.signal.throwIfAborted();
      if (!all.has(url)) {
        all.add(url);
        patch(key, { urls: [...all] });
      }
      await put(cache, url, ctl.signal, onBytes, from);
    };
    const canConvert = item.kind === "video" && !!(await get<Boot>("/boot").catch(() => null))?.remux;
    for (const url of urls) await store(url);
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
        if (!Number.isSafeInteger(count) || count < 1 || count > 100000) throw new Error("pages");
        total += count;
        patch(key, { total, bytes }, false);
        for (let n = 0; n < count; n++) {
          // 与阅读器使用同一个版本的页地址。进度只在内存中更新，避免每页重写整份清单。
          await put(cache, comicPage(pagesUrl, n, version ?? ""), ctl.signal, onBytes);
          done++;
          if (n === 0) patch(key, { done, bytes }, false);
        }
        continue;
      }
      patch(key, { done: ++done, bytes }, false);
    }
    patch(key, { state: "done", bytes, done, total, urls: [...all], error: undefined });
  } catch (err) {
    const aborted = ctl.signal.aborted || (err as Error).name === "AbortError";
    if (aborted) await remove(key);
    else {
      const failure = { ...entry, state: "failed" as const, bytes, done, total, error: (err as Error).message };
      const current = list.find(s => s.key === key);
      if (current) failure.urls = current.urls;
      const next = [failure, ...list.filter(s => s.key !== key)];
      try { commit(next); } catch { commit(next, false); }
    }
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
  await discard(cache, s.urls);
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
