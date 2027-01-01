// 只在创作页的隔离世界内执行。两种浏览器共用同一组页面规则。
// 不读取登录存储，不调用站点接口，不接受调用方提供的选择器或代码。
globalThis.alephCreatorStep = function (action, platform, origin, post, job, fill, embedded, tap) {
  // 嵌入页只有远程浏览器核对前景框架后才能进入，且只允许检查或填写独立短信框。
  if (location.origin !== origin || (embedded
    ? window === window.top || window.origin !== origin || platform !== "douyin" || !["view", "fill"].includes(action) || post
    : window !== window.top)) return { state: "unsupported" };
  const red = platform === "xiaohongshu";
  if (!red && platform !== "douyin") return { state: "unsupported" };
  if (post && ["fill", "view", "touch"].includes(action)) return { state: "unsupported" };
  const all = (selector) => [...document.querySelectorAll(selector)];
  const visible = (el) => {
    const rect = el.getBoundingClientRect();
    return rect.width > 0 && rect.height > 0 && el.checkVisibility({ visibilityProperty: true, opacityProperty: true });
  };
  const shown = (selector) => all(selector).filter(visible);
  const clean = (s) =>
    (s ?? "")
      .replace(/\u200b/g, "")
      .replace(/\u00a0/g, " ")
      .replace(/\r\n/g, "\n")
      .trim();
  const label = (el) => clean(el.innerText);
  const unique = (els) => (els.length === 1 ? els[0] : null);
  const disabled = (el) =>
    el.matches(":disabled, [aria-disabled=true], [class*=disabled]") || getComputedStyle(el).pointerEvents === "none";
  // 标记只在本页的隔离世界内有效。节点替换、切换登录方式、填入一次后都必须重新核对。
  const previous = globalThis.alephLoginFields;
  if (action === "view" || action === "fill" || action === "touch") {
    globalThis.alephLoginFields = {};
    globalThis.alephSMSOwner = null;
  }
  const verify = shown(
    'iframe[src*="captcha"], iframe[src*="verify"], [id*="captcha"], [class*="captcha-container"], .geetest_panel, [class*="verify-modal"], [class*="verify-dialog"]',
  );
  const dialogSelector = "dialog, [role=dialog], [aria-modal=true], .semi-modal-content, .d-modal, .el-dialog, .ant-modal-content";
  const dialogs = shown(dialogSelector);
  // 作品预览也可能使用对话框，不能因文案里有核验字样就开放画面或点击。
  const content = '[contenteditable=true], [class*="preview" i], [class*="comment" i]';
  const checks = verify.concat(dialogs.filter((el) => !el.closest(content) && !el.querySelector(content) &&
    /扫码验证|短信验证|安全验证|拖动滑块|完成验证|请进行验证/.test(label(el))));
  const width = embedded?.width ?? innerWidth, height = embedded?.height ?? innerHeight;
  const rect = (b) => ({ x: b.left / width, y: b.top / height, w: b.width / width, h: b.height / height });
  const onScreen = (b) => b.left >= 0 && b.top >= 0 && b.right <= width && b.bottom <= height;
  const freshID = () => crypto.randomUUID().replaceAll("-", "");
  const box = (left, top, right, bottom) => ({ left, top, right, bottom, width: right - left, height: bottom - top });
  const foreground = (doc, x, y) => {
    let el = doc.elementFromPoint(x, y);
    for (let depth = 0; el?.shadowRoot && depth < 4; depth++) {
      const inner = el.shadowRoot.elementFromPoint(x, y);
      if (!inner || inner === el) break;
      el = inner;
    }
    return el;
  };
  // 有些核验页把原生 label 放在输入框前面。只承认浏览器实际关联的控件，
  // 不把浮在上面的重发按钮或普通遮罩当成输入框。
  const verificationInput = (node) => {
    if (!node || node.closest("a, button, [role=button], select, textarea")) return null;
    const el = node.matches("input") ? node : node.closest("label")?.control;
    return el?.matches("input") ? el : null;
  };
  // 区号按钮可能叠在手机号输入框的左侧，发送按钮也可能叠在验证码右侧。
  // 只让本机键盘覆盖网页中能点到输入框的部分，两边仍交给网页处理。
  const editable = (el, challenge) => {
    if (!el || el.readOnly || disabled(el)) return null;
    const b = el.getBoundingClientRect();
    let center = b.left + b.width / 2;
    const { layers, dx = 0, dy = 0, bounds } = challenge ?? {};
    const y = b.top + b.height / 2;
    const hit = (x) => {
      const front = foreground(el.ownerDocument, x, y);
      return (challenge ? verificationInput(front) === el : front === el) &&
        (!layers || layers.every((layer) => layer.hit(x + dx, y + dy)));
    };
    if (challenge) {
      // 验证码框两侧可能压着图标或重发按钮。只开放命中同一控件的连续区间。
      const x = challenge.point ? challenge.point.x - dx : -1;
      const probes = [center, b.left + b.width / 4, b.left + b.width * 0.75];
      if (x >= b.left && x < b.right) probes.unshift(x);
      center = probes.find(hit);
      if (center === undefined) return null;
    } else if (!hit(center)) return null;
    const edge = (end) => {
      if (challenge) {
        const step = Math.sign(end - center) * 4;
        let inside = center;
        while (Math.abs(inside - end) > 4 && hit(inside + step)) inside += step;
        return Math.abs(inside - end) <= 4 && hit(end - Math.sign(step) * 0.5) ? end : inside;
      }
      // 外框有一圈边线，不能只检测最边上的一个像素。
      const inner = end + Math.sign(center - end) * Math.min(12, b.width / 4);
      if (hit(inner)) return end;
      let inside = center;
      end = inner;
      while (Math.abs(inside - end) > 1) {
        const mid = (inside + end) / 2;
        if (hit(mid)) inside = mid;
        else end = mid;
      }
      return inside;
    };
    const left = edge(b.left), right = edge(b.right);
    const pad = red ? 0 : Math.max(0, (44 - b.height) / 2);
    // 扩大触摸热区时不能越过核验卡片。输入框本身必须完全位于卡片内。
    const top = Math.max(bounds?.top ?? 0, b.top + dy - pad);
    const bottom = Math.min(bounds?.bottom ?? height, b.bottom + dy + pad);
    return right - left >= 16 && bottom > top ? { el, box: rect(box(left + dx, top, right + dx, bottom)) } : null;
  };
  const sameSiteForm = (el) => !el.form ||
    (!el.form.hasAttribute("action") && el.ownerDocument.defaultView.origin === origin && /^about:(?:blank|srcdoc)$/.test(el.ownerDocument.URL)) ||
    (URL.canParse(el.form.action, el.ownerDocument.baseURI) && new URL(el.form.action, el.ownerDocument.baseURI).origin === origin);
  const fillDigits = (el, kind, result) => {
    if (!/^[0-9]{1,15}$/.test(fill.digits) || (kind === "sms" && fill.digits.length > 8) ||
        (el.maxLength > 0 && fill.digits.length > el.maxLength)) return result;
    // 只替换当前输入框，绝不按回车、点击发送或代为登录。短信码在回传画面中用圆点遮住。
    if (kind === "sms") el.style.setProperty("-webkit-text-security", "disc", "important");
    const win = el.ownerDocument.defaultView;
    Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, "value").set.call(el, fill.digits);
    el.dispatchEvent(new win.Event("input", { bubbles: true }));
    el.dispatchEvent(new win.Event("change", { bubbles: true }));
    return { state: "filled" };
  };
  let modes;
  const phonePrompt = /^(?:请输入)?手机号(?:码)?$/;
  const smsPrompt = /^(?:请输入)?(?:短信)?验证码$/;
  const mode = (text) => {
    modes ??= shown("span, [role=tab]");
    return unique(modes.filter((el) => label(el) === text));
  };
  // 抖音的扫码区和表单并排显示，样式类会变化。由登录方式标签向上找唯一的小表单。
  const douyinForm = () => {
    const password = mode("密码登录");
    // 创作首页本身用 article 做容器，须同时核对并排的扫码入口和两种手机登录标签。
    if (!password || !mode("扫码登录")) return null;
    for (let el = mode("验证码登录")?.parentElement; el && el !== document.body; el = el.parentElement) {
      const b = el.getBoundingClientRect();
      if (b.width > 420 || b.height > 520) break;
      if (el.contains(password) && el.querySelector('input[type=tel][placeholder*="手机号"]') &&
          el.querySelector("input[role=combobox]") && !el.closest('[contenteditable=true], [class*="preview" i], [class*="comment" i]') &&
          !el.querySelector('input[type=file], [contenteditable=true]')) return el;
    }
    return null;
  };
  const scanHeading = (p) => {
    const heading = mode("扫码登录")?.getBoundingClientRect();
    if (heading && Math.abs(heading.top - p.top) <= 20 && heading.right < p.left && p.left - heading.right < 320) return heading;
  };
  // 只有已确认的登录页才提供取景位置。二维码仍只在画面里。
  const loginView = () => {
    const result = { state: "login" };
    if (!["view", "fill", "touch"].includes(action)) return result;
    const panel = red
      ? unique(shown(".login-container .sso-login-wrapper")) || unique(shown(".login-container .login-box-container"))
      : douyinForm();
    if (!panel) return result;
    const p = panel.getBoundingClientRect();
    if (p.width < 200 || p.height < 200 || !onScreen(p)) return result;
    const r = red ? p : box(Math.max(0, p.left - 12), Math.max(0, p.top - 12),
      Math.min(innerWidth, p.right + 12), Math.min(innerHeight, p.bottom + 12));
    result.panel = rect(r);
    if (!red) {
      const heading = scanHeading(p);
      if (!heading) return { state: "login" };
      const center = heading.left + heading.width / 2;
      const qr = box(center - 130, r.top, center + 130, Math.min(r.bottom, p.top + 288));
      if (onScreen(qr) && qr.right < r.left) result.qr = rect(qr);
    }
    const passwords = [...panel.querySelectorAll('input[type=password]')].filter(visible);
    if (passwords.length && red) return result;
    // 限定登录组件内可直接点到的短信表单。密码、遮挡、重名、第三方表单和额外核验均不支持填入。
    const fields = [...panel.querySelectorAll("input")].filter((el) => {
      if (!["text", "tel", "number"].includes(el.type) || !visible(el)) return false;
      if (!sameSiteForm(el)) return false;
      const b = el.getBoundingClientRect();
      return b.left >= r.left && b.top >= r.top && b.right <= r.right && b.bottom <= r.bottom;
    });
    const field = (rule) => unique(fields.filter((el) => rule.test(clean(el.placeholder))));
    const phone = field(phonePrompt);
    const sms = field(smsPrompt);
    // 仅在已确认的抖音双栏登录页提供切换验证码登录的入口。密码表单在远程
    // 浏览器的隔离世界内另行核验，不能复用这里的切换标记来填密码。
    if (passwords.length) {
      const password = unique(passwords);
      const tab = mode("验证码登录");
      if (action === "touch" || !result.qr || !password || !sameSiteForm(password) || !/^(?:请输入)?密码$/.test(clean(password.placeholder)) ||
          !tab || disabled(tab) || tab.closest("button, a, label, [role=button]") || !panel.contains(tab) ||
          !phone || phone.type !== "tel" || sms || phone.form !== password.form || dialogs.some((el) => !el.contains(panel))) return result;
      const target = editable(phone), secret = editable(password);
      const b = tab.getBoundingClientRect();
      if (!target || !secret || !onScreen(b) || b.bottom > phone.getBoundingClientRect().top ||
          !tab.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2))) return result;
      const old = previous?.sms_phone;
      const same = old?.tab === tab && old.panel === panel && old.phone === phone && old.password === password;
      if (action === "view") {
        const id = same ? old.id : freshID();
        globalThis.alephLoginFields.sms_phone = { tab, panel, phone, password, id, passwordBox: secret.box };
        result.sms_phone = { ...target.box, id };
      } else if (fill?.kind === "sms_phone" && same && old.id === fill.id && /^[0-9]{1,15}$/.test(fill.digits)) {
        return switchAndFillPhone(tab, panel, password);
      }
      return result;
    }
    if (!phone || (!red && (phone.type !== "tel" || sms?.type !== "tel"))) return result;
    // 只识别紧挨手机号的区号控件。列表可能挂在页面根节点，并越过原登录框底边。
    const number = phone.getBoundingClientRect();
    const trigger = unique(fields.filter((el) => {
      if (el === phone || el === sms || el.type !== "text" || disabled(el) ||
          !(red ? el.closest('[role="list"]') : el.matches('[role="combobox"]'))) return false;
      const b = el.getBoundingClientRect();
      return b.width >= 18 && b.width <= number.width / 2 && b.height >= 16 &&
        Math.abs(b.top + b.height / 2 - number.top - number.height / 2) < 5 &&
        (red ? Math.abs(b.left - number.left) < 8 : b.right <= number.left && number.left - b.right <= 48) &&
        document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2) === el;
    }));
    let dial;
    if (trigger) {
      const b = trigger.getBoundingClientRect();
      // 长列表使用虚拟滚动，筛选后可能改用普通短列表。用触发器旁边实际露出的列表定位，
      // 不依赖站点的随机类名，也不会把下方的验证码、登录按钮或整页识别为可滚动区。
      const findMenu = () => {
        for (const y of [b.bottom + 28, b.top - 28, b.bottom + 12, b.top - 12]) {
          const hit = document.elementFromPoint(b.left + b.width / 2, y);
          for (let el = hit; el && el !== document.body; el = el.parentElement) {
            const m = el.getBoundingClientRect();
            if (!onScreen(m) || m.height < 20 || m.height > 420 || m.width < b.width - 6 || m.width > r.width ||
                Math.abs(m.left - b.left) > 16 || Math.min(Math.abs(m.top - b.bottom), Math.abs(m.bottom - b.top)) >= 36 ||
                !/^(auto|scroll)$/.test(getComputedStyle(el).overflowY) ||
                el.querySelector("input, textarea, [contenteditable=true]") ||
                !el.contains(document.elementFromPoint(m.left + m.width / 2, m.top + m.height / 2))) continue;
            if (/\+\s*\d{1,4}(?!\d)/.test(label(el))) return el;
          }
        }
        return null;
      };
      const menu = findMenu();
      const list = menu?.getBoundingClientRect();
      // 筛选无结果时原站会隐藏选项，保留在已聚焦区号框里重新搜索的能力。
      const search = !trigger.readOnly && document.activeElement === trigger;
      const old = previous?.dial;
      // 虚拟列表复用节点。换页、滚动、过滤或布局变化后，旧坐标不能再选择另一项。
      const stamp = JSON.stringify([p, b, list, search, menu?.scrollTop, menu?.innerText.slice(0, 1024)]);
      const same = previous?.anchor === phone && old?.el === trigger && old.menu === menu && old.stamp === stamp;
      const id = same ? old.id : freshID();
      dial = { el: trigger, menu, stamp, id };
      const area = red ? box(b.left, number.top, b.right, number.bottom)
        : box(Math.max(p.left, b.left - 12), b.top - 11, Math.min(number.left, b.right + 24), b.bottom + 11);
      result.dial = { ...rect(area), id, search };
      // 小红书的箭头在筛选时只清空搜索词。收起菜单时只点已核实的表单留白，
      // 不碰下层的验证码、协议或登录按钮。这个坐标只在执行手势时传给浏览器进程。
      if (red && action === "touch" && (menu || search)) {
        for (const [x, y] of [[p.left + 16, p.top + 16], [p.left + 16, p.bottom - 16]]) {
          const el = document.elementFromPoint(x, y);
          if (!el || !panel.contains(el) || menu?.contains(el) || !el.matches("div,section") || getComputedStyle(el).cursor === "pointer" ||
              el.closest("a,button,label,[role=button],[onclick],[tabindex],[contenteditable=true]")) continue;
          result.dial.dismiss = { x: x / innerWidth, y: y / innerHeight };
          break;
        }
      }
      if (list) {
        result.dial.menu = rect(list);
        const left = Math.min(r.left, list.left), top = Math.min(r.top, list.top);
        result.panel = rect({ left, top, width: Math.max(r.right, list.right) - left,
          height: Math.max(r.bottom, Math.min(innerHeight, list.bottom + 4)) - top });
      }
    }
    if (action === "touch") return result;
    const targets = dial?.menu || result.dial?.search ? {} : { phone: editable(phone), sms: editable(sms) };
    if (action === "fill") {
      const kind = fill?.kind;
      if (kind === "dial") {
        if (!result.dial?.search || dial.id !== fill.id || !/^[0-9]{1,4}$/.test(fill.digits) ||
            (trigger.maxLength > 0 && fill.digits.length > trigger.maxLength)) return result;
        // 只筛选原站的区号，等本人点选，不自动选择首项。
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(trigger, fill.digits);
        trigger.dispatchEvent(new Event("input", { bubbles: true }));
        return { state: "filled" };
      }
      if (kind !== "phone" && kind !== "sms") return result;
      const el = targets[kind]?.el, old = previous?.[kind];
      if (!el || !old || old.el !== el || old.id !== fill.id || previous.anchor !== phone) return result;
      return fillDigits(el, kind, result);
    }
    globalThis.alephLoginFields.anchor = phone;
    globalThis.alephLoginFields.dial = dial;
    for (const [kind, target] of Object.entries(targets)) {
      if (!target) continue;
      const { el, box } = target;
      const old = previous?.[kind];
      const id = old?.el === el && previous.anchor === phone ? old.id : freshID();
      globalThis.alephLoginFields[kind] = { el, id };
      result[kind] = { ...box, id };
    }
    return result;
  };
  // 只点击一次登录方式标签。等待原站切换完成后，重新走前景核验和短信
  // 表单检查。任何弹窗、导航或超时都停止，不点击发送验证码或登录。
  const switchAndFillPhone = async (tab, panel, password) => {
    const changed = { state: "field_changed" };
    const url = location.href;
    const deadline = performance.now() + 1000;
    tab.click();
    // 等待期间仅看原面板内的表单变化，避免重复扫描整页和产生中间标记。
    while (performance.now() < deadline) {
      if (!tab.isConnected || !panel.contains(tab) || location.href !== url ||
          shown(dialogSelector).some((el) => !el.contains(panel))) return changed;
      // 切换时两个输入框可能分帧出现，等二者都可见再核验。
      const inputs = [...panel.querySelectorAll('input[type=tel]')].filter(visible);
      const ready = (rule) => inputs.some((el) => rule.test(clean(el.placeholder)));
      if (!visible(password) && ready(phonePrompt) && ready(smsPrompt)) {
        const view = globalThis.alephCreatorStep("view", platform, origin);
        const targets = globalThis.alephLoginFields;
        if (view.state !== "login" || !view.qr || !view.phone || !view.sms ||
            !panel.contains(targets.phone.el) || !panel.contains(targets.sms.el)) return changed;
        return globalThis.alephCreatorStep("fill", platform, origin, null, "", {
          kind: "phone", id: view.phone.id, digits: fill.digits,
        });
      }
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
    return changed;
  };
  // 小红书可能在原地把手机表单换成扫码面板，提示用普通文本，扫码后还会移除码图。
  // 限定在登录组件内判断过期和确认提示。分享码、文稿和预览不能开放截图或点击。
  const loginArea = '[class*="login" i], [id*="login" i]';
  const qrArea = '[class*="qrcode" i], [class*="qr-code" i], [class*="qr_code" i]';
  const redQR = () =>
    shown(loginArea + ", " + qrArea).some((panel) => {
      if (
        panel.closest('article, [contenteditable=true], [class*="preview" i], [class*="comment" i]') ||
        panel.querySelector('[contenteditable=true], input[type=file]')
      ) return false;
      const text = label(panel).replace(/\s+/g, "");
      if (text.length > 512) return false;
      if (/(?:扫码|扫一扫|二维码)(?:安全)?登录/.test(text)) return true;
      if (!panel.closest(loginArea)) return false;
      if (/小红书(?:App)?(?:扫码|扫一扫)|已扫码|扫码成功|手机上?确认|二维码(?:已)?(?:过期|失效)|刷新二维码/i.test(text)) return true;
      return [...panel.querySelectorAll("canvas, img, svg")].some((el) => el.closest(qrArea) && visible(el));
    });
  const login =
    /\/(login|passport|signin)(\/|$)/i.test(location.pathname) ||
    shown('input[type="password"], input[placeholder*="手机号"], .login-container, [class*="login-qrcode"], [class*="login-panel"]')
      .length ||
    (red && redQR()) ||
    shown("h1,h2,h3,[role=heading],button").some((el) =>
      /^(请先登录|登录|立即登录|扫码登录|手机登录|登录创作服务平台)$/.test(label(el)),
    );
  // 抖音扫码后可能保留原来的两栏，在前面另开身份核验。底层控件仍有尺寸，
  // 不能据此继续放大二维码，也不能拿核验窗口里的昵称当成登录账号。
  let floatingPanel;
  // 取景和识别输入框必须看到同一个扫码入口、同一层遮罩。
  const scan = !red && !embedded && login && mode("扫码登录");
  const scanBox = scan && scan.getBoundingClientRect();
  const cover = scanBox && document.elementFromPoint(scanBox.left + scanBox.width / 2, scanBox.top + scanBox.height / 2);
  const blocked = cover && !scan.contains(cover) && !cover.contains(scan);
  const coversScan = (el) => blocked && !el.contains(scan) && (el.contains(cover) ||
    (el.matches("iframe") && cover.contains(el)) ||
    (cover.matches('[class*="modal-mask"], [class*="overlay-mask"]') &&
      cover.parentElement !== document.body && cover.parentElement?.contains(el) && !cover.parentElement.contains(scan)));
  const parent = (el) => el.assignedSlot ?? el.parentElement ?? el.getRootNode().host;
  const inside = (el, selector) => {
    for (; el; el = parent(el)) if (el.matches(selector)) return true;
    return false;
  };
  const editingArea = '[contenteditable]:not([contenteditable="false" i]), [class*="preview" i], [class*="comment" i]';
  const unsafe = "article, " + editingArea;
  // 抖音可能把核验层挂在双栏登录页的 article 内。只认可同时容纳扫码入口与
  // 登录表单的这一层，不能豁免独立作品、内嵌正文或编辑区。
  const coveredLogin = () => {
    if (!scan || !blocked) return;
    const article = scan.closest("article");
    if (!article || article.parentElement?.closest(unsafe) || inside(article, editingArea) ||
        article.querySelector('input[type=file], ' + editingArea)) return;
    const form = douyinForm();
    if (!form || form.closest("article") !== article) return;
    const b = form.getBoundingClientRect();
    if (b.width >= 200 && b.height >= 200 && onScreen(b) && scanHeading(b)) return form;
  };
  const contains = (area, el) => {
    for (; el; el = parent(el)) if (el === area) return true;
    return false;
  };
  // 按实际渲染的层级核对弹窗。插槽的正文和控件都在组件外，不能漏检或计算两次。
  // 限制遍历范围，遇到无法完整核对的结构不开放输入。
  const smsScope = (root) => {
    const elements = [], parts = [];
    const range = root.ownerDocument.createRange();
    let count = 0;
    const visit = (node, depth, shadows) => {
      if (++count > 4096 || depth > 64 || shadows > 4) return false;
      if (node.nodeType === Node.TEXT_NODE && node.data.trim()) {
        range.selectNodeContents(node);
        if (range.getClientRects().length && getComputedStyle(parent(node)).visibility === "visible") parts.push(node);
      }
      if (node.nodeType !== Node.ELEMENT_NODE) return true;
      elements.push(node);
      const assigned = node.assignedNodes?.();
      const children = assigned?.length ? assigned : (node.shadowRoot ?? node).childNodes;
      for (const child of children) if (!visit(child, depth + 1, shadows + (node.shadowRoot ? 1 : 0))) return false;
      return true;
    };
    if (!visit(root, 0, 0)) return;
    const text = (area) => parts.filter((node) => contains(area, node)).map((node) => node.data).join(" ")
      .normalize("NFKC").replace(/[\u200b-\u200f\u2060\ufeff]/g, "").replace(/\s+/g, " ");
    return { elements, text };
  };
  const receiving = (text) => /短信验证|手机短信校验/.test(text) && /已发|发送|已向|接收手机|获取验证码/.test(text);
  // 只报告固定类别。提示不携带收件人、原文、坐标或页面地址。
  let smsIssue;
  // 按本人点按的位置或视口中心逐层检查同源验证框。跨源时仍由浏览器核对实际的文档。
  const smsAt = (front, point) => {
    const loginForm = inside(front, "article") ? coveredLogin() : undefined;
    const host = loginForm?.closest("article");
    const inContent = (el) => {
      for (; el; el = parent(el)) {
        if (el === loginForm || el.matches(editingArea) || (el.matches("article") && el !== host)) return true;
      }
      return false;
    };
    const layerNode = (el) => {
      const position = getComputedStyle(el).position;
      if (el.matches(dialogSelector) || position === "fixed" || checks.includes(el)) return true;
      // 非固定的核验卡片必须由本人点中，并且在扫码入口前方，不能把普通页面当成弹窗。
      if (!point || el.ownerDocument !== document || position !== "absolute" || !coversScan(el)) return false;
      const b = el.getBoundingClientRect();
      return b.width >= 200 && b.height >= 160 && b.left <= width / 2 && b.right >= width / 2 &&
        b.top <= height / 2 && b.bottom >= height / 2;
    };
    const inLayer = (el) => {
      for (; el && el !== el.ownerDocument.documentElement; el = parent(el)) if (layerNode(el)) return true;
      return false;
    };
    // 登录容器中，遮住扫码标题的可能是对话框外的遮罩。只用它核对归属，
    // 不往外扩大核验文本的范围。进入子页面前也要先核对这一层。
    const inLoginOverlay = (el) => !host || (!contains(el, loginForm) && !contains(cover, loginForm) &&
      (coversScan(el) || contains(cover, el)));
    const layers = [];
    let doc = document, dx = embedded?.x ?? 0, dy = embedded?.y ?? 0;
    let clip = box(Math.max(0, dx), Math.max(0, dy), Math.min(width, dx + innerWidth), Math.min(height, dy + innerHeight));
    // 按可见内容区裁剪，仅外框允许浏览器默认边框。实际输入框不享有容差。
    const clipped = (b) => {
      if (b.left < clip.left - 2 || b.top < clip.top - 2 || b.right > clip.right + 2 || b.bottom > clip.bottom + 2) return;
      return box(Math.max(clip.left, b.left), Math.max(clip.top, b.top), Math.min(clip.right, b.right), Math.min(clip.bottom, b.bottom));
    };
    const absolute = (b) => box(b.left + dx, b.top + dy, b.right + dx, b.bottom + dy);
    while (front?.matches("iframe")) {
      const frame = front;
      if (layers.length >= 4 || inContent(frame) || !visible(frame) ||
          (!layers.length && !embedded && (!inLayer(frame) || !inLoginOverlay(frame)))) return;
      const b = absolute(frame.getBoundingClientRect());
      if (Math.abs(b.width - frame.offsetWidth) > 1 || Math.abs(b.height - frame.offsetHeight) > 1) return;
      const style = getComputedStyle(frame);
      const x = dx, y = dy;
      layers.push({ hit: (u, v) => foreground(frame.ownerDocument, u - x, v - y) === frame });
      dx = b.left + frame.clientLeft + parseFloat(style.paddingLeft);
      dy = b.top + frame.clientTop + parseFloat(style.paddingTop);
      const w = frame.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
      const h = frame.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom);
      clip = clipped(box(dx, dy, dx + w, dy + h));
      if (!clip || clip.width < 200 || clip.height < 160) return;
      doc = frame.contentDocument;
      if (!doc) {
        if (!embedded && action === "view" && !frame.hasAttribute("srcdoc") &&
            (!frame.hasAttribute("sandbox") || frame.sandbox.contains("allow-same-origin"))) {
          globalThis.alephSMSOwner = {
            frame, viewport: { x: dx, y: dy, w, h, width, height },
            hit: (u, v) => layers.every((layer) => layer.hit(u, v)),
          };
        }
        return;
      }
      // 原站用空白文档或 srcdoc 承载面板时，location.origin 可能是 null。
      // 以浏览器实际的安全源为准，不接受隔离沙箱里的不透明文档。
      if (!doc.body || doc.defaultView.origin !== origin) return;
      front = foreground(doc, (point?.x ?? width / 2) - dx, (point?.y ?? height / 2) - dy);
      if (front === doc.documentElement) front = doc.body;
    }
    if (point && verificationInput(front)) smsIssue = "context";
    if (!front || inContent(front)) return;
    if (point) {
      front = verificationInput(front);
      if (!front || inContent(front)) return;
      if (front.getRootNode().activeElement !== front) {
        smsIssue = "focus";
        return;
      }
      smsIssue = "card";
    }
    const framed = embedded || layers.length > 0;
    if (!framed && !inLayer(front)) return;
    const result = { state: "verify" };
    // 标题、输入行和留白可能都带有弹窗类名。样式类只是线索，不能在内层截断，
    // 更不能跨过真正的对话框。取景时再从唯一输入框向上找最小的完整核验卡片。
    let root;
    for (let node = front; node && node !== doc.documentElement; node = parent(node)) {
      if (scan && contains(node, scan)) break;
      if (node.matches(dialogSelector)) {
        root = node;
        break;
      }
      if (!layerNode(node)) continue;
      const b = node.getBoundingClientRect();
      if (b.width < 200 || b.height < 160) continue;
      root = node;
      if (b.width >= width * 0.9 && b.height >= height * 0.9) break;
    }
    if (!root && !framed) return;
    root ??= doc.body;
    if (!root || (scan && contains(root, scan)) || (!framed && !inLoginOverlay(root))) return;
    const scope = smsScope(root);
    if (!scope) return;
    const otherControl = (el) => el.matches("input") && ["checkbox", "radio", "button", "submit", "reset", "image"].includes(el.type);
    const candidates = (point ? [front] : scope.elements.filter((node) => node.matches("input"))).filter((el) => {
      if (otherControl(el) || inContent(el) || !visible(el)) return false;
      const b = el.getBoundingClientRect();
      return !!point || [0.5, 0.25, 0.75].some((k) => verificationInput(foreground(doc, b.left + b.width * k, b.top + b.height / 2)) === el);
    });
    if (candidates.length !== 1) return;
    const el = candidates[0];
    // 即使另一控件在外层的同级区域或组件插槽内，也不能将两个表单当成一个。
    const ambiguous = scope.elements.some((other) => other.matches(unsafe + ", input[type=file], textarea") ||
      (other !== el && other.matches("input, iframe") && !otherControl(other) && visible(other)));
    if (ambiguous) {
      if (point) smsIssue = "ambiguous";
      return;
    }
    let card, bounds, recipient, tapOnly = false;
    // 从中心空白处找到的候选也必须遵守输入框自己的对话框边界，不能借用外层收件提示。
    for (let node = parent(el); node && node !== doc.documentElement && node !== parent(root);
      node = node.matches(dialogSelector) ? null : parent(node)) {
      const b = framed && node === doc.body ? clip : clipped(absolute(node.getBoundingClientRect()));
      const x = point?.x ?? width / 2, y = point?.y ?? height / 2;
      if (!b || b.width < 200 || b.height < 160 || (!visible(node) && !(framed && node === doc.body)) ||
          b.left > x || b.right < x || b.top > y || b.bottom < y ||
          !contains(node, el) || !(contains(node, front) || contains(front, node)) || (!framed && !inLayer(node))) continue;
      const text = scope.text(node);
      const words = text.replace(/\s/g, "");
      const confirm = /取消/.test(words) && /(?:取消(?:确认)?验证|验证取消|确认验证|下一步)/.test(words);
      const resend = /重新发送|重新获取|重发|其他验证方式|获取验证码|\d+(?:s|秒)/i.test(words);
      if (text.length > 512 || !receiving(words) || !(confirm || resend)) continue;
      // 掩码与通知文案可能分属多个元素。只比较同一卡片内唯一的掩码，绝不传出号码或原文。
      const receivers = [...text.matchAll(/(?:^|\D)((?:\+?\d{1,4}[- ]?)?\d{1,4}\s*(?:[*•●·]\s*){2,12}\d{2,4})(?!\d)/g)];
      if (receivers.length !== 1) {
        if (point) smsIssue = "recipient";
        continue;
      }
      recipient = receivers[0][1].replace(/\s/g, "");
      // 点击后独立的占位文字可能消失。没有长度或数字键盘声明时，仍须同时核实
      // 收码标题、已发送通知、唯一掩码、验证和重发操作，且稍后只接受本人点中的框。
      tapOnly = /(?:接收|输入|获取)短信验证码/.test(words) &&
        (/输入(?:\d位)?(?:短信)?验证码/.test(words) || (el.maxLength >= 4 && el.maxLength <= 8) ||
          (confirm && resend && (el.inputMode === "numeric" || /验证码已发送[至到]/.test(words))));
      card = node;
      bounds = b;
      break;
    }
    if (!card || !onScreen(bounds)) return;
    if (action !== "view" && action !== "fill") return result;
    const refused = (why) => action === "view" ? { ...result, input_unavailable: true, input_issue: why } : result;
    // 取景失败仍可在全景里操作，输入边界来自已核验的卡片，不从截图像素猜测。
    if (action === "view" && bounds.width < width * 0.8 && bounds.height < height) result.challenge = rect(bounds);
    const hint = clean(el.placeholder || el.getAttribute("aria-label")).normalize("NFKC").replace(/[\s\u200b-\u200f\u2060\ufeff]/g, "");
    if (!["text", "tel", "number"].includes(el.type) || !sameSiteForm(el) || /password|cc-|username/.test(el.autocomplete) ||
        (el.maxLength > 0 && el.maxLength < 4)) return refused("field");
    if (hint && !/^(?:(?:请)?输入)?(?:[4-8]位)?(?:手机)?(?:短信|动态)?验证码(?:\([4-8]位\))?$/.test(hint)) return refused("hint");
    const b = absolute(el.getBoundingClientRect());
    if (b.left < bounds.left || b.right > bounds.right || b.top < bounds.top || b.bottom > bounds.bottom) return refused("covered");
    const target = editable(el, { layers, dx, dy, bounds, point });
    if (!target) return refused("covered");
    const old = previous?.challenge;
    const same = old?.el === el && old.form === el.form && old.card === card && old.host === host &&
      old.loginForm === loginForm && old.recipient === recipient && old.session === embedded?.session;
    // 有的核验页把提示文字放在独立元素里。必须本人点中且聚焦唯一的短信框，
    // 不能只凭一个坐标或由网页自行聚焦的普通输入框获取填写权限。
    if (!hint && el.autocomplete !== "one-time-code") {
      if (!tapOnly || (el.autocomplete && el.autocomplete !== "off")) return refused("hint");
      if (!point || (point.id && (!same || old.id !== point.id))) {
        if (action === "view") result.input_tap = true;
        return result;
      }
    }
    if (action === "fill") {
      if (!same || fill?.kind !== "sms" || old.id !== fill.id) return result;
      return fillDigits(el, "sms", result);
    }
    const id = same ? old.id : freshID();
    globalThis.alephLoginFields.challenge = { el, form: el.form, card, host, loginForm, recipient, id, session: embedded?.session };
    result.challenge_sms = { ...target.box, id };
    return result;
  };
  const smsChallenge = (front) => {
    if (tap && (action === "view" || action === "fill")) {
      const hit = foreground(document, tap.x - (embedded?.x ?? 0), tap.y - (embedded?.y ?? 0));
      if (hit?.matches("iframe") || verificationInput(hit)) {
        const direct = smsAt(hit, tap);
        // 已点中输入框却无法确认时，不改选中心位置的另一个输入框。
        if (direct || smsIssue || globalThis.alephSMSOwner) return direct;
      }
    }
    return smsAt(front);
  };
  if (embedded) {
    if (Math.abs(innerWidth - embedded.w) > 1 || Math.abs(innerHeight - embedded.h) > 1) return { state: "unsupported" };
    const front = foreground(document, width / 2 - embedded.x, height / 2 - embedded.y);
    return smsChallenge(front === document.documentElement ? document.body : front) ?? { state: "verify", input_issue: smsIssue };
  }
  const douyinChallenge = () => {
    const front = foreground(document, innerWidth / 2, innerHeight / 2);
    if (!front || inside(front, content) || (!login && inside(front, "article"))) return;
    const sms = smsChallenge(front);
    if (sms) return sms;
    let found = false, smsPanel = false;
    let challenge;
    for (let el = front; el && el !== document.body; el = parent(el)) {
      if (scan && el.contains(scan)) break;
      const bounds = el.getBoundingClientRect();
      if (bounds.width < 200 || bounds.height < 180 || !visible(el)) continue;
      const layer = dialogs.includes(el) || el.matches("iframe") || getComputedStyle(el).position === "fixed";
      if (!layer && !blocked && !checks.includes(el)) continue;
      // 选完验证方式，悬浮卡片可能只剩昵称。位置仅用来排除身份，不能单凭它允许截图或操作。
      const fits = onScreen(bounds) && bounds.width < innerWidth * 0.8 && bounds.height < innerHeight;
      if (layer && fits) floatingPanel = el;
      if (el.querySelector('input[type=file], ' + content)) break;
      // 跨域嵌入页只看外框及它是否盖住登录区，不进入子页面读取资料。
      // 扫码标题可能在嵌入页外侧，此时遮住标题的是嵌入页所在的遮罩。
      const overScan = layer && coversScan(el);
      const text = label(el).replace(/\s+/g, "");
      if (!checks.includes(el) && !overScan) {
        if (text.length > 512 || !/选择验证方式|身份验证|身份核验|风险验证|抖音验证|安全验证|扫码验证|短信验证/.test(text)) continue;
        // 登录表单可能先于核验窗口卸载。此时只认前景弹层中成组的核验方式。
        if (!login && !(layer && (
          (/短信验证/.test(text) && /抖音验证|风险验证|选择验证方式|验证码(?:已)?发送[到至]/.test(text)) ||
          (/扫码验证/.test(text) && /扫一扫|二维码/.test(text) && el.querySelector("img, canvas, svg"))
        ))) continue;
      }
      found = true;
      // 选择方式页也有“短信验证码”几个字。只有进到收码步骤才提示输入状态。
      if (text.length <= 512 && /(?:接收|输入)短信验证码/.test(text) && /发送|已向|重发/.test(text)) smsPanel = true;
      if (fits && !challenge && (layer || checks.includes(el))) challenge = rect(bounds);
    }
    if (found) {
      const result = { state: "verify" };
      if (action === "view" && challenge) result.challenge = challenge;
      if (action === "view" && smsPanel && !globalThis.alephSMSOwner) {
        if (tap && verificationInput(foreground(document, tap.x, tap.y))) {
          result.input_unavailable = true;
          result.input_issue = smsIssue ?? "context";
        } else result.input_tap = true;
      }
      return result;
    }
  };
  if (!red) {
    const check = douyinChallenge();
    if (check) return check;
  }
  if (checks.length) return { state: "verify" };
  if (login) return loginView();
  // 仅采信平台自己的结果提示。正文出现“发布成功”或跳到管理页都不算回执。
  if (action === "receipt") {
    const markers = shown(
      '[role=alert], [role=status], .d-message, .el-message, .semi-toast, .ant-message, [class*="publish-success"], [class*="success-title"], [class*="successTitle"], .success-container, .success-tip',
    );
    const success = markers.some((el) =>
      /^(?:笔记|作品|视频|投稿)?(?:发布成功|发布成功，正在审核|已提交审核|投稿成功|提交成功|发布完成)(?:[！!。\s]|$)/.test(label(el)),
    );
    const successPage =
      (red && /^\/publish\/success(\/|$)/.test(location.pathname)) ||
      (!red && /^\/creator-micro\/content\/(publish-)?success(\/|$)/.test(location.pathname));
    return { state: success || successPage ? "success" : "waiting" };
  }
  const validName = (s) => s && s.length <= 64 && !/[\r\n\u202a-\u202e\u2066-\u2069]|^(登录|账号|用户|创作服务平台|个人中心)$/.test(s);
  const outsideContent = (el) => !floatingPanel?.contains(el) && !el.closest("main article, " + content + ", " + dialogSelector);
  let account = "";
  const home = !red && /^\/creator-micro\/home\/?$/.test(location.pathname) && shown("main.creator-home-redesign");
  if (home?.length) {
    // 新版首页的普通 name 类也用于作品、评论和推荐。只认首页头部中紧邻抖音号的当前账号，
    // 不把抖音号带出页面。核验未结束或名片尚未加载时不回退到页面中其他昵称。
    if (home.length !== 1 || dialogs.length || floatingPanel) return { state: "identity" };
    const slot = (name) => ':is([class^="' + name + '-"], [class*=" ' + name + '-"])';
    const names = [...home[0].querySelectorAll(slot("header") + " > " + slot("left") + " > " + slot("name"))]
      .filter((el) => {
        if (!visible(el) || !outsideContent(el) || !validName(label(el))) return false;
        // 只接受同一张名片的两种排版，不跨栏去其他作者或推荐作品中寻找抖音号。
        const left = el.parentElement;
        const id = unique([left, left.parentElement].flatMap((row) =>
          [...row.querySelectorAll(":scope > " + slot("unique_id"))].filter(visible)));
        return id && /^抖音号[：:]\s*\S+$/.test(label(id));
      });
    if (names.length > 1) return { state: "ambiguous" };
    if (names.length !== 1) return { state: document.readyState === "complete" ? "identity" : "loading" };
    account = label(names[0]);
  }
  const profile = [
    '.creator-header .user-name, .user-info .user-name, .user-info .name, .user-info .nickname, [class*="user-info"] [class*="name"], [class*="userInfo"] [class*="name"]',
    'header [class*="nickname"], [class*="header"] [class*="userName"], [class*="header"] [class*="user-name"], [class*="header"] [class*="nick-name"], [class*="account-info"] [class*="name"]',
    '.user-name, .user-nickname, .creator-name, .user_name, [class^="user-name-"], [class^="userName-"], [class^="nickname-"], [class^="nickName-"], [data-e2e=user-name]',
  ];
  for (const rule of profile) {
    if (account) break;
    const candidates = Array.from(
      new Set(
        shown(rule)
          .filter(outsideContent)
          .map(label)
          .filter(validName),
      ),
    );
    if (candidates.length > 1) return { state: "ambiguous" };
    if (candidates.length === 1) {
      account = candidates[0];
      break;
    }
  }
  if (!account) return { state: document.readyState === "complete" ? "identity" : "loading" };
  if (!post) return { state: "account", account };
  if (account !== post.account) return { state: "changed" };
  const composer = red
    ? /^\/publish\/publish(\/|$)/.test(location.pathname)
    : /^\/creator-micro\/content\/(upload|publish|post)(\/|$)/.test(location.pathname);
  // 扫码后可能回到创作首页。仅在交付素材之前，允许返回同一站点的固定创作页。
  if (!composer && action === "upload" && !dialogs.length) {
    return { state: "composer" };
  }
  if (!composer || dialogs.length) return { state: "waiting" };
  const video = post.media[0].type.startsWith("video/");
  const previews = () => {
    const nodes = shown(
      red
        ? ".img-preview-area .pr, .img-preview-area .img-container, .img-preview-area .upload-item, .img-preview-area .drag-item, .img-preview-area .upload-img"
        : '[class*="image-item-"], [class*="img-item-"], [class*="imageItem-"]',
    );
    // 缩略图和外面的拖动节点可能同时命中，只数最里面的一层。
    return nodes.filter((node) => !nodes.some((other) => other !== node && node.contains(other)));
  };
  if (action === "upload") {
    const desired = video ? /^(上传视频|发布视频|视频发布)$/ : /^(上传图文|发布图文|图文发布|上传图片)$/;
    const tab = unique(shown('.creator-tab, [role=tab], .semi-tabs-tab, [class^="tab-item-"]').filter((x) => desired.test(label(x))));
    if (tab && !tab.matches('[aria-selected=true], .active, .semi-tabs-tab-active, [class*="selected"], [class*="active"]')) {
      if (globalThis.alephChosen !== job) {
        globalThis.alephChosen = job;
        tab.click();
        return { state: "waiting" };
      }
    }
    if (previews().length || globalThis.alephSent === job) return { state: "unsafe" };
    const inputs = all("input[type=file]").filter((x) => {
      const accept = x.accept.toLowerCase();
      return (
        !x.disabled &&
        !x.closest('[class*="cover"], [class*="avatar"], [hidden], [aria-hidden=true]') &&
        (post.media.length === 1 || x.multiple) &&
        (video ? /video|\.mp4|\.mov/.test(accept) : /image|\.jpeg|\.jpg|\.png|\.webp/.test(accept))
      );
    });
    const input =
      unique(inputs) ||
      unique(
        inputs.filter(
          (x) => x.matches(".upload-input, .upload-btn-input, [class^=upload-btn-input]") && x.parentElement?.getClientRects().length,
        ),
      );
    return input || { state: "waiting" };
  }
  if (shown('[class*="upload-error"], .upload-fail, [class*="upload-fail-"]').length) return { state: "failed" };
  const title = unique(
    shown(
      red
        ? '.title-container input, input[placeholder*="填写标题"], input[placeholder*="输入标题"]'
        : 'input[placeholder*="作品标题"], input[placeholder*="填写标题"], input[placeholder*="输入标题"]',
    ),
  );
  const editor = unique(
    shown(
      red
        ? ".tiptap[contenteditable=true], .ql-editor[contenteditable=true], [contenteditable=true][role=textbox], .ProseMirror[contenteditable=true]"
        : '.zone-container[contenteditable=true], [contenteditable=true][role=textbox], [class*="editor"] [contenteditable=true]',
    ),
  );
  if ((!title && post.title) || (!editor && post.caption)) return { state: "waiting" };
  if (
    shown('[role=progressbar], .upload-progress, [class*="uploading-"], .upload-loading').some(
      (el) => el.getAttribute("aria-valuenow") !== "100",
    )
  )
    return { state: "waiting" };
  // 文件选择器接受素材不等于平台已经收齐，编辑和提交前都必须看到足量预览。
  if (!video && previews().length !== post.media.length) return { state: "waiting" };
  // Chromium 会把空行写成 <div><br></div>，innerText 会把占位换行重复计算。
  // 只对编辑器直接生成的段落还原边界，不折叠用户自己的空行或其他文字。
  const captionMatches = () => {
    if (clean(editor?.innerText) === clean(post.caption)) return true;
    if (!editor || !editor.querySelector(":scope > :is(div,p)")) return false;
    const lines = [];
    let inline = "";
    for (const part of editor.childNodes) {
      if (part.nodeType === Node.TEXT_NODE) {
        inline += part.nodeValue;
      } else if (part.nodeType === Node.ELEMENT_NODE && part.matches("div,p") && !part.querySelector("div,p")) {
        if (inline) lines.push(inline);
        inline = "";
        lines.push(part.childNodes.length === 1 && part.firstChild.nodeName === "BR" ? "" : part.innerText);
      } else {
        return false;
      }
    }
    if (inline) lines.push(inline);
    return clean(lines.join("\n")) === clean(post.caption);
  };
  const matches = () => clean(title?.value) === clean(post.title) && captionMatches();
  if (action === "write") {
    if (globalThis.alephWritten !== job) {
      if (title && title.maxLength > 0 && post.title.length > title.maxLength) return { state: "toolong" };
      globalThis.alephWritten = job;
      if (title) {
        title.focus();
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(title, post.title);
        title.dispatchEvent(new Event("input", { bubbles: true }));
        title.dispatchEvent(new Event("change", { bubbles: true }));
        title.blur();
      }
      if (editor && clean(editor.innerText) !== clean(post.caption)) {
        editor.focus();
        const range = document.createRange();
        range.selectNodeContents(editor);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
        if (!document.execCommand("insertText", false, post.caption)) {
          editor.textContent = post.caption;
          editor.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: post.caption }));
        }
        editor.blur();
      }
      return { state: "editing" };
    }
    if (!matches()) return { state: "mismatch" };
  }
  if (globalThis.alephWritten !== job || !matches() || globalThis.alephSent === job) return { state: "unsafe" };
  const button = unique(
    shown("button, [role=button]").filter(
      (x) => !x.closest("header, nav, [role=dialog], [contenteditable=true]") && !disabled(x) && /^发\s*布$/.test(label(x)),
    ),
  );
  if (!button) return { state: "waiting" };
  if (action === "write") return { state: "ready" };
  if (action !== "submit") return { state: "unsafe" };
  // 最后一次页面检查和点击在同一轮执行。点击以后只能读回执，永不重试点击。
  globalThis.alephSent = job;
  button.click();
  return { state: "clicked" };
};
