import { LoaderCircle, Maximize2, Minimize2, QrCode, Smartphone, ZoomIn, ZoomOut } from "lucide-react";
import { useEffect, useEffectEvent, useId, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { t } from "../../i18n";
import type { BrowserReply, LoginFill, LoginRect } from "../../publication";
import { sealLoginPassword } from "./creatorPassword";
import { creatorTouch, dialHit, dialToggle, dialWheel, inMenu, loginPanel, panVerification, verificationCenter, type Touch } from "./creatorMonitor";

type Field = Pick<LoginFill, "kind" | "id">;
const verificationIssue = (issue: BrowserReply["input_issue"]) => {
  if (issue === "focus") return t("输入框没有获得焦点，请点验证码框左侧。");
  if (issue === "card") return t("无法确认短信窗口，请返回平台重新选择短信验证。");
  if (issue === "recipient") return t("无法确认收件号码，请改用其他验证方式。");
  if (issue === "ambiguous") return t("无法确定唯一的验证码框，请改用其他验证方式。");
  if (issue === "context") return t("无法确认这是登录窗口，请在画面中返回并重新选择短信验证。");
  if (issue === "field") return t("此输入框不支持填写短信验证码，请改用其他验证方式。");
  if (issue === "hint") return t("未识别到短信验证码提示，请在画面中重新选择短信验证。");
  if (issue === "covered") return t("输入框被遮挡或不可编辑，请等窗口就绪后再点。");
  if (issue === "frame") return t("当前核验页只支持查看和点按，无法填入验证码。");
  return t("无法核实验证码框，请在平台上选择其他验证方式。");
};
const label = (kind: Field["kind"]) => {
  if (kind === "sms_phone") return t("手机号（验证码登录）");
  if (kind === "password") return t("抖音登录密码");
  if (kind === "dial") return t("搜索区号");
  return kind === "sms" ? t("短信验证码") : t("手机号");
};
const place = (r: LoginRect) => ({
  left: r.x * 100 + "%", top: r.y * 100 + "%", width: r.w * 100 + "%", height: r.h * 100 + "%",
});
const unit = (v: number) => Math.max(0, Math.min(0.9999, v));
const digitsFor = (raw: string, kind: Field["kind"]) =>
  raw.normalize("NFKC").replace(/\D/g, "").slice(0, kind === "dial" ? 4 : kind === "sms" ? 8 : 15);
// 高清图、全景图和输入框共享同一个虚拟桌面，切换清晰度不会改变手势位置。
function point(e: { clientX: number; clientY: number }, rect: DOMRect) {
  return { x: unit((e.clientX - rect.left) / rect.width), y: unit((e.clientY - rect.top) / rect.height) };
}

// 放大后只平移本地画面。和远端的点击、滑块手势分开，避免找二维码时误操作平台。
function VerificationZoom({ reply, center }: { reply: BrowserReply; center: LoginRect }) {
  const [view, setView] = useState(center);
  const viewport = useRef<HTMLDivElement>(null);
  const drag = useRef<{ id: number; x: number; y: number; view: LoginRect } | null>(null);
  const endDrag = (e: { pointerId: number }) => {
    if (drag.current?.id === e.pointerId) drag.current = null;
  };
  useEffect(() => {
    viewport.current?.focus({ preventScroll: true });
  }, []);
  const centered = view.x === center.x && view.y === center.y;
  // 无损中央图只覆盖原始取景区。移出后改用全景图，不能把中央图贴到别的位置。
  const detail = reply.panel ? reply.detail : centered && reply.center_detail;
  return (
    <div ref={viewport} className="creator-desktop creator-zoom" style={loginPanel(view, true)?.image}
      role="group" aria-label={t("拖动查看二维码，还原后可操作平台。")} tabIndex={0}
      onPointerDown={(e) => {
        if (!e.isPrimary || e.button !== 0) return;
        drag.current = { id: e.pointerId, x: e.clientX, y: e.clientY, view };
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        const from = drag.current;
        if (from?.id !== e.pointerId) return;
        const { width, height } = e.currentTarget.getBoundingClientRect();
        if (width && height) setView(panVerification(from.view, reply.panel, (from.x - e.clientX) / width, (from.y - e.clientY) / height));
      }}
      onPointerUp={endDrag} onPointerCancel={endDrag} onLostPointerCapture={endDrag}
      onKeyDown={(e) => {
        const dx = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
        const dy = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
        if (!dx && !dy) return;
        e.preventDefault();
        e.stopPropagation();
        setView((current) => panVerification(current, reply.panel, dx * current.w / 4, dy * current.h / 4));
      }}>
      <img draggable={false} alt={t("创作页登录与验证画面")} style={detail ? place(reply.panel ?? center) : undefined}
        src={detail ? "data:image/png;base64," + detail : "data:image/jpeg;base64," + reply.screen} />
    </div>
  );
}

export function VerificationScreen({ reply, touch, fill, disabled }: {
  reply: BrowserReply;
  touch: (pos: Touch) => Promise<boolean> | undefined;
  fill?: (value: LoginFill) => Promise<boolean>;
  disabled: boolean;
}) {
  const start = useRef<{
    x: number; y: number; id: number; dial?: string; hit: ReturnType<typeof dialHit>;
    state: string; bounds: DOMRect;
  } | null>(null);
  const busy = useRef(false);
  const desktop = useRef<HTMLDivElement>(null);
  const [fullFor, setFullFor] = useState<"login" | "verify" | null>(null);
  const [showQR, setShowQR] = useState(false);
  const [zoom, setZoom] = useState(false);
  const [edit, setEdit] = useState<Field | null>(null);
  const [ready, setReady] = useState(false);
  const [tooLong, setTooLong] = useState(false);
  const secretEpoch = useRef(0);
  const [writing, setWriting] = useState(false);
  const [failed, setFailed] = useState<"fill" | "touch" | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const passwordNote = useId();
  const focusedReply = useRef<BrowserReply | null>(null);
  const login = reply.state === "login";
  const refreshing = reply.state === "refreshing";
  const full = fullFor && (refreshing || fullFor === reply.state);
  const qr = login && !full && showQR && !!reply.qr;
  const region = qr ? reply.qr : reply.panel;
  const verify = reply.state === "verify";
  const crop = loginPanel(region, verify || refreshing);
  const center = (verify || (refreshing && zoom)) && !reply.sms && !reply.input_tap && (!region || (crop && region.w * 1120 > 300))
    ? verificationCenter(region) : undefined;
  const zoomPanel = center && loginPanel(center, true);
  const canZoom = !!zoomPanel && !!reply.screen;
  const enlarged = !!zoomPanel && zoom;
  const panel = enlarged ? zoomPanel : full ? undefined : crop;
  const detail = panel && (qr ? reply.qr_detail : reply.detail);
  const dial = login && !qr && fill && !disabled && reply.screen ? reply.dial : undefined;
  const open = !!(dial?.menu || dial?.search);
  const canEdit = !qr && !!fill && !!(login ? crop && (reply.phone || reply.sms_phone || reply.sms || dial?.search) : verify && reply.sms)
    && !disabled && !!reply.screen;
  const current = canEdit && edit && (login || edit.kind === "sms") && reply[edit.kind]?.id === edit.id &&
    (edit.kind !== "dial" || dial?.search) ? edit : null;
  useEffect(() => {
    if (!refreshing && !canZoom) setZoom(false);
  }, [refreshing, canZoom]);
  useEffect(() => {
    if (!refreshing && !full) setFullFor(null);
    if (verify) setShowQR(false);
  }, [verify, refreshing, full]);
  useEffect(() => {
    setFailed(null);
  }, [reply.state, enlarged, qr]);
  useEffect(() => {
    if (!reply.focus_sms) {
      focusedReply.current = null;
      return;
    }
    if (focusedReply.current === reply) return;
    focusedReply.current = reply;
    if (!reply.sms || !verify || !canEdit || document.hidden) return;
    setReady(false);
    setFailed(null);
    setEdit({ kind: "sms", id: reply.sms.id });
  }, [reply, verify, canEdit]);
  // 同一帧内连续收到的滚轮、点按和回车也必须互斥，避免迟到的操作提前解锁。
  const write = async (kind: "fill" | "touch", send: () => Promise<boolean> | undefined) => {
    if (busy.current || disabled) return;
    busy.current = true;
    start.current = null;
    setFailed(null);
    try {
      const pending = send();
      if (!pending) return;
      setWriting(true);
      if (!(await pending)) setFailed(kind);
    } finally {
      busy.current = false;
      setWriting(false);
    }
  };
  const gesture = (pos: Touch) => {
    if (!current) void write("touch", () => touch(pos));
  };
  const menuID = !current && dial?.menu ? dial.id : undefined;
  const overMenu = useEffectEvent((p: { x: number; y: number }) => inMenu(dial?.menu, p));
  const scrollMenu = useEffectEvent((id: string, p: { x: number; y: number }, pixels: number, height: number) => {
    if (!dial || menuID !== id) return;
    const pos = dialWheel(dial, p, pixels, height);
    if (pos) gesture(pos);
  });
  useEffect(() => {
    const el = desktop.current;
    if (!el || !menuID) return;
    // 触控板一次滑动可能分成几十个小滚轮事件，合并一小段位移再发给当前列表。
    let timer = 0, dy = 0;
    const wheel = (event: WheelEvent) => {
      const bounds = el.getBoundingClientRect();
      const p = point(event, bounds);
      if (!overMenu(p) || !event.deltaY || event.ctrlKey) return;
      event.preventDefault();
      if (busy.current || writing) return;
      const step = event.deltaMode === 0 ? 1 : event.deltaMode === 1 ? 32 : bounds.height;
      dy += event.deltaY * step;
      if (timer) return;
      timer = window.setTimeout(() => {
        timer = 0;
        scrollMenu(menuID, p, dy, bounds.height);
        dy = 0;
      }, 48);
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      window.clearTimeout(timer);
      el.removeEventListener("wheel", wheel);
    };
  }, [menuID, full, writing]);
  const cancelInput = () => {
    if (input.current) input.current.value = "";
    setEdit(null);
  };
  useEffect(() => {
    if (edit && !current) cancelInput();
  }, [edit, current]);
  useEffect(() => {
    const clear = () => {
      secretEpoch.current++;
      cancelInput();
    };
    document.addEventListener("visibilitychange", clear);
    window.addEventListener("pagehide", clear);
    return () => {
      secretEpoch.current++;
      document.removeEventListener("visibilitychange", clear);
      window.removeEventListener("pagehide", clear);
    };
  }, [reply.password?.id]);
  const select = (field: Field) => {
    if (busy.current || disabled) return;
    // iOS 需要在本人点击的同一轮事件内聚焦，不能等远端返回截图后再弹键盘。
    flushSync(() => {
      setReady(false);
      setTooLong(false);
      setFailed(null);
      setEdit(field);
    });
    input.current?.focus();
  };
  const submit = async (switchToSMS = false) => {
    const el = input.current;
    if (!el || !current || !fill || busy.current || disabled || !el.value) return;
    if (current.kind === "password") {
      const field = reply.password;
      if (!field || field.id !== current.id || tooLong || document.hidden) return;
      const epoch = secretEpoch.current;
      const encrypted = sealLoginPassword(field, el.value);
      el.value = "";
      setEdit(null);
      await write("fill", async () => {
        try {
          const payload = await encrypted;
          if (epoch !== secretEpoch.current || document.hidden) return false;
          return await fill(payload);
        } catch {
          return false;
        }
      });
      return;
    }
    const digits = digitsFor(el.value, current.kind);
    if (!digits) return;
    const payload: LoginFill = switchToSMS && current.kind === "password_phone" && reply.sms_phone
      ? { kind: "sms_phone", id: reply.sms_phone.id, digits }
      : { kind: current.kind, id: current.id, digits };
    el.value = "";
    setEdit(null);
    await write("fill", () => fill(payload));
  };
  return (
    <div className="creator-screen">
      <div className={current ? "creator-viewport creator-editing" : "creator-viewport"} style={panel?.box} aria-busy={writing || !reply.screen}>
        {reply.screen && enlarged && center ? (
          <VerificationZoom key={JSON.stringify(region ?? null)} reply={reply} center={center} />
        ) : reply.screen ? (
          <div ref={desktop} className="creator-desktop" style={panel?.image}>
            <img
              style={detail && region ? place(region) : undefined}
              src={detail ? "data:image/png;base64," + detail : "data:image/jpeg;base64," + reply.screen}
              draggable={false}
              alt={t("创作页登录与验证画面")}
              onPointerDown={(e) => {
                if (e.isPrimary && e.button === 0 && !busy.current && !disabled && !current) {
                  const bounds = desktop.current!.getBoundingClientRect();
                  const p = point(e, bounds);
                  start.current = { ...p, id: e.pointerId, dial: dial?.id, hit: dialHit(dial, p), state: reply.state, bounds };
                  e.currentTarget.setPointerCapture(e.pointerId);
                }
              }}
              onLostPointerCapture={() => { start.current = null; }}
              onPointerUp={(e) => {
                if (start.current?.id !== e.pointerId) return;
                const from = start.current;
                start.current = null;
                // 按住期间轮询可能把扫码区切成核验窗口，旧手势不得落到新选项上。
                const bounds = desktop.current!.getBoundingClientRect();
                if (from.state !== reply.state || from.bounds.left !== bounds.left || from.bounds.top !== bounds.top ||
                  from.bounds.width !== bounds.width || from.bounds.height !== bounds.height) return;
                if (from.dial !== dial?.id || from.hit !== dialHit(dial, from)) return;
                if (from.hit === "outside" && dial) return gesture(dialToggle(dial));
                const pos = creatorTouch(from, point(e, bounds), bounds, e.pointerType);
                if (from.hit === "option") pos.dial = from.dial;
                void gesture(pos);
              }}
            />
            {canEdit && !current && !writing && (["phone", "sms_phone", "password_phone", "password", "sms"] as const).map((kind) => {
              if (kind === "sms_phone" && reply.password_phone) return null;
              const field = login || kind === "sms" ? reply[kind] : undefined;
              return field && (
                <button key={field.id} type="button" className="creator-field" style={place(field)} aria-label={label(kind)}
                  onClick={() => select({ kind, id: field.id })} />
              );
            })}
            {dial && !current && (
              <button type="button" className="creator-field creator-dial" style={place(dial)} disabled={writing}
                aria-label={t("手机区号")} aria-expanded={open} onClick={() => void gesture(dialToggle(dial))} />
            )}
          </div>
        ) : (
          <div className="creator-screen-wait" role="status">
            <LoaderCircle className="spin" size={24} aria-hidden />
            {t("正在更新登录画面…")}
          </div>
        )}
      </div>
      {current && (
        <div className="creator-input" data-keyboard-group="" role="group" aria-label={label(current.kind)}>
          <label className="field">
            <span>{label(current.kind)}</span>
            {current.kind === "password" && (
              <small id={passwordNote} className="set-note" role="status">
                {tooLong ? t("密码不能超过 190 个字节。") : t("密码将填入远程抖音页面。仅在信任这台服务器时使用。")}
              </small>
            )}
            <input key={current.id} ref={input} autoFocus type={current.kind === "sms" || current.kind === "password" ? "password" : "tel"}
              aria-label={label(current.kind)} aria-describedby={current.kind === "password" ? passwordNote : undefined}
              inputMode={current.kind === "password" ? "text" : "numeric"} autoComplete={current.kind === "sms" ? "one-time-code" : "off"}
              enterKeyHint="done" dir="ltr"
              autoCapitalize="none" autoCorrect="off" spellCheck={false}
              onChange={(e) => {
                const el = e.currentTarget;
                if (current.kind === "password") {
                  const length = new TextEncoder().encode(el.value).length;
                  setTooLong(length > 190);
                  setReady(length > 0 && length <= 190);
                  return;
                }
                el.value = digitsFor(el.value, current.kind);
                setReady(!!el.value);
              }}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || (e.key !== "Enter" && e.key !== "Escape")) return;
                e.preventDefault();
                e.stopPropagation();
                if (e.key === "Enter") void submit();
                else cancelInput();
              }} />
          </label>
          <button type="button" className="btn btn-soft" onClick={cancelInput}>{t("取消")}</button>
          <button type="button" className="btn btn-primary" disabled={!ready} onClick={() => void submit()}>
            {current.kind === "dial" ? t("搜索") : current.kind === "sms_phone" ? t("切换并填入") : t("填入")}
          </button>
          {current.kind === "password_phone" && reply.sms_phone && (
            <button type="button" className="link creator-sms-switch" disabled={!ready} onClick={() => void submit(true)}>
              {t("改用验证码登录并填入")}
            </button>
          )}
        </div>
      )}
      <div className="creator-screen-tools">
        <p className="set-note" role="status">
          {writing && <LoaderCircle className="spin" size={14} aria-hidden />}
          {enlarged ? t("拖动查看二维码，还原后可操作平台。")
            : verify && fill && reply.input_unavailable ? verificationIssue(reply.input_issue)
            : failed === "touch" && (dial || verify) ? t("请核对当前画面后重试。")
            : failed === "fill" && canEdit ? t("未确认填入，请核对登录画面。")
            : verify && fill && reply.input_tap ? t("点画面中的短信框输入，填入后再点「验证」。")
            : dial?.menu ? t("上下滑动选择区号。")
            : dial?.search ? t("未找到区号，请重新搜索。")
            : verify && canEdit ? t("填入短信验证码后，请在画面中点「验证」。")
            : verify ? t("按平台提示完成验证，Aleph 会自动检查登录状态。")
            : qr ? t("登录二维码只供本人使用。")
            : canEdit && reply.password ? t("点手机号或密码框填写，再手动点「登录」。")
            : canEdit && reply.sms_phone ? t("点手机号改用验证码登录。密码登录需要 HTTPS 和新版远程浏览器。")
            : canEdit ? t("点输入框填写数字。发送验证码和登录需自行点击。")
            : fill && reply.qr && reply.state === "login" ? t("请切换到验证码登录，或使用扫码登录。")
            : fill && reply.state === "login" && !reply.keyboard
              ? t("短信登录需同步更新远程浏览器。也可切换到扫码登录。")
              : t("可直接在画面中点击或拖动。登录二维码只供本人使用。")}
        </p>
        {dial?.search && (
          <button type="button" className="link creator-screen-action" disabled={!!current || writing}
            onClick={() => select({ kind: "dial", id: dial.id })}>{t("搜索区号")}</button>
        )}
        {login && reply.qr && !open && !full && (
          <button type="button" className="link creator-screen-action" disabled={!!current || writing || disabled}
            onClick={() => { setFailed(null); setShowQR(!qr); }}>
            {qr ? <Smartphone size={16} /> : <QrCode size={16} />}
            {qr ? t("手机登录") : t("扫码登录")}
          </button>
        )}
        {verify && canEdit && reply.sms && (
          <button type="button" className="link creator-screen-action" disabled={!!current || writing}
            onClick={() => select({ kind: "sms", id: reply.sms!.id })}>{t("填入验证码")}</button>
        )}
        {canZoom && (
          <button type="button" className="link creator-screen-action" disabled={writing || disabled}
            onClick={() => setZoom(!enlarged)}>
            {enlarged ? <ZoomOut size={16} /> : <ZoomIn size={16} />}
            {enlarged ? t("还原画面") : t("放大中心")}
          </button>
        )}
        {crop && !enlarged && (
          <button type="button" className="icon-btn" disabled={!!current || writing} onClick={() => setFullFor(full ? null : verify ? "verify" : "login")}
            aria-label={!full ? t("查看完整画面") : reply.state === "verify" ? t("放大验证窗口") : t("放大登录框")}>
            {full ? <Maximize2 size={16} /> : <Minimize2 size={16} />}
          </button>
        )}
      </div>
    </div>
  );
}
