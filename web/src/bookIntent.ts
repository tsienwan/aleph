import type { BookSource } from "./pages/settings/BookAccountSheet";

// 不让来自网页或对话的数据指定连接、请求、保存路径或执行动作。
export interface BookIntent {
  title: string;
  author?: string;
  isbn?: string;
  language?: string;
  volume?: string;
  format?: string;
  kind?: "comic" | "novel";
}

export function parseBookIntent(json: string): BookIntent | undefined {
  if (json.length > 2048) return;
  let item: BookIntent;
  try { item = JSON.parse(json); } catch { return; }
  if (!item || typeof item !== "object" || Array.isArray(item)) return;
  const fields = new Map([["title", 160], ["author", 80], ["isbn", 24], ["language", 32], ["volume", 32], ["kind", 5], ["format", 4]]);
  for (const [key, value] of Object.entries(item)) {
    const max = fields.get(key);
    if (!max || typeof value !== "string" || [...value].length > max ||
      /[\p{C}\u2028\u2029<>\\@=]|:\/\/|(?:data|javascript|magnet|cookie|authorization)\s*:|www\./iu.test(value)) return;
  }
  if (!item.title?.trim() || (item.kind !== undefined && item.kind !== "novel" && item.kind !== "comic")) return;
  if (item.isbn && !/^(?:\d{9}[\dXx]|\d{13})$/.test(item.isbn.replace(/[ -]/g, ""))) return;
  if (item.volume && !/^[\d０-９第卷部巻至册冊话話~～\s–—.-]+$/u.test(item.volume)) return;
  if (item.format !== undefined) {
    if (!/^(?:azw3|epub|mobi|cbz|pdf|txt|zip)$/i.test(item.format)) return;
    item.format = item.format.toUpperCase();
  }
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
  return noRemote.test(compact) || /书架|書架|书库|書庫|我的(?:图书馆|圖書館)|本地|本機|本机|离线|離線|(?:不要|不用|别|別|禁止|无需|無需).{0,10}(?:外部|外网|外網|上网|上網|网上|網上|在线|在線|联网|聯網|外发|外傳|外传)/u.test(compact)
    || /\b(?:offline|local(?:ly)?|my (?:bookshelf|shelf|library)|(?:no|without) (?:online|external|web|internet))\b/iu.test(text);
}

// 只有明确的找书命令由当前页直接执行。保留用户点名的来源，不允许模型指定或扩大范围。
export interface BookLookup { book: BookIntent; shelfOnly: boolean; sourceName?: string }

const providers = /z[- ]?lib(?:rary)?|open[ -]?library|google[ -]?books|\bopds\b/iu;
const quotedTitle = /《[^《》]*》|「[^「」]*」|“[^“”]*”/gu;
const noRemote = /(?:不要|不用|无需|無需|不必|不需要|不|别|別|禁止)\s*(?:查找|查|搜(?:索)?|用|访问|訪問)?\s*(?:外部(?:来源|來源)?|外[网網]|[联聯][网網]|上[网網]|外[传傳发發])/u;
const generic = /^(?:aleph|图书馆|圖書館|已选来源|已選來源|图书来源|圖書來源|[网網]上?|在线|在線|互联网|互聯網)$/iu;
const command = /^(?:(?:在|去|从|從|用|通过|透過)\s*([\p{L}\p{N} ._-]{1,60}?)\s*(?:上|里|裡|中)?\s*(?:请|請)?(?:帮我|幫我)?\s*)?(?:查找|搜索|检索|搜尋|檢索|找找|搜搜|查查|找|搜|查(?!看|阅|閱|证|證|核|改|删)|下载|下載|(?:please\s+)?(?:find|search(?: for)?|look up|download)\b)\s*(?:一[下搜找查])?\s*[:：]?\s*/iu;
function heading(text: string) {
  // 只解析包含明确查找动词和书名的请求，保留书名原文，不把完整句子交给来源。
  const example = /^漫画「([^「」\n]+)」第(\d+)巻を検索して[。！]?$/u.exec(text)
    ?? /^만화 《([^《》\n]+)》 (\d+)권을 찾아줘[.!]?$/u.exec(text)
    ?? /^Cherche le manga «\s*([^«»\n]+?)\s*» tome (\d+)[.!]?$/iu.exec(text)
    ?? /^Suche den Manga „([^„“\n]+)“ Band (\d+)[.!]?$/iu.exec(text);
  if (example) return { body: "漫画《" + example[1] + "》第" + example[2] + "卷", source: undefined };
  const start = text.replace(/^(?:请|請|麻烦|麻煩|帮我|幫我|给我|給我|我想|我要|我想要|可以|能不能|能否|你|再|先|直接|帮忙|幫忙|仅|僅|只|[，,\s])+/u, "");
  const short = /^(?:我的\s*)?(?:z[- ]?lib(?:rary)?|图书馆|圖書館|书库|書庫|书架|書架|本地)\s*(?:上|里|裡)?/iu.test(start);
  const line = short ? "在" + start : start;
  const match = command.exec(line);
  if (match) return { source: match[1]?.trim().replace(/^我的\s*(?=z[- ]?lib(?:rary)?$)/iu, ""), body: line.slice(match[0].length).trim() };
}

// 手动选了「搜索图书」可以只填书名，但仍要检查否定指令和敏感内容。
export function searchRequest(text: string, template = false) {
  if (!text || text.length > 500 || /[\r\n`@=\\]|:\/\/|怎么|如何|为什么|为啥|怎样|教我|示例|模板|密码|密钥|凭据|验证码|cookie|token|authorization|\b(?:do not|don't|never)\s+(?:search|find|look up)\b/iu.test(text)) return false;
  // “只搜，不下载”可以执行搜索。“不用某个来源”不能把该来源误当成指定检索站点。
  const rest = text.replace(quotedTitle, " ").replace(new RegExp(noRemote, "gu"), "")
    .replace(/(?:不要|不用|无需|不必|不需要|不|别|別|禁止)\s*(?:下载|下載|保存|入库|入庫)/gu, "");
  if (/(?:不要|不用|无需|不必|不需要|不想|别再|禁止|停止|取消|暂不|先不)|(?:别|別|不)\s*(?:再|查|搜|找|访问|发给|在|用|去)/u.test(rest)) return false;
  return template || !!heading(text);
}

export function bookTarget(request: string) {
  if (shelfOnly(request)) return { shelfOnly: true };
  const head = heading(request);
  const outside = (head?.body ?? request).replace(quotedTitle, "");
  const suffix = /(?:只|仅|僅)(?:在|用|查|搜(?!索))\s*(?!不|别|无需)([\p{L}\p{N} ._-]{1,60}?)\s*(?:上|里|裡|中)?\s*(?:搜索|检索|搜|找|查)?(?:[，,。；;！？!?]|$)/u.exec(outside)?.[1];
  const qualifier = suffix?.trim().replace(/版$/u, "");
  const named = head?.source ?? (qualifier && languages.exec(qualifier)?.[0] === qualifier ? undefined : suffix?.trim());
  const sourceName = named && !generic.test(named) ? named : providers.exec(outside)?.[0];
  return { shelfOnly: false, sourceName };
}

// 显式点名时只查同名连接或对应的书目服务。模糊子串、网页入口、未勾选账号不能扩大检索范围。
function matchesBookSource(name: string, source: BookSource) {
  const fold = (s: string) => s.normalize("NFKC").toLowerCase().replace(/[\s_-]/gu, "").replace(/^zlib$/, "zlibrary");
  const key = fold(name);
  if (key === "openlibrary" || key === "googlebooks" || key === "opds") return source.kind === key;
  return key === fold(source.name);
}

export function bookSources(shelf: BookSource, sources: BookSource[], inScope: (source: BookSource) => boolean,
  target: { shelfOnly?: boolean; sourceName?: string }) {
  if (target.shelfOnly) return { enabled: [shelf], options: [shelf], chosen: [shelf] };
  const named = target.sourceName;
  const enabled = sources.filter(s => s.enabled && (!named || matchesBookSource(named, s)));
  if (!named) enabled.unshift(shelf);
  const options = enabled.filter(s => s.search && s.kind !== "website");
  return { enabled, options, chosen: options.filter(inScope) };
}

const comic = /漫画|漫畫|绘本|繪本|\b(?:comics?|manga|cbz)\b/iu;
const novel = /小说|小說|\bnovels?\b/iu;
const bookType = /图书|圖書|电子书|電子書|书籍|書籍|本[书書]|\b(?:books?|isbn|azw3|epub|mobi)\b/iu;
const range = /第?\s*(\d{1,5})(?:\s*[卷冊册巻]?\s*[-–—~至到]\s*第?\s*(\d{1,5}))?\s*[卷冊册巻]/u;
const prefixRange = /(?:[卷巻]|\bvol(?:ume)?s?\.?)\s*(\d{1,5})(?:\s*[-–—~至到]\s*[卷巻]?\s*(\d{1,5}))?(?!\d)/iu;
const formatHint = /(?:优先|優先|首选|首選|最好是?|格式为?|格式為?)?\s*\b(azw3|epub|mobi|cbz|pdf|txt|zip)\b\s*(?:格式|版本?)?/iu;
const languages = /中文|简体|繁体|简中|繁中|英文|英语|日文|日语|韩文|韩语|\b(?:chinese|english|japanese|korean)\b/iu;
const otherMedia = /电影|電影|影视|影視|动画|動畫|电视剧|電視劇|动漫|動漫|预告|影评|改编|\b(?:movie|anime)\b/iu;
const settingQuestion = /权限|教程|接口|配置|设置|用法|登录|账号|账户|安装|连接|报错|失败|问题|功能|支持吗|\b(?:how|why|settings|configure)\b/iu;
const discussion = /读后感|写一|书评|剧情|简介|作者是谁|的作者|[收目]录|推荐|是否|类似|找不到|例子|举例|测试|价格|书单|解读|分析|总结|\breview\b/iu;

// 未加书名号时只剥离首尾的类型、卷次和常见限定词，不把整句或后续指令当检索词。
function plainTitle(body: string) {
  const first = body.split(/[，,。；;！？!?]/u, 1)[0]
    .replace(/^(?:在|从)?\s*(?:(?:我的|aleph\s*的?)?\s*(?:书架|書架|书库|書庫)|z[- ]?lib(?:rary)?|open[ -]?library|google[ -]?books)\s*(?:上|里|裡|中)?\s*(?:的|有没有|搜索|检索|找|查)?/iu, "");
  let name = first.replace(prefixRange, "").replace(range, "").replace(formatHint, " ").trim();
  const prefix = /^(?:一[部本套]|的|中文|简体|繁体|简中|繁中|英文|日文|韩文|漫画|漫畫|图书|圖書|电子书|電子書|小说|小說|绘本|繪本|书籍|書籍|\b(?:the|books?|comics?|manga|novels?)\b)\s*/iu;
  const suffix = /\s*(?:的|资源|全集|合集|全套|中文版|中文|漫画|漫畫|图书|圖書|电子书|電子書|小说|小說|绘本|繪本|书籍|書籍|\b(?:books?|comics?|manga|novels?)\b)$/iu;
  let before;
  do { before = name; name = name.replace(prefix, "").replace(suffix, "").trim(); } while (name !== before);
  if (!/[\p{L}\p{N}]/u.test(name) || /^(?:这|這|那|几|哪|某|一些|一本|所有|全部|好看|最近|最新|推荐|类似|关于|相关|有没有|资源|帮我|看看|随便)/u.test(name)) return;
  if (/^(?:本|套|部|个|书|本书|作者|标题|资料|有|我|你)$|[《》“”「」:：]/u.test(name)) return;
  if (/只在|只查|只搜|請|请|以及|然后|并且|下载|保存|搜索|查找|检索|书架|来源|推荐|相关|有什么|有哪些|是否|什么|哪里|能否|可以|能不能|吗|呢|吧|的内容|\b(?:about|some|any|new|my library|on|in|without|for me)\b/iu.test(name)) return;
  return name;
}

export function directBook(text: string, name?: string, template = false): BookLookup | undefined {
  // 只认正在对话的助手称呼，不删除任意前言或否定语。
  if (name && text.startsWith(name) && /^[，,：:\s]/u.test(text.slice(name.length))) text = text.slice(name.length).replace(/^[，,：:\s]+/u, "");
  if (!searchRequest(text, template)) return;
  const head = heading(text);
  const body = (head?.body ?? text).normalize("NFKC").trim();
  const quoted = [...body.matchAll(/《([^《》]+)》|「([^「」]+)」|“([^“”]+)”/gu)];
  if (quoted.length > 1) return;
  const label = quoted[0];
  const rest = label ? body.replace(label[0], "") : body;
  if (otherMedia.test(rest) || settingQuestion.test(rest) || discussion.test(rest)) return;
  const scope = bookTarget(text);
  const kind = comic.test(rest) ? "comic" : novel.test(rest) ? "novel" : undefined;
  const vol = prefixRange.exec(rest) ?? range.exec(rest);
  const format = formatHint.exec(rest)?.[1];
  const volume = vol && Number(vol[1]) > 0 && (!vol[2] || Number(vol[2]) >= Number(vol[1])) ? vol.slice(1).filter(Boolean).join("-") : undefined;
  const isbn = /\bisbn(?:-1[03])?\s*[:：]?\s*((?:\d[ -]?){12}\d|(?:\d[ -]?){9}[\dX])(?!\d)/iu.exec(body)?.[1];
  if ((vol && !volume) || (/\bisbn\b/iu.test(rest) && !isbn)) return;
  if (!template && !kind && !volume && !isbn && !bookType.test(rest) && !providers.test(head?.source ?? "") && !(scope.shelfOnly && (label || head?.source))) return;
  // 已明确选择找书，允许直接粘贴含冒号、介词的外文书名，保留原有冠词。
  const literal = template && !head && !scope.sourceName && !scope.shelfOnly && !kind && !vol && !format &&
    /^[\p{Script=Latin}\p{N}][\p{Script=Latin}\p{N} :'’–-]+$/u.test(body);
  const title = label ? label[1] || label[2] || label[3] : isbn || (literal ? body : plainTitle(body));
  if (!title?.trim()) return;
  const lang = languages.exec(rest)?.[0];
  const language = !lang ? undefined : /英|english/i.test(lang) ? "en" : /日|japanese/i.test(lang) ? "ja" : /韩|korean/i.test(lang) ? "ko" : "zh";
  const book = parseBookIntent(JSON.stringify({ title, isbn, kind, language, volume, format }));
  if (!book || !requestedTerms(text, book)) return;
  return { book, ...scope };
}

export function bookCommand(text: string, name?: string) {
  return !!directBook(text, name);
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
