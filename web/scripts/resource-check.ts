// 只读授权不能夹带目录。确认操作要针对用户刚看到的内容，过期、被处理或提交不明时都不能再确认。
import assert from "node:assert/strict";
import { grantInput, reviewState } from "../src/resourceAccess.ts";

const draft = { name: "  星河 ", mode: "confirm", dirs: ["/视频"], limit: 3 };
assert.deepEqual(grantInput({ ...draft, mode: "search" }), { name: "星河", mode: "search", dirs: [], limit: 10 });
assert.deepEqual(grantInput({ ...draft, dirs: ["/视频", "/视频", "/图书"] }), { ...draft, name: "星河", dirs: ["/视频", "/图书"] });
for (const name of [" ", "啊".repeat(41)]) assert.equal(grantInput({ ...draft, name }), null);
assert.equal(grantInput({ ...draft, mode: "unknown" }), null);
for (const mode of ["confirm", "auto"]) {
  for (const limit of [0, 2.5, 11]) assert.equal(grantInput({ ...draft, mode, limit }), null);
  for (const dirs of [[], Array.from({ length: 11 }, (_, i) => "/" + i)]) assert.equal(grantInput({ ...draft, mode, dirs }), null);
}

const req = { id: "1", state: "pending", grant_id: "2", source: "测试索引", folder: "/电影", filename: "星河.mkv", title: "星河", name: "小禾", expires: 99, similar: false, size: 1024 };
assert.equal(reviewState(req, { ...req }, 98), "pending");
assert.equal(reviewState(req, req, 99), "stale");
assert.equal(reviewState(req, undefined, 90), "stale");
for (const key of Object.keys(req)) assert.equal(reviewState(req, { ...req, [key]: null }, 90), "stale");
for (const state of ["uncertain", "submitting"]) {
  const sent = { ...req, state };
  assert.equal(reviewState(sent, sent, 100), state);
}
assert.equal(reviewState({ ...req, state: "unknown" }, { ...req, state: "unknown" }, 95), "stale");
console.log("✓ 助手授权、请求变更、过期与重复确认检查通过");

// 新窗口只有通过来源、窗口引用、协议版本和本轮目标的全部检查，才能触发一次签发。
const { pairOrigin, pairResource, sameTarget } = await import("../src/resourcePair.ts");
const { randomBytes } = await import("node:crypto");
const panel = "https://panel.example.com";
const target = { url: panel, host: "web-1", instance: "hermes-a", profile: "" };
for (const bad of ["http://panel.example.com", panel + "/wrong", panel + "?x=1", "https://u@panel.example.com"]) assert.equal(pairOrigin(bad), "");
for (const change of [{ url: "https://test.example.com" }, { host: "web-2" }, { instance: "hermes-b" }, { profile: "writer" }]) {
  assert.equal(sameTarget(target, { ...target, ...change }), false);
}
for (const stop of ["success", "cancel", "timeout", "closed", "abort"]) {
  let receive, tick, proof, complete, signal, sent = 0, issued = 0;
  const key = "aleph_res_" + randomBytes(32).toString("base64url");
  const popup = { closed: false, postMessage(m, origin) {
    assert.equal(origin, panel);
    assert.equal(m.key, key);
    sent++;
  } };
  globalThis.location = { origin: "https://library.example.com" };
  globalThis.window = {
    open(url) {
      assert(!url.includes(key));
      proof = new URL(url).hash.slice(1);
      return popup;
    },
    setInterval(h) { tick = h; return 1; },
    clearInterval() { tick = null; },
    addEventListener(type, h) { if (type === "message") receive = h; },
    removeEventListener(type, h) { if (type === "message" && h === receive) receive = null; },
  };
  const ctl = new AbortController();
  const result = pairResource(target, "search", (s) => {
    signal = s;
    issued++;
    return new Promise((resolve) => { complete = resolve; });
  }, ctl.signal);
  const msg = (type, extra = {}, event = {}) => receive?.({ origin: panel, source: popup, data: { v: 1, proof, type: "hostower.resources." + type, ...extra }, ...event });
  await msg("ready", {}, { source: {} });
  await msg("ready", {}, { origin: location.origin });
  await msg("ready", { proof: proof + "x" });
  await msg("ready", { v: 2 });
  assert.equal(issued, 0);
  if (stop === "cancel") await msg("result", { ok: false });
  else {
    const pending = msg("ready");
    await msg("ready");
    assert.equal(issued, 1);
    if (stop === "closed") { popup.closed = true; tick(); }
    if (stop === "timeout") await msg("result", { ok: false });
    if (stop === "abort") ctl.abort();
    complete(key);
    await pending;
    await msg("result", { ok: true });
    assert(signal.aborted);
  }
  assert.equal(await result, stop === "success");
  assert.equal(sent, stop === "success" ? 1 : 0);
  assert(!receive && !tick);
}
console.log("✓ 助手目标、来源、单次配对和迟到密钥检查通过");
