// 本机扩展只认安装包绑定的 Aleph 标签页，不在第三方网页安装消息入口。
importScripts("config.js");
const { site, sites, accounts } = globalThis.alephConfig;

async function operate(msg, source) {
  const { platform, action } = msg;
  if (!Object.hasOwn(sites, platform)) return { state: "unsupported" };
  const key = String(source.tab.id) + ":" + platform;
  const tabId = (await chrome.storage.session.get(key))[key];
  const origin = new URL(sites[platform]).origin;
  if (action === "open") {
    // 只复用由本标签页创建、且仍停留在同一官方创作站点的窗口。
    const tab = tabId ? await chrome.tabs.get(tabId).catch(() => null) : null;
    const openAccount = async () => {
      const created = await chrome.tabs.create({ url: accounts[platform], active: false });
      await chrome.storage.session.set({ [key]: created.id });
    };
    if (tab?.url?.startsWith(origin + "/") && !tab.pendingUrl && !tab.discarded) {
      if (platform === "douyin") {
        const { state } = await operate({ platform, action: "probe", reconnect: true }, source);
        if (state === "verify" || state === "login") return { state: "loading" };
        // 投稿页可能只有头像。另开首页核对，不覆盖用户已经在编辑的内容或过期的核验窗口。
        const path = new URL(tab.url).pathname.replace(/\/+$/, "");
        if (state === "expired" || (state === "identity" && path !== new URL(accounts[platform]).pathname)) {
          await openAccount();
          return { state: "loading" };
        }
      }
      const [probe] = await chrome.scripting
        .executeScript({
          target: { tabId, frameIds: [0] },
          func: () => !!(globalThis.alephSent || globalThis.alephUploaded),
        })
        .catch(() => []);
      // 上次在上传后中断也会留下预览。再次连接时只重置本扩展已写入过的页面。
      if (probe?.result || /\/success(?:[/?#]|$)/.test(tab.url)) await chrome.tabs.update(tabId, { url: accounts[platform] });
    } else if (!tab?.pendingUrl?.startsWith(origin + "/")) {
      await openAccount();
    }
    return { state: "loading" };
  }
  if (!tabId) return { state: "closed" };
  if (action === "focus") {
    await chrome.tabs.update(tabId, { active: true });
    return { state: "loading" };
  }
  const target = { tabId, frameIds: [0] };
  if (action !== "part") await chrome.scripting.executeScript({ target, files: ["driver.js"] });
  const [frame] = await chrome.scripting.executeScript({
    target,
    args: [origin, msg],
    func: (expected, req) => {
      if (location.origin !== expected || window !== window.top) return { state: "unsupported" };
      const { action, job, post } = req;
      if (action === "part") {
        if (!globalThis.alephFiles || globalThis.alephFiles.job !== job) {
          globalThis.alephFiles = { job, parts: [] };
        }
        const parts = globalThis.alephFiles.parts;
        parts[req.index] ??= [];
        if (parts[req.index].length !== req.seq) return { state: "failed" };
        const bytes = Uint8Array.from(atob(req.data), (c) => c.charCodeAt(0));
        parts[req.index].push(new Blob([bytes]));
        return { state: "stored" };
      }
      if (action === "discard") {
        if (globalThis.alephFiles?.job === job) delete globalThis.alephFiles;
        return { state: "closed" };
      }
      const state = globalThis.alephCreatorStep(action, req.platform, expected, post, job);
      if (req.platform === "douyin" && action === "probe") {
        // 计时只在此页面的隔离世界内有效。轮询不会重载，五分钟后主动重连才另开首页。
        if (state.state === "verify") {
          globalThis.alephVerifyAt ??= Date.now();
          if (req.reconnect && Date.now() - globalThis.alephVerifyAt >= 300000) return { state: "expired" };
        } else if (state.state === "account" || state.state === "login") delete globalThis.alephVerifyAt;
      }
      if (action !== "upload" || !(state instanceof HTMLInputElement)) return state;
      if (!req.deliver) return { state: "input" };
      const staged = globalThis.alephFiles;
      if (staged?.job !== job || staged.parts.length !== post.media.length) return { state: "media" };
      const transfer = new DataTransfer();
      for (const [index, media] of post.media.entries()) {
        const file = new File(staged.parts[index], req.names[index], { type: media.type });
        if (file.size !== media.size) return { state: "media" };
        transfer.items.add(file);
      }
      delete globalThis.alephFiles;
      if (globalThis.alephUploaded === job) return { state: "unsafe" };
      globalThis.alephUploaded = job;
      state.files = transfer.files;
      state.dispatchEvent(new Event("input", { bubbles: true }));
      state.dispatchEvent(new Event("change", { bubbles: true }));
      return { state: "uploaded" };
    },
  });
  if (action === "upload" && frame?.result?.state === "composer") {
    await chrome.tabs.update(tabId, { url: sites[platform] });
    return { state: "loading" };
  }
  return frame?.result ?? { state: "loading" };
}

chrome.runtime.onMessage.addListener((msg, source, respond) => {
  if (
    source.id !== chrome.runtime.id ||
    !source.tab ||
    source.frameId !== 0 ||
    source.origin !== site ||
    new URL(source.url).origin !== site
  )
    return false;
  operate(msg, source).then(respond, () =>
    respond({
      state: msg.action === "probe" || msg.action === "receipt" || (msg.action === "upload" && !msg.deliver) ? "loading" : "offline",
    }),
  );
  return true;
});

chrome.tabs.onRemoved.addListener(async (id) => {
  const handles = await chrome.storage.session.get(null);
  const expired = Object.keys(handles).filter((key) => key.startsWith(id + ":") || handles[key] === id);
  if (expired.length) await chrome.storage.session.remove(expired);
});
