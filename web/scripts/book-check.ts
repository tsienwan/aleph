import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { bookCommand, bookSources, directBook, parseBookIntent, parseBookReply, requestedTerms, searchRequest, searchTerms, shelfOnly, takeBookIntent } from "../src/bookIntent.ts";
import { withBooks } from "../src/pages/agent/bookTurns.ts";
import { groupEditions, missing, volumes, volumeText, type Found } from "../src/pages/settings/bookEditions.ts";

const book = { title: "云海航记", volume: "41-48", kind: "comic" };
const encode = JSON.stringify(book);
const fenced = "```aleph-book\n" + encode + "\n```";
assert.deepEqual(parseBookReply(fenced), book);
assert.deepEqual(takeBookIntent("#aleph-book=" + encodeURIComponent(encode)), book);
assert.equal(parseBookReply("另有文字\n" + fenced), undefined);
assert.equal(parseBookReply(fenced + "\n" + fenced), undefined);
assert.equal(takeBookIntent("#aleph-book=%xy"), undefined);
assert.equal(searchTerms({ title: "书", isbn: "0-12345678-9" }), "0123456789");
for (const question of ["帮我找《云海航记》第41至48卷，中文漫画，优先 AZW3", "请搜索漫画《云海航记》，不要下载",
  "帮我在书库里找电子书《星河》", "找这本书 ISBN 0-12345678-9", "Find the manga Cloud Sea Voyage"]) {
  assert.equal(bookCommand(question), true, question);
}
for (const question of ["怎么搜索漫画？", "请不要联网搜漫画《云海航记》", "请搜索电影《云海航记》", "找《云海航记》",
  "查看漫画目录的权限", "写一个漫画的故事", "如何设置图书 Cookie", "搜索漫画 https://example.com/", fenced]) {
  assert.equal(bookCommand(question), false, question);
}
assert.equal(searchRequest("帮我找《云海航记》"), true);
assert.equal(searchRequest("不要搜索云海航记"), false);
assert.equal(bookCommand("拾光，帮我在 Z-Library 搜索漫画《云海航记》", "拾光"), true);
assert.equal(bookCommand("这是一段示例，帮我搜索漫画《云海航记》", "拾光"), false);
for (const request of ["找漫画《云海航记》，只在我的书架里找", "搜索漫画《云海航记》，不联网", "帮我在书架上找漫画《云海航记》"]) {
  assert.equal(bookCommand(request), true);
  assert.equal(shelfOnly(request), true);
}
assert.equal(shelfOnly("云海航记，只查书架"), true);
assert.equal(shelfOnly("Find the manga in my library"), true);
assert.equal(shelfOnly("在 Z-Library 搜索漫画《云海航记》"), false);
assert.equal(shelfOnly("搜索漫画《云海航记》并下载到本地"), false);
assert.equal(searchRequest("《云海航记》", true), true);
assert.equal(searchRequest("不要搜索漫画《云海航记》", true), false);
assert.equal(searchRequest("《云海航记》 cookie: abc", true), false);
// 直接从这次发送的原话生成卡片，书架和指定来源不借助智能体改写或授权。
assert.deepEqual(directBook("帮我在 Aleph 的书架里搜索漫画《云海航记》，找一下第 41 至 48 卷的中文合集。只搜索，不下载。"),
  { book: { ...book, language: "zh" }, shelfOnly: true });
assert.deepEqual(directBook("请帮我搜一下云海航记漫画 第41卷到第48卷 中文合集，只查书架"), { book: { ...book, language: "zh" }, shelfOnly: true });
assert.deepEqual(directBook("拾光，帮我在 Z-Library 搜索云海航记漫画", "拾光"),
  { book: { title: book.title, kind: "comic" }, shelfOnly: false, sourceName: "Z-Library" });
assert.equal(directBook("帮我找云海航记漫画")?.book.title, book.title);
assert.equal(directBook("帮我找《云海航记》第41至48卷，中文漫画，优先 AZW3")?.book.volume, "41-48");
assert.equal(directBook("搜小说《云海航记》，日文")?.book.language, "ja");
assert.equal(directBook("找这本书 ISBN 0-12345678-9")?.book.isbn, "0-12345678-9");
assert.equal(directBook("搜索漫画《云海航记》，不联网")?.shelfOnly, true);
assert.equal(directBook("在我的书库里找漫画《云海航记》")?.shelfOnly, true);
assert.equal(directBook("搜索漫画《云海航记》，只在北馆里搜")?.sourceName, "北馆");
assert.equal(directBook("我的 Z-Library 搜漫画《云海航记》")?.sourceName, "Z-Library");
assert.equal(directBook("搜小说《不要回头》")?.book.title, "不要回头");
assert.equal(directBook("不要搜小说《不要回头》"), undefined);
assert.deepEqual(directBook("在网上找小说《云海航记》")?.book, { title: book.title, kind: "novel" });
assert.equal(directBook("在网上找小说《云海航记》")?.sourceName, undefined);
assert.equal(directBook("找漫画《云海航记》，只搜中文")?.sourceName, undefined);
assert.equal(directBook("找漫画《云海航记》，只搜中文")?.book.language, "zh");
for (const limit of ["不要查外网", "不要用外部来源", "不搜外网", "别联网", "不需要访问外部来源"]) {
  assert.equal(directBook("找漫画《云海航记》，" + limit)?.shelfOnly, true, limit);
}
for (const title of ["The New Voyage", "The Town in Winter", "Nightfall: On the Road"]) {
  assert.equal(directBook(title, undefined, true)?.book.title, title);
}
assert.equal(directBook("《云海航记》", undefined, true)?.book.title, book.title);
for (const question of ["我想知道如何搜索漫画《云海航记》", "搜索漫画《云海航记》的配置教程", "帮我查漫画《云海航记》的作者",
  "帮我找本漫画", "搜一部漫画看看", "找几本类似《云海航记》的小说", "找漫画《甲》和《乙》", "不要在书架里找漫画《云海航记》",
  "找漫画《云海航记》，别在北馆搜索", "找漫画《云海航记》，不用 Z-Library", "搜索漫画《云海航记》，取消搜索",
  "找漫画《云海航记》 密钥", "帮我在 Z-Library 搜索账号", "找漫画《云海航记》第48至41卷", "搜索漫画《云海航记》\n附加文字"]) {
  assert.equal(directBook(question), undefined, question);
}
const shelf = { id: "shelf", kind: "opds", name: "我的书架", enabled: true, search: true };
assert.equal(directBook("帮我找《云海航记》第41至48卷，中文漫画，优先 azw3")?.book.format, "AZW3");
assert.equal(directBook("查漫画《云海航记》卷41~卷48")?.book.volume, "41-48");
assert.equal(directBook("搜索云海航记漫画 优先AZW3格式")?.book.title, "云海航记");
assert.equal(directBook("搜漫画《PDF图鉴》")?.book.format, undefined);
const source = { id: "a", name: "Z-Library", enabled: true, kind: "webform", search: true };
const others = [{ ...source, id: "b", name: "北馆" }, { ...source, id: "c", name: "Z-Library 备用" },
  { ...source, id: "d", enabled: false }, { ...source, id: "e", kind: "website" }];
const requested = directBook("在 ZLib 搜索云海航记漫画")!;
assert.deepEqual(bookSources(shelf, others, () => true, requested).chosen, []);
assert.deepEqual(bookSources(shelf, [source, ...others], s => s !== source, requested).chosen, []);
assert.deepEqual(bookSources(shelf, [source, ...others], () => true, requested).chosen, [source]);
assert.deepEqual(bookSources(shelf, [source, ...others], () => true, { shelfOnly: true, sourceName: source.name }).chosen, [shelf]);
assert.deepEqual(bookSources(shelf, [source, ...others], s => s === others[0], directBook("帮我找云海航记漫画")!).chosen, [others[0]]);
assert.deepEqual(withBooks(undefined, [{ after: 0, node: "书甲" }]), ["书甲"]);
assert.deepEqual(withBooks(["问", "答", "再问"], [{ after: 0, node: "书甲" }, { after: 2, node: "书乙" }, { after: 2, node: "书丙" }]),
  ["书甲", "问", "答", "书乙", "书丙", "再问"]);
assert.equal(requestedTerms("帮我找《云海航记》第41卷", { title: "云海航记", author: "未提及", isbn: "0123456789" }), "云海航记");
assert.equal(requestedTerms("找林溪的《云海航记》", { title: "云海航记", author: "林溪" }), "云海航记 林溪");
assert.equal(requestedTerms("ISBN 0-12345678-9", { title: "未提及", isbn: "0123456789" }), "0123456789");
assert.equal(requestedTerms("搜索漫画《云海航记》", { title: "其他对话里的书名" }), undefined);
for (const extra of [{ source: "1" },{ dir: "/" },{ download: true },{ kind: "audio" },{ format: "exe" },
  { title: "https://example.com" },{ author: "Cookie: a=b" },{ title: " " },{ volume: "go" },{ isbn: "123" }]) {
  assert.equal(parseBookIntent(JSON.stringify({ ...book, ...extra })), undefined);
}

assert.deepEqual(volumes("云海航记（第6部：卷41~卷48）",true), { start: 41, end: 48 });
assert.equal(volumes("云海航记 2026",true), null);
const rows = [
  { book: { title: "云海航记", shelf: { title: "卷1", book_volumes: ["Vol.33-40","42","44~46"] } }, source: { id: "a" } },
  { book: { title: "云海航记 · 卷 41–48", language: "zh", author: "林溪" }, source: { id: "b" } },
] as Found[];
const groups = groupEditions(rows, "zh", volumes("41-48"));
assert.equal(groups.length, 1);
assert.equal(groups[0].rows.length, 2);
assert.equal(volumeText(missing(volumes("41-48")!, groups[0].owned)), "41, 43, 47–48");

const alternatives = ["EPUB", "azw3", "PDF"].map((format, index) => ({
  ...rows[1], book: { ...rows[1].book, format, id: String(index) },
}));
const ranked = groupEditions([...alternatives, rows[0]], "zh", volumes("41-48"), "AZW3");
assert.deepEqual(ranked[0].rows.map(row => row.book.format), [undefined, "azw3", "EPUB", "PDF"]);

// 系统分享的附件只可取一次，退出或过期后都不能再读。
const origin = "https://aleph.example.com";
const events = new Map();
const timers: Array<() => void> = [];
const caches = { delete: async () => true, open: async () => caches };
runInNewContext(readFileSync("public/sw.js", "utf8"), {
  self: { location: { origin }, addEventListener: (event: string, handler: unknown) => events.set(event, handler) },
  URL, URLSearchParams, Response, Blob, crypto, caches, setTimeout: (cb: () => void) => timers.push(cb),
});
async function post(n: number, site = "none") {
  const form = new FormData();
  form.append("text", "测试分享");
  for (let i = 0; i < n; i++) form.append("book", new Blob(["example"]),"book.azw3");
  const request = new Request(origin + "/share", { method: "POST", headers: { "Sec-Fetch-Site": site }, body: form });
  Object.defineProperty(request, "mode", { value: "navigate" });
  let pending;
  events.get("fetch")({ request, respondWith: (p: Promise<Response>) => { pending = p; } });
  const res = await pending as unknown as Response;
  if (res.status === 403) return "rejected";
  assert.equal(res.status, 303);
  const target = new URL(res.headers.get("location")!);
  assert.equal(target.origin,origin);
  if (!n) return target.searchParams.get("text");
  return target.hash.slice(12);
}
function take(key: string | null, url = origin) {
  let file: File | null | undefined;
  events.get("message")({ data: { type: "take-book", key }, source: { type: "window", url },
    ports: [{postMessage: (value: File | null) => { file = value; }}] });
  return file;
}
assert.equal(await post(1,"cross-site"), "rejected");
assert.equal(await post(0), "测试分享");
assert.equal(await post(2), "pick");
const key = await post(1);
assert.equal(take(key, "https://other.example.com"), undefined);
assert.equal(await take(key)?.text(), "example");
assert.equal(take(key), null);
const expired = await post(1);
timers.forEach(timer => timer());
assert.equal(take(expired), null);
const clear = await post(1);
events.get("message")({ data: "clear", waitUntil: () => {} });
assert.equal(take(clear), null);
console.log("图书搜索卡、卷次核对和系统分享检查通过");
