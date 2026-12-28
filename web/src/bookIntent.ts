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

// 范围由这次的用户原话决定，重开历史卡片也不能把书架查询扩大到外部来源。
export function shelfOnly(text: string) {
  const compact = text.replace(/\s+/gu, "").replace(/(?:下载|下載|保存|存|放|导入|導入)(?:至|到)(?:我的)?(?:本地)?(?:本地|本機|本机|书架|書架)/gu, "");
  return /书架|書架|本地|本機|本机|离线|離線|不联[网網]|不聯網|不外传|不外傳|(?:不要|不用|别|別|禁止|无需|無需).{0,10}(?:外部|外网|外網|上网|上網|网上|網上|在线|在線|联网|聯網)/u.test(compact)
    || /\b(?:offline|local(?:ly)?|my (?:bookshelf|shelf|library)|(?:no|without) (?:online|external|web|internet))\b/iu.test(text);
}

// 手动选了「搜索图书」可以只填书名，但仍要检查否定指令和敏感内容。
export function searchRequest(text: string, template = false) {
  if (!text || text.length > 500 || /[\r\n`]|:\/\/|(?:不要|不用|无需|不必|别|別|禁止)\s*(?:联网|聯網|查|搜|找)|怎么|如何|为什么|为啥|怎样|教我|示例|模板|密码|cookie|不要访问|不要发给|别外传|\b(?:do not|don't|never)\s+(?:search|find|look up)\b/iu.test(text)) return false;
  if (template) return true;
  const start = text.replace(/^(?:请|請|麻烦|麻煩|帮我|幫我|给我|給我|你|再|先|直接|帮忙|幫忙|仅|僅|只|[，,\s])+/u, "");
  return /^(?:(?:在|去|从|從|用|通过|透過)?\s*(?:我的)?(?:z[- ]?lib(?:rary)?|图书馆|圖書館|书库|書庫|书架|書架|本地)\s*(?:上|里|裡)?)?\s*(?:查找|搜索|检索|搜尋|檢索|找|搜|查(?!看|阅|閱|证|證|核|改|删)|下载|下載)/iu.test(start)
    || /^(?:please\s+)?(?:find|search|look up|download)\b/i.test(start);
}

export function bookCommand(text: string, name?: string) {
  // 只认正在对话的助手称呼，不能把任意前半句（包括否定语）抹掉。
  if (name && text.startsWith(name) && /^[，,：:\s]/u.test(text.slice(name.length))) {
    text = text.slice(name.length).replace(/^[，,：:\s]+/u, "");
  }
  if (!searchRequest(text) || /电影|電影|影视|影視|动画|動畫|电视剧|電視劇|动漫|動漫|预告|影评|改编|读后感|写一|书评|权限|教程|接口|配置|设置|剧情|简介|作者是谁|[收目]录/u.test(text)) return false;
  return /漫画|漫畫|图书|圖書|电子书|電子書|小说|小說|绘本|繪本|书籍|書籍|本[书書]|\d+\s*[卷冊册]|z[- ]?lib(?:rary)?|\b(?:books?|comics?|manga|novel|isbn|azw3|epub|cbz|mobi)\b/iu.test(text);
}

// 自动发送给来源的内容必须来自用户这次输入。模型推断的作者、译名、ISBN 不随检索外发。
export function requestedTerms(request: string, book: BookIntent) {
  const fold = (s: string) => s.normalize("NFKC").toLowerCase().replace(/\s+/gu, "");
  const asked = fold(request);
  if (book.isbn && asked.replaceAll("-", "").includes(fold(book.isbn).replaceAll("-", ""))) return searchTerms(book);
  if (!asked.includes(fold(book.title))) return;
  const author = book.author && asked.includes(fold(book.author)) ? book.author : undefined;
  return searchTerms({ title: book.title, author });
}
