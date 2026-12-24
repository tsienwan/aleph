import { useEffect, useState } from "react";
import { t } from "../../i18n";

// span 把一段时间写成“12 秒”“1 分 05 秒”“1 小时 02 分”；不到 1 秒是空的。
export function span(ms: number | undefined): string {
  const s = Math.floor((ms ?? 0) / 1000);
  const two = (n: number) => String(n).padStart(2, "0");
  if (s < 1) return "";
  if (s < 60) return t("{s} 秒", { s });
  if (s < 3600) return t("{m} 分 {s} 秒", { m: Math.floor(s / 60), s: two(s % 60) });
  return t("{h} 小时 {m} 分", { h: Math.floor(s / 3600), m: two(Math.floor((s % 3600) / 60)) });
}

// Ticker 是已经用了多久，一秒一跳。它自己重画，不带着整个会话一起。
// since 是按这台设备的钟算出来的开始时间（毫秒）。读屏的不念：它在会自动念出来的那一行里，一秒念一次太吵。
export function Ticker({ since }: { since: number }) {
  const [, redraw] = useState(0);
  useEffect(() => {
    let timer = 0;
    const next = () => {
      timer = window.setTimeout(() => {
        redraw((n) => n + 1);
        next();
      }, 1000 - ((((Date.now() - since) % 1000) + 1000) % 1000) + 5); // 对着整秒跳，不会忽快忽慢
    };
    redraw((n) => n + 1);
    next();
    return () => window.clearTimeout(timer);
  }, [since]);
  const s = span(Date.now() - since);
  return s ? (
    <span className="tick" aria-hidden>
      {s}
    </span>
  ) : null;
}
