import { useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { ChevronsUpDown, Fingerprint, KeyRound, Languages, Monitor, Moon, Sun } from "lucide-react";
import { send } from "../api";
import { PickMenu } from "../components/PickMenu";
import { SecondField } from "../components/SecondField";
import { getLangChoice, languages, setLangChoice, t, useLang } from "../i18n";
import { passkeyLogin, passkeySupported } from "../passkey";
import { getTheme, setTheme } from "../theme";
import type { ThemeChoice } from "../theme";
import { langOptions } from "./settings/LangRow";
import { themes } from "./settings/parts";

const themeIcons = { system: Monitor, light: Sun, dark: Moon };

// AuthFrame 是登录和首次设置共用的外框，和 Hostower 的登录页同一种布局：电脑上左边欢迎区、右边表单，手机上欢迎区在上面。
// 没登录的人也看得到这一页，所以只有中性的欢迎语，不写这是什么、里面有什么。
function AuthFrame({ big, sub, note, title, hint, slim = false, children }: { big: string; sub: string; note: string; title: string; hint: string; slim?: boolean; children: ReactNode }) {
  const lang = useLang();
  const [theme, setChoice] = useState<ThemeChoice>(getTheme);
  const Icon = themeIcons[theme];
  return (
    <div className={slim ? "auth auth-slim" : "auth"}>
      <aside className="auth-art">
        <span className="auth-orb auth-orb-1" aria-hidden />
        <span className="auth-orb auth-orb-2" aria-hidden />
        <span className="auth-orb auth-orb-3" aria-hidden />
        <div className="auth-hello">
          <p className="auth-big">
            {big}
            <span>{sub}</span>
          </p>
          <p className="auth-note">{note}</p>
        </div>
      </aside>
      <main className="auth-pane">
        <div className="auth-card">
          <header className="auth-head">
            <h1>{title}</h1>
            <p>{hint}</p>
          </header>
          {children}
          <footer className="auth-foot">
            <PickMenu title={t("语言")} className="auth-lang" value={getLangChoice()} options={langOptions()} onPick={setLangChoice}>
              <Languages size={16} aria-hidden />
              {languages.find((l) => l.code === lang)?.name}
              <ChevronsUpDown size={14} aria-hidden />
            </PickMenu>
          </footer>
        </div>
      </main>
      <PickMenu
        title={t("外观")}
        label={t("外观")}
        className="icon-btn auth-theme"
        value={theme}
        options={themes.map((x) => ({ key: x.key, label: t(x.label) }))}
        onPick={(v) => {
          setTheme(v);
          setChoice(v);
        }}
      >
        <Icon size={20} strokeWidth={1.8} aria-hidden />
      </PickMenu>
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

// Login 一次只显示一种登录方式：添加过 Passkey 的设备先用 Passkey，密码放在“其他登录方式”里。
export function Login({ passkey, onDone }: { passkey: boolean; onDone: () => void }) {
  const canPasskey = passkey && passkeySupported();
  const [way, setWay] = useState<"passkey" | "password">(canPasskey ? "passkey" : "password");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [spare, setSpare] = useState(false); // 验证器丢了，用恢复码
  const form = useSubmit(async () => {
    await send("POST", "/auth/login", { password, code });
    onDone();
  });
  const byPasskey = useSubmit(async () => {
    try {
      await passkeyLogin();
      onDone();
    } catch (err) {
      // 用户自己取消时浏览器抛的是 NotAllowedError，不用当成错误显示。
      if ((err as Error).name !== "NotAllowedError") throw err;
    }
  });
  const choose = (w: typeof way) => {
    form.setError(null);
    byPasskey.setError(null);
    setWay(w);
  };
  const error = way === "passkey" ? byPasskey.error : form.error;
  const errorLine = error && (
    <p className="form-error" role="alert">
      {error}
    </p>
  );
  return (
    <AuthFrame
      big={t("欢迎回来")}
      sub={t("请先验证身份")}
      note={t("继续之前，需要确认是你本人。")}
      title={t("登录")}
      hint={way === "passkey" ? t("用面容、指纹或设备密码确认是你。") : spare ? t("输入密码，和一个还没用过的恢复码。") : t("输入密码，和验证器里现在显示的 6 位数字。")}
    >
      {way === "passkey" ? (
        <div className="form">
          <button type="button" className="btn btn-primary btn-block" disabled={byPasskey.busy} onClick={() => byPasskey.run()}>
            <Fingerprint size={18} strokeWidth={1.8} aria-hidden />
            {t("用 Passkey 登录")}
          </button>
          {errorLine}
        </div>
      ) : (
        <form className="form" onSubmit={form.run}>
          <label className="field">
            <span>{t("密码")}</span>
            {/* 自己点进来的，直接开始输入；一打开就是这个表单时，只在有鼠标的设备上自动选中，手机上不弹键盘 */}
            <input type="password" required autoFocus={canPasskey || matchMedia("(hover: hover)").matches} autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </label>
          <SecondField spare={spare} value={code} onChange={setCode} />
          {errorLine}
          <button type="submit" className="btn btn-primary btn-block" disabled={form.busy}>
            {form.busy ? t("正在登录…") : t("登录")}
          </button>
          <button
            type="button"
            className="set-text-btn auth-spare"
            onClick={() => {
              setSpare(!spare);
              setCode("");
              form.setError(null);
            }}
          >
            {spare ? t("用动态码") : t("验证器不在身边？用恢复码")}
          </button>
        </form>
      )}
      {canPasskey && (
        <>
          <p className="auth-or">{t("其他登录方式")}</p>
          <button type="button" className="btn btn-soft btn-block" onClick={() => choose(way === "passkey" ? "password" : "passkey")}>
            {way === "passkey" ? <KeyRound size={17} strokeWidth={1.8} aria-hidden /> : <Fingerprint size={18} strokeWidth={1.8} aria-hidden />}
            {way === "passkey" ? t("用密码和动态码登录") : t("用 Passkey 登录")}
          </button>
        </>
      )}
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
      <AuthFrame slim big={t("欢迎使用")} sub={t("先设好怎么登录")} note={t("设好之后，只有你能进来。")} title={t("首次设置")} hint={t("给 Aleph 设一个密码。之后登录要用密码加动态码，也可以再添加 Passkey。")}>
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
    <AuthFrame slim big={t("欢迎使用")} sub={t("先设好怎么登录")} note={t("设好之后，只有你能进来。")} title={t("绑定动态码")} hint={t("把下面的密钥录进验证器应用，再填上它显示的 6 位数字。")}>
      <form className="form" onSubmit={finish.run}>
        <div className="secret mono">{totp.secret.replace(/(.{4})/g, "$1 ").trim()}</div>
        <a className="btn btn-soft btn-block" href={totp.uri}>
          {t("在这台设备的验证器应用里打开")}
        </a>
        <p className="form-hint">{t("密钥只显示这一次。登录以后到“设置 → 登录与设备”生成一组恢复码，验证器丢了也能进来。")}</p>
        <SecondField spare={false} value={code} onChange={setCode} />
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
