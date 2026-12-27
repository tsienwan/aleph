// 资源授权、单次保存请求的接口约定。密钥只在新建和换钥的响应里出现，不属于授权列表。
import type { ResourceTarget } from "./resourcePair";
import type { SaveAs, WorkKind } from "./saving";

export type GrantMode = "search" | "confirm" | "auto";
export const destinationTypes = ["movie", "series", "anime", "comic", "novel"] as const;
export type DestinationType = typeof destinationTypes[number];
export type PreferredDirs = Partial<Record<DestinationType, string>>;
export interface GrantInput {
  name: string;
  mode: GrantMode;
  dirs: string[];
  preferred?: PreferredDirs;
  limit: number;
}

export interface Grant extends GrantInput {
  stamp?: string;
  target?: ResourceTarget;
  target_hidden?: boolean;
  id: string;
  created: number;
}

export interface ResourceRequest {
  id: string;
  grant_id: string;
  name: string;
  title: string;
  source: string;
  size: number;
  folder: string;
  dst?: string; // 授权目录。folder 还可能包含整理时自动创建的子目录。
  dirs?: string[];
  recommended?: string;
  filename: string;
  naming?: {
    search?: { title: string; year?: number; season?: number; scope?: string };
    save: SaveAs;
    poster?: string;
    overview?: string;
    existing?: boolean;
    file?: string;
    season_dir?: string;
    pack?: boolean;
    edited?: boolean;
    taken?: boolean;
    child?: string;
  };
  expires: number;
  state: "pending" | "uncertain" | "submitting";
  similar: boolean;
}

// 一次改一项。只发送作品编号或用户手写的名字，不能替换原资源或提交图片地址。
export type ReviewEdit = { child: string } | { reset: true } | { save: SaveAs; lang: string } |
  { pick: { source: string; id: string }; kind?: WorkKind; lang: string };

export const reviewPath = "/downloads?review=1";
export const reviewChanged = "aleph:resource-requests";
export const maxDirs = 20;
export const maxSaves = 20;
export const defaultSaves = 10;

// 只有手动下载和编辑权限时才用媒体库作候选。审批时只从本次授权中选择。
export function folderGroups(libraries: Partial<Record<"video" | "comic" | "novel", string[]>>, extra: string[]) {
  const seen = new Set<string>();
  const take = (paths: string[] = []) => paths.filter((path) => {
    if (seen.has(path)) return false;
    seen.add(path);
    return true;
  });
  return { video: take(libraries.video), comic: take(libraries.comic), novel: take(libraries.novel), other: take(extra) };
}

export function toggleFolder(selected: string[], path: string) {
  if (selected.includes(path)) return selected.filter((dir) => dir !== path);
  return selected.length < maxDirs ? [...selected, path] : selected;
}

// 展开时只把推荐项提到首位。权限外的建议不能借排序进入候选。
export function folderChoices(dirs: string[], recommended?: string) {
  const paths = [...new Set(dirs)];
  const top = recommended && paths.includes(recommended) ? recommended : "";
  if (top) paths.unshift(...paths.splice(paths.indexOf(top), 1));
  return { paths, top };
}

// 编辑时可以来回切换，提交只读授权时绝不把先前选过的目录发出去。
export function grantInput(value: GrantInput): GrantInput | null {
  const { mode, limit } = value;
  const name = value.name.trim();
  if (!name || Array.from(name).length > 40) return null;
  if (mode === "search") return { name, mode, dirs: [], limit: defaultSaves };
  if (mode !== "confirm" && mode !== "auto") return null;
  const dirs = [...new Set(value.dirs)];
  if (!dirs.length || dirs.length > maxDirs || !Number.isInteger(limit) || limit < 1 || limit > maxSaves) return null;
  const preferred: PreferredDirs = {};
  for (const type of destinationTypes) {
    const dir = value.preferred?.[type];
    if (dir && dirs.includes(dir)) preferred[type] = dir;
  }
  return { name, mode, dirs, limit, ...(value.preferred && { preferred }) };
}

// 确认的只能是打开弹窗时看到的那一份。列表刷新期间即使编号未变，目标或内容变了也要重新打开。
export function reviewState(shown: ResourceRequest, current: ResourceRequest | undefined, now: number) {
  if (!current || (Object.keys(shown) as (keyof ResourceRequest)[]).some((key) => key !== "dirs" && key !== "naming" && shown[key] !== current[key])) return "stale";
  if (JSON.stringify(shown.naming) !== JSON.stringify(current.naming)) return "stale";
  // 每次轮询都是新的数组，按路径对比；权限范围变化时不复用旧的确认。
  if (shown.dst !== current.dst || shown.recommended !== current.recommended || shown.dirs?.length !== current.dirs?.length ||
    shown.dirs?.some((dir, i) => dir !== current.dirs?.[i])) return "stale";
  if (current.state === "uncertain" || current.state === "submitting") return current.state;
  if (current.state !== "pending" || (current.expires > 0 && current.expires <= now)) return "stale";
  return "pending";
}
