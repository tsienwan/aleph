// 不让来自网页或对话的数据指定连接、请求、保存路径或执行动作。
export interface BookIntent {
  title: string;
  author?: string;
  isbn?: string;
  language?: string;
  volume?: string;
  kind?: "comic" | "novel";
}

export function parseBookIntent(json: string): BookIntent | undefined {
  if (json.length > 2048) return;
  let item: BookIntent;
  try { item = JSON.parse(json); } catch { return; }
  if (!item || typeof item !== "object" || Array.isArray(item)) return;
  const fields = new Map([["title", 160], ["author", 80], ["isbn", 24], ["language", 32], ["volume", 32], ["kind", 5]]);
  for (const [key, value] of Object.entries(item)) {
    const max = fields.get(key);
    if (!max || typeof value !== "string" || [...value].length > max ||
      /[\p{C}\u2028\u2029<>\\@=]|:\/\/|(?:data|javascript|magnet|cookie|authorization)\s*:|www\./iu.test(value)) return;
  }
  if (!item.title?.trim() || (item.kind !== undefined && item.kind !== "novel" && item.kind !== "comic")) return;
  if (item.isbn && !/^(?:\d{9}[\dXx]|\d{13})$/.test(item.isbn.replace(/[ -]/g, ""))) return;
  if (item.volume && !/^[\d０-９第卷部巻至册冊话話~～\s–—.-]+$/u.test(item.volume)) return;
  return item;
}

export function parseBookReply(text: string) {
  if (text.length > 2100) return;
  const block = /^`{3}aleph-book[ \t]*\r?\n([\s\S]+)\r?\n`{3}$/.exec(text.trim());
  return block ? parseBookIntent(block[1]) : undefined;
}

export function takeBookIntent(hash: string) {
  if (!hash.startsWith("#aleph-book=") || hash.length > 8192) return;
  try { return parseBookIntent(decodeURIComponent(hash.slice(12))); } catch { return; }
}

export function searchTerms(item: BookIntent) {
  if (item.isbn) return item.isbn.replace(/[ -]/g, "");
  const terms = [item.title.trim(), item.author?.trim()].filter(Boolean).join(" ");
  return [...terms].length <= 160 ? terms : item.title.trim();
}
