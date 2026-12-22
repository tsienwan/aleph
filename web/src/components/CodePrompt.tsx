import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { send, setCodePrompt } from "../api";
import { t } from "../i18n";

// CodePrompt 是改敏感设置之前问动态码的对话框。它把自己登记给 api.ts：
// 后端说这一步要先输动态码时弹出来，验证通过后原来的操作接着做，取消就算了。
export function CodePrompt() {
  const ref = useRef<HTMLDialogElement>(null);
  const done = useRef<((ok: boolean) => void) | null>(null);
  const [open, setOpen] = useState(false);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setCodePrompt(
      () =>
        new Promise<boolean>((resolve) => {
          done.current = resolve;
          setCode("");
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
        <h2 id="code-prompt-title">{t("输入动态码")}</h2>
        <p className="form-hint">{t("添加或删除 Passkey、修改服务的地址和令牌之前，要再确认一次是你本人。输一次之后 5 分钟内不用再输。")}</p>
        <label className="field">
          <span>{t("动态码")}</span>
          <input
            inputMode="numeric"
            pattern="[0-9]{6}"
            maxLength={6}
            required
            autoFocus
            autoComplete="one-time-code"
            placeholder="000000"
            value={code}
            onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
          />
        </label>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={() => finish(false)}>
            {t("取消")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || code.length !== 6}>
            {busy ? t("正在验证…") : t("确认")}
          </button>
        </div>
      </form>
    </dialog>
  );
}
