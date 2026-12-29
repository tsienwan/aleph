// 来自网页的消息只能检查连接、打开平台、聚焦或领取一份已确认的任务。
// 正文、账号和执行许可从同源 Aleph 单独领取，不使用网页消息里的发布指令。
(() => {
  const { site, sites, ext } = globalThis.alephConfig;
  if (location.origin !== site || window.top !== window) return;
  const active = new Set();
  const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const send = (msg) => chrome.runtime.sendMessage(msg);
  async function call(path, input) {
    const res = await fetch("/api/v1/" + path, {
      method: input ? "POST" : "GET",
      credentials: "same-origin",
      redirect: "error",
      cache: "no-store",
      headers: input ? { "Content-Type": "application/json" } : {},
      body: input ? JSON.stringify(input) : undefined,
      signal: AbortSignal.timeout(input ? 15000 : 300000),
    });
    if (!res.ok) throw new Error("请求失败");
    if (!input) return res.blob();
    return res.status === 204 ? null : res.json();
  }
  async function run({ platform, draft, job, files }) {
    const control = (action, result) => call("drafts/" + encodeURIComponent(draft) + "/publication/control", { job, action, result });
    const { post, sources } = await control("claim");
    let final = "failed";
    try {
      if (post.platform !== platform) return;
      const step = (action, extra = {}) => send({ platform, action, post, job, ...extra });
      const names = post.media.map((m, index) => String(index + 1).padStart(2, "0") + ext[m.type]);
      const blobs = [];
      // 扫码、核验或切换图文标签可能重建文档。先找到账号匹配的上传框，再分片传给隔离世界。
      // 分片尚未交给页面时才可重新暂存，交付结果未知时绝不重试。
      async function stage() {
        await send({ action: "discard", job, platform });
        for (const [index, m] of post.media.entries()) {
          const file = (blobs[index] ??= sources[index]
            ? await call("chats/files/" + encodeURIComponent(sources[index]))
            : files?.[index]);
          if (!(file instanceof Blob) || file.size !== m.size || !Object.hasOwn(ext, m.type)) return false;
          const partSize = 384 * 1024;
          for (let seq = 0; seq * partSize < file.size; seq++) {
            const b = new Uint8Array(await file.slice(seq * partSize, (seq + 1) * partSize).arrayBuffer());
            let raw = "";
            for (let i = 0; i < b.length; i += 16384) raw += String.fromCharCode(...b.subarray(i, i + 16384));
            if ((await send({ platform, job, action: "part", index, seq, data: btoa(raw) })).state !== "stored") return false;
          }
        }
        return true;
      }
      let action = "upload",
        phase = "upload",
        deadline = Date.now() + 45000;
      let stagingAttempts = 0,
        identitySince = 0;
      const waitFor = (action) => (action === "write" ? 480000 : action === "receipt" ? 40000 : 45000);
      while (Date.now() < deadline) {
        if (action === "submit") {
          await control("authorize");
          final = "unknown";
        }
        let { state } = await step(action);
        if (action === "upload" && state === "input") {
          if (++stagingAttempts > 3) {
            final = "media";
            return;
          }
          if (!(await stage())) {
            deadline = Date.now() + waitFor(action);
            await delay(900);
            continue;
          }
          await control("progress", "upload");
          deadline = Date.now() + waitFor(action);
          ({ state } = await step("upload", { names, deliver: true }));
        }
        if (action === "submit") {
          if (state !== "clicked") return;
          phase = action = "receipt";
          deadline = Date.now() + 40000;
          continue;
        }
        if (action === "receipt" && state === "success") {
          final = "success";
          return;
        }
        if (state !== "identity") identitySince = 0;
        else if (!identitySince) identitySince = Date.now();
        else if (Date.now() - identitySince >= 20000) {
          final = "identity";
          return;
        }
        if (state === "login" || state === "verify") {
          if (phase !== "verify") {
            await control("progress", "verify");
            await send({ platform, action: "focus" });
            phase = "verify";
            deadline = Date.now() + 300000;
          }
          await delay(1200);
          continue;
        }
        if (phase === "verify") {
          phase = action;
          await control("progress", phase);
          deadline = Date.now() + waitFor(action);
        }
        if (action === "upload" && state === "uploaded") {
          phase = action = "write";
          deadline = Date.now() + waitFor(action);
          await control("progress", phase);
          continue;
        }
        if (action === "write" && state === "ready") {
          action = "submit";
          continue;
        }
        if (!["waiting", "loading", "editing", "identity"].includes(state)) {
          if (action !== "receipt")
            final = ["changed", "unsupported", "mismatch", "ambiguous", "toolong", "unsafe", "media"].includes(state)
              ? state
              : "failed";
          return;
        }
        await delay(900);
      }
      if (action !== "receipt") final = "expired";
    } finally {
      await send({ action: "discard", job, platform }).catch(() => {});
      await control("finish", final);
    }
  }
  async function handle(m) {
    if (m.action === "ping") return { state: "connected" };
    if (!Object.hasOwn(sites, m.platform)) return { state: "unsupported" };
    if (m.action === "run" && /^d_[a-f0-9]{24}$/.test(m.draft) && /^send_[a-f0-9]{24}$/.test(m.job) && !active.has(m.platform)) {
      active.add(m.platform);
      run(m)
        .catch(() => {})
        .finally(() => active.delete(m.platform));
      return { state: "running" };
    }
    if (["open", "probe", "focus"].includes(m.action) && !(m.action === "open" && active.has(m.platform)))
      return send({ action: m.action, platform: m.platform });
    return { state: "unsupported" };
  }
  window.addEventListener("message", (e) => {
    if (e.origin !== site || e.source !== window || e.data?.type !== "aleph-creator-request" || typeof e.data.nonce !== "string")
      return;
    handle(e.data)
      .catch(() => ({ state: "offline" }))
      .then((result) => {
        window.postMessage({ type: "aleph-creator-response", nonce: e.data.nonce, result }, site);
      });
  });
})();
