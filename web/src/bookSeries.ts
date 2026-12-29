import type { Item } from "./api";
import { bookUnit, comicNameParts } from "./comicTitle.ts";

type Unit = "volume" | "chapter" | "part" | "section";
type Range = { from: number; to: number };
export type BookFile = Range & { item: Item; title: string; unit: Unit; key: string; author: string };
export type BookGroup = { current: BookFile; files: BookFile[]; gaps: Range[]; overlap: boolean; next?: BookFile };

// 不把年份、孤立的数字或宣传语当作卷号。中文数字只在明确的单位旁解析。
function ordinal(raw: string) {
  if (/^\d+(?:\.\d+)?$/.test(raw)) return Number(raw);
  const digits = raw.replaceAll("〇", "零").replaceAll("两", "二");
  const numbers = "零一二三四五六七八九";
  if (!/[十百千]/u.test(digits)) return Number([...digits].map(c => numbers.indexOf(c)).join(""));
  if (!/^(?:[一二三四五六七八九]千)?(?:零?[一二三四五六七八九]百)?(?:零?[一二三四五六七八九]?十)?(?:零?[一二三四五六七八九])?$/u.test(digits)) return NaN;
  let n = 0, digit = 0;
  for (const char of digits) {
    const scale = char === "千" ? 1000 : char === "百" ? 100 : char === "十" ? 10 : 0;
    if (scale) {
      n += (digit || 1) * scale;
      digit = 0;
    } else digit = numbers.indexOf(char);
  }
  return n + digit;
}

const normalize = (s: string) => s.normalize("NFKC").trim().replace(/\s+/g, " ").toLowerCase();
const format = /\.(?:azw3?|mobi|epub|pdf|cb[zr7]|zip|rar|7z|fb2|djvu|txt|md)$/i;

export function bookFile(item: Item): BookFile | null {
  if (item.folder || (item.kind !== "comic" && item.kind !== "novel") || !item.dir || !format.test(item.id)) return null;
  const raw = item.id.replace(format, "");
  const name = comicNameParts(raw);
  const shown = comicNameParts(item.title);
  const imported = item.book_title && comicNameParts(item.book_title);
  // 手工写明的卷次优先，其次是导入时确认的卷次。刮削的作品名常常没有卷次。
  const confirmed = item.book_volumes?.length === 1 ? item.book_volumes[0].normalize("NFKC").trim() : "";
  const volume = (item.custom_title && shown.volume) || confirmed || (imported && imported.volume) || name.volume || shown.volume;
  if (!volume) return null;
  const mark = bookUnit(/^\d{1,5}(?:\s*[-~至–—]\s*\d{1,5})?$/u.test(volume) ? "卷" + volume : volume);
  if (!mark) return null;
  const from = ordinal(mark.from), to = mark.to ? ordinal(mark.to) : from;
  if (!(from > 0 && to >= from && to <= 99999)) return null;
  const unit = /^(?:[卷巻册冊]|vol)/i.test(mark.unit) ? "volume" : /^(?:部|part)/i.test(mark.unit) ? "part" :
    mark.unit === "章" || (/^ch/i.test(mark.unit) && item.kind === "novel") ? "section" : "chapter";
  // 合集的“第6部 卷41–48”按绝对卷号列出。卷内从头编号的话、章只在同一卷里排列。
  const parent = unit === "volume" && to > from && /^(?:第\S+部|part\.?\s*\d+)$/iu.test(mark.parent) ? "" : mark.parent;
  const base = (item.custom_title && shown.title) || (imported && imported.title) || (name.volume && name.title) || shown.title;
  if (!base) return null;
  const title = parent ? base + " · " + parent : base;
  const key = JSON.stringify([item.kind, item.dir, normalize(title), unit]);
  return { item, title, key, author: normalize(item.book_author ?? ""), unit, from, to };
}

// 若同名书出现不同的作者，没有作者信息的文件也不擅自分配给其中一位。
export function indexBooks(items: Item[]) {
  const byID = new Map<string, BookFile>();
  const authors = new Map<string, Set<string>>();
  for (const item of items) {
    const f = bookFile(item);
    if (!f) continue;
    byID.set(idOf(item), f);
    if (!f.author) continue;
    const known = authors.get(f.key) ?? new Set<string>();
    authors.set(f.key, known.add(f.author));
  }
  const groups = new Map<string, BookFile[]>();
  for (const f of byID.values()) {
    if ((authors.get(f.key)?.size ?? 0) > 1) f.key += JSON.stringify(f.author || [f.item.id]);
    const list = groups.get(f.key);
    if (list) list.push(f);
    else groups.set(f.key, [f]);
  }
  for (const files of groups.values()) files.sort((a, b) => a.from - b.from || a.to - b.to || a.item.id.localeCompare(b.item.id));
  return { byID, groups };
}

export type BookIndex = ReturnType<typeof indexBooks>;

export function bookGroup(selected: BookFile, items: Item[]): BookGroup {
  const single = { files: [selected], current: selected, gaps: [], overlap: false };
  const { item } = selected;
  const { byID, groups } = indexBooks(items.filter(it => it.dir === item.dir && it.kind === item.kind));
  const current = byID.get(idOf(item));
  // 修改标题后两条请求可能先后返回。不同版本的书不能沿用旧标题的分组。
  if (!current || (item.added && current.item.added && item.added !== current.item.added) ||
    current.unit !== selected.unit || current.from !== selected.from || current.to !== selected.to ||
    current.title !== selected.title || current.author !== selected.author) return single;
  const files = groups.get(current.key)!;
  const gaps: Range[] = [];
  let end = files[0].to, overlap = false;
  const whole = files.every(f => Number.isInteger(f.from) && Number.isInteger(f.to));
  for (let i = 1; i < files.length; i++) {
    const f = files[i];
    if (f.from <= end) overlap = true;
    if (whole && f.from > end + 1) gaps.push({ from: end + 1, to: f.from - 1 });
    end = Math.max(end, f.to);
  }
  // 不跨缺口或替用户选择重叠版本。仅当本卷和下一卷都唯一时提供顺读入口。
  const adjacent = files[files.indexOf(current) + 1];
  const next = whole && adjacent?.from === current.to + 1 &&
    files.every(f => f === current || f === adjacent || f.to < current.from || f.from > adjacent.to) ? adjacent : undefined;
  return { files, current, next, gaps, overlap };
}

const idOf = (it: Item) => JSON.stringify([it.kind, it.dir, it.id]);

// 按完整书架分组，再投影到续读、未读完和收藏。避免筛选后少算文件，或把同名的书合错。
// 首页只拿到最近几条，不能把它当成整部作品的文件数。点击和文件操作始终指向真实文件。
export function bookCards(items: Item[], recent: Item[], subtitle: (file: BookFile) => string, inventory: BookIndex | null = null) {
  if (!items.length) return [];
  const { groups, byID } = inventory ?? indexBooks(items);
  const visible = new Map(items.map(it => [idOf(it), it]));
  const rank = new Map(recent.map((it, i) => [idOf(it), i]));
  const seen = new Set<string>();
  const cards: Item[] = [];
  for (const it of items) {
    const file = byID.get(idOf(it));
    if (!file) { cards.push(it); continue; }
    if (seen.has(file.key)) continue;
    seen.add(file.key);
    const files = groups.get(file.key)!;
    let target = file;
    let best = Infinity, added = 0;
    for (const f of files) {
      const id = idOf(f.item);
      const row = visible.get(id);
      if (!row) continue;
      const order = rank.get(id) ?? (row.finished ? recent.length + 1 : recent.length);
      if (order < best) { best = order; target = f; }
      added = Math.max(added, row.added ?? 0);
    }
    cards.push({ ...visible.get(idOf(target.item))!, title: target.title, subtitle: subtitle(target),
      shelfCount: inventory ? files.length : undefined, added });
  }
  return cards;
}
