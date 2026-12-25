// 资源授权、单次保存请求的接口约定。密钥只在新建和换钥的响应里出现，不属于授权列表。
import type { ResourceTarget } from "./resourcePair";

export type GrantMode = "search" | "confirm" | "auto";
export interface GrantInput {
  name: string;
  mode: GrantMode;
  dirs: string[];
  limit: number;
}

export interface Grant extends GrantInput {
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
  filename: string;
  expires: number;
  state: "pending" | "uncertain" | "submitting";
  similar: boolean;
}

export const reviewPath = "/downloads?review=1";
export const reviewChanged = "aleph:resource-requests";
export const maxDirs = 10;
export const maxSaves = 10;

// 编辑时可以来回切换，提交只读授权时绝不把先前选过的目录发出去。
export function grantInput(value: GrantInput): GrantInput | null {
  const { mode, limit } = value;
  const name = value.name.trim();
  if (!name || Array.from(name).length > 40) return null;
  if (mode === "search") return { name, mode, dirs: [], limit: maxSaves };
  if (mode !== "confirm" && mode !== "auto") return null;
  const dirs = [...new Set(value.dirs)];
  if (!dirs.length || dirs.length > maxDirs || !Number.isInteger(limit) || limit < 1 || limit > maxSaves) return null;
  return { name, mode, dirs, limit };
}

// 确认的只能是打开弹窗时看到的那一份。列表刷新期间即使编号未变，目标或内容变了也要重新打开。
export function reviewState(shown: ResourceRequest, current: ResourceRequest | undefined, now: number) {
  if (!current || (Object.keys(shown) as (keyof ResourceRequest)[]).some((key) => shown[key] !== current[key])) return "stale";
  if (current.state === "uncertain" || current.state === "submitting") return current.state;
  if (current.state !== "pending" || (current.expires > 0 && current.expires <= now)) return "stale";
  return "pending";
}
