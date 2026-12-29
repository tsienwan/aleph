// 断网处理：请求发不出去时先确认是不是真的连不上 Aleph；是的话每隔几秒再试，连上以后开着的页面自己重新读一遍（useGet 看 rev）。
import { useSyncExternalStore } from "react";
import { forget } from "./keep";

interface Net {
  down: boolean; // 现在连不上
  back: boolean; // 刚刚又连上了，说一声用的
  rev: number; // 每次断了又连上就加一
}

// netBack 是“断了以后又连上”的事件名，不用 useGet 的地方（会话、补报进度）听它。
export const netBack = "aleph:net-back";

let state: Net = { down: false, back: false, rev: 0 };
let timer = 0; // 过一会儿再试
let hide = 0; // 把“又连上了”收起来
let probing: Promise<boolean> | null = null;
const listeners = new Set<() => void>();

function set(next: Partial<Net>) {
  state = { ...state, ...next };
  listeners.forEach((fn) => fn());
}

// 同一浏览器的窗口共用登录会话。只发出重读信号，目录、身份和验证结果都不跨窗口传递。
export const folderChange = "aleph:folders-changed";
const folderChanges = (() => {
  try {
    return new window.BroadcastChannel("aleph:folders");
  } catch {
    return null;
  }
})();
folderChanges?.addEventListener("message", () => {
  forget();
  window.dispatchEvent(new Event(folderChange));
  set({ rev: state.rev + 1 });
});

export function announceFolderChange() {
  forget();
  window.dispatchEvent(new Event(folderChange));
  folderChanges?.postMessage(null);
}

// alive 问一下 Aleph 还在不在；同时有几处要问时只问一次。
// 不带 Cookie，浏览器就会另开一条连接：网络突然没了时，原来那几条可能还占着、却再也没有回音，排在后面问不出结果。
function alive(): Promise<boolean> {
  probing ??= fetch("/healthz", { cache: "no-store", credentials: "omit", signal: AbortSignal.timeout(5000) })
    .then(
      (r) => r.ok,
      () => false,
    )
    .finally(() => {
      probing = null;
    });
  return probing;
}

async function check() {
  const ok = await alive();
  window.clearTimeout(timer);
  if (!ok) {
    if (!state.down) set({ down: true, back: false });
    timer = window.setTimeout(check, document.visibilityState === "visible" ? 4000 : 30_000);
    return;
  }
  if (!state.down) return;
  set({ down: false, back: true, rev: state.rev + 1 });
  window.dispatchEvent(new Event(netBack));
  window.clearTimeout(hide);
  hide = window.setTimeout(() => set({ back: false }), 2500);
}

// suspect：有请求没发出去，看看是不是断了。
export function suspect() {
  if (!state.down) void check();
}

export const netDown = () => state.down;

window.addEventListener("offline", () => void check());
window.addEventListener("online", () => state.down && void check());
document.addEventListener("visibilitychange", () => document.visibilityState === "visible" && state.down && void check());

const subscribe = (fn: () => void) => {
  listeners.add(fn);
  return () => listeners.delete(fn);
};

export const useNet = (): Net => useSyncExternalStore(subscribe, () => state);
export const useNetRev = (): number => useSyncExternalStore(subscribe, () => state.rev);
