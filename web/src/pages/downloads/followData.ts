import { t } from "../../i18n";
import type { Guess, WorkKind } from "../../saving";

export const followsPath = "/downloads?follows=1";
export const followsApi = "/resource-follows";
export const followApi = (item: Follow) => followsApi + "/" + encodeURIComponent(item.id);

export interface FollowGrant {
  id: string;
  name: string;
  host?: string;
  instance?: string;
  profile?: string;
  mode: "auto" | "confirm";
  dirs: string[];
  scope: string;
}

export interface FollowResult {
  id: string;
  title: string;
  size: number;
  source: string;
  seeders: number;
  guess: Guess;
}

export interface FollowInput {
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

export interface FollowsData {
  items: Follow[];
  grants: FollowGrant[];
  ready: boolean;
  scope: string;
}

export const grantLabel = (g: FollowGrant) => [g.name, g.host, g.instance, g.profile].filter(Boolean).join(" · ");
export const localLabel = () => t("Aleph 本机");
export const bindingWarning = () => t("连接或授权已变，请重新选择跟进方式和目录。");
