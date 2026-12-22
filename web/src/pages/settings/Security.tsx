import { ChevronRight, Copy, Download, KeyRound, LifeBuoy, Smartphone } from "lucide-react";
import { useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { send } from "../../api";
import { copyText } from "../../components/Markdown";
import { Sheet, ask, toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { saveFile } from "../../save";
import { ErrorLine, FormActions, Label, Tile } from "./parts";

// Security 是账号自救那一组：改密码、换验证器、恢复码。都要先输一次动态码（或恢复码）。
export function Security({ recovery, onChanged }: { recovery: number; onChanged: () => void }) {
  const [open, setOpen] = useState<"password" | "totp" | "codes" | null>(null);
  const close = () => setOpen(null);
  const row = (icon: typeof KeyRound, title: string, sub: ReactNode, what: typeof open) => (
    <button type="button" className="set-row set-row-btn" onClick={() => setOpen(what)} aria-haspopup="dialog">
      <Tile icon={icon} />
      <span className="row-text">
        <strong>{title}</strong>
        <span>{sub}</span>
      </span>
      <ChevronRight size={18} aria-hidden className="set-chev" />
    </button>
  );
  return (
    <>
      <Label>{t("密码和验证器")}</Label>
      <div className="set-group">
        {row(KeyRound, t("改密码"), t("改完以后别的设备都要重新登录"), "password")}
        {row(Smartphone, t("换验证器"), t("换了手机，或者想换一个验证器应用"), "totp")}
        {row(LifeBuoy, t("恢复码"), recovery > 0 ? t("还有 {n} 个没用过", { n: recovery }) : t("还没有。验证器丢了，靠它登录"), "codes")}
      </div>
      {open === "password" && <PasswordSheet onDone={onChanged} onClose={close} />}
      {open === "totp" && <TotpSheet onClose={close} />}
      {open === "codes" && <CodesSheet left={recovery} onDone={onChanged} onClose={close} />}
    </>
  );
}

// useRun 包住一次提交：提交时禁用按钮，失败时把原因留在表单里。
function useRun() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await f();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, setError, run };
}

function PasswordSheet({ onDone, onClose }: { onDone: () => void; onClose: () => void }) {
  const [old, setOld] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const { busy, error, setError, run } = useRun();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (next !== again) return setError(t("两次输入的密码不一样。"));
    void run(async () => {
      await send("POST", "/auth/password", { old, new: next });
      haptic("done");
      toast.ok(t("密码改好了，别的设备已经退出登录。"));
      onDone();
      onClose();
    });
  };
  return (
    <Sheet title={t("改密码")} keep onClose={onClose}>
      <form className="set-form" onSubmit={submit}>
        <label className="field">
          <span>{t("现在的密码")}</span>
          <input type="password" required autoComplete="current-password" value={old} onChange={(e) => setOld(e.target.value)} />
        </label>
        <div className="set-fields">
          <label className="field">
            <span>{t("新密码（至少 10 个字符）")}</span>
            <input type="password" required minLength={10} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
          </label>
          <label className="field">
            <span>{t("再输入一次密码")}</span>
            <input type="password" required minLength={10} autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
          </label>
        </div>
        <ErrorLine error={error} />
        <FormActions busy={busy} busyLabel={t("正在保存…")} label={t("改密码")} onCancel={onClose} />
      </form>
    </Sheet>
  );
}

// TotpSheet 换验证器：先给一个新密钥，输对它显示的动态码才真的换掉，中途关掉还是用旧的。
function TotpSheet({ onClose }: { onClose: () => void }) {
  const [totp, setTotp] = useState<{ secret: string; uri: string } | null>(null);
  const [code, setCode] = useState("");
  const { busy, error, run } = useRun();
  return (
    <Sheet title={t("换验证器")} keep onClose={onClose}>
      {!totp ? (
        <>
          <p className="set-note">{t("会给你一个新的密钥，录进新的验证器应用。输对新的动态码以后，旧的才作废。")}</p>
          <ErrorLine error={error} />
          <div className="sheet-actions">
            <button type="button" className="btn btn-soft" onClick={onClose}>
              {t("取消")}
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => run(async () => setTotp(await send<{ secret: string; uri: string }>("POST", "/auth/totp/begin")))}>
              {t("下一步")}
            </button>
          </div>
        </>
      ) : (
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            void run(async () => {
              await send("POST", "/auth/totp/finish", { code });
              haptic("done");
              toast.ok(t("换好了，以后用新的验证器。"));
              onClose();
            });
          }}
        >
          <div className="secret mono">{totp.secret.replace(/(.{4})/g, "$1 ").trim()}</div>
          <a className="btn btn-soft btn-block" href={totp.uri}>
            {t("在这台设备的验证器应用里打开")}
          </a>
          <label className="field">
            <span>{t("新验证器显示的动态码")}</span>
            <input inputMode="numeric" pattern="[0-9]{6}" maxLength={6} required autoComplete="one-time-code" placeholder="000000" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))} />
          </label>
          <ErrorLine error={error} />
          <FormActions busy={busy} busyLabel={t("正在验证…")} label={t("完成")} onCancel={onClose} />
        </form>
      )}
    </Sheet>
  );
}

function CodesSheet({ left, onDone, onClose }: { left: number; onDone: () => void; onClose: () => void }) {
  const [codes, setCodes] = useState<string[] | null>(null);
  const { busy, error, run } = useRun();
  const text = codes ? `${t("Aleph 恢复码")}\n${location.host}\n\n${codes.join("\n")}\n` : "";
  const make = async () => {
    if (left > 0 && !(await ask(t("重新生成一组？旧的恢复码会全部作废。"), t("重新生成")))) return;
    await run(async () => {
      setCodes((await send<{ codes: string[] }>("POST", "/auth/recovery")).codes);
      haptic("done");
      onDone();
    });
  };
  if (codes)
    return (
      <Sheet title={t("恢复码")} keep onClose={onClose}>
        <p className="set-note set-note-strong">{t("只显示这一次，现在就存到密码管理器里，或者抄下来。每个只能用一次。")}</p>
        <ol className="codes mono">
          {codes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ol>
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={async () => ((await copyText(text)) ? toast.ok(t("已复制")) : toast.error(t("没能复制，手动抄一下。")))}>
            <Copy size={17} strokeWidth={1.8} aria-hidden />
            {t("复制")}
          </button>
          <button type="button" className="btn btn-soft" onClick={() => saveFile("aleph-recovery-codes.txt", new Blob([text], { type: "text/plain" }))}>
            <Download size={17} strokeWidth={1.8} aria-hidden />
            {t("保存文件")}
          </button>
          <button type="button" className="btn btn-primary" onClick={onClose}>
            {t("存好了")}
          </button>
        </div>
      </Sheet>
    );
  return (
    <Sheet title={t("恢复码")} onClose={onClose}>
      <p className="set-note">{t("一组 8 个，每个能代替一次动态码。验证器丢了、手机坏了，用密码加一个恢复码就能登录，再去换验证器。")}</p>
      {left > 0 && <p className="set-note">{t("现在这一组还有 {n} 个没用过。生成时只显示一次，之后看不到。", { n: left })}</p>}
      <ErrorLine error={error} />
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" onClick={onClose}>
          {t("取消")}
        </button>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={make}>
          {left > 0 ? t("重新生成") : t("生成一组")}
        </button>
      </div>
    </Sheet>
  );
}
