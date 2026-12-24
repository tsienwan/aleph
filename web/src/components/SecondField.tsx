import { t } from "../i18n";

// SecondField 是登录的第二步：平时是 6 位动态码；spare 为真时是恢复码（16 位，四个一组，自动加横线）。
// big 是弹窗里只有这一格的时候：大号数字居中，两种码一样高，换来换去弹窗不变。label 是框上面那行字，默认是“动态码”。
export function SecondField({ spare, value, onChange, autoFocus, big, label, readOnly, describedBy }: { spare: boolean; value: string; onChange: (v: string) => void; autoFocus?: boolean; big?: boolean; label?: string; readOnly?: boolean; describedBy?: string }) {
  if (spare)
    return (
      <label className="field" key="spare">
        <span className={big ? "sr-only" : undefined}>{t("恢复码")}</span>
        <input
          required
          autoFocus
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          placeholder="XXXX-XXXX-XXXX-XXXX"
          className={big ? "mono-input code-big code-spare" : "mono-input"}
          readOnly={readOnly}
          aria-describedby={describedBy}
          value={value}
          onChange={(e) => onChange(group(e.target.value))}
        />
      </label>
    );
  return (
    <label className="field" key="code">
      <span className={big ? "sr-only" : undefined}>{label ?? t("动态码")}</span>
      {/* 不设 maxLength：验证器里抄来的是“123 456”，照字数截会丢掉最后一位 */}
      <input
        inputMode="numeric"
        pattern="[0-9]{6}"
        required
        autoFocus={autoFocus}
        autoComplete="one-time-code"
        placeholder="000000"
        className={big ? "mono-input code-big" : undefined}
        readOnly={readOnly}
        aria-describedby={describedBy}
        value={value}
        onChange={(e) => onChange(e.target.value.replace(/\D/g, "").slice(0, 6))}
      />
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
