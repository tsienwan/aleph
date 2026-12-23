// 推送通知在浏览器这边的部分：订阅、取消订阅、查这台设备订阅了没有。
// 订阅要用后端给的 VAPID 公钥；订阅之后把浏览器给的推送地址和加密公钥交给后端，后端有事时加密推过来，sw.js 负责显示。
import { send } from "./api";

export interface PushConf {
  key: string;
  events: string[];
  subs: { id: string; name: string; added: number; endpoint: string }[];
}

export const pushSupported = () =>
  "serviceWorker" in navigator && "PushManager" in window && "Notification" in window && window.isSecureContext;

// iPhone 和 iPad 上只有添加到主屏幕、从主屏幕打开的网页才能订阅通知。
export const isIOS = () =>
  /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
export const standalone = () =>
  matchMedia("(display-mode: standalone)").matches || (navigator as { standalone?: boolean }).standalone === true;

export const permission = (): NotificationPermission | "unsupported" =>
  "Notification" in window ? Notification.permission : "unsupported";

async function registration(): Promise<ServiceWorkerRegistration> {
  const reg = (await navigator.serviceWorker.getRegistration()) ?? (await navigator.serviceWorker.register("/sw.js"));
  await navigator.serviceWorker.ready;
  return reg;
}

export async function currentSub(): Promise<PushSubscription | null> {
  if (!pushSupported()) return null;
  const reg = await navigator.serviceWorker.getRegistration();
  return reg ? reg.pushManager.getSubscription() : null;
}

function keyBytes(b64: string): Uint8Array<ArrayBuffer> {
  const s = atob(b64.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (b64.length % 4)) % 4));
  const out = new Uint8Array(new ArrayBuffer(s.length));
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
}

export class PushDenied extends Error {}

// subscribe 先问浏览器要通知权限，再订阅并交给后端。用的公钥和已有订阅不一样时先退掉旧的。
export async function subscribe(key: string, lang: string): Promise<PushSubscription> {
  if ((await Notification.requestPermission()) !== "granted") throw new PushDenied();
  const reg = await registration();
  const server = keyBytes(key);
  let sub = await reg.pushManager.getSubscription();
  const old = sub?.options.applicationServerKey;
  if (sub && old && !sameKey(new Uint8Array(old), server)) {
    await sub.unsubscribe();
    sub = null;
  }
  sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: server });
  const json = sub.toJSON();
  await send("POST", "/push/subscribe", { endpoint: json.endpoint, keys: json.keys, lang });
  return sub;
}

function sameKey(a: Uint8Array, b: Uint8Array) {
  return a.length === b.length && a.every((x, i) => x === b[i]);
}

// renew 在打开 Aleph 时说一声这台设备还在收通知，后端把订阅记到现在这个登录名下（重新登录以后编号会变），
// 之后让哪台设备退出，停的就是哪台的通知。没开通知的设备什么也不发。
export async function renew(): Promise<void> {
  if (permission() !== "granted") return;
  const sub = await currentSub();
  if (sub) await send("POST", "/push/renew", { endpoint: sub.endpoint });
}

export async function unsubscribe(): Promise<void> {
  const sub = await currentSub();
  if (!sub) return;
  const endpoint = sub.endpoint;
  await sub.unsubscribe().catch(() => null);
  await send("POST", "/push/unsubscribe", { endpoint });
}
