import type { ResourceRequest } from "../../resourceAccess";
import type { FollowGrant } from "./followData";
import type { Guess, Match, SaveAs, WorkKind } from "../../saving";

export interface FollowNaming {
  save_title?: string;
  save_year?: number;
  folder_style?: SaveAs["folder_style"];
}

export type FollowSeed = FollowNaming & {
  title: string; kind?: WorkKind; year?: number; season?: number; dst?: string;
  review?: { grant: string; scope?: string; dirs: string[] };
};

// 保存片名和年份作为一组设置。清空时显式送回三个空值，编辑旧订阅也能恢复自动识别。
export function followNaming(value?: FollowNaming): Required<FollowNaming> {
  return value?.save_title
    ? { save_title: value.save_title, save_year: value.save_year ?? 0, folder_style: value.folder_style ?? "" }
    : { save_title: "", save_year: 0, folder_style: "" };
}

// 按资源里的原名、年份搜索，尤其不能把资料年份填进原本没有年份的筛选栏。
export function followSeed(guess: Guess, original: string, view: Match | null, chosen: boolean): FollowSeed {
  const save = view?.save;
  const kind = save?.kind ?? guess.kind;
  const video = kind === "movie" || kind === "series";
  const resourceTitle = guess.titles?.[0];
  const custom = video && save?.title && (chosen || view?.existing || view?.remembered || view?.state === "own" || view?.state === "remembered" || save.folder_style);
  return {
    title: (video ? resourceTitle || save?.title : save?.title || resourceTitle) || original,
    year: video ? guess.year : undefined,
    season: kind === "series" ? guess.season : undefined,
    kind,
    ...(custom && { save_title: save.title, save_year: save.year, folder_style: save.folder_style }),
  };
}

// 审批卡片只沿用实际授权的根目录，子目录是这次下载的专用设置。
export function reviewFollowSeed(item: ResourceRequest): FollowSeed | null {
  const { naming, dst, dirs } = item;
  const search = naming?.search;
  if (item.state !== "pending" || !naming || naming.taken || !search?.title.trim() || !dst || dst === "/" || !dirs?.includes(dst)) return null;
  const { kind, title, year, folder_style } = naming.save;
  if (kind !== "series" && kind !== "movie") return null;
  return {
    title: search.title, year: search.year, season: kind === "series" ? search.season : undefined, kind, dst,
    save_title: title, save_year: year, folder_style,
    review: { grant: item.grant_id, scope: search.scope, dirs },
  };
}

// 助手名称和编号都可能复用。按卡片生成时的授权和目录快照核对，失效时等用户重选。
export function reviewGrantMatches(review: NonNullable<FollowSeed["review"]>, grants: FollowGrant[]) {
  return !!review.scope && grants.some((g) => g.id === review.grant && g.scope === review.scope &&
    g.dirs.length === review.dirs.length && review.dirs.every((dir) => g.dirs.includes(dir)));
}
