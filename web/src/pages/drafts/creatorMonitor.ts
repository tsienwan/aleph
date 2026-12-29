import type { BrowserReply } from "../../publication";

export type Touch = { x: number; y: number; to_x: number; to_y: number };

// 每次打开账号只管理一个页面。切换登录方式后只读取当前页，不能重新导航或重放点击。
export function creatorMonitor(
  request: (action: "probe" | "open" | Touch, signal: AbortSignal) => Promise<BrowserReply>,
  receive: (reply: BrowserReply, error?: string) => void,
) {
  let timer = 0, checks = 0, failures = 0;
  let active: AbortController | undefined;
  let stopped = false, hasFrame = false, interactive = false;
  const later = (ms: number) => {
    timer = window.setTimeout(() => void run("probe"), ms);
  };
  const run = async (action: "probe" | "open" | Touch) => {
    if (stopped) return;
    window.clearTimeout(timer);
    // 轮询可能恰好在点击前发出，迟到的旧画面不能盖住新二维码。
    active?.abort();
    active = new AbortController();
    const { signal } = active;
    const tapped = typeof action === "object";
    if (tapped) {
      interactive = false;
      receive({ state: "refreshing" });
    }
    try {
      const r = await request(action, signal);
      if (signal.aborted) return;
      failures = 0;
      const login = r.state === "login" || r.state === "verify";
      if (r.state === "loading" || r.state === "identity" || (login && hasFrame && !r.screen)) {
        interactive = false;
        if (++checks >= 16) {
          receive({ state: hasFrame ? "unrecognized" : "identity" });
          return;
        }
        // 只保留画面所占空间，不能继续点击旧页面或扫描已过期的码。
        receive({ state: hasFrame ? "refreshing" : "loading" });
        later(tapped ? 180 : hasFrame && checks < 4 ? 350 : 1100);
        return;
      }
      checks = 0;
      hasFrame = login && !!r.screen;
      interactive = hasFrame;
      receive(r);
      if (login) later(r.screen ? 2200 : 1100);
    } catch (e) {
      if (signal.aborted) return;
      interactive = false;
      const error = e as Error & { code?: string };
      if (hasFrame && ++failures <= 2 && (error.code === "network" || error.code === "browser_offline")) {
        receive({ state: "refreshing" });
        later(1100);
        return;
      }
      receive({ state: "offline" }, error.message);
    }
  };
  return {
    start(action: "open" | "probe") {
      if (stopped) return;
      if (hasFrame && !interactive) receive({ state: "refreshing" });
      checks = failures = 0;
      void run(action);
    },
    touch: (point: Touch) => {
      if (interactive) void run(point);
    },
    stop() {
      stopped = true;
      window.clearTimeout(timer);
      active?.abort();
    },
  };
}
