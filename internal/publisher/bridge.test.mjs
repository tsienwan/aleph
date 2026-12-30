import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";

const script = readFileSync(new URL("./assets/bridge.js", import.meta.url), "utf8");
const site = "https://example.com";
const platform = "xiaohongshu";

test("抖音扩展重连保留核验窗口，只有头像时另开创作者首页", async () => {
  const script = readFileSync(new URL("./assets/worker.js", import.meta.url), "utf8");
  const upload = site + "/creator-micro/content/upload";
  const home = site + "/creator-micro/home";
  for (const [url, state, reopen, discarded] of [
    [upload, "login", false], [upload, "verify", false], [upload + "/", "identity", true],
    [home + "/", "identity", false], [site + "/creator-micro/content/post", "identity", true],
    [home, "verify", false], [home, "account", false], [home, "identity", true, true],
  ]) {
    const created = [], saved = [];
    let now = 100;
    const window = {};
    window.top = window;
    const world = {
      URL, importScripts() {},
      window, location: { origin: site }, Date: { now: () => now },
      alephCreatorStep: () => ({ state }),
      alephConfig: { site, sites: { douyin: upload }, accounts: { douyin: home } },
      chrome: {
        storage: { session: {
          get: async () => ({ "7:douyin": 8 }),
          set: async (data) => saved.push(data["7:douyin"]),
        } },
        tabs: {
          get: async () => ({ url, discarded }),
          create: async (args) => { created.push(args.url); return { id: 9 }; },
          update: () => assert.fail("不可覆盖原标签页"),
          onRemoved: { addListener() {} },
        },
        scripting: { executeScript: async ({ files, func, args }) => files ? [] : [{ result: func(...(args ?? [])) }] },
        runtime: { onMessage: { addListener() {} } },
      },
    };
    runInNewContext(script, world);
    const act = (action) => world.operate({ platform: "douyin", action }, { tab: { id: 7 } });
    const result = await act("open");
    assert.equal(result.state, "loading");
    assert.deepEqual(created, reopen ? [home] : []);
    assert.deepEqual(saved, reopen ? [9] : []);
    if (state === "verify") {
      now += 299999;
      assert.equal((await act("open")).state, "loading");
      now += 1;
      assert.equal((await act("probe")).state, "verify");
      assert.deepEqual(created, []);
      assert.equal((await act("open")).state, "loading");
      assert.deepEqual(created, [home]);
      assert.deepEqual(saved, [9]);
    }
  }
});

// 用虚拟时钟驱动实际消息桥，按顺序给出创作页的响应，所有请求止于本进程。
async function run(steps) {
  const calls = [];
  let onMessage,
    finish,
    now = 0;
  const result = new Promise((resolve) => {
    finish = resolve;
  });
  const window = {
    addEventListener: (_, cb) => {
      onMessage = cb;
    },
    postMessage: () => {},
  };
  window.top = window;
  const sendMessage = async ({ action, deliver }) => {
    if (action === "focus" || action === "discard") return {};
    calls.push(deliver ? "deliver" : action);
    return { state: action === "part" ? "stored" : (steps.shift() ?? "offline") };
  };
  const fetch = async (url, req) => {
    assert.match(url, /^\/api\/v1\/drafts\/d_[a-f0-9]+\/publication\/control$/);
    const { action, result } = JSON.parse(req.body);
    calls.push(result ? action + "/" + result : action);
    if (action === "finish") finish(result);
    if (action === "claim")
      return {
        ok: true,
        json: async () => ({ sources: [""], post: { platform, media: [{ type: "image/png", size: 1 }] } }),
      };
    return { ok: true, status: 204 };
  };
  runInNewContext(script, {
    alephConfig: { site, sites: { [platform]: site }, ext: { "image/png": ".png" } },
    location: { origin: site },
    window,
    chrome: { runtime: { sendMessage } },
    fetch,
    Blob,
    AbortSignal,
    btoa,
    Date: { now: () => now },
    setTimeout: (fn, ms) => {
      now += ms;
      queueMicrotask(fn);
    },
  });
  const data = {
    type: "aleph-creator-request",
    nonce: "test",
    action: "run",
    platform,
    job: "send_" + "a".repeat(24),
    draft: "d_" + "b".repeat(24),
    files: [new Blob(["x"])],
  };
  onMessage({ origin: site + ":8443", source: window, data });
  assert.deepEqual(calls, []);
  onMessage({ origin: site, source: window, data });
  onMessage({ origin: site, source: window, data });
  const state = await result;
  assert.equal(calls.filter((v) => v === "claim").length, 1);
  return { state, calls };
}

test("先确认账号和上传框，再暂存素材。验证后继续等待视频，点击后只核对回执", async () => {
  const { state, calls } = await run([
    "login",
    "loading",
    "input",
    "uploaded",
    "verify",
    ...Array(60).fill("waiting"),
    "ready",
    "clicked",
    "verify",
    "success",
  ]);
  assert.equal(state, "success");
  assert.ok(calls.indexOf("progress/verify") < calls.indexOf("part"));
  assert.equal(calls.filter((s) => s === "deliver").length, 1);
  assert.deepEqual(calls.slice(calls.indexOf("authorize")), [
    "authorize",
    "submit",
    "receipt",
    "progress/verify",
    "receipt",
    "finish/success",
  ]);
});

test("登录账号变更、素材交付不明时都不能点击发布", async () => {
  for (const steps of [["changed"], ["input", "offline"], ["input", "uploaded", "mismatch"]]) {
    const { calls, state } = await run(steps);
    assert.notEqual(state, "success");
    assert.ok(!calls.includes("authorize"));
    assert.ok(!calls.includes("submit"));
  }
});

test("失去回执不能再点击或自行判为成功", async () => {
  const { state, calls } = await run(["input", "uploaded", "ready", "clicked", "offline"]);
  assert.equal(state, "unknown");
  assert.equal(calls.filter((s) => s === "submit").length, 1);
});
