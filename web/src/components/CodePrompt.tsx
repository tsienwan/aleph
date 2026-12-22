import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { send, setCodePrompt } from "../api";
import { t } from "../i18n";
import { SecondField, secondReady } from "./SecondField";

// CodePrompt 是改敏感设置之前问动态码的对话框。它把自己登记给 api.ts：
// 后端说这一步要先输动态码时弹出来，验证通过后原来的操作接着做，取消就算了。
export function CodePrompt() {
  const ref = useRef<HTMLDialogElement>(null);
  const done = useRef<((ok: boolean) => void) | null>(null);
  const [open, setOpen] = useState(false);
  const [code, setCode] = useState("");
  const [spare, setSpare] = useState(false); // 用恢复码代替动态码
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setCodePrompt(
      () =>
        new Promise<boolean>((resolve) => {
          done.current = resolve;
          setCode("");
          setSpare(false);
          setError(null);
          setOpen(true);
        }),
    );
    return () => setCodePrompt(null);
  }, []);

  useEffect(() => {
    const el = ref.current;
    if (open && el && !el.open) el.showModal();
    if (!open && el?.open) el.close();
  }, [open]);

  const finish = (ok: boolean) => {
    setOpen(false);
    done.current?.(ok);
    done.current = null;
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await send("POST", "/auth/verify", { code });
      finish(true);
    } catch (err) {
      setError((err as Error).message);
      setCode("");
    } finally {
      setBusy(false);
    }
  };

  return (
    <dialog ref={ref} className="sheet" aria-labelledby="code-prompt-title" onCancel={(e) => (e.preventDefault(), finish(false))}>
      <form className="sheet-body form" onSubmit={submit}>
        <h2 id="code-prompt-title">{spare ? t("输入恢复码") : t("输入动态码")}</h2>
        <p className="form-hint">{t("改密码、改服务的地址和令牌、恢复备份这类操作之前，要再确认一次是你本人。输一次之后 5 分钟内不用再输。")}</p>
        <SecondField spare={spare} value={code} onChange={setCode} autoFocus />
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <button
          type="button"
          className="set-text-btn"
          onClick={() => {
            setSpare(!spare);
            setCode("");
            setError(null);
          }}
        >
          {spare ? t("用动态码") : t("验证器不在身边？用恢复码")}
        </button>
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={() => finish(false)}>
            {t("取消")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !secondReady(spare, code)}>
            {busy ? t("正在验证…") : t("确认")}
          </button>
        </div>
      </form>
    </dialog>
  );
}
