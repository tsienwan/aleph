import type { MediaKind, MetaSource } from "./api";
import { k, t } from "./i18n";
import { videoTitle } from "./videoTitle";

// 下载之前定名字用到的样子和说法。名字、文件夹、“会存成”的那几行都由后端算（internal/server/naming.go），这里只管显示。

export type WorkKind = "movie" | "series" | "comic" | "novel" | "other";

export const kindLabel: Record<WorkKind, string> = { movie: k("电影"), series: k("剧集"), comic: k("漫画"), novel: k("小说"), other: k("其他") };

// Guess 是从资源名里拆出来的，没认出来的几项不带。
export interface Guess {
  kind: WorkKind;
  titles?: string[];
  year?: number;
  author?: string;
  season?: number;
  episode?: number;
  pack?: boolean; // 整季、整套
  loose?: boolean; // 只归到一个文件夹，里面的名字都不动
}

// SaveAs 是定好的一种存法，按“下载”时原样交回去。漫画、小说的 season 是第几卷，episode 是第几话。
export interface SaveAs {
  kind: WorkKind;
  title: string;
  author: string;
  year: number; // 0 是不知道
  season: number | null;
  season_to: number | null;
  episode: number | null;
  episode_to: number | null;
  point: number; // 第 7.5 话是 episode 7、point 5
  loose: boolean;
  unsure: boolean;
  source: MetaSource | "";
  id: string;
  folder: string;
  folder_style?: "" | "title" | "year"; // 仅影视的最外层作品目录，省略时自动匹配
  lang: string;
  scope?: string;
}

export interface MatchWork {
  source: MetaSource;
  id: string;
  kind: WorkKind;
  title: string;
  original: string;
  author: string;
  year: number;
  poster: string;
}

// Match 是一条资源会存成什么。state：认准了、有一个候选、有几部同名的、没对上、资料库连不上、名字被另一部占着、自己写的、只按资源名拆的、其他。
export interface Match {
  overview?: string;
  existing?: boolean;
  state: "ok" | "maybe" | "pick" | "none" | "down" | "taken" | "own" | "rules" | "other" | "remembered";
  correction?: string;
  remembered?: boolean;
  save: SaveAs;
  poster: string;
  joined: boolean; // 放进已经有的文件夹
  lines: { depth: number; text: string; dir?: boolean }[];
  rest: "" | "raw" | "keep" | "unread";
  results: MatchWork[];
}

// mediaOf 是一种资源放在哪一类媒体库里；“其他”和影视用同一个默认目录。
export const mediaOf = (kind: WorkKind): MediaKind => (kind === "comic" || kind === "novel" ? kind : "video");

export const isBook = (kind: WorkKind) => kind === "comic" || kind === "novel";

// nameOf 是大字写的那个名字：影视带年份。
export const nameOf = (s: Pick<SaveAs, "title" | "year">) => (s.year ? `${videoTitle(s.title, s.year).title} (${s.year})` : s.title);

// draft 按资源名里拆出来的估一估“会存成”有几行、各有多长，核对时照它画骨架，结果出来下面的不跳。
export function draft(g: Guess): string[] {
  const title = g.titles?.[0] ?? "";
  if (g.kind === "other" || !title) return [t("原样存进去，不另建文件夹。")];
  const folder = isBook(g.kind) ? (g.author ? `${title} (${g.author})` : title) : nameOf({ title, year: g.year ?? 0 });
  if (g.kind === "movie") return [folder, folder];
  const inner = g.loose || (g.season === undefined && g.episode === undefined) ? [] : isBook(g.kind) ? [`${title} Vol.01`] : ["Season 01", `${title} S01E01`];
  return [folder, ...inner, ...(g.pack || inner.length === 0 ? [t("里面的文件保持原来的名字。")] : [])];
}

// span 把“从几到几”写成 3 或 1–12；point 是小数后面那一位。
export function span(from: number, to: number | null, point = 0): string {
  return to !== null && to > from ? `${from}–${to}` : point ? `${from}.${point}` : String(from);
}

// partsOf 是大字下面那一行：什么类型、谁写的、第几季第几集（第几卷第几话）。
export function partsOf(s: SaveAs): string {
  const out = [t(kindLabel[s.kind])];
  if (isBook(s.kind)) {
    if (s.author) out.push(s.author);
    if (s.season !== null) out.push(t("第 {n} 卷", { n: span(s.season, s.season_to) }));
    if (s.episode !== null) out.push(t("第 {n} 话", { n: span(s.episode, s.episode_to, s.point) }));
  } else if (s.kind === "series" && s.season !== null) {
    out.push(t("第 {n} 季", { n: span(s.season, s.season_to) }));
    if (s.episode !== null) out.push(t("第 {n} 集", { n: span(s.episode, s.episode_to) }));
    else if (s.season_to === null) out.push(t("整季"));
  }
  return out.join(" · ");
}
