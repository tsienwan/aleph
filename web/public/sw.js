// Aleph 的 service worker：让装到桌面的 Aleph 在没网的时候也能打开，并播放“存到本机”的内容。
// 除了接收系统分享，只管同源的 GET 请求：
// - 存到本机的内容（aleph-saved）直接从本机取，视频按 Range 切出一段（拖动进度条要用）；
// - 页面本身（index.html）和带哈希的脚本、样式、字体（aleph-shell）有网时照常取并顺手存一份，没网时用存下的；
// - 启动信息（/api/v1/boot）同上，没网时页面才知道自己是登录着的。
// 别的接口一律直接走网络，不缓存（在新标签页里打开的 PDF、图片也是接口，不能当成页面存下来）。存到本机由页面自己写进缓存（web/src/offline.ts），这里只负责读。

const SHELL = "aleph-shell-v2";
const SAVED = "aleph-saved-v1";

self.addEventListener("install", () => self.skipWaiting());

self.addEventListener("activate", (e) => {
  e.waitUntil(
    (async () => {
      for (const name of await caches.keys()) {
        if (name.startsWith("aleph-shell-") && name !== SHELL) await caches.delete(name);
      }
      await self.clients.claim();
    })(),
  );
});

// ranged 从存下的完整响应里切出浏览器要的那一段。
async function ranged(res, header) {
  return rangeBlob(await res.blob(), header, res.headers.get("Content-Type"));
}

function rangeBlob(blob, header, type) {
  const m = /^bytes=(\d*)-(\d*)$/.exec(header.trim());
  const size = blob.size;
  let start = 0;
  let end = size - 1;
  if (m) {
    if (m[1] === "" && m[2] !== "") {
      start = Math.max(0, size - Number(m[2]));
    } else {
      start = Number(m[1] || 0);
      if (m[2] !== "") end = Math.min(size - 1, Number(m[2]));
    }
  }
  if (!m || (!m[1] && !m[2]) || start >= size || start > end) {
    return new Response(null, { status: 416, headers: { "Content-Range": `bytes */${size}` } });
  }
  return new Response(blob.slice(start, end + 1), {
    status: 206,
    headers: {
      "Content-Type": type || "application/octet-stream",
      "Content-Range": `bytes ${start}-${end}/${size}`,
      "Content-Length": String(end - start + 1),
      "Accept-Ranges": "bytes",
    },
  });
}

async function fromSaved(req, url) {
  const cache = await caches.open(SAVED);
  // 播放编号只用于停止线上原片。保留旧版离线键的转义方式，空格不能被改写成加号。
  const search = url.pathname === "/api/v1/stream" ? url.search.replace(/&play=[0-9a-f]{32}$/, "") : url.search;
  let hit = await cache.match(url.pathname + search);
  // 早先保存的漫画页未带版本。仅当本机页清单的版本也匹配时才使用，避免串页。
  if (!hit && url.pathname === "/api/v1/page" && url.searchParams.get("kind") === "comic") {
    const m = /^(.*)&n=(\d+)&v=([a-f0-9]*)$/.exec(search);
    if (m) {
      const old = await cache.match(url.pathname + m[1] + "&n=" + m[2]);
      if (!old) return null;
      const manifest = await cache.match("/api/v1/pages" + m[1]);
      const meta = await manifest?.json().catch(() => null);
      if (meta && (meta.version ?? "") === m[3] && Number(m[2]) < meta.count) hit = old;
    }
  }
  if (!hit) return null;
  // 联网时先核对当前权限和进度。任何明确的拒绝都不得回退到存下的详情。
  if (url.pathname === "/api/v1/item") {
    try {
      return await fetch(req);
    } catch (err) {
      if (req.signal?.aborted) throw err;
      return new Response(hit.body, { headers: { "Content-Type": "application/json", "X-Aleph-Offline": "1" } });
    }
  }
  const range = req.headers.get("Range");
  return range ? ranged(hit, range) : hit;
}

// keep 顺手存一份。存不下（离线内容占满了空间）时不管它，取到的内容照样要交给页面。
const keep = (cache, key, res) => cache.put(key, res).then(() => true, () => false);

// networkFirst：有网时取新的并存一份，没网时用存下的。
async function networkFirst(e, req, key) {
  const cache = await caches.open(SHELL);
  try {
    const res = await fetch(req);
    if (res.ok) e.waitUntil(keep(cache, key, res.clone())); // 边存边交给页面：存得慢不能拖住页面
    return res;
  } catch (err) {
    const hit = await cache.match(key);
    if (hit) return hit;
    throw err;
  }
}

// 原样转发导航以保留反代登录所需的导航头。入口在服务端禁用缓存，只有网络失败才取离线副本。
async function page(e) {
  let res;
  try {
    res = await fetch(e.request);
  } catch (err) {
    const cache = await caches.open(SHELL);
    const hit = await cache.match("/index.html");
    if (hit) return hit;
    throw err;
  }
  if (res.status === 200 && !res.redirected && /^text\/html\b/i.test(res.headers.get("Content-Type") || "")) {
    e.waitUntil(rememberPage(res.clone()).catch(() => null));
  }
  return res;
}

let revision = 0;
async function rememberPage(res) {
  // 导航到健康检查、反代登录页等地址时，不能把它们当成离线首页。
  const html = await res.clone().text();
  const entry = html.match(/<script\b[^>]*\bsrc="(\/assets\/index-[\w-]+\.js)"/)?.[1];
  if (!entry || !html.includes('<div id="root">')) return;
  const current = ++revision;
  const cache = await caches.open(SHELL);
  const old = await cache.match("/index.html").then((r) => r?.text());
  if (html === old) return;
  // 浏览器在并行加载脚本和样式。只等这些请求落库，不重复下载；中途断网仍可打开上次完整的页面。
  const required = [...html.matchAll(/\b(?:src|href)="(\/assets\/[\w.-]+\.(?:js|css))"/g)].map((m) => m[1]);
  let missing = required;
  for (const delay of [100, 300, 800, 2000, 4000, 8000]) {
    await new Promise((done) => setTimeout(done, delay));
    if (current !== revision) return;
    const hits = await Promise.all(missing.map((path) => cache.match(path)));
    missing = missing.filter((path, i) => !validAsset(path, hits[i]));
    if (!missing.length) break;
  }
  if (missing.length || current !== revision || !(await keep(cache, "/index.html", res)) || !old) return;
  // 滚动升级中清单和页面可能来自不同的版本。只有清单包含新入口时才清理。
  const list = await fetch("/assets.json", { cache: "no-store", redirect: "error" }).then((r) => (r.ok ? r.json() : null));
  if (!Array.isArray(list) || !required.every((path) => list.includes(path))) return;
  const live = new Set(list);
  for (const k of await cache.keys()) {
    if (current !== revision) return;
    const path = new URL(k.url).pathname;
    if (path.startsWith("/assets/") && !live.has(path)) await cache.delete(k);
  }
}

// 反代登录页也可能返回 200。不能把它当脚本长期复用，已有的错误副本也要跳过。
function validAsset(path, res) {
  if (!res || res.status !== 200 || res.redirected) return false;
  const type = res.headers.get("Content-Type") || "";
  if (path.endsWith(".js")) return /^(text|application)\/javascript\b/i.test(type);
  if (path.endsWith(".css")) return /^text\/css\b/i.test(type);
  return !/^text\/html\b/i.test(type);
}

// cacheFirst：文件名带哈希的，存过就不再取。
async function cacheFirst(e, req) {
  const path = new URL(req.url).pathname;
  const cache = await caches.open(SHELL);
  const hit = await cache.match(req);
  if (validAsset(path, hit)) return hit;
  const res = await fetch(req);
  if (validAsset(path, res)) e.waitUntil(keep(cache, req, res.clone()));
  return res;
}

// 系统分享只转给发起此次导航的页面。文件绝不进入离线缓存，接收不代表同意上传。
// 系统中止 worker、分享过大或分享多个文件时打开普通选择器，由使用者重新选择。
const shared = new Map();
const shareLimit = 64 * 1024 * 1024;
async function acceptShare(req) {
  const go = path => Response.redirect(new URL(path, self.location.origin), 303);
  const fallback = () => go("/#aleph-file=pick");
  const site = req.headers.get("Sec-Fetch-Site");
  if (site && !["none", "same-origin"].includes(site)) return new Response(null, { status: 403 });
  if (!/^multipart\/form-data;/i.test(req.headers.get("Content-Type") || "")) return fallback();
  const length = Number(req.headers.get("Content-Length"));
  if (length > shareLimit + 65536) return fallback();
  try {
    // 导航请求可能不提供长度，在解析 multipart 之前也要约束实际读取量。
    const reader = req.body.getReader();
    let size = 0;
    const chunks = [];
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      size += value.length;
      if (size > shareLimit + 65536) { void reader.cancel(); return fallback(); }
      chunks.push(value);
    }
    const form = await new Response(new Blob(chunks), { headers: { "Content-Type": req.headers.get("Content-Type") } }).formData();
    const files = form.getAll("book").filter(f => typeof f !== "string" && f.name);
    if (!files.length) {
      const params = new URLSearchParams();
      for (const k of ["title", "text", "url"]) {
        const val = form.get(k);
        if (typeof val === "string" && val) params.set(k, val.slice(0, 4096));
      }
      return go("/search?" + params);
    }
    const file = files[0];
    if (files.length !== 1 || !file.size || file.size > shareLimit ||
      !/\.(?:pdf|txt|epub|mobi|azw3|cbz|cbr|zip|fb2|djvu)$/i.test(file.name)) return fallback();
    const key = crypto.randomUUID();
    for (const [id, book] of shared) if (book.until < Date.now()) shared.delete(id);
    if (shared.size >= 2) return fallback();
    shared.set(key, { file, until: Date.now() + 90000 });
    setTimeout(() => shared.delete(key), 90000);
    return go("/#aleph-file=" + key);
  } catch { return fallback(); }
}

// 素材预览只从发起播放的这一页索取当前文件。既不写入缓存，也不把本地视频交给服务器。
// 每次从 File 切片，不加载整个视频；页面关闭、换标签页或预览结束都无法再读取。
async function previewVideo(e, id) {
  const fail = () => new Response(null, { status: 404 });
  if (!e.clientId || e.request.destination !== "video" || !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(id)) return fail();
  const client = await self.clients.get(e.clientId);
  if (!client) return fail();
  const { port1, port2 } = new MessageChannel();
  let timer;
  let file;
  try {
    file = await new Promise((resolve) => {
      timer = setTimeout(() => resolve(null), 4000);
      port1.onmessage = ({ data }) => resolve(data);
      client.postMessage({ type: "creator-preview", id }, [port2]);
    });
  } catch {
    return fail();
  } finally {
    clearTimeout(timer);
    port1.close();
  }
  if (!(file instanceof File) || !["video/mp4", "video/quicktime"].includes(file.type)) return fail();
  const range = e.request.headers.get("Range");
  const reply = range ? rangeBlob(file, range, file.type) : new Response(file, { headers: {
    "Content-Type": file.type, "Accept-Ranges": "bytes", "Content-Length": String(file.size)
  }});
  reply.headers.set("Cache-Control", "no-store");
  reply.headers.set("X-Content-Type-Options", "nosniff");
  return reply;
}

self.addEventListener("fetch", (e) => {
  const req = e.request;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (req.method === "POST" && url.pathname === "/share" && req.mode === "navigate") {
    e.respondWith(acceptShare(req));
    return;
  }
  if (req.method !== "GET") return;

  if (url.pathname.startsWith("/api/v1/local-preview/")) {
    e.respondWith(previewVideo(e,url.pathname.slice("/api/v1/local-preview/".length)));
    return;
  }
  if (url.pathname === "/api/v1/boot") {
    e.respondWith(
      (async () => {
        const res = await networkFirst(e, req, "/api/v1/boot");
        return res;
      })(),
    );
    return;
  }
  if (url.pathname.startsWith("/api/")) {
    // 只查 offline.ts 真正存过的内容。转码、字幕、事件流等交给浏览器直接请求和取消。
    if (!/^\/api\/v1\/(item|cover|stream|text|pages|page)$/.test(url.pathname)) return;
    e.respondWith(
      (async () => (await fromSaved(req, url)) || fetch(req))(),
    );
    return;
  }
  if (/^\/(agent-files\/|healthz$|sw\.js$|assets\.json$|pdfjs\/)/.test(url.pathname)) return;
  if (url.pathname.startsWith("/assets/")) {
    e.respondWith(cacheFirst(e, req));
    return;
  }
  if (req.mode === "navigate") {
    e.respondWith(page(e));
    return;
  }
  // 清单和图标的文件名不带哈希：有网时取新的（改了图标能生效），没网时用存下的
  if (/^\/(manifest\.webmanifest|icon[\w-]*\.(svg|png)|badge-96\.png)$/.test(url.pathname)) {
    e.respondWith(networkFirst(e, req, url.pathname));
  }
});

// 第一次打开时，首页和启动信息可能早于 worker 接管。用户主动离线保存时补齐
// 这次构建的页面脚本（含按需加载的阅读器），全部成功后才替换上次能打开的首页。
let cleared = 0;
async function prepareOffline(entry) {
  if (!/^\/assets\/index-[\w-]+\.js$/.test(entry)) return false;
  const at = cleared;
  const options = { cache: "no-store", redirect: "error" };
  const res = await fetch("/index.html", options);
  if (!res.ok || !/^text\/html\b/i.test(res.headers.get("Content-Type") || "")) return false;
  const html = await res.clone().text();
  if (!html.includes('<div id="root">') || !html.includes('src="' + entry + '"')) return false;
  const files = await (await fetch("/assets.json", options)).json();
  if (!Array.isArray(files) || !files.includes(entry)) return false;
  const paths = files.filter(p => typeof p === "string" && /^\/assets\/[\w.-]+\.(js|css)$/.test(p));
  if (paths.length > 512) return false;
  const required = [...html.matchAll(/\b(?:src|href)="(\/assets\/[\w.-]+\.(?:js|css))"/g)].map(m => m[1]);
  if (!required.every(path => paths.includes(path))) return false;
  const cache = await caches.open(SHELL);
  for (const path of paths) {
    if (cleared !== at) return false;
    if (validAsset(path, await cache.match(path))) continue;
    const asset = await fetch(path, { redirect: "error" });
    if (!validAsset(path, asset) || !(await keep(cache, path, asset))) return false;
  }
  const boot = await fetch("/api/v1/boot", options);
  if (!boot.ok || !(await boot.clone().json()).authed || cleared !== at) return false;
  if (!(await keep(cache, "/api/v1/boot", boot)) || cleared !== at) return false;
  return keep(cache, "/index.html", res);
}

// 页面退出登录时发来 clear：删掉存下的启动信息和所有存到本机的内容。
self.addEventListener("message", (e) => {
  if (e.data?.type === "prepare-offline" && e.ports[0] && e.source?.type === "window" &&
      new URL(e.source.url).origin === self.location.origin) {
    e.waitUntil(prepareOffline(e.data.entry).catch(() => false).then(ok => e.ports[0].postMessage(ok)));
    return;
  }
  if (e.data?.type === "take-book" && e.ports[0] && e.source?.type === "window" &&
      new URL(e.source.url).origin === self.location.origin) {
    const book = shared.get(e.data.key);
    shared.delete(e.data.key);
    e.ports[0].postMessage(book && book.until > Date.now() ? book.file : null);
  }
  if (e.data === "clear") {
    cleared++;
    shared.clear();
    e.waitUntil(Promise.all([caches.delete(SAVED), caches.open(SHELL).then((c) => c.delete("/api/v1/boot"))]));
  }
});

// 推送通知：后端推来的是 {kind, title, body, url, tag}，内容已经由浏览器解密。
// 同一个 tag 的通知替换旧的；Aleph 的页面正开着并且在前台时不弹（铃铛里已经能看到）。
self.addEventListener("push", (e) => {
  let msg = {};
  try {
    msg = e.data ? e.data.json() : {};
  } catch {
    return;
  }
  e.waitUntil(
    (async () => {
      const list = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      if (msg.kind !== "test" && list.some((c) => c.visibilityState === "visible" && c.focused)) return;
      await self.registration.showNotification(msg.title || "Aleph", {
        body: msg.body || "",
        tag: msg.tag || undefined,
        icon: "/icon-192.png",
        badge: "/badge-96.png", // 安卓状态栏里的小图标，只看透明度
        data: { url: typeof msg.url === "string" ? msg.url : "/" },
        renotify: !!msg.tag,
      });
      // 图标上先标一个点，打开 Aleph 以后换成等你处理的件数（页面里的 BellButton）
      if (msg.kind !== "test") await self.navigator.setAppBadge?.().catch(() => null);
    })(),
  );
});

// 点通知：站内地址就找一个开着的 Aleph 窗口跳过去，没有就新开；Hostower 的审批链接直接新开。
self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  let url;
  try {
    url = new URL(e.notification.data?.url || "/", self.location.origin);
  } catch {
    url = new URL("/", self.location.origin);
  }
  if (url.protocol !== "https:" && url.origin !== self.location.origin) return;
  e.waitUntil(
    (async () => {
      if (url.origin === self.location.origin) {
        const list = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
        for (const c of list) {
          if (new URL(c.url).origin === self.location.origin && "focus" in c) {
            await c.focus();
            if ("navigate" in c) await c.navigate(url.href).catch(() => null);
            return;
          }
        }
      }
      await self.clients.openWindow(url.href);
    })(),
  );
});

// 浏览器换了推送订阅（比如过期重签）：用同样的公钥重新订阅，再告诉后端。
self.addEventListener("pushsubscriptionchange", (e) => {
  e.waitUntil(
    (async () => {
      const old = e.oldSubscription;
      const opts = old?.options;
      if (!opts?.applicationServerKey) return;
      const sub = e.newSubscription || (await self.registration.pushManager.subscribe(opts));
      const json = sub.toJSON();
      await fetch("/api/v1/push/subscribe", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ endpoint: json.endpoint, keys: json.keys, lang: self.navigator.language || "" }),
      }).catch(() => null);
      if (old && old.endpoint !== sub.endpoint) {
        await fetch("/api/v1/push/unsubscribe", {
          method: "POST",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ endpoint: old.endpoint }),
        }).catch(() => null);
      }
    })(),
  );
});
