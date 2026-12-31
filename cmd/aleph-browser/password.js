// 仅在抖音创作页顶层的隔离世界内运行。轮询会再次注入脚本，同一张表单
// 复用尚未消费的临时密钥，私钥和密码都不通过调试管道返回。
globalThis.alephPassword ??= (() => {
  const changed = { state: "field_changed" };
  const id = () => crypto.randomUUID().replaceAll("-", "");
  const label = (key) => new TextEncoder().encode("aleph/douyin/password/" + key);
  let ticket, forget, clearPassword;
  const revoke = () => {
    ticket = undefined;
    clearTimeout(forget);
  };
  const allowed = (platform, origin) => platform === "douyin" && window === window.top &&
    location.origin === origin && window.origin === origin && isSecureContext && !!crypto.subtle &&
    /^\/(?:creator-micro(?:\/(?:home|login))?|login)?\/?$/.test(location.pathname);

  // 先通过通用驱动核对扫码区、两个标签、同源表单和前景控件，再限制密码框。
  const formFor = (view) => {
    const f = globalThis.alephLoginFields?.sms_phone;
    if (!f || view.state !== "login" || !view.qr || !view.panel || view.sms_phone?.id !== f.id) return;
    const p = f.password, form = p.form;
    if (p.type !== "password" || p.autocomplete === "new-password" || p.autocomplete === "one-time-code" ||
        form !== f.phone.form || (form && (form.target && form.target !== "_self" || p.name && form.method !== "post")) ||
        p.closest("[inert], [aria-hidden=true]") || f.phone.closest("[inert], [aria-hidden=true]")) return;
    const b = p.getBoundingClientRect(), r = f.panel.getBoundingClientRect();
    if (b.left < r.left || b.right > r.right || b.bottom > r.bottom || b.top < f.phone.getBoundingClientRect().bottom) return;
    return f;
  };
  const matches = (t, f) => !!t && !!f && t.anchor === f.id && t.form === f.password.form &&
    t.href === location.href && performance.now() < t.until;

  const view = async (...args) => {
    const result = globalThis.alephCreatorStep(...args);
    const login = allowed(args[1], args[2]) && result.state === "login";
    const f = login && formFor(result);
    if (!f) {
      revoke();
      if (!login) clearPassword?.();
      return result;
    }
    if (!matches(ticket, f)) {
      revoke();
      const href = location.href;
      try {
        const pair = await crypto.subtle.generateKey({
          name: "RSA-OAEP", modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256",
        }, false, ["encrypt", "decrypt"]);
        const spki = await crypto.subtle.exportKey("spki", pair.publicKey);
        if (href !== location.href || !f.password.isConnected || !f.phone.isConnected) return result;
        ticket = { anchor: f.id, form: f.password.form, href, until: performance.now() + 120000,
          phone: id(), password: id(), key: pair.privateKey, publicKey: btoa(String.fromCharCode(...new Uint8Array(spki))) };
        forget = setTimeout(revoke, 120000);
      } catch {
        // 缺少加密能力时保留短信和扫码，不回退到明文。
        return result;
      }
    }
    result.password_phone = { ...result.sms_phone, id: ticket.phone };
    result.password = { ...f.passwordBox, id: ticket.password, public_key: ticket.publicKey };
    return result;
  };
  const replace = (el, value) => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  };

  // 远端不提供密码明文预览。禁止点击密码行的显示开关，原站若仍切换为明文，
  // 在下次绘制前清空。超时、离开页面或切换表单也清空，并通知受控表单。
  const protect = (f) => {
    const p = f.password;
    const href = location.href;
    const events = new AbortController();
    const options = { capture: true, signal: events.signal };
    const stop = () => {
      if (events.signal.aborted) return;
      events.abort();
      observer.disconnect();
      clearTimeout(timer);
      clearPassword = undefined;
      replace(p, "");
    };
    const check = () => {
      if (location.href !== href || !p.isConnected || !f.panel.contains(p) || !f.phone.isConnected ||
          p.type !== "password" || !p.getClientRects().length ||
          getComputedStyle(p).webkitTextSecurity !== "disc") stop();
    };
    const observer = new MutationObserver(check);
    p.style.setProperty("-webkit-text-security", "disc", "important");
    p.setAttribute("autocomplete", "off");
    // 也观察整块表单被替换和站内路由变化，不能只依赖页面卸载。
    observer.observe(document, { subtree: true, childList: true, attributeFilter: ["type", "style", "hidden", "class"] });
    const guard = (e) => {
      const r = p.getBoundingClientRect(), panel = f.panel.getBoundingClientRect();
      const pad = Math.max(0, (48 - r.height) / 2);
      if (e.clientX >= panel.left && e.clientX <= panel.right && e.clientY >= r.top - pad && e.clientY <= r.bottom + pad) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    for (const type of ["pointerdown", "pointerup", "mousedown", "mouseup", "click"]) window.addEventListener(type, guard, options);
    window.navigation?.addEventListener("currententrychange", check, options);
    window.addEventListener("pagehide", stop, options);
    f.tab.addEventListener("click", stop, options);
    const timer = setTimeout(stop, 120000);
    clearPassword = stop;
  };

  const fill = async (platform, origin, input) => {
    const t = ticket;
    revoke();
    if (!allowed(platform, origin) || !t || !["password_phone", "password"].includes(input.kind) ||
        (input.kind === "password" ? t.password : t.phone) !== input.id) return changed;
    const current = () => {
      const f = formFor(globalThis.alephCreatorStep("view", platform, origin));
      return allowed(platform, origin) && matches(t, f) ? f : undefined;
    };
    let bytes;
    try {
      if (!current()) return changed;
      const secret = input.kind === "password";
      if (secret) {
        const data = Uint8Array.from(atob(input.sealed), (c) => c.charCodeAt(0));
        bytes = new Uint8Array(await crypto.subtle.decrypt({ name: "RSA-OAEP", label: label(t.password) }, t.key, data));
      } else if (!/^[0-9]{1,15}$/.test(input.digits)) return changed;
      const value = secret ? new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes) : input.digits;
      if (!value || /[\0\r\n]/.test(value)) return changed;
      // 解密、清理旧值均可能使页面变化，最后一次核对与写入之间不能再异步等待。
      const previous = current();
      if (!previous) return changed;
      if (secret || previous.phone.value && previous.phone.value !== value) clearPassword?.();
      const f = current();
      if (!f) return changed;
      const el = secret ? f.password : f.phone;
      if (el.maxLength >= 0 && value.length > el.maxLength) return changed;
      globalThis.alephLoginFields = {};
      if (secret) protect(f);
      replace(el, value);
      return { state: "filled" };
    } catch {
      return changed;
    } finally {
      bytes?.fill(0);
    }
  };
  window.addEventListener("pagehide", revoke);
  return { view, fill };
})();
