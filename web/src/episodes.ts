import type { ItemData, Part } from "./api";
import { langName } from "./subs";
import { t } from "./i18n";

// 一部作品的各集（各话）怎么数、怎么往前往后换。同一集的另一个版本（2160p、别的格式）在列表里挨着，
// 自己能点开，但不算一集：不进“共几集”，自动接着放、上一集下一集都跳过它。

export type Episode = NonNullable<ItemData["info"]>["episodes"][string];

// mains 是去掉另一个版本以后的各集。
export const mains = (parts: Part[]) => parts.filter((p) => !p.same);

// numberOf 是 id 在各集里排第几（从 0 数）；另一个版本和它的那一集同一个数。找不到时是 -1。
export function numberOf(parts: Part[], id: string): number {
  const i = parts.findIndex((p) => p.id === id);
  return i < 0 ? -1 : mains(parts.slice(0, i + 1)).length - 1;
}

// beside 是 id 前面或后面的那一集，没有时是 null。
export function beside(parts: Part[], id: string, d: 1 | -1): Part | null {
  const n = numberOf(parts, id);
  return n < 0 ? null : (mains(parts)[n + d] ?? null);
}

// fullTitle 在“S01E07”后面接上这一集的标题；文件名里本来就写着的不重复加。
export function fullTitle(title: string, ep: Episode | undefined): string {
  const plain = (s: string) => s.toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, "");
  return ep?.title && !plain(title).includes(plain(ep.title)) ? `${title} · ${ep.title}` : title;
}

// lasts 把片长写成“1 小时 52 分”。
export function lasts(minutes: number): string {
  if (!(minutes > 0)) return "";
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return !h ? t("{n} 分钟", { n: m }) : m ? t("{h} 小时 {m} 分", { h, m }) : t("{n} 小时", { n: h });
}

// onlyIn 是没有界面语言的介绍、用了别的语言时说的那一句；是同一种语言（简体、繁体也算）或者不知道时是空的。
export function onlyIn(lang: string): string {
  const mine = document.documentElement.lang;
  return !lang || lang.split("-")[0] === mine.split("-")[0] ? "" : t("只有{lang}的", { lang: langName(lang.split("-")[0], mine) });
}

// countryName 把国家代码说成界面语言里的名字，认不出时原样写。
export function countryName(code: string): string {
  try {
    return new Intl.DisplayNames([document.documentElement.lang], { type: "region" }).of(code) ?? code;
  } catch {
    return code;
  }
}
