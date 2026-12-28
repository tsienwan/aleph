import type { ResourceRow } from "../../resourceRows";

// [发布组][作品名/译名][规格] 中第二个方括号才是片名。没有后续规格时不猜测。
const wrappedTitle = /^(\[[^\[\]]{1,40}\]\s*\[)([^\[\]]+)\](?=\s*\[(?:\d{3,4}[pi]|[48]k|BDRip|BluRay|WEB[- .]?DL|HEVC|AV1|MKV|MP4)\b)/iu;

function checkAliases(text: string): string {
  const title = wrappedTitle.exec(text)?.[2];
  if (!title) return text;
  // 只有多词外文名与东亚文字译名之间的单个斜杠可紧贴。保留两个名称和整行后缀供隐私检查。
  const names = title.split("/");
  const latin = /^(?=.* [a-z])[a-z][a-z\d .,'’!()-]*$/i;
  const eastAsian = /^[\p{sc=Han}\p{sc=Hiragana}\p{sc=Katakana}]/u;
  const bilingual = names.length === 2 && names.some(s => latin.test(s.trim())) && names.some(s => eastAsian.test(s.trim()));
  const checked = (bilingual ? names.join("·") : title).replace(/(\p{sc=Han}):(?=\p{sc=Han})/gu, "$1·");
  return text.replace(wrappedTitle, (_, prefix) => prefix + checked + "]");
}

// 助手回复是外部文本。只查询资源名，不拼接编号、备注、整行或会话上下文。
// 先检查整段，不能因为截掉了不安全的后缀，就把前面的文字当成搜索词。
function checkedName(name: string, kind: "query" | "title"): string {
  const limit = kind === "query" ? 100 : 300;
  const q = name.trim();
  if (!q || q.length > limit * 2 || [...q].length > limit || /[\p{C}\p{Zl}\p{Zp}]/u.test(name)) return "";
  let check = q.normalize("NFKC").replace(/[。｡]/g, ".");
  if (kind === "title") {
    // 标题可用 “ / ” 分隔译名、“ & ” 并列画质、“: ” 引出副标题。路径、协议和查询参数仍整行拒绝。
    if (/\b(?:https?|ftps?|magnet|file|data|mailto|smb|ssh|javascript|[a-z])\s*:|:\s*[/\\]/i.test(check)) return "";
    check = checkAliases(check).replace(/\|/g, "·").replace(/(\s)[/&](?=\s)/gu, "$1·").replace(/([\p{L}\p{N}]):(?=\s)/gu, "$1·");
  }
  if (!/[\p{L}\p{N}]/u.test(check) || /[:/\\@?&=#%|<>{}]/.test(check)) return "";
  if (/(?:https?|ftp|magnet|www)\s*\.|(?:^|[^\d])\d{1,3}(?:\.\d{1,3}){3}(?!\d)/i.test(check)) return "";
  if (/\.(?:[a-z]{2}|com|org|net|dev|app|xyz|info|top|onion|local|example|online|site|test|cloud|link|vip|icu|club|edu|gov|lan|internal|下载|中国)(?![\p{L}\d])/iu.test(check)) return "";
  if (/(?:api[ _-]?key|pass(?:word|key)|bearer|cookie|token|secret|authorization|aleph_res_|ghp_|github_pat_|xox[baprs]-|sk_(?:live|test)_|sk-[\w-]{8}|密码|密钥|令牌|验证码|身份证|银行卡号)/i.test(check)) return "";
  if (/[a-f\d]{16}|[a-f\d]{8}(?:-[a-f\d]{4}){3}-[a-f\d]{12}|[a-z\d]{28}|\d{10}|(?:\d[ ._-]?){11}/i.test(check)) return "";
  return q;
}

export function resourceQuery(name: string): string {
  return checkedName(name, "query");
}

// 网页结果的标题最长 300 字。助手按约定把表格内的竖线写成全角，核对时只还原这一处。
function resourceTitle(name: string): string {
  if (!checkedName(name, "title")) return "";
  return name.trim().normalize("NFC").replace(/｜/g, "|");
}

function titleQuery(name: string): string {
  const direct = resourceQuery(name);
  if (name.trim().length > 600) return "";
  const label = wrappedTitle.exec(name.trim().normalize("NFKC"))?.[2];
  const wrapped = label && !/^(?:\d{3,4}[pi]|[48]k|BDRip|BluRay|WEB[- .]?DL|HEVC|AV1|MKV|MP4)$/i.test(label) ? label : "";
  if (direct && !wrapped) return direct;
  const title = resourceTitle(name);
  if (!title) return "";
  if (wrapped) {
    for (const alias of wrapped.split(/[|/]/u)) {
      const q = resourceQuery(alias.split(":", 1)[0]);
      if (q) return q;
    }
    return "";
  }
  // 只取首个标题中的作品名，去掉前置发布组及后面的年份、规格。保留作品名中的季号。
  const group = /^(?:(?:\[[^\]]{1,40}\]|【[^】]{1,40}】|［[^］]{1,40}］)\s*)+/u;
  const main = title.trim().replace(group, "");
  const words = main.split(/[|［\[（(【]|\s+[/／]\s+|[:：]\s+|\s+(?:\d{3,4}[pi]|[48]k)\b/iu, 1)[0];
  return resourceQuery(words.replace(/\s+[&＆]\s+/gu, " "));
}

// 只拦整行都是季集信息的摘要，允许分隔符后附单个发布组和清晰度。
// 手动改词时仍由 resourceQuery 单独校验。
export function initialResourceQuery(name: string) {
  const q = titleQuery(name);
  const [season, ...suffix] = q.normalize("NFKC").split(/\s*[·•・]\s*/u);
  const seasonPrefix = /^(?:第\s*[0-9零〇一二三四五六七八九十百两兩]{1,4}\s*季|(?:season\s+|s)\d{1,3})\s*/iu;
  const rest = season.replace(seasonPrefix, "");
  const cnEpisodes = /^(?:第\s*)?\d{1,4}(?:\s*[-‐‑‒–—~至]\s*\d{1,4})?\s*[集话話]$/u;
  const enEpisodes = /^(?:episodes?\s+|ep?\s*)\d{1,4}(?:\s*[-‐‑‒–—~]\s*e?\d{1,4})?$/i;
  const onlyEpisodes = !!season && (!rest || cnEpisodes.test(rest) || enEpisodes.test(rest));
  const release = /^(?:(?:[a-z0-9_-]+|\[[a-z0-9_-]+\])\s+)?(?:\d{3,4}p|[48]k|\((?:\d{3,4}p|[48]k)\))$/i;
  const needsTitle = onlyEpisodes && (!suffix.length || (suffix.length <= 2 && release.test(suffix.join(" "))));
  return { q: needsTitle ? "" : q, needsTitle };
}

interface Facts {
  title: string;
  source: string;
  size: number;
}

// 行标仅指向当前轮的服务端记录。工具可能多次搜到同一链接，合并后的别名仍指向同一张卡。
export function linkedResource<T extends { ref?: string; aliases?: string[] }>(ref: string, items: T[]): T | null {
  if (!ref) return null;
  const hits = items.filter(it => it.ref === ref || it.aliases?.includes(ref));
  return hits.length === 1 ? hits[0] : null;
}

// 和 humanSize 一样，以 1024 换算。只接受写出的精度，不用百分比容差或猜测单位。
function matchesSize(label: string, bytes: number): boolean {
  if (!Number.isSafeInteger(bytes) || bytes <= 0) return false;
  // 单个分隔符后有三位时可能是千位分组，例如 1,500 MB。交给用户选择。
  const parts = /^(\d+)(?:[.,](\d{1,2}))?\s*([KMGT]i?)?B$/i.exec(label.trim());
  if (!parts) return false;
  const unit = parts[3]?.[0].toUpperCase();
  const scale = unit ? 1024 ** ("KMGT".indexOf(unit) + 1) : 1;
  const size = bytes / scale;
  if (!parts[2]) return size === Number(parts[1]);
  return scale > 1 && size >= 1 && size.toFixed(parts[2].length) === parts[1] + "." + parts[2];
}

// HTML 会把连续空格显示成一个。只归一化显示差异，不删标点、分辨率或发布组。
const visible = (s: string) => s.trim().normalize("NFC").replace(/[ \u00a0]+/gu, " ");

function matching<T extends Facts>(row: ResourceRow, items: T[]): T[] {
  const name = resourceTitle(row.name);
  const source = visible(row.source);
  if (!name || !source || /^(?:[-—?]+|来源不明|未知|unknown|n\/a)$/i.test(source) || /…|\.\.\./.test(name + source)) return [];
  const title = visible(name);
  return items.filter((it) =>
    visible(it.title).replace(/｜/g, "|") === title && visible(it.source ?? "") === source && matchesSize(row.size, it.size));
}

// 名称、来源和大小都能核对且只对应一条时，才直接进确认页。做种数随时间变化，不能用来排除歧义。
export function matchResource<T extends Facts>(row: ResourceRow, items: T[]): T | null {
  const found = matching(row, items);
  return found.length === 1 ? found[0] : null;
}

// 只在同轮回执中供用户手选。推荐顺序不同于检索顺序，不能拿行号代替候选编号。
export function resourceChoices<T extends Facts & { ref?: string; aliases?: string[] }>(row: ResourceRow, items: T[]): T[] {
  // 显式关联只允许核对这一条，不能拿同名的其他助手或其他版本替代失效的回执。
  if (row.ref !== undefined) {
    const linked = linkedResource(row.ref, items);
    return linked ? [linked] : [];
  }
  const exact = matching(row, items);
  if (exact.length) return exact;
  const score = (it: T) => Number(visible(it.title) === visible(row.name)) * 4
    + Number(visible(it.source ?? "") === visible(row.source)) * 2 + Number(matchesSize(row.size, it.size));
  return [...items].sort((a, b) => score(b) - score(a));
}
