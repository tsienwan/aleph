import { t } from "../../i18n";
import { kindLabel, nameOf, type Guess, type WorkKind } from "../../saving";
import type { FollowNaming } from "./followNaming";

export const followsPath = "/downloads?follows=1";
export const followsApi = "/resource-follows";
export const followApi = (item: Pick<Follow, "id">) => followsApi + "/" + encodeURIComponent(item.id);

export interface FollowGrant {
  id: string;
  name: string;
  host?: string;
  instance?: string;
  profile?: string;
  mode: "auto" | "confirm";
  dirs: string[];
  scope: string;
  chat_auto?: boolean;
}

export interface FollowResult {
  id: string;
  title: string;
  size: number;
  source: string;
  seeders: number;
  guess: Guess;
}

export interface FollowInput extends FollowNaming {
  title: string;
  kind: Exclude<WorkKind, "other">;
  season: number;
  from: number;
  year: number;
  quality: number;
  keyword: string;
  interval: number;
  folder: string;
  grant: string;
  auto: boolean;
  continuous?: boolean;
}

export interface Follow extends FollowInput {
  id: string;
  rev: string;
  paused: boolean;
  stale: boolean;
  busy: boolean;
  unread: boolean;
  checked: number;
  next: number;
  status: "new" | "ok" | "empty" | "failed" | "sent" | "review" | "unavailable" | "limited" | "uncertain";
  results?: FollowResult[];
}

// 只显示服务器按会话和轮次核对过的订阅，不解析助手回答里的指令。
export interface FollowProposal {
  card: string;
  turn: string;
  name: string;
  action: "create" | "edit" | "pause" | "resume" | "delete" | "status";
  rule: FollowInput;
  scope: string;
  id?: string;
  rev?: string;
  paused?: boolean;
  latest?: number;
  needs_episode?: boolean;
  requested_auto?: boolean;
  expires: number;
  saved?: boolean;
}

export interface FollowsData {
  items: Follow[];
  grants: FollowGrant[];
  ready: boolean;
  scope: string;
}

export const grantLabel = (g: FollowGrant) => [g.name, g.host, g.instance, g.profile].filter(Boolean).join(" · ");
export const localLabel = () => t("Aleph 本机");
export const bindingWarning = () => t("连接或授权已变，请重新选择跟进方式和目录。");

export function namingSummary(x: FollowNaming) {
  if (!x.save_title) return t("自动识别");
  const format = x.folder_style === "title" ? t("目录仅用片名") : x.folder_style === "year" ? t("目录带年份") : t("目录自动匹配");
  return nameOf({ title: x.save_title, year: x.save_year ?? 0 }) + " · " + format;
}

export function followFilters(x: FollowInput) {
  return [t(kindLabel[x.kind]), x.year, x.season && t("第 {n} 季", { n: x.season }), x.continuous && t("连续编号"),
    x.from && t("从第 {n} 集起", { n: x.from }), x.quality && x.quality + "p+", x.keyword].filter(Boolean).join(" · ");
}

export const needsReview = (p: FollowProposal) => !!p.requested_auto && !p.rule.auto;
export const reviewHint = () => t("此订阅只会提醒你确认，不会自动下载。");
