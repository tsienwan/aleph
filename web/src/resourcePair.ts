import type { GrantMode } from "./resourceAccess";

export interface ResourceTarget {
  url: string; host: string; instance: string; profile: string;
  kind?: "plugin" | "dashboard"; endpoint?: string; identity?: string;
}
export interface DirectGroup {
  id: string; kind: "plugin" | "dashboard"; url: string; problem?: "endpoint" | "unavailable";
  bots: { target: ResourceTarget; name: string; online: boolean; conflict?: boolean }[];
}
export interface DirectDirectory { groups: DirectGroup[]; base: string }
export const directPath = "/settings/indexer/links";
export const placeOf = (a: ResourceTarget) => a.kind ? a.url.replace(/^https?:\/\//, "") : a.host + " / " + a.instance;
export interface Assistant extends Omit<ResourceTarget, "url"> { alias?: string; name: string; face?: string; online: boolean }
export interface Directory { url: string; targets: Assistant[] | null }

export function sameTarget(a: ResourceTarget | undefined, b: ResourceTarget) {
  return a?.url === b.url && a.kind === b.kind && a.endpoint === b.endpoint && a.identity === b.identity &&
    a.host === b.host && a.instance === b.instance && (a.profile || "") === b.profile;
}

export function pairOrigin(address: string) {
  try {
    const u = new URL(address);
    if (u.username || u.password || u.pathname !== "/" || u.search || u.hash) return "";
    if (u.protocol === "https:" || (u.protocol === "http:" && ["localhost", "127.0.0.1", "[::1]"].includes(u.hostname))) return u.origin;
  } catch { /* 地址无效 */ }
  return "";
}

// 只在所有者确认目标后才签发。跨窗口消息中只交付一次密钥，网址片段仅绑定本次选择和随机编号。
export function pairResource(target: ResourceTarget, mode: GrantMode, issue: (abort: AbortSignal) => Promise<string>, signal: AbortSignal) {
  return new Promise<boolean>((resolve, reject) => {
    const origin = pairOrigin(target.url);
    if (!origin || !pairOrigin(location.origin) || signal.aborted) return resolve(false);
    const proof = new URLSearchParams({ host: target.host, instance: target.instance, profile: target.profile, mode, nonce: crypto.randomUUID() }).toString();
    const popup = window.open(origin + "/link/agent?kind=aleph-resources&from=" + encodeURIComponent(location.origin) + "#" + proof, "_blank");
    if (!popup) return resolve(false);
    const handoff = new AbortController();
    let state: "waiting" | "issuing" | "sent" | "done" = "waiting";
    const finish = (ok: boolean, err?: unknown) => {
      if (state === "done") return;
      state = "done";
      handoff.abort();
      window.clearInterval(timer);
      window.removeEventListener("message", receive);
      signal.removeEventListener("abort", cancel);
      if (err) reject(err);
      else resolve(ok);
    };
    const cancel = () => finish(false);
    const start = Date.now();
    const timer = window.setInterval(() => {
      if (popup.closed || Date.now() - start > 15 * 60_000) cancel();
    }, 750);
    const receive = async (e: MessageEvent) => {
      if (handoff.signal.aborted || e.source !== popup || e.origin !== origin || !e.data || e.data.v !== 1 || e.data.proof !== proof) return;
      if (popup.closed || Date.now() - start > 15 * 60_000) return cancel();
      if (state === "waiting" && e.data.type === "hostower.resources.ready") {
        state = "issuing";
        try {
          const key = await issue(handoff.signal);
          if (handoff.signal.aborted || popup.closed || Date.now() - start > 15 * 60_000 || !/^aleph_res_[\w-]{43}$/.test(key)) return cancel();
          state = "sent";
          popup.postMessage({ type: "hostower.resources.key", v: 1, proof, key }, origin);
        } catch (err) {
          if (!handoff.signal.aborted && !popup.closed) popup.close();
          finish(false, err);
        }
      } else if (e.data.type === "hostower.resources.result" && (e.data.ok === false || state === "sent")) {
        finish(state === "sent" && e.data.ok === true);
      }
    };
    window.addEventListener("message", receive);
    signal.addEventListener("abort", cancel, { once: true });
  });
}
