import { Fingerprint } from "lucide-react";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { t } from "../i18n";
import { passkeySupported, verifyIdentity, type FolderProof } from "../passkey";
import { SecondField, secondReady } from "./SecondField";
import { Sheet } from "./Sheet";

interface VerificationProps {
  target: "settings" | FolderProof;
  passkey: boolean;
  title: string;
  icon?: ReactNode;
  children: ReactNode;
  onClose: () => void;
  onDone: () => void;
}

// 共用验证界面和取消逻辑。只有敏感设置允许使用恢复码，文件夹始终按本次操作单独验证。
export function VerificationSheet({ target, passkey, title, icon, children, onClose, onDone }: VerificationProps) {
  const settings = target === "settings";
  const useKey = passkey && passkeySupported();
  const form = useRef<HTMLFormElement>(null);
  const request = useRef<AbortController | null>(null);
  const say = useId();
  const [code, setCode] = useState("");
  const [spare, setSpare] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => () => request.current?.abort(), []);

  const close = () => {
    request.current?.abort();
    onClose();
  };
  const verify = async (value?: string) => {
    if (request.current || (value === undefined ? !useKey : !secondReady(spare, value))) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    try {
      await verifyIdentity(target, value, controller.signal);
      if (!controller.signal.aborted) onDone();
    } catch (e) {
      if (controller.signal.aborted) return;
      const err = e as Error & { code?: string };
      // 取消设备验证时保留已输入的码，允许直接换方式。
      if (err.name === "NotAllowedError" || err.name === "AbortError") return;
      if (err.code === "bad_code") {
        setError(spare ? t("恢复码不对，或者已经用过了。看看有没有抄错，或者换一个。") : t("动态码无效或已用过，请等新的动态码。"));
      } else {
        setError(typeof err.code === "string" && err.code ? err.message : t("验证未完成，请重试。"));
      }
      if (value !== undefined) {
        if (err.code !== "network") setCode("");
        form.current?.querySelector("input")?.focus();
      }
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  };

  return (
    <Sheet title={title} icon={icon} narrow keep cover={settings} quiet={useKey} onClose={close}>
      <form
        ref={form}
        className="set-form code-form"
        onSubmit={(e) => {
          e.preventDefault();
          void verify(code);
        }}
      >
        {children}
        {useKey && (
          <button type="button" className="btn btn-primary code-passkey" disabled={busy} onClick={() => void verify()}>
            <Fingerprint size={20} aria-hidden />
            {t("用 Passkey 验证")}
          </button>
        )}
        {(useKey || !settings) && (
          <div className="code-alternative">{!useKey ? t("动态码") : spare ? t("或输入恢复码") : t("或输入动态码")}</div>
        )}
        {/* 验证时保留输入焦点，避免手机键盘反复收起。 */}
        <SecondField
          big
          autoFocus={!useKey}
          spare={spare}
          readOnly={busy}
          describedBy={say}
          value={code}
          onChange={(v) => {
            setCode(v);
            if (!spare && v.length === 6) void verify(v);
          }}
        />
        <p id={say} className={error ? "code-say alert-text" : "code-say"} role={error ? "alert" : "status"}>
          {error || (busy ? t("正在验证…") : spare ? t("填一个还没用过的恢复码，用掉就作废。") : t("打开验证器，输入现在显示的 6 位数字。"))}
        </p>
        {settings && (
          <button type="button" className="set-text-btn" disabled={busy} onClick={() => {
            setSpare(!spare);
            setCode("");
            setError("");
          }}>
            {spare ? t("用动态码") : t("验证器不在身边？用恢复码")}
          </button>
        )}
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={close}>
            {t("取消")}
          </button>
          <button type="submit" className={useKey && !code ? "btn btn-soft" : "btn btn-primary"} disabled={busy || !secondReady(spare, code)}>
            {t("确认")}
          </button>
        </div>
      </form>
    </Sheet>
  );
}
