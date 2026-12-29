import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { trackUpload, watchShellUpdate } from "../src/shellUpdate.ts";

// 用手动推进的计时器模拟 iOS 恢复旧页面、重新联网以及核对期间用户开始操作。
const js = "/assets/index-a.js", css = "/assets/index-b.css", next = "/assets/index-c.js";
let scheduled: (() => Promise<void>) | undefined;
let reloads = 0, checks = 0, stamp = "";
let files = [js, css];
let busy = false;
const view = Object.assign(new EventTarget(), {
  setTimeout(fn: typeof scheduled) { scheduled = fn; return 1; },
  clearTimeout() { scheduled = undefined; },
});
const doc = Object.assign(new EventTarget(), {
  hidden: false,
  querySelector(s: string) {
    if (s.startsWith("script") || s.startsWith("link")) return { getAttribute: () => s.startsWith("script") ? js : css };
    return busy ? {} : null;
  },
});
const loc = { pathname: "/files", reload() { reloads++; } };
Object.assign(globalThis, {
  window: view, document: doc, location: loc,
  sessionStorage: { getItem: () => stamp, setItem: (_key: string, value: string) => { stamp = value; } },
  fetch: async (path: string, init: RequestInit) => {
    assert.equal(path, "/assets.json");
    assert.equal(init.cache, "no-store");
    checks++;
    return Response.json(files);
  },
});
function fire(type: string) {
  const target = type === "visibilitychange" ? doc : view;
  target.dispatchEvent(Object.assign(new Event(type), { persisted: true }));
  return scheduled?.();
}
const stop = watchShellUpdate();
await scheduled?.();
assert.equal(checks, 1);
assert.equal(reloads, 0);
doc.hidden = true;
await fire("visibilitychange");
assert.equal(checks, 1);
doc.hidden = false;
files = [next]; // 清单不完整
await fire("pageshow");
files = [next, css];
const pending = fire("online");
busy = true;
await pending;
busy = false;
loc.pathname = "/agent";
await fire("visibilitychange");
assert.equal(reloads, 0);
loc.pathname = "/hosts";
const upload = new EventTarget();
trackUpload(upload as XMLHttpRequest);
upload.dispatchEvent(new Event("loadstart"));
await fire("online");
assert.equal(reloads, 0);
upload.dispatchEvent(new Event("loadend"));
await fire("pageshow");
assert.equal(reloads, 1);
await fire("online");
assert.equal(reloads, 1); // 新旧实例交替返回时不能反复重载
stamp = "";
files = [js, "/assets/index-d.css"];
await fire("visibilitychange");
assert.equal(reloads, 2);
stamp = "";
const late = fire("online");
stop?.();
await late;
assert.equal(reloads, 2);

// 在隔离的全局环境运行真实 worker，离线副本只能被 Aleph 的线上页面更新。
const origin = "https://example.com";
const handlers = new Map<string, (event: unknown) => void>();
const pages = new Map<string, Response>();
const buckets = new Set(["aleph-saved-v1", "aleph-shell-v1", "aleph-shell-v2", "other"]);
const keyOf = (k: string | Request) => typeof k === "string" ? k : new URL(k.url).pathname;
const cache = {
  match: async (key: string | Request) => pages.get(keyOf(key))?.clone(),
  put: async (key: string | Request, res: Response) => pages.set(keyOf(key), res.clone()),
  keys: async () => [...pages.keys()].map((key) => new Request(new URL(key, origin))),
  delete: async (key: Request) => pages.delete(new URL(key.url).pathname),
};
let online: Response | null = null;
let boot: Response | null = null;
const html = (path: string) => new Response('<script type="module" src="' + path + '"></script><link rel="stylesheet" href="' + css + '"><div id="root"></div>', {
  headers: { "Content-Type": "text/html; charset=utf-8" },
});
runInNewContext(readFileSync(new URL("../public/sw.js", import.meta.url), "utf8"), {
  setTimeout: (fn: () => void) => fn(),
  URL, Response, self: { location: { origin }, clients: { claim() {} }, addEventListener: (k: string, fn) => handlers.set(k, fn) },
  caches: { keys: async () => [...buckets], delete: (k: string) => buckets.delete(k), open: async () => cache },
  fetch: async (req: unknown, init?: RequestInit) => {
    if (req === "/assets.json") assert.equal(init?.cache, "no-store");
    else if ((req as Request).mode === "navigate") assert.equal(init, undefined);
    if (req === "/assets.json") return Response.json(files);
    if (req === "/api/v1/boot" && boot) return boot.clone();
    if (!online) throw new Error("断网");
    return online.clone();
  },
});
async function run(type: string, path: string, headers = new Headers()) {
  const jobs: Promise<unknown>[] = [];
  let result: Promise<Response> | undefined;
  handlers.get(type)!({
    request: { method: "GET", mode: "navigate", url: origin + path, headers },
    waitUntil(p: Promise<unknown>) { jobs.push(p); },
    respondWith(p: Promise<Response>) { result = p; },
  });
  const res = await result;
  await Promise.all(jobs);
  return res?.text();
}
await run("activate", "");
assert.deepEqual([...buckets], ["aleph-saved-v1", "aleph-shell-v2", "other"]);
pages.set(js, new Response("旧脚本", { headers: { "Content-Type": "text/javascript" } }));
pages.set(css, new Response("样式", { headers: { "Content-Type": "text/css" } }));
online = html(js);
await run("fetch", "/files");
online = new Response("ok");
assert.equal(await run("fetch", "/healthz"), undefined);
assert.equal(await run("fetch", "/api/v1/files"), undefined);
for (const path of ["remux", "subtitles", "inbox", "offline", "chats"]) {
  assert.equal(await run("fetch", "/api/v1/" + path), undefined);
}
for (const path of ["item", "cover", "stream", "text", "pages", "page"]) {
  assert.equal(await run("fetch", "/api/v1/" + path), "ok");
}
for (const kind of ["novel", "video"]) {
  const item = "/api/v1/item?kind=" + kind + "&dir=%2F&name=test";
  pages.set(item, new Response("离线详情"));
  online = new Response("需要验证", {status: 403});
  assert.equal(await run("fetch", item), "需要验证");
  online = null;
  assert.equal(await run("fetch", item), "离线详情");
}
online = new Response("登录页", { headers: { "Content-Type": "text/html" } });
const video = "/api/v1/stream?kind=video&dir=%2F&name=one%20two&part=03";
pages.set(video, new Response("本机视频"));
assert.equal(await run("fetch", video + "&play=" + "a".repeat(32)), "本机视频");
assert.equal(await run("fetch", video + "4&play=" + "b".repeat(32)), "登录页");
assert.equal(await run("fetch", video + "&play=" + "c".repeat(32), new Headers({ Range: "bytes=0-2" })), "本");
pages.delete(video);
// 存过漫画后，联网续读不能一直用下载时的页码。断网时仍按原样读取离线详情和对应版本的图片。
const comic = "kind=comic&dir=%2F&name=book%20one.azw3";
const comicItem = "/api/v1/item?" + comic;
const comicPage = "/api/v1/page?" + comic + "&part=&n=1598&v=";
pages.set(comicItem, new Response("下载时第 1 页"));
pages.set(comicPage + "a".repeat(32), new Response("漫画页"));
online = new Response("最新第 1599 页");
assert.equal(await run("fetch", comicItem), "最新第 1599 页");
assert.equal(await run("fetch", comicPage + "a".repeat(32)), "漫画页");
assert.equal(await run("fetch", comicPage + "b".repeat(32)), "最新第 1599 页");
const listKey = "/api/v1/pages?" + comic + "&part=";
pages.set(listKey, Response.json({ count: 1600, version: "abc123" }));
pages.set(comicPage.slice(0, -3), new Response("早先保存的漫画页"));
assert.equal(await run("fetch", comicPage + "abc123"), "早先保存的漫画页");
assert.equal(await run("fetch", comicPage + "abc124"), "最新第 1599 页");
online = new Response("登录已过期", { status: 401 });
assert.equal(await run("fetch", comicItem), "登录已过期");
online = null;
assert.equal(await run("fetch", comicItem), "下载时第 1 页");
assert.equal(await run("fetch", comicPage + "a".repeat(32)), "漫画页");
online = new Response("登录页", { headers: { "Content-Type": "text/html" } });
await run("fetch", "/");
await run("fetch", next);
assert.ok(!pages.has(next));
online = null;
assert.equal(await run("fetch", "/hosts"), await html(js).text());
files = [next, css];
// 新版入口尚未存好。即使清单是新的，断网时也要能回到上次完整的页面。
online = html(next);
await run("fetch", "/hosts");
online = null;
assert.equal(await run("fetch", "/files"), await html(js).text());
assert.ok(pages.has(js));
pages.set(next, html(js)); // 旧版误存的登录页不能当脚本复用
online = new Response("新脚本", { headers: { "Content-Type": "text/javascript" } });
assert.equal(await run("fetch", next), "新脚本");
online = html(next);
await run("fetch", "/hosts");
assert.ok(!pages.has(js) && pages.has(next));
online = null;
assert.equal(await run("fetch", "/files"), await html(next).text());
async function prepare(entry: string) {
  const jobs: Promise<unknown>[] = [];
  let result: boolean | undefined;
  handlers.get("message")!({
    data: { type: "prepare-offline", entry }, source: { type: "window", url: origin + "/" },
    ports: [{ postMessage(ok: boolean) { result = ok; } }],
    waitUntil(job: Promise<unknown>) { jobs.push(job); },
  });
  await Promise.all(jobs);
  return result;
}
// 首次进站时 worker 尚未接管页面，主动保存需要准备一套能在断网后独立启动的文件。
pages.delete("/index.html");
online = html(next);
boot = Response.json({ authed: false });
assert.equal(await prepare(next), false);
assert.ok(!pages.has("/index.html"));
boot = Response.json({ authed: true });
assert.equal(await prepare(js), false);
assert.equal(await prepare("/api/v1/boot"), false);
assert.equal(await prepare(next), true);
online = boot = null;
assert.equal(await run("fetch", "/files"), await html(next).text());
assert.equal(await run("fetch", "/api/v1/boot"), JSON.stringify({ authed: true }));
console.log("前端恢复、版本核对和离线缓存检查通过");

// 本机视频只由请求页面授权一次切片。用独立 worker 模拟换页、错误目标与不合法的 Range。
{
  const id = "b341ab90-0de1-41bc-9188-b15852b66a5b";
  const route = origin + "/api/v1/local-preview/";
  let preview: (e: unknown) => void;
  let reads = 0;
  class Pair {
    port1 = { onmessage: (_: { data: File }) => {}, close() {} };
    port2 = { postMessage: (data: File) => this.port1.onmessage({ data }) };
  }
  const file = new File(["0123456789"], "sample.mp4", { type: "video/mp4" });
  const clients = {
    async get(key: string) {
      if (key !== "active") return;
      return {
        postMessage(msg: { type: string; id: string }, [port]: [Pair["port2"]]) {
          assert.equal(msg.type, "creator-preview");
          assert.equal(msg.id, id);
          reads++;
          port.postMessage(file);
        },
      };
    },
  };
  runInNewContext(readFileSync(new URL("../public/sw.js", import.meta.url), "utf8"), {
    URL, Response, File, MessageChannel: Pair, setTimeout, clearTimeout,
    self: { location: { origin }, clients, addEventListener(k: string, cb: (e: unknown) => void) { if (k === "fetch") preview = cb; } },
    // 故意不提供 fetch 和 caches。所有响应都应在内存中生成。
  });
  function play(range: string, clientId = "active", destination = "video", key = id) {
    let result: Promise<Response> | undefined;
    preview({
      clientId,
      request: { url: route + key, destination, method: "GET", headers: new Headers(range ? { Range: range } : {}) },
      respondWith(r: Promise<Response>) { result = r; },
    });
    assert.ok(result);
    return result;
  }
  assert.equal((await play("", "other")).status, 404);
  assert.equal((await play("", "", "video")).status, 404);
  assert.equal((await play("", "active", "document")).status, 404);
  assert.equal((await play("", "active", "video", "bad")).status, 404);
  assert.equal(reads, 0);
  const part = await play("bytes=3-6");
  assert.equal(part.status, 206);
  assert.equal(part.headers.get("Content-Range"), "bytes 3-6/10");
  assert.equal(part.headers.get("Cache-Control"), "no-store");
  assert.equal(part.headers.get("X-Content-Type-Options"), "nosniff");
  assert.equal(await part.text(), "3456");
  assert.equal(await (await play("bytes=-2")).text(), "89");
  assert.equal(await (await play("bytes=8-")).text(), "89");
  assert.equal((await play("bytes=10-")).status, 416);
  assert.equal((await play("bytes=2-1")).status, 416);
  assert.equal((await play("bytes=-")).status, 416);
  const all = await play("");
  assert.equal(all.status, 200);
  assert.equal(all.headers.get("Cache-Control"), "no-store");
  assert.equal(await all.text(), "0123456789");
  console.log("✓ 素材视频预览仅应答当前页面，按需读分片且不缓存");
}
