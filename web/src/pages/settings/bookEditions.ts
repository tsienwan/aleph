import type { Item } from "../../api";
import type { BookSource } from "./BookAccountSheet";

export interface Edition {
  id: string; title: string; author: string; year: string; format: string; language: string; size: string; name: string;
  identifier?: string; translator?: string; info_url?: string; preview_url?: string;
  access?: "download" | "catalog" | "preview" | "read" | "borrow" | "buy";
  shelf?: Item;
}
export interface Results {
  folders: { id: string; title: string }[] | null; next: string; items: Edition[] | null;
  root: string; comic: string[] | null; novel: string[] | null;
}
export interface Found { book: Edition; source: BookSource; results: Results }
export interface Volumes { start: number; end: number }
export interface Work { title: string; author: string; rows: Found[]; owned: Volumes[]; key: string }

export const normalized = (s: string) => s.normalize("NFKC").toLowerCase().replace(/\s+/g, "");
const volume = /(?:卷|\bvol(?:ume)?\.?)\s*(\d{1,5})(?:\s*[-–—~至]\s*(?:卷|vol(?:ume)?\.?)?\s*(\d{1,5}))?(?!\d)|第?\s*(\d{1,5})(?:\s*卷?\s*[-–—~至]\s*第?\s*(\d{1,5}))?\s*卷(?!\s*\d)/i;

export function volumes(value: string, title = false): Volumes | null {
  const text = value.normalize("NFKC").trim();
  const m = volume.exec(text) ?? (!title && /^(\d{1,5})(?:\s*[-–—~至]\s*(\d{1,5}))?$/.exec(text));
  if (!m) return null;
  const start = Number(m[1] ?? m[3]);
  const end = Number(m[2] ?? m[4] ?? start);
  return start > 0 && start <= end ? { start, end } : null;
}

// 卷号相同时沿用文件名的写法。正文目录校正了卷号时，仍保留独立的部号。
export function importComicVolume(file: string, detected: string): string {
  if (!file || !detected) return detected || file;
  const named = volumes(file, true);
  const actual = volumes(detected, true);
  if (named && actual && named.start === actual.start && named.end === actual.end) return file;
  const part = file.match(/^第\S+部(?=\s|$)/u)?.[0];
  return part ? part + " " + detected : detected;
}

// 与后端 bookFileName 的字节上限一致，扩展名另算。
export function validBookBase(base: string) {
  return !!base && !/^\.|\.$/.test(base) && !/[\/\\:*?"<>|\p{C}]/u.test(base) &&
    new TextEncoder().encode(base).length <= 220;
}

// “书名 (作者)”会由网盘改名预览拼回去，书名和作者不能重复带上同一个尾注。
export function comicRenameFields(title: string, tail: string, saved: string) {
  const author = tail && !/\.[a-z]{2,}\b|[卷巻册冊話话，,]|版$|^\d+$|^(?:vol(?:ume)?|ch(?:apter)?)\.?\s*\d/i.test(tail) ? tail : saved;
  const end = " (" + author + ")";
  if (author && title.endsWith(end)) title = title.slice(0, -end.length);
  return { title, author };
}

function series(title: string) {
  const normalizedTitle = title.normalize("NFKC");
  const match = volume.exec(normalizedTitle);
  if (!match) return title;
  // 只摘取末尾明确的卷次。标题中的年份和“珍藏版”“再版”等版本标记保留。
  if (!/^[\s)\]】]*$/.test(normalizedTitle.slice(match.index + match[0].length))) return title;
  return normalizedTitle.slice(0, match.index).replace(/(?:第\s*\d+\s*部)?[\s(·:【\[-]*$/u, "")
    .replace(/[\s(·:【\[-]+$/u, "") || title;
}

function merge(ranges: Volumes[]) {
  const result: Volumes[] = [];
  for (const range of ranges.sort((a, b) => a.start - b.start)) {
    const prev = result.at(-1);
    if (prev && prev.end + 1 >= range.start) prev.end = Math.max(prev.end, range.end);
    else result.push({ ...range });
  }
  return result;
}

// 只提示可能缺少的卷，不据此拒绝下载。文件相同与否由后端校验。
export function missing(wanted: Volumes, owned: Volumes[]) {
  let from = wanted.start;
  const gaps: Volumes[] = [];
  for (const range of owned) {
    if (range.start > wanted.end) break;
    if (range.start > from) gaps.push({ start: from, end: range.start - 1 });
    from = Math.max(from, range.end + 1);
  }
  if (from <= wanted.end) gaps.push({ start: from, end: wanted.end });
  return gaps;
}

export const volumeText = (ranges: Volumes[]) => ranges.map(({ start, end }) => start === end ? start : start + "–" + end).join(", ");

// 目录里常见 ISO 639-1、639-2 两种语言代码。统一比较后也能匹配用户输入的本地语言名称。
function languageMatches(raw: string, wanted: string, names?: Intl.DisplayNames) {
  if (!raw || !wanted || normalized(raw).includes(wanted)) return true;
  const iso = (s: string) => /^[a-z]{2,3}$/.test(s) ? new Intl.Locale(s).language : s;
  for (const token of raw.toLowerCase().split(/[,;/\s]+/)) {
    const code = iso(token.split("-")[0]);
    if (code === iso(wanted.split("-")[0])) return true;
    if (!/^[a-z]{2,3}$/.test(code)) continue;
    if (normalized(names?.of(code) || "") === wanted) return true;
  }
  return false;
}

export function groupEditions(rows: Found[], language: string, requested: Volumes | null, preferred = "") {
  const works = new Map<string, Work>();
  const authors = new Map<string, Set<string>>();
  const indexed = rows.map(row => {
    const title = series(row.book.title);
    const name = normalized(title);
    const author = normalized(row.book.author || "");
    if (author) {
      if (!authors.has(name)) authors.set(name, new Set());
      authors.get(name)!.add(author);
    }
    return { row, title, name, author };
  });
  const wantLang = normalized(language);
  const names = wantLang && Intl.DisplayNames ? new Intl.DisplayNames(undefined, { type: "language" }) : undefined;
  const seen = new Set<string>();
  for (const { row, title, name, author } of indexed) {
    const { book: b, source } = row;
    const range = volumes(b.title, true);
    if (!b.shelf && range && requested && (range.start > requested.end || range.end < requested.start)) continue;
    if (!b.shelf && !languageMatches(b.language, wantLang, names)) continue;
    // 同名不同作者不合并，书架缺作者且有重名时也不推定是其中某一版。
    const candidates = authors.get(name);
    const owner = author || (candidates?.size === 1 ? [...candidates][0] : "");
    const key = JSON.stringify([name, owner]);
    const uniq = JSON.stringify([source.id, b.shelf?.dir, b.shelf?.id, b.id, b.title, b.author, b.translator,
      b.year, b.language, b.identifier, b.name, b.format, b.size, b.access, b.info_url, b.preview_url]);
    if (seen.has(uniq)) continue;
    seen.add(uniq);
    if (!works.has(key)) works.set(key, { title, author: "", key, rows: [], owned: [] });
    const work = works.get(key)!;
    if (b.shelf) {
      const explicit = (b.shelf.book_volumes ?? []).map(v => volumes(v)).filter(v => v !== null);
      const fallback = range ?? volumes(b.shelf.title, true) ?? (b.shelf.custom_title ? volumes(b.shelf.id, true) : null);
      if (explicit.length) work.owned.push(...explicit);
      else if (fallback) work.owned.push(fallback);
    }
    if (b.author) work.author = b.author;
    work.rows.push(row);
  }
  // 偏好只影响同一作品的展示顺序，保留备选版本，不会替用户确认下载。
  function rank({ book }: Found) {
    if (book.shelf) return 0;
    const range = requested && volumes(book.title, true);
    const exact = range && range.start === requested?.start && range.end === requested.end;
    const match = preferred && book.format?.toUpperCase() === preferred.toUpperCase();
    return (exact ? 1 : 3) + (match ? 0 : 1);
  }
  for (const work of works.values()) {
    work.owned = merge(work.owned);
    if (preferred || requested) work.rows.sort((a, b) => rank(a) - rank(b));
  }
  return [...works.values()];
}

// 只渲染用户主动点击的 HTTPS 入口，不预取站外内容。
export function externalPage(value?: string) {
  if (!value) return "";
  try {
    const url = new URL(value);
    return url.protocol === "https:" && !url.username && !url.password ? url.href : "";
  } catch {
    return "";
  }
}
