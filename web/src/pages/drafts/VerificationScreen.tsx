import { LoaderCircle, Maximize2, Minimize2 } from "lucide-react";
import { useEffect, useRef, useState, type PointerEvent } from "react";
import { flushSync } from "react-dom";
import { t } from "../../i18n";
import type { BrowserReply, LoginFill, LoginRect } from "../../publication";
import { creatorTouch, loginPanel, type Touch } from "./creatorMonitor";

type Field = Pick<LoginFill, "kind" | "id">;
const label = (kind: Field["kind"]) => kind === "phone" ? t("手机号") : t("短信验证码");
const place = (r: LoginRect) => ({
  left: r.x * 100 + "%", top: r.y * 100 + "%", width: r.w * 100 + "%", height: r.h * 100 + "%",
});

export function VerificationScreen({ reply, touch, fill, disabled }: {
  reply: BrowserReply;
  touch: (pos: Touch) => void;
  fill?: (value: LoginFill) => Promise<boolean>;
  disabled: boolean;
}) {
  const start = useRef<{ x: number; y: number; id: number } | null>(null);
  const [full, setFull] = useState(false);
  const [edit, setEdit] = useState<Field | null>(null);
  const [ready, setReady] = useState(false);
  const [writing, setWriting] = useState(false);
  const [failed, setFailed] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const crop = loginPanel(reply.panel);
  const panel = full ? undefined : crop;
  const detail = panel && reply.detail ? reply.panel : undefined;
  const canEdit = !!fill && !!(reply.phone || reply.sms) && !disabled && !!reply.screen;
  const current = canEdit && edit && reply[edit.kind]?.id === edit.id ? edit : null;
  const point = (e: PointerEvent<HTMLImageElement>) => {
    // 高清图、全景图和输入框共享同一个虚拟桌面，取景或切换清晰度不会改变手势位置。
    const rect = e.currentTarget.parentElement!.getBoundingClientRect();
    const unit = (v: number) => Math.max(0, Math.min(0.9999, v));
    return { x: unit((e.clientX - rect.left) / rect.width), y: unit((e.clientY - rect.top) / rect.height) };
  };
  useEffect(() => {
    if (!edit) return;
    const clear = () => setEdit(null);
    document.addEventListener("visibilitychange", clear);
    window.addEventListener("pagehide", clear);
    return () => {
      document.removeEventListener("visibilitychange", clear);
      window.removeEventListener("pagehide", clear);
    };
  }, [edit]);
  const select = (field: Field) => {
    // iOS 需要在本人点击的同一轮事件内聚焦，不能等远端返回截图后再弹键盘。
    flushSync(() => {
      setReady(false);
      setFailed(false);
      setEdit(field);
    });
    input.current?.focus();
  };
  const submit = async () => {
    const el = input.current;
    if (!el || !current || !fill || writing || !el.value) return;
    const digits = el.value;
    el.value = "";
    setEdit(null);
    setWriting(true);
    try {
      setFailed(!(await fill({ ...current, digits })));
    } finally {
      setWriting(false);
    }
  };
  return (
    <div className="creator-screen">
      <div className="creator-viewport" style={panel?.box} aria-busy={writing || !reply.screen}>
        {reply.screen ? (
          <div className="creator-desktop" style={panel?.image}>
            <img
              style={detail ? place(detail) : undefined}
              src={detail ? "data:image/png;base64," + reply.detail : "data:image/jpeg;base64," + reply.screen}
              draggable={false}
              alt={t("创作页登录与验证画面")}
              onPointerDown={(e) => {
                if (e.isPrimary && e.button === 0 && !writing && !disabled && !current) {
                  start.current = { ...point(e), id: e.pointerId };
                  e.currentTarget.setPointerCapture(e.pointerId);
                }
              }}
              onLostPointerCapture={() => { start.current = null; }}
              onPointerUp={(e) => {
                if (start.current?.id !== e.pointerId) return;
                const from = start.current;
                start.current = null;
                setFailed(false);
                touch(creatorTouch(from, point(e), e.currentTarget.parentElement!.getBoundingClientRect(), e.pointerType));
              }}
            />
            {canEdit && !current && !writing && (["phone", "sms"] as const).map((kind) => {
              const field = reply[kind];
              return field && (
                <button key={field.id} type="button" className="creator-field" style={place(field)} aria-label={label(kind)}
                  onClick={() => select({ kind, id: field.id })} />
              );
            })}
          </div>
        ) : (
          <div className="creator-screen-wait" role="status">
            <LoaderCircle className="spin" size={24} aria-hidden />
            {t("正在更新登录画面…")}
          </div>
        )}
        {current && (
          <div className="creator-input-wrap">
            <div className="creator-input" role="group" aria-label={label(current.kind)}>
              <label className="field">
                <span>{label(current.kind)}</span>
                <input ref={input} type={current.kind === "sms" ? "password" : "tel"}
                  inputMode="numeric" autoComplete="off" enterKeyHint="done" dir="ltr"
                  onChange={(e) => {
                    const el = e.currentTarget;
                    el.value = el.value.normalize("NFKC").replace(/\D/g, "").slice(0, current.kind === "sms" ? 8 : 15);
                    setReady(!!el.value);
                  }}
                  onKeyDown={(e) => {
                    if (e.key !== "Enter" && e.key !== "Escape") return;
                    e.preventDefault();
                    e.stopPropagation();
                    if (e.key === "Enter") void submit();
                    else setEdit(null);
                  }} />
              </label>
              <button type="button" className="btn btn-soft" onClick={() => setEdit(null)}>{t("取消")}</button>
              <button type="button" className="btn btn-primary" disabled={!ready} onClick={() => void submit()}>{t("填入")}</button>
            </div>
          </div>
        )}
      </div>
      <div className="creator-screen-tools">
        <p className="set-note" role="status">
          {writing && <LoaderCircle className="spin" size={14} aria-hidden />}
          {failed && canEdit ? t("未确认填入，请核对登录画面。")
            : canEdit ? t("点输入框填写数字。发送验证码和登录需自行点击。")
            : fill && reply.state === "login" && !reply.keyboard
              ? t("短信登录需同步更新 VPS 浏览器。也可切换到扫码登录。")
              : t("可直接在画面中点击或拖动。登录二维码只供本人使用。")}
        </p>
        {crop && (
          <button type="button" className="icon-btn" disabled={!!current || writing} onClick={() => setFull(!full)}
            aria-label={full ? t("放大登录框") : t("查看完整画面")}>
            {full ? <Maximize2 size={16} /> : <Minimize2 size={16} />}
          </button>
        )}
      </div>
    </div>
  );
}
