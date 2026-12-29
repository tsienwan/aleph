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
  const dialogs = shown("[role=dialog], .semi-modal-content, .d-modal, .el-dialog, .ant-modal-content");
  if (verify.length || dialogs.some((el) => /扫码验证|短信验证|安全验证|拖动滑块|完成验证|请进行验证/.test(label(el)))) {
    return { state: "verify" };
  }
  // 只有已确认的登录页才提供取景位置。二维码仍只在画面里。
  const loginView = () => {
    const result = { state: "login" };
    if (!red || (action !== "view" && action !== "fill")) return result;
    const panel = unique(shown(".login-container .sso-login-wrapper")) || unique(shown(".login-container .login-box-container"));
    if (!panel) return result;
    const r = panel.getBoundingClientRect();
    if (r.width < 200 || r.height < 200 || r.left < 0 || r.top < 0 || r.right > innerWidth || r.bottom > innerHeight) return result;
    const rect = (b) => ({ x: b.left / innerWidth, y: b.top / innerHeight, w: b.width / innerWidth, h: b.height / innerHeight });
    result.panel = rect(r);
    // 限定小红书登录组件内可直接点到的短信表单。密码、遮挡、重名、第三方表单和额外核验均不支持填入。
    const fields = [...panel.querySelectorAll("input")].filter((el) => {
      if (!["text", "tel", "number"].includes(el.type) || !visible(el)) return false;
      if (el.form && (!URL.canParse(el.form.action, location.href) || new URL(el.form.action, location.href).origin !== origin)) return false;
      const b = el.getBoundingClientRect();
      return b.left >= r.left && b.top >= r.top && b.right <= r.right && b.bottom <= r.bottom;
    });
    const field = (rule) => unique(fields.filter((el) => rule.test(clean(el.placeholder))));
    const phone = field(/^(?:请输入)?手机号(?:码)?$/);
    const sms = field(/^(?:请输入)?(?:短信)?验证码$/);
    if (!phone) return result;
    // 发送短信后平台可能锁定手机号，此时仅验证码仍可填写。
    const editable = (el) => {
      if (!el || el.readOnly || disabled(el)) return null;
      const b = el.getBoundingClientRect();
      return document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2) === el ? el : null;
    };
    const targets = { phone: editable(phone), sms: editable(sms) };
    if (action === "fill") {
      const kind = fill?.kind;
      if (kind !== "phone" && kind !== "sms") return result;
      const el = targets[kind], old = previous?.[kind];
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
    for (const [kind, el] of Object.entries(targets)) {
      if (!el) continue;
      const old = previous?.[kind];
      const id = old?.el === el && previous.anchor === phone ? old.id : crypto.randomUUID().replaceAll("-", "");
      globalThis.alephLoginFields[kind] = { el, id };
      result[kind] = { ...rect(el.getBoundingClientRect()), id };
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
  if (
    /\/(login|passport|signin)(\/|$)/i.test(location.pathname) ||
    shown('input[type="password"], input[placeholder*="手机号"], .login-container, [class*="login-qrcode"], [class*="login-panel"]')
      .length ||
    (red && redQR()) ||
    shown("h1,h2,h3,[role=heading],button").some((el) =>
      /^(请先登录|登录|立即登录|扫码登录|手机登录|登录创作服务平台)$/.test(label(el)),
    )
  ) {
    return loginView();
  }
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
          .filter((el) => !el.closest('main article,[contenteditable=true], [role=dialog], [class*="comment"], [class*="preview"]'))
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
