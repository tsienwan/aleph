// 只在创作页的隔离世界内执行。两种浏览器共用同一组页面规则。
// 不读取登录存储，不调用站点接口，不接受调用方提供的选择器或代码。
globalThis.alephCreatorStep = function (action, platform, origin, post, job, fill) {
  if (location.origin !== origin || window !== window.top) return { state: "unsupported" };
  const red = platform === "xiaohongshu";
  if (!red && platform !== "douyin") return { state: "unsupported" };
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
  if (action === "view" || action === "fill" || action === "touch") globalThis.alephLoginFields = {};
  const verify = shown(
    'iframe[src*="captcha"], iframe[src*="verify"], [id*="captcha"], [class*="captcha-container"], .geetest_panel, [class*="verify-modal"], [class*="verify-dialog"]',
  );
  const dialogSelector = "dialog, [role=dialog], [aria-modal=true], .semi-modal-content, .d-modal, .el-dialog, .ant-modal-content";
  const dialogs = shown(dialogSelector);
  // 作品预览也可能使用对话框，不能因文案里有核验字样就开放画面或点击。
  const content = '[contenteditable=true], [class*="preview" i], [class*="comment" i]';
  const checks = verify.concat(dialogs.filter((el) => !el.closest(content) && !el.querySelector(content) &&
    /扫码验证|短信验证|安全验证|拖动滑块|完成验证|请进行验证/.test(label(el))));
  const rect = (b) => ({ x: b.left / innerWidth, y: b.top / innerHeight, w: b.width / innerWidth, h: b.height / innerHeight });
  const onScreen = (b) => b.left >= 0 && b.top >= 0 && b.right <= innerWidth && b.bottom <= innerHeight;
  let modes;
  const mode = (text) => {
    modes ??= shown("span, [role=tab]");
    return unique(modes.filter((el) => label(el) === text));
  };
  // 只有已确认的登录页才提供取景位置。二维码仍只在画面里。
  const loginView = () => {
    const result = { state: "login" };
    if (!["view", "fill", "touch"].includes(action)) return result;
    const box = (left, top, right, bottom) => ({ left, top, right, bottom, width: right - left, height: bottom - top });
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
      const heading = mode("扫码登录")?.getBoundingClientRect();
      if (!heading || Math.abs(heading.top - p.top) > 20 || heading.right >= p.left || p.left - heading.right >= 320) return { state: "login" };
      const center = heading.left + heading.width / 2;
      const qr = box(center - 130, r.top, center + 130, Math.min(r.bottom, p.top + 288));
      if (onScreen(qr) && qr.right < r.left) result.qr = rect(qr);
    }
    // 切到密码登录时仍可查看和切回，绝不向密码表单提供输入能力。
    if ([...panel.querySelectorAll('input[type=password]')].some(visible)) return result;
    // 限定登录组件内可直接点到的短信表单。密码、遮挡、重名、第三方表单和额外核验均不支持填入。
    const fields = [...panel.querySelectorAll("input")].filter((el) => {
      if (!["text", "tel", "number"].includes(el.type) || !visible(el)) return false;
      if (el.form && (!URL.canParse(el.form.action, location.href) || new URL(el.form.action, location.href).origin !== origin)) return false;
      const b = el.getBoundingClientRect();
      return b.left >= r.left && b.top >= r.top && b.right <= r.right && b.bottom <= r.bottom;
    });
    const field = (rule) => unique(fields.filter((el) => rule.test(clean(el.placeholder))));
    const phone = field(/^(?:请输入)?手机号(?:码)?$/);
    const sms = field(/^(?:请输入)?(?:短信)?验证码$/);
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
    const freshID = () => crypto.randomUUID().replaceAll("-", "");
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
    // 区号按钮可能叠在手机号输入框的左侧，发送按钮也可能叠在验证码右侧。
    // 只让本机键盘覆盖网页中能点到输入框的部分，两边仍交给网页处理。
    const editable = (el) => {
      if (!el || el.readOnly || disabled(el)) return null;
      const b = el.getBoundingClientRect();
      const center = b.left + b.width / 2;
      const hit = (x) => document.elementFromPoint(x, b.top + b.height / 2) === el;
      if (!hit(center)) return null;
      const edge = (end) => {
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
      return right - left >= 16 ? { el, box: rect(box(left, b.top - pad, right, b.bottom + pad)) } : null;
    };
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
      if (!el || !old || old.el !== el || old.id !== fill.id || previous.anchor !== phone ||
          !/^[0-9]{1,15}$/.test(fill.digits) || (kind === "sms" && fill.digits.length > 8) ||
          (el.maxLength > 0 && fill.digits.length > el.maxLength)) return result;
      // 只替换当前输入框，绝不按回车、点击发送或代为登录。短信码在回传画面中用圆点遮住。
      if (kind === "sms") el.style.setProperty("-webkit-text-security", "disc", "important");
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(el, fill.digits);
      el.dispatchEvent(new Event("input", { bubbles: true }));
      el.dispatchEvent(new Event("change", { bubbles: true }));
      return { state: "filled" };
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
  const douyinChallenge = () => {
    const front = document.elementFromPoint(innerWidth / 2, innerHeight / 2);
    if (!front || front.closest(content) || (!login && front.closest("article"))) return;
    const scan = login && mode("扫码登录");
    const b = scan && scan.getBoundingClientRect();
    const cover = b && document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
    const blocked = cover && !scan.contains(cover) && !cover.contains(scan);
    let found = false;
    let challenge;
    for (let el = front; el && el !== document.body; el = el.parentElement) {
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
      const overScan = blocked && layer && (el.contains(cover) || (el.matches("iframe") && cover.contains(el)));
      if (!checks.includes(el) && !overScan) {
        const text = label(el).replace(/\s+/g, "");
        if (text.length > 512 || !/选择验证方式|身份验证|身份核验|风险验证|抖音验证|安全验证/.test(text)) continue;
        // 登录表单可能先于核验窗口卸载。此时只认前景弹层中成组的核验方式。
        if (!login && !(layer && /短信验证/.test(text) && /抖音验证|风险验证|选择验证方式/.test(text))) continue;
      }
      found = true;
      if (fits) challenge = rect(bounds);
    }
    if (found) return action === "view" && challenge ? { state: "verify", challenge } : { state: "verify" };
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
  const profile = [
    '.creator-header .user-name, .user-info .user-name, .user-info .name, .user-info .nickname, [class*="user-info"] [class*="name"], [class*="userInfo"] [class*="name"]',
    'header [class*="nickname"], [class*="header"] [class*="userName"], [class*="header"] [class*="user-name"], [class*="header"] [class*="nick-name"], [class*="account-info"] [class*="name"]',
    '.user-name, .user-nickname, .creator-name, .user_name, [class^="user-name-"], [class^="userName-"], [class^="nickname-"], [class^="nickName-"], [data-e2e=user-name]',
  ];
  let account = "";
  for (const rule of profile) {
    const candidates = Array.from(
      new Set(
        shown(rule)
          .filter((el) => !floatingPanel?.contains(el) && !el.closest("main article, " + content + ", " + dialogSelector))
          .map(label)
          .filter((s) => s && s.length <= 64 && !/[\r\n\u202a-\u202e\u2066-\u2069]|^(登录|账号|用户|创作服务平台|个人中心)$/.test(s)),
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
