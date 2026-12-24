import { useEffect, useRef, useState } from "react";
import { send, setCodePrompt } from "../api";
import { t } from "../i18n";
import { SecondField, secondReady } from "./SecondField";
import { Sheet } from "./Sheet";

// CodePrompt 是改敏感设置之前问动态码的弹窗。它把自己登记给 api.ts：
// 后端说这一步要先输动态码时弹出来，验证通过后原来的操作接着做，取消就算了。
export function CodePrompt() {
  const done = useRef<((ok: boolean) => void) | null>(null);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    setCodePrompt(
      () =>
        new Promise<boolean>((resolve) => {
          done.current = resolve;
          setOpen(true);
        }),
    );
    return () => setCodePrompt(null);
  }, []);

  const finish = (ok: boolean) => {
    setOpen(false);
    done.current?.(ok);
    done.current = null;
  };
  return open ? <CodeSheet onDone={finish} /> : null;
}

function CodeSheet({ onDone }: { onDone: (ok: boolean) => void }) {
  const form = useRef<HTMLFormElement>(null);
  const [code, setCode] = useState("");
  const [spare, setSpare] = useState(false); // 用恢复码代替动态码
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const verify = async (value: string) => {
    if (busy || !secondReady(spare, value)) return;
    setBusy(true);
    setError(null);
    try {
      await send("POST", "/auth/verify", { code: value });
      onDone(true);
    } catch (e) {
      const { code: why, message } = e as Error & { code?: string };
      setError(why !== "bad_code" ? message : spare ? t("恢复码不对，或者已经用过了。看看有没有抄错，或者换一个。") : t("动态码不对。等验证器换出下一组数字，再输一次。"));
      if (why !== "network") setCode(""); // 没发出去的不用重输，网好了点“确认”就行
      setBusy(false);
      form.current?.querySelector("input")?.focus();
    }
  };
  const swap = () => {
    setSpare(!spare);
    setCode("");
    setError(null);
  };

  return (
    <Sheet title={t("确认是你本人")} narrow keep cover onClose={() => onDone(false)}>
      <form
        ref={form}
        className="set-form code-form"
        onSubmit={(e) => {
          e.preventDefault();
          void verify(code);
        }}
      >
        <p className="set-note">{t("改密码、改服务、恢复备份之前要再确认一次，之后 5 分钟内不用再输。")}</p>
        {/* 验证时不禁用输入框：一禁用手机键盘就收起来，输错了又要弹一次 */}
        <SecondField
          big
          autoFocus
          spare={spare}
          readOnly={busy}
          describedBy="code-say"
          value={code}
          onChange={(v) => {
            setCode(v);
            if (!spare && v.length === 6) void verify(v); // 填满就验，不用再点
          }}
        />
        {/* 说明、正在验证、输错了都写在这一处，弹窗不会忽高忽低 */}
        <p id="code-say" className={error ? "code-say alert-text" : "code-say"} role={error ? "alert" : "status"}>
          {error ?? (busy ? t("正在验证…") : spare ? t("填一个还没用过的恢复码，用掉就作废。") : t("打开验证器，输入现在显示的 6 位数字。"))}
        </p>
        <button type="button" className="set-text-btn" disabled={busy} onClick={swap}>
          {spare ? t("用动态码") : t("验证器不在身边？用恢复码")}
        </button>
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={() => onDone(false)}>
            {t("取消")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !secondReady(spare, code)}>
            {t("确认")}
          </button>
        </div>
      </form>
    </Sheet>
  );
}
