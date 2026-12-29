import type { BrowserReply, LoginField, LoginFill, LoginRect } from "../../publication";

export type Touch = { x: number; y: number; to_x: number; to_y: number };

// 取景只影响显示，坐标始终基于完整视口。异常、过扁或不完整的区域退回全图。
export function loginPanel(panel: BrowserReply["panel"]) {
  if (!panel) return;
  const { x, y, w, h } = panel;
  if (![x, y, w, h].every(Number.isFinite) || x < 0 || y < 0 || w < 0.15 || h < 0.2 || x + w > 1 || y + h > 1) return;
  const ratio = (w * 1120) / (h * 800);
  if (ratio < 0.65 || ratio > 1.4) return;
  return {
    box: { aspectRatio: String(ratio), maxWidth: `min(410px, ${ratio * 44}svh)` },
    image: { width: `${100 / w}%`, height: `${100 / h}%`, left: `${(-100 * x) / w}%`, top: `${(-100 * y) / h}%` },
  };
}

export function loginField(panel: LoginRect | undefined, field: LoginField | undefined) {
  if (!panel || !field || !/^[a-f0-9]{32}$/.test(field.id)) return;
  const { x, y, w, h } = field;
  if (![x, y, w, h].every(Number.isFinite) || w <= 0 || h <= 0 || x < panel.x || y < panel.y ||
    x + w > panel.x + panel.w + 1e-6 || y + h > panel.y + panel.h + 1e-6) return;
  return field;
}

// 按手机上的实际位移判断微小抖动。把几像素的指尖偏移放大到远端桌面，可能会把点击变成拖动图片。
export function creatorTouch(
  start: { x: number; y: number },
  end: { x: number; y: number },
  rect: { width: number; height: number },
  pointer: string,
): Touch {
  const tap = pointer === "touch" && Math.hypot((end.x - start.x) * rect.width, (end.y - start.y) * rect.height) <= 6;
  return { x: start.x, y: start.y, to_x: tap ? start.x : end.x, to_y: tap ? start.y : end.y };
}

// 每次打开账号只管理一个页面。切换登录方式后只读取当前页，不能重新导航或重放点击。
export function creatorMonitor(
  request: (action: "probe" | "open" | Touch | LoginFill, signal: AbortSignal) => Promise<BrowserReply>,
  receive: (reply: BrowserReply, error?: string) => void,
  remote = false,
) {
  let timer = 0, checks = 0, failures = 0;
  let active: AbortController | undefined;
  let stopped = false, hasFrame = false, interactive = false, writing = false;
  let panel: BrowserReply["panel"];
  let fields: Pick<BrowserReply, "phone" | "sms"> = {};
  const placeholder = (state: string) => receive(panel ? { state, panel } : { state });
  const later = (ms: number) => {
    timer = window.setTimeout(() => void run("probe"), ms);
  };
  const run = async (action: "probe" | "open" | Touch) => {
    if (stopped || writing) return;
    window.clearTimeout(timer);
    // 轮询可能恰好在点击前发出，迟到的旧画面不能盖住新二维码。
    active?.abort();
    active = new AbortController();
    const { signal } = active;
    const tapped = typeof action === "object";
    if (tapped) {
      interactive = false;
      placeholder("refreshing");
    }
    try {
      const r = await request(action, signal);
      if (signal.aborted) return;
      failures = 0;
      const login = r.state === "login" || r.state === "verify";
      // 平台给出明确错误时立即停止。普通跨站跳转可能只是中间页，只读检查短暂等待。
      const outside = r.state === "outside";
      const missingFrame = login && (remote || hasFrame) && !r.screen;
      if (r.state === "loading" || r.state === "identity" || outside || missingFrame) {
        interactive = false;
        if (++checks >= (outside ? 4 : 16)) {
          const noImage = hasFrame || (remote && r.state !== "identity");
          receive({ state: outside ? "outside" : noImage ? "unrecognized" : "identity" });
          return;
        }
        // 只保留画面所占空间，不能继续点击旧页面或扫描已过期的码。
        placeholder(hasFrame ? "refreshing" : "loading");
        later(tapped ? 180 : hasFrame && checks < 4 ? 350 : 1100);
        return;
      }
      checks = 0;
      hasFrame = login && !!r.screen;
      panel = hasFrame && r.state === "login" ? r.panel : undefined;
      interactive = hasFrame;
      fields = {};
      const frame: BrowserReply = { state: r.state, screen: r.screen, panel };
      if (remote && r.state === "login" && r.keyboard) frame.keyboard = true;
      if (remote && loginPanel(panel)) {
        if (r.detail) frame.detail = r.detail;
        for (const kind of ["phone", "sms"] as const) {
          const field = loginField(panel, r[kind]);
          if (field) fields[kind] = field;
        }
      }
      receive(hasFrame ? { ...frame, ...fields } : { state: r.state, account: r.account });
      if (login) later(r.screen ? 2200 : 1100);
    } catch (e) {
      if (signal.aborted) return;
      interactive = false;
      const error = e as Error & { code?: string };
      if (hasFrame && ++failures <= 2 && (error.code === "network" || error.code === "browser_offline")) {
        placeholder("refreshing");
        later(1100);
        return;
      }
      receive({ state: "offline" }, error.message);
    }
  };
  return {
    start(action: "open" | "probe") {
      if (stopped || writing) return;
      if (hasFrame && !interactive) placeholder("refreshing");
      checks = failures = 0;
      void run(action);
    },
    touch: (point: Touch) => {
      if (interactive) void run(point);
    },
    async fill(input: LoginFill) {
      if (stopped || !interactive || writing || fields[input.kind]?.id !== input.id) return false;
      // 保留当前画面，取消迟到的轮询。无论填入的应答是否到达，都只读一次最新页面，绝不重发数字。
      writing = true;
      interactive = false;
      window.clearTimeout(timer);
      active?.abort();
      active = new AbortController();
      const { signal } = active;
      let ok = false;
      try {
        ok = (await request(input, signal)).state === "filled";
      } catch {
        // 结果不明，由用户核对画面后决定是否重新输入。
      } finally {
        writing = false;
      }
      if (signal.aborted) return false;
      await run("probe");
      return ok;
    },
    stop() {
      stopped = true;
      window.clearTimeout(timer);
      active?.abort();
    },
  };
}
