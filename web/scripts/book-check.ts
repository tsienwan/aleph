import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { bookCommand, parseBookIntent, parseBookReply, requestedTerms, searchRequest, searchTerms, shelfOnly, takeBookIntent } from "../src/bookIntent.ts";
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
assert.equal(requestedTerms("帮我找《云海航记》第41卷", { title: "云海航记", author: "未提及", isbn: "0123456789" }), "云海航记");
assert.equal(requestedTerms("找林溪的《云海航记》", { title: "云海航记", author: "林溪" }), "云海航记 林溪");
assert.equal(requestedTerms("ISBN 0-12345678-9", { title: "未提及", isbn: "0123456789" }), "0123456789");
assert.equal(requestedTerms("搜索漫画《云海航记》", { title: "其他对话里的书名" }), undefined);
for (const extra of [{ source: "1" },{ dir: "/" },{ download: true },{ kind: "audio" },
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
