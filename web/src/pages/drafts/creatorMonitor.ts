import type { BrowserReply, DialControl, LoginField, LoginFill, LoginRect } from "../../publication";

export type Touch = { x: number; y: number; to_x: number; to_y: number; dial?: string };

const inputIssues = new Set<NonNullable<BrowserReply["input_issue"]>>([
  "focus", "card", "recipient", "ambiguous", "context", "field", "hint", "covered", "frame",
]);

// 取景只影响显示，坐标始终基于完整视口。异常、过扁或不完整的区域退回全图。
export function loginPanel(panel: BrowserReply["panel"], verification = false) {
  if (!panel) return;
  const { x, y, w, h } = panel;
  if (![x, y, w, h].every(Number.isFinite) || x < 0 || y < 0 || w < 0.15 || h < 0.2 || x + w > 1 || y + h > 1) return;
  const ratio = (w * 1120) / (h * 800);
  // 抖音的二次核验窗口约为 3:2，初次登录仍只裁切单栏。
  if (ratio < 0.65 || ratio > (verification ? 1.8 : 1.4)) return;
  return {
    box: { aspectRatio: String(ratio), maxWidth: `min(${verification ? 492 : 410}px, ${ratio * 44}svh)` },
    image: { width: `${100 / w}%`, height: `${100 / h}%`, left: `${(-100 * x) / w}%`, top: `${(-100 * y) / h}%` },
  };
}

// 有些核验页把二维码画在全屏嵌入页正中。只由本人选择放大，保留退回全景的入口。
export function verificationCenter(panel?: LoginRect): LoginRect {
  const { x, y, w, h } = panel ?? { x: 0, y: 0, w: 1, h: 1 };
  const side = Math.min(256, w * 1120, h * 800);
  const width = side / 1120, height = side / 800;
  return { x: x + (w - width) / 2, y: y + (h - height) / 2, w: width, h: height };
}

// 位移按完整画面的宽高归一化。已取景时只在卡片中移动，不能拖出空白。
export function panVerification(view: LoginRect, panel: LoginRect | undefined, dx: number, dy: number): LoginRect {
  const { x, y, w, h } = panel ?? { x: 0, y: 0, w: 1, h: 1 };
  return {
    ...view,
    x: Math.max(x, Math.min(x + w - view.w, view.x + dx)),
    y: Math.max(y, Math.min(y + h - view.h, view.y + dy)),
  };
}

function contained(panel: LoginRect | undefined, field: LoginRect) {
  const { x, y, w, h } = field;
  return !!panel && [x, y, w, h].every(Number.isFinite) && w > 0 && h > 0 && x >= panel.x && y >= panel.y &&
    x + w <= panel.x + panel.w + 1e-6 && y + h <= panel.y + panel.h + 1e-6;
}

export function loginField(panel: LoginRect | undefined, field: LoginField | undefined) {
  if (field && /^[a-f0-9]{32}$/.test(field.id) && contained(panel, field)) return field;
}

export function inMenu(menu: LoginRect | undefined, p: { x: number; y: number }) {
  return !!menu && p.x >= menu.x && p.x < menu.x + menu.w && p.y >= menu.y && p.y < menu.y + menu.h;
}

// 按下和抬起时都核对原触点。即使列表在原位收起，旧触点也不能落到下面的登录按钮。
export function dialHit(dial: DialControl | undefined, p: { x: number; y: number }) {
  if (inMenu(dial?.menu, p)) return "option";
  return dial?.menu || dial?.search ? "outside" : "closed";
}

// 滚轮只能滚动。忽略触控板的微小惯性，在菜单内部构造非零位移，避免裁剪后被当成点击。
export function dialWheel(dial: DialControl, p: { x: number; y: number }, pixels: number, height: number): Touch | undefined {
  const m = dial.menu;
  if (!m || !inMenu(m, p) || !Number.isFinite(pixels) || !Number.isFinite(height) || height <= 0) return;
  const delta = Math.sign(pixels) * Math.min(Math.abs(pixels) / height, m.h * 0.9);
  if (Math.abs(delta) * height < 3) return;
  const y = m.y + (m.h + delta) / 2;
  return { x: p.x, y, to_x: p.x, to_y: y - delta, dial: dial.id };
}

// 点在菜单外只请求收起区号列表，不把原坐标交给底下的发送和登录按钮。
export function dialToggle(dial: DialControl): Touch {
  const x = dial.x + dial.w * (dial.menu || dial.search ? 0.85 : 0.5);
  const y = dial.y + dial.h / 2;
  return { x, y, to_x: x, to_y: y, dial: dial.id };
}

// 按手机上的实际位移判断微小抖动。把几像素的指尖偏移放大到远端桌面，可能会把点击变成拖动图片。
export function creatorTouch(
  start: { x: number; y: number },
  end: { x: number; y: number },
  rect: { width: number; height: number },
  pointer: string,
): Touch {
  const drift = Math.hypot((end.x - start.x) * rect.width, (end.y - start.y) * rect.height);
  const tap = drift <= (pointer === "touch" ? 6 : 2);
  return { x: start.x, y: start.y, to_x: tap ? start.x : end.x, to_y: tap ? start.y : end.y };
}

// 每次打开账号只管理一个页面。切换登录方式后只读取当前页，不能重新导航或重放点击。
export function creatorMonitor(
  request: (action: "probe" | "open" | Touch | LoginFill, signal: AbortSignal) => Promise<BrowserReply>,
  receive: (reply: BrowserReply, error?: string) => void,
  remote = false,
  passwordEnabled = false,
) {
  const lifetime = new AbortController();
  let timer = 0, checks = 0, failures = 0;
  let active: AbortController | undefined;
  let hasFrame = false, verifying = false, interactive = false, writing = false;
  let focusPoint: Touch | undefined;
  // 点按失败后短暂保留提示。轮询会清除远端的点按标记，不要马上又提示用户点相同位置。
  let rejected: { issue: BrowserReply["input_issue"]; panel?: LoginRect; polls: number } | undefined;
  let panel: BrowserReply["panel"];
  let fields: Pick<BrowserReply, "phone" | "sms_phone" | "password_phone" | "password" | "sms" | "dial"> = {};
  const placeholder = (state: string) => receive(panel ? { state, panel } : { state });
  const later = (ms: number, point?: Touch) => {
    timer = window.setTimeout(() => void run("probe", point), ms);
  };
  const run = async (action: "probe" | "open" | Touch, tappedField?: Touch) => {
    if (lifetime.signal.aborted || writing) return;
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
        rejected = undefined;
        interactive = false;
        if (++checks >= (outside ? 4 : 16)) {
          // 核验已结束但尚未读到账号时，应提示核对身份。登录窗口丢失则保留只读刷新入口。
          const noImage = r.state === "identity" ? hasFrame && !verifying : hasFrame || remote;
          receive({ state: outside ? "outside" : noImage ? "unrecognized" : "identity" });
          return;
        }
        // 只保留画面所占空间，不能继续点击旧页面或扫描已过期的码。
        placeholder(hasFrame ? "refreshing" : "loading");
        // 点按后的第一张截图还在生成时，只让紧接的一次只读检查核对触点，不重发操作。
        const retryPoint = verifying && r.state === "loading" && checks === 1 ? tappedField : undefined;
        later(tapped ? 180 : hasFrame && checks < 4 ? 350 : 1100, retryPoint);
        return;
      }
      checks = 0;
      hasFrame = login && !!r.screen;
      verifying = r.state === "verify";
      const region = r.state === "verify" ? r.challenge : r.panel;
      const lastPanel = panel;
      panel = hasFrame && remote && loginPanel(region, verifying) ? region : undefined;
      const prior = rejected?.panel;
      // 临时退回全景不代表换了弹窗。只在有新取景范围时比较，最多保留两次提示。
      const changed = panel && (panel.x !== prior?.x || panel.y !== prior?.y || panel.w !== prior?.w || panel.h !== prior?.h);
      if (!verifying || !hasFrame || !r.input_tap || r.challenge_sms || action !== "probe" || tappedField || changed) rejected = undefined;
      interactive = hasFrame;
      fields = {};
      const frame: BrowserReply = { state: r.state, screen: r.screen, panel };
      if (remote && r.state === "login" && r.keyboard) frame.keyboard = true;
      // 核验窗口只使用自己本帧的取景范围，不沿用下层登录区的二维码或输入热区。
      if (panel && r.detail) frame.detail = r.detail;
      if (remote && r.state === "verify" && !region && r.center_detail) frame.center_detail = r.center_detail;
      if (remote && hasFrame && verifying) {
        // 能否输入由浏览器核对的前景控件决定，和预览图能否裁切分开。
        // 服务端给了窗口范围时仍须在窗口内，异常坐标不能退回全屏。
        const viewport = { x: 0, y: 0, w: 1, h: 1 };
        const sms = (!region || contained(viewport, region)) && loginField(region ?? viewport, r.challenge_sms);
        if (sms) {
          fields.sms = sms;
          // 只有本人刚刚点中的输入框可以拉起键盘。轮询、拖动和迟到的画面都不能抢走焦点。
          if (tappedField && inMenu(sms, tappedField)) frame.focus_sms = true;
        } else if (r.input_unavailable) {
          frame.input_unavailable = true;
          const issue = r.input_issue && inputIssues.has(r.input_issue) ? r.input_issue : undefined;
          if (issue) frame.input_issue = issue;
          if (tappedField) rejected = { issue, panel: panel ?? lastPanel, polls: 2 };
        } else if (r.input_tap) {
          if (rejected) {
            frame.input_unavailable = true;
            if (rejected.issue) frame.input_issue = rejected.issue;
            if (--rejected.polls === 0) rejected = undefined;
          } else frame.input_tap = true;
        }
      }
      if (r.state === "login" && panel) {
        if (loginPanel(r.qr)) {
          frame.qr = r.qr;
          if (r.qr_detail) frame.qr_detail = r.qr_detail;
        }
        const dial = r.dial;
        if (!r.sms_phone && dial && loginField(panel, dial) && (!dial.menu || contained(panel, dial.menu))) {
          fields.dial = dial;
        }
        if (r.sms_phone) {
          // 从密码页切换的入口和普通输入框互斥，不能混用两种表单的标记。
          if (remote && r.keyboard && frame.qr && !dial && !r.phone && !r.sms) {
            const field = loginField(panel, r.sms_phone);
            if (field) fields.sms_phone = field;
            // 两种填写方式必须指向同一手机号框，密码框独立且位于其下方。
            const phone = loginField(panel, r.password_phone);
            const pass = loginField(panel, r.password);
            if (passwordEnabled && field && phone && pass && r.password &&
                field.x === phone.x && field.y === phone.y && field.w === phone.w && field.h === phone.h &&
                pass.y >= phone.y + phone.h && new Set([field.id, phone.id, pass.id]).size === 3 &&
                /^[A-Za-z0-9+/]{392}$/.test(r.password.public_key)) {
              fields.password_phone = phone;
              fields.password = { id: pass.id, x: pass.x, y: pass.y, w: pass.w, h: pass.h, public_key: r.password.public_key };
            }
          }
        } else if (!dial?.menu && !dial?.search) {
          for (const kind of ["phone", "sms"] as const) {
            const field = loginField(panel, r[kind]);
            if (field) fields[kind] = field;
          }
        }
      }
      receive(hasFrame ? { ...frame, ...fields } : r.state === "account" ? { state: r.state, account: r.account } : { state: r.state });
      if (login) later(r.screen ? 2200 : 1100);
    } catch (e) {
      if (signal.aborted) return;
      rejected = undefined;
      interactive = false;
      const error = e as Error & { code?: string };
      // 过期时只让读取画面的请求等待验证。不能在验证后用旧坐标点击新页面。
      if (tapped && error.code === "need_verify") {
        void run("probe");
        return;
      }
      if (hasFrame && ++failures <= 2 && (error.code === "network" || error.code === "browser_offline")) {
        placeholder("refreshing");
        later(1100);
        return;
      }
      receive({ state: "offline" }, error.message);
    }
  };
  const write = async (input: LoginFill | Touch) => {
    if (lifetime.signal.aborted || !interactive || writing) return false;
    const fill = "kind" in input;
    if (fill) {
      if (fields[input.kind]?.id !== input.id || (input.kind === "dial" && !fields.dial?.search)) return false;
    } else if (input.dial ? input.dial !== fields.dial?.id : !remote || !verifying) return false;
    // 核验弹窗内的点击也只更新当前一帧，避免点一次输入区就整屏闪烁。
    // 取消迟到的轮询。操作后只读一次最新页面，绝不重发点击或数字。
    writing = true;
    rejected = undefined;
    interactive = false;
    window.clearTimeout(timer);
    active?.abort();
    active = new AbortController();
    const { signal } = active;
    let ok = false;
    const verifyTap = !fill && verifying;
    focusPoint = verifyTap && !fields.sms && input.x === input.to_x && input.y === input.to_y ? input : undefined;
    // 慢连接不应让已失效的二维码一直留在屏幕上。
    if (verifyTap) timer = window.setTimeout(() => placeholder("refreshing"), 1500);
    try {
      ok = (await request(input, signal)).state === (fill ? "filled" : "loading");
    } catch {
      // 结果不明，由用户核对画面后决定是否重新输入。
      if (verifyTap && !signal.aborted) placeholder("refreshing");
    } finally {
      writing = false;
    }
    if (signal.aborted) return false;
    const tappedField = focusPoint;
    focusPoint = undefined;
    await run("probe", ok ? tappedField : undefined);
    return ok;
  };
  return {
    signal: lifetime.signal,
    start(action: "open" | "probe") {
      focusPoint = undefined;
      rejected = undefined;
      if (lifetime.signal.aborted || writing) return;
      if (hasFrame && !interactive) placeholder("refreshing");
      checks = failures = 0;
      void run(action);
    },
    touch(point: Touch) {
      if (point.dial) return write(point);
      const dial = fields.dial;
      if (dial?.menu || dial?.search) return write(dialToggle(dial));
      if (interactive && remote && verifying) return write(point);
      if (interactive) void run(point);
    },
    fill: write,
    stop() {
      focusPoint = undefined;
      lifetime.abort();
      window.clearTimeout(timer);
      active?.abort();
    },
  };
}
