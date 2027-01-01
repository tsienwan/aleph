import { get, putPublicationChunk, send } from "./api";
import type { CreatorAccount } from "./creatorSites";
import type { Draft } from "./draft";
import { t } from "./i18n";
import { rawURL } from "./files";

export type Transport = "vps" | "chrome";
export type LoginRect = { x: number; y: number; w: number; h: number };
export type LoginField = LoginRect & { id: string };
export type DialControl = LoginField & { menu?: LoginRect; search?: boolean };
export type PasswordField = LoginField & { public_key: string };
export type LoginFill = { kind: "phone" | "sms_phone" | "password_phone" | "sms" | "dial"; id: string; digits: string }
  | { kind: "password"; id: string; sealed: string };
export interface BrowserReply {
  state: string;
  account?: string;
  screen?: string;
  panel?: LoginRect;
  challenge?: LoginRect;
  challenge_sms?: LoginField;
  input_unavailable?: boolean;
  input_issue?: "focus" | "card" | "recipient" | "ambiguous" | "context" | "field" | "hint" | "covered" | "frame";
  input_tap?: boolean;
  // 本机只对刚才点中的新热区请求一次聚焦，不从服务端复制此标记。
  focus_sms?: boolean;
  center_detail?: string;
  detail?: string;
  qr?: LoginRect;
  qr_detail?: string;
  keyboard?: boolean;
  phone?: LoginField;
  sms_phone?: LoginField;
  password_phone?: LoginField;
  password?: PasswordField;
  sms?: LoginField;
  dial?: DialControl;
}
export interface CreatorDrive {
  id: string;
  root: string;
  read_only: boolean;
}
export interface Capabilities {
  drive?: CreatorDrive | null;
  accounts: CreatorAccount[] | null;
  vps: boolean;
  sites: Record<string, string>;
}
export interface PublishAsset {
  id: string;
  name: string;
  type: string;
  size: number;
  file?: File;
  thumb?: string;
  cloud?: { drive: string; path: string; mtime: number };
}
export interface AvailableMedia {
  files: PublishAsset[];
  resources: PublishAsset[];
  error: string | null;
}
export interface Progress {
  draft: Draft;
  phase?: string;
  submitted?: boolean;
  job?: string;
}

export function assetURL(item: PublishAsset) {
  const { cloud, id, size } = item;
  if (cloud) return rawURL(cloud.path) + "&" + new URLSearchParams({ drive: cloud.drive, mtime: String(cloud.mtime), size: String(size) });
  return id ? "/api/v1/chats/files/" + encodeURIComponent(id) : "";
}

// 本机扩展只接收已选文件本身，外部页面看不到网盘路径。远程浏览器则在服务器间读取，不经手机中转。
async function chromeFiles(assets: PublishAsset[]) {
  const files: (Blob | undefined)[] = [];
  for (const item of assets) {
    if (!item.cloud) {
      files.push(item.file);
      continue;
    }
    const r = await fetch(assetURL(item), { redirect: "error", cache: "no-store", signal: AbortSignal.timeout(300000) });
    if (!r.ok || (r.headers.has("content-length") && Number(r.headers.get("content-length")) !== item.size))
      throw new Error(t("网盘、目录或素材有变化，请重新选择。"));
    const b = await r.blob();
    if (b.size !== item.size || b.type !== item.type) throw new Error(t("网盘、目录或素材有变化，请重新选择。"));
    files.push(b);
  }
  return files;
}

export function updateCreatorAccount(input: {
  action: "save" | "remove" | "bind";
  platform: string;
  id?: string;
  ver?: string;
  alias?: string;
  focus?: string;
  identity?: string;
  provider?: Transport;
}, signal?: AbortSignal) {
  return send<{ accounts: CreatorAccount[]; id: string }>("POST", "/publisher/accounts", input, signal);
}

export const autoPlatform = (p: string) => p === "xiaohongshu" || p === "douyin";
export const jobPath = (id: string) => "/drafts/" + encodeURIComponent(id) + "/publication";

export function localCreator(
  action: "open" | "ping" | "probe" | "focus" | "run",
  platform: string,
  extra: Record<string, unknown> = {},
): Promise<BrowserReply> {
  return new Promise((resolve) => {
    const nonce = crypto.randomUUID();
    const finish = (result: BrowserReply) => {
      clearTimeout(timer);
      window.removeEventListener("message", receive);
      resolve(result);
    };
    const receive = (ev: MessageEvent) => {
      const d = ev.data;
      if (
        ev.source === window &&
        ev.origin === location.origin &&
        d?.type === "aleph-creator-response" &&
        d.nonce === nonce &&
        typeof d.result?.state === "string"
      )
        finish(d.result);
    };
    const timer = window.setTimeout(() => finish({ state: "missing" }), action === "ping" ? 800 : 12000);
    window.addEventListener("message", receive);
    window.postMessage({ ...extra, type: "aleph-creator-request", nonce, platform, action }, location.origin);
  });
}

export const viewJob = (id: string) => get<Progress>(jobPath(id));
export function controlJob(id: string, job: string, action: "cancel" | "start") {
  return send("POST", jobPath(id) + "/control", { job, action });
}

export async function startJob(
  draft: Draft,
  provider: Transport,
  account: string,
  caption: string,
  assets: PublishAsset[],
  progress: (value: number) => void,
  target?: CreatorAccount,
) {
  const path = jobPath(draft.id);
  const post = {
    platform: draft.platform,
    title: draft.title.trim(),
    account,
    caption: caption.trim().replaceAll("\r\n", "\n"),
    media: assets.map(({ type, size }) => ({ type, size })),
  };
  const files = provider === "chrome" ? await chromeFiles(assets) : undefined;
  const data = await send<Progress & { job: string }>("POST", path, {
    confirm: true,
    ver: draft.ver,
    provider,
    profile: target?.id,
    profile_ver: target?.ver,
    post,
    sources: assets.map((a) => a.id),
    cloud: provider === "vps" && assets.some((a) => a.cloud) ? assets.map((a) => a.cloud ?? null) : undefined,
  });
  try {
    if (provider === "chrome") {
      const reply = await localCreator("run", draft.platform, { draft: draft.id, job: data.job, files });
      if (reply.state !== "running") throw new Error(t("未连接本机 Chrome 扩展。"));
    } else {
      const total = assets.reduce((n, a) => n + (a.file?.size ?? 0), 0);
      let sent = 0;
      for (const [index, { file }] of assets.entries()) {
        if (!file) continue;
        const chunk = 8 * 1024 * 1024;
        for (let offset = 0; offset < file.size; offset += chunk) {
          const blob = file.slice(offset, offset + chunk);
          await putPublicationChunk(path + "/media/" + index + "?job=" + encodeURIComponent(data.job) + "&offset=" + offset, blob);
          sent += blob.size;
          progress(Math.round((100 * sent) / total));
        }
      }
      await controlJob(draft.id, data.job, "start");
    }
    return data.draft;
  } catch (e) {
    // 服务端一旦允许提交就不再接受取消，网络中断也不重新派单。
    await controlJob(draft.id, data.job, "cancel").catch(() => {});
    throw e;
  }
}

export function resultText(s?: string) {
  switch (s) {
    case "ambiguous":
    case "identity":
      return t("无法确认当前账号，请检查创作页。");
    case "changed":
      return t("登录账号已变化，已停止发布。");
    case "media":
      return t("素材未传输完整或格式不匹配，请重新选择。");
    case "unsafe":
    case "mismatch":
    case "toolong":
      return t("平台上的素材或文字与确认时不一致，已停止发布。");
    case "cancelled":
      return t("已取消投稿。");
    case "offline":
      return t("浏览器连接已中断，请重新连接。");
    case "expired":
    case "timeout":
      return t("等待创作页超时，请检查登录状态和素材。");
    default:
      return t("创作页未就绪，已停止发布。可在平台手动核对。");
  }
}
