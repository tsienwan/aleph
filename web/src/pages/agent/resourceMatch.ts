import type { ResourceRow } from "../../resourceRows";

// 助手回复是外部文本。只查询资源名，不拼接编号、备注、整行或会话上下文。
// 不擅自删改或截断疑似私密内容，交给用户重填。手工改词同样检查。
export function resourceQuery(name: string): string {
  const q = name.trim();
  if (!q || q.length > 200 || [...q].length > 100 || /[\p{C}\p{Zl}\p{Zp}]/u.test(name)) return "";
  const check = q.normalize("NFKC").replace(/[。｡]/g, ".");
  if (!/[\p{L}\p{N}]/u.test(check) || /[:/\\@?&=#%|<>{}]/.test(check)) return "";
  if (/(?:https?|ftp|magnet|www)\s*\.|(?:^|[^\d])\d{1,3}(?:\.\d{1,3}){3}(?!\d)/i.test(check)) return "";
  if (/\.(?:[a-z]{2}|com|org|net|dev|app|xyz|info|top|onion|local|example|online|site|test|cloud|link|vip|icu|club|edu|gov|lan|internal|下载|中国)(?![\p{L}\d])/iu.test(check)) return "";
  if (/(?:api[ _-]?key|pass(?:word|key)|bearer|cookie|token|secret|authorization|aleph_res_|ghp_|github_pat_|xox[baprs]-|sk_(?:live|test)_|sk-[\w-]{8}|密码|密钥|令牌|验证码|身份证|银行卡号)/i.test(check)) return "";
  if (/[a-f\d]{16}|[a-f\d]{8}(?:-[a-f\d]{4}){3}-[a-f\d]{12}|[a-z\d]{28}|\d{10}|(?:\d[ ._-]?){11}/i.test(check)) return "";
  return q;
}

// 只拦整行都是季集信息的摘要，允许分隔符后附单个发布组和清晰度。
// 完整标题照原样查。用户主动按搜索时仍由 resourceQuery 单独校验。
export function initialResourceQuery(name: string) {
  const q = resourceQuery(name);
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

// 名称、来源和大小都能核对且只对应一条时，才直接进确认页。做种数随时间变化，不能用来排除歧义。
export function matchResource<T extends Facts>(row: ResourceRow, items: T[]): T | null {
  const name = resourceQuery(row.name).normalize("NFC");
  const source = row.source.trim().normalize("NFC");
  if (!name || !source || /^(?:[-—?]+|来源不明|未知|unknown|n\/a)$/i.test(source) || /…|\.\.\./.test(name + source)) return null;
  const found = items.filter((it) =>
    it.title.trim().normalize("NFC") === name && it.source?.trim().normalize("NFC") === source && matchesSize(row.size, it.size));
  return found.length === 1 ? found[0] : null;
}
