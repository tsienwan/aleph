import type { Grant, GrantMode } from "./resourceAccess";

export interface ResourceTarget {
  url: string; host: string; instance: string; profile: string;
  kind?: "plugin" | "dashboard"; endpoint?: string; identity?: string;
}
export type SkillState = "available" | "installed" | "conflict" | "disabled" | "update";
export interface DirectBot {
  target: ResourceTarget;
  name: string;
  online: boolean;
  conflict?: boolean;
  skill?: SkillState;
  skill_version?: string;
  skill_latest?: string;
}
export interface DirectGroup {
  id: string; kind: "plugin" | "dashboard"; url: string; problem?: "endpoint" | "unavailable";
  bots: DirectBot[];
}

// 只在插件明确支持、目标与本组一致时允许操作。旧版未返回技能状态时不能推断为未安装。
export type SkillAction = "install" | "remove";

// 老插件只识别原来的请求。新插件同时比对已装版本和将安装的版本，避免操作过期的列表。
export function skillRequest(bot: DirectBot, action: SkillAction) {
  const { target, skill_latest, skill_version } = bot;
  return skill_latest
    ? { target, action, expected_version: skill_latest, installed_version: skill_version ?? "" }
    : { target, action };
}

// 插件只给可核验归属的冲突文件返回双版本。与后端一样按三段数字比较，不能用字典序。
function removableConflict({ skill_version: installed, skill_latest: latest }: DirectBot) {
  const version = /^(?:0|[1-9]\d{0,8})(?:\.(?:0|[1-9]\d{0,8})){2}$/;
  if (!installed || !latest || !version.test(installed) || !version.test(latest)) return false;
  const a = installed.split(".").map(Number), b = latest.split(".").map(Number);
  const i = a.findIndex((v, i) => v !== b[i]);
  return i < 0 || a[i] > b[i];
}

export function skillActions(group: DirectGroup, bot: DirectBot): SkillAction[] {
  const { target, skill } = bot;
  if (group.kind !== "plugin" || group.problem || target.kind !== group.kind || target.host !== group.id ||
    target.url !== group.url || !target.instance || !target.identity || !target.endpoint || !bot.online || bot.conflict) return [];
  switch (skill) {
    case "available": case "disabled": return ["install"];
    case "installed": return ["remove"];
    case "update": return ["install", "remove"];
    case "conflict": return removableConflict(bot) ? ["remove"] : [];
    default: return [];
  }
}
export interface DirectDirectory { groups: DirectGroup[]; base: string }
export const directPath = "/settings/indexer/links";
export const placeOf = (a: ResourceTarget) => a.kind ? a.url.replace(/^https?:\/\//, "") : a.host + " / " + a.instance;
export interface Assistant extends Omit<ResourceTarget, "url"> { alias?: string; name: string; face?: string; online: boolean }
export interface Directory {
  url: string; targets: Assistant[] | null;
  direct?: { host: string; instance: string; bridge: string };
}
export const panelPath = "/hostower/resource-targets";

// 两个目录的实例编号含义不同。只用后端确认过的同一对容器展示头像，
// 不合并授权目标，不用名称、地址或碰巧相同的 profile 推断关联。
export function assistantFaces(directory?: Directory | null) {
  const faces = new Map<string, string>();
  const key = (host: string, instance: string, profile: string) => JSON.stringify([host, instance, profile]);
  for (const a of directory?.targets ?? []) {
    if (a.profile && a.face) faces.set(key(a.host, a.instance, a.profile), a.face);
  }
  return (target?: ResourceTarget) => {
    if (!target?.profile || !directory) return;
    if (!target.kind && target.url === directory.url) return faces.get(key(target.host, target.instance, target.profile));
    const d = directory.direct;
    if (target.kind === "plugin" && target.host === "direct" && d?.bridge && target.instance === d.bridge) {
      return faces.get(key(d.host, d.instance, target.profile));
    }
  };
}

export function sameTarget(a: ResourceTarget | undefined, b: ResourceTarget) {
  return a?.url === b.url && a.kind === b.kind && a.endpoint === b.endpoint && a.identity === b.identity &&
    a.host === b.host && a.instance === b.instance && (a.profile || "") === b.profile;
}

// 名字只用于显示，重名时给建议名加序号，不能将同名助手当成已授权的目标。
export function grantLabel(value: string, grants: Grant[]) {
  const used = new Set(grants.map((g) => g.name.toLowerCase()));
  const title = Array.from(value.trim()).slice(0, 40).join("");
  let name = title;
  for (let i = 2; used.has(name.toLowerCase()); i++) name = Array.from(title).slice(0, 36).join("") + " " + i;
  return name;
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
