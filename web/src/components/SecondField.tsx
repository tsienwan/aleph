import { t } from "../i18n";

// SecondField 是登录的第二步：平时是 6 位动态码；spare 为真时是恢复码（16 位，四个一组，自动加横线）。
export function SecondField({ spare, value, onChange, autoFocus }: { spare: boolean; value: string; onChange: (v: string) => void; autoFocus?: boolean }) {
  if (spare)
    return (
      <label className="field" key="spare">
        <span>{t("恢复码")}</span>
        <input
          required
          autoFocus
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          maxLength={19}
          placeholder="XXXX-XXXX-XXXX-XXXX"
          className="mono-input"
          value={value}
          onChange={(e) => onChange(group(e.target.value))}
        />
      </label>
    );
  return (
    <label className="field" key="code">
      <span>{t("动态码")}</span>
      <input inputMode="numeric" pattern="[0-9]{6}" maxLength={6} required autoFocus={autoFocus} autoComplete="one-time-code" placeholder="000000" value={value} onChange={(e) => onChange(e.target.value.replace(/\D/g, ""))} />
    </label>
  );
}

const group = (s: string) =>
  s
    .toUpperCase()
    .replace(/[^A-Z2-7]/g, "")
    .slice(0, 16)
    .replace(/(.{4})(?=.)/g, "$1-");

// secondReady 说这一栏填完整了没有。
export const secondReady = (spare: boolean, code: string) => (spare ? code.length === 19 : code.length === 6);
