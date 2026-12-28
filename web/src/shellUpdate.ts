// 从后台或离线副本恢复时，旧脚本也能读到新版的启动信息。用页面实际加载的入口和本次构建清单核对。
const entryScript = /^\/assets\/index-[\w-]+\.js$/;
const entryStyle = /^\/assets\/index-[\w-]+\.css$/;
const lastReload = "aleph.shell.reload";

// 切换页签会卸载上传列表，文件和聊天附件仍可能在发送。
const uploads = new Set<XMLHttpRequest>();
export function trackUpload(xhr: XMLHttpRequest) {
  xhr.addEventListener("loadstart", () => uploads.add(xhr), { once: true });
  xhr.addEventListener("loadend", () => uploads.delete(xhr), { once: true });
}

export function canUpdateShell(path: string) {
  // 只在浏览页自动刷新，避免中断会话、编辑和阅读。
  return ["/", "/files", "/hosts", "/media", "/history", "/downloads"].includes(path);
}

function idle() {
  return !document.hidden && !uploads.size && canUpdateShell(location.pathname)
    && !document.querySelector('dialog[open], [role="dialog"], .sunny-chat, .shell.has-mini, input:focus, textarea:focus, [contenteditable]:focus')
    && !document.querySelector<HTMLInputElement>(".top-search input")?.value;
}

export function watchShellUpdate() {
  const script = document.querySelector('script[type="module"][src^="/assets/index-"]')?.getAttribute("src");
  const style = document.querySelector('link[rel="stylesheet"][href^="/assets/index-"]')?.getAttribute("href");
  if (!script || !entryScript.test(script)) return;

  let stopped = false;
  let checking = false;
  let timer = 0;
  const check = async () => {
    if (checking || !idle()) return;
    checking = true;
    try {
      const res = await fetch("/assets.json", { cache: "no-store", redirect: "error", signal: AbortSignal.timeout(5000) });
      if (!res.ok) return;
      const files: unknown = await res.json();
      if (!Array.isArray(files) || !files.every((p) => typeof p === "string" && p.startsWith("/assets/"))) return;
      if (!files.some((p) => entryScript.test(p)) || !files.some((p) => entryStyle.test(p))) return;
      if (files.includes(script) && (!style || files.includes(style))) return;
      // 请求期间可能切到了会话、打开了弹窗或开始了上传。反代轮换版本时也不能连续刷新。
      if (stopped || !idle() || Date.now() - Number(sessionStorage.getItem(lastReload)) < 120_000) return;
      sessionStorage.setItem(lastReload, String(Date.now()));
      location.reload();
    } catch {
      // 离线、清单不可用或不能记录刷新时间时保留现有页面，等下次回到前台再核对。
    } finally {
      checking = false;
    }
  };
  const schedule = () => {
    window.clearTimeout(timer);
    if (!document.hidden) timer = window.setTimeout(check, 200);
  };
  const restored = (event: PageTransitionEvent) => {
    if (event.persisted) schedule();
  };
  schedule();
  window.addEventListener("pageshow", restored);
  document.addEventListener("visibilitychange", schedule);
  window.addEventListener("online", schedule);
  window.addEventListener("vite:preloadError", schedule);
  return () => {
    stopped = true;
    window.clearTimeout(timer);
    window.removeEventListener("pageshow", restored);
    document.removeEventListener("visibilitychange", schedule);
    window.removeEventListener("online", schedule);
    window.removeEventListener("vite:preloadError", schedule);
  };
}
