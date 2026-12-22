import { useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { KeyRound } from "lucide-react";
import { send } from "../api";
import { t } from "../i18n";
import { BrandMark } from "../components/BrandMark";
import { passkeyLogin, passkeySupported } from "../passkey";

// AuthFrame 是登录和首次设置共用的外框：居中的一张卡片。
function AuthFrame({ title, hint, children }: { title: string; hint: string; children: ReactNode }) {
  return (
    <div className="auth">
      <div className="auth-card card">
        <div className="auth-brand">
          <BrandMark size={44} />
          <h1>{title}</h1>
          <p>{hint}</p>
        </div>
        {children}
      </div>
    </div>
  );
}

// useSubmit 包住一次提交：提交时禁用按钮，失败时留下说明。
function useSubmit(action: () => Promise<void>) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = async (e?: FormEvent) => {
    e?.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await action();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, run, setError };
}

function CodeField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <label className="field">
      <span>{t("动态码")}</span>
      <input inputMode="numeric" pattern="[0-9]{6}" maxLength={6} required autoComplete="one-time-code" placeholder="000000" value={value} onChange={(e) => onChange(e.target.value.replace(/\D/g, ""))} />
    </label>
  );
}

export function Login({ passkey, onDone }: { passkey: boolean; onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const form = useSubmit(async () => {
    await send("POST", "/auth/login", { password, code });
    onDone();
  });
  const usePasskey = async () => {
    form.setError(null);
    try {
      await passkeyLogin();
      onDone();
    } catch (err) {
      // 用户自己取消时浏览器抛的是 NotAllowedError，不用当成错误显示。
      if ((err as Error).name !== "NotAllowedError") form.setError((err as Error).message);
    }
  };
  return (
    <AuthFrame title="Aleph" hint={t("登录后继续。")}>
      {passkey && passkeySupported() && (
        <>
          <button type="button" className="btn btn-primary btn-block" onClick={usePasskey}>
            <KeyRound size={17} strokeWidth={1.8} aria-hidden />
            {t("用 Passkey 登录")}
          </button>
          <p className="auth-or">{t("或者用密码和动态码")}</p>
        </>
      )}
      <form className="form" onSubmit={form.run}>
        <label className="field">
          <span>{t("密码")}</span>
          <input type="password" required autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <CodeField value={code} onChange={setCode} />
        {form.error && (
          <p className="form-error" role="alert">
            {form.error}
          </p>
        )}
        <button type="submit" className={passkey && passkeySupported() ? "btn btn-soft btn-block" : "btn btn-primary btn-block"} disabled={form.busy}>
          {form.busy ? t("正在登录…") : t("登录")}
        </button>
      </form>
    </AuthFrame>
  );
}

export function Setup({ onDone }: { onDone: () => void }) {
  const [setupCode, setSetupCode] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [totp, setTotp] = useState<{ secret: string; uri: string } | null>(null);
  const [code, setCode] = useState("");

  const begin = useSubmit(async () => {
    if (password !== again) throw new Error(t("两次输入的密码不一样。"));
    setTotp(await send<{ secret: string; uri: string }>("POST", "/auth/setup/begin", { code: setupCode, password }));
  });
  const finish = useSubmit(async () => {
    await send("POST", "/auth/setup/finish", { code });
    onDone();
  });

  if (!totp) {
    return (
      <AuthFrame title={t("首次设置")} hint={t("给 Aleph 设一个密码。之后登录要用密码加动态码，也可以再添加 Passkey。")}>
        <form className="form" onSubmit={begin.run}>
          <label className="field">
            <span>{t("设置码")}</span>
            <input required autoComplete="off" spellCheck={false} value={setupCode} onChange={(e) => setSetupCode(e.target.value)} />
          </label>
          <p className="form-hint">{t("设置码打印在 Aleph 的启动日志里，用来确认你就是部署它的人。")}</p>
          <label className="field">
            <span>{t("密码（至少 10 个字符）")}</span>
            <input type="password" required minLength={10} autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </label>
          <label className="field">
            <span>{t("再输入一次密码")}</span>
            <input type="password" required minLength={10} autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
          </label>
          {begin.error && (
            <p className="form-error" role="alert">
              {begin.error}
            </p>
          )}
          <button type="submit" className="btn btn-primary btn-block" disabled={begin.busy}>
            {t("下一步")}
          </button>
        </form>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame title={t("绑定动态码")} hint={t("把下面的密钥录进验证器应用，再填上它显示的 6 位数字。")}>
      <form className="form" onSubmit={finish.run}>
        <div className="secret mono">{totp.secret.replace(/(.{4})/g, "$1 ").trim()}</div>
        <a className="btn btn-soft btn-block" href={totp.uri}>
          {t("在这台设备的验证器应用里打开")}
        </a>
        <p className="form-hint">{t("密钥只显示这一次。验证器丢了的话，只能在服务器上用 -reset-login 重新设置。")}</p>
        <CodeField value={code} onChange={setCode} />
        {finish.error && (
          <p className="form-error" role="alert">
            {finish.error}
          </p>
        )}
        <button type="submit" className="btn btn-primary btn-block" disabled={finish.busy}>
          {t("完成")}
        </button>
      </form>
    </AuthFrame>
  );
}
