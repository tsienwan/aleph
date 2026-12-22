import { useState } from "react";
import type { MediaKind } from "../api";
import type { Footprints } from "../api";
import { k, t } from "../i18n";
import { today } from "../player";

// 足迹用到的计算和图：每天看了多久（一周七根柱子，视频、漫画、小说叠在一起）、一格一天的深浅图。
// 图上的数都能在旁边读到：点一天（或用键盘走到它），下面的图例就换成那一天的。

export type Days = Footprints["days"];
export const kinds: MediaKind[] = ["video", "comic", "novel"];
export const kindName: Record<MediaKind, string> = { video: k("视频"), comic: k("漫画"), novel: k("小说") };

export const sum = (d: Days[string] | undefined) => kinds.reduce((n, x) => n + (d?.[x] ?? 0), 0);

export const addDays = (d: Date, n: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
// monday 是这一天所在那一周的星期一
export const monday = (d: Date) => addDays(d, -((d.getDay() + 6) % 7));
const fmt = (d: Date, o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(document.documentElement.lang || undefined, o).format(d);
export const shortDay = (d: Date) => fmt(d, { month: "short", day: "numeric" });

// dur 把秒数说成“2 小时 10 分”。不到一分钟的算一分钟，免得看过却写着 0。
export function dur(secs: number): string {
  const m = secs > 0 ? Math.max(1, Math.round(secs / 60)) : 0;
  if (m < 60) return t("{n} 分钟", { n: m });
  const h = Math.floor(m / 60);
  return m % 60 ? t("{h} 小时 {m} 分", { h, m: m % 60 }) : t("{n} 小时", { n: h });
}

// streak 是到今天为止连着多少天有看；今天还没看时从昨天往前数。
export function streak(days: Days): number {
  let d = new Date();
  if (sum(days[today(d)]) === 0) d = addDays(d, -1);
  let n = 0;
  while (sum(days[today(d)]) > 0) {
    n++;
    d = addDays(d, -1);
  }
  return n;
}

export const weekOf = (start: Date) => Array.from({ length: 7 }, (_, i) => addDays(start, i));
export const weekTotal = (days: Days, start: Date) => weekOf(start).reduce((n, d) => n + sum(days[today(d)]), 0);

// 刻度的顶：取整到看着顺眼的时长，图里画顶上和一半两条线
const tops = [1800, 3600, 7200, 10800, 14400, 21600, 28800, 43200, 86400];
const topOf = (max: number) => tops.find((x) => x >= max) ?? 86400;

const H = 132;
const W = 22;

// Bar 是一天的柱子：三类叠着，之间空 2px，最上面一段圆头。
function Bar({ day, top }: { day: Days[string] | undefined; top: number }) {
  const parts = kinds.map((x) => ({ x, h: ((day?.[x] ?? 0) / top) * H })).filter((p) => p.h > 0).map((p) => ({ ...p, h: Math.max(2, p.h) }));
  let y = H;
  return (
    <svg className="fp-bar" width={W} height={H} viewBox={`0 0 ${W} ${H}`} aria-hidden>
      {parts.map((p, i) => {
        const gap = i > 0 ? 2 : 0;
        const h = Math.max(1.5, p.h - gap);
        y -= p.h;
        const r = i === parts.length - 1 ? Math.min(4, h) : 0;
        return <path key={p.x} className={`fp-${p.x}`} d={`M0 ${y + h}V${y + r}Q0 ${y} ${r} ${y}H${W - r}Q${W} ${y} ${W} ${y + r}V${y + h}Z`} />;
      })}
    </svg>
  );
}

// Week 是一周的图：柱子、刻度和图例。图例上的时长平时是整周的，选中一天就换成那一天的。
export function Week({ days, start }: { days: Days; start: Date }) {
  const [on, setOn] = useState<string | null>(null);
  const [over, setOver] = useState<string | null>(null);
  const list = weekOf(start);
  const now = today();
  const top = topOf(Math.max(...list.map((d) => sum(days[today(d)]))));
  const show = over ?? on;
  const shown = list.find((d) => today(d) === show);
  const total = (x: MediaKind) => (shown ? (days[today(shown)]?.[x] ?? 0) : list.reduce((n, d) => n + (days[today(d)]?.[x] ?? 0), 0));
  return (
    <div className="fp-week">
      <div className="fp-plot" onPointerLeave={() => setOver(null)}>
        <div className="fp-grid" aria-hidden>
          <span>{dur(top)}</span>
          <span>{dur(top / 2)}</span>
          <span />
        </div>
        {list.map((d) => {
          const id = today(d);
          const n = sum(days[id]);
          const future = id > now;
          return (
            <button
              key={id}
              type="button"
              className={`fp-day${show === id ? " fp-on" : ""}${id === now ? " fp-now" : ""}`}
              disabled={future}
              aria-pressed={on === id}
              aria-label={`${fmt(d, { weekday: "long", month: "long", day: "numeric" })}${t("，")}${dur(n)}`}
              onPointerEnter={(e) => e.pointerType === "mouse" && setOver(id)}
              onFocus={(e) => e.target.matches(":focus-visible") && setOver(id)}
              onBlur={() => setOver(null)}
              onClick={() => setOn(on === id ? null : id)}
            >
              <Bar day={days[id]} top={top} />
              <span className="fp-label">{fmt(d, { weekday: "narrow" })}</span>
            </button>
          );
        })}
      </div>
      <div className="fp-legend" aria-live="polite">
        <span className="fp-when">{shown ? fmt(shown, { month: "short", day: "numeric", weekday: "short" }) : t("这一周合计")}</span>
        {kinds.map((x) => (
          <span key={x} className="fp-key">
            <i className={`fp-dot fp-bg-${x}`} aria-hidden />
            {t(kindName[x])}
            <strong>{total(x) ? dur(total(x)) : "–"}</strong>
          </span>
        ))}
      </div>
    </div>
  );
}

// Heat 一格一天，最右边是这一周；越深看得越久。选中一格，下面写出那一天看了多久。
export function Heat({ days, weeks }: { days: Days; weeks: number }) {
  const [on, setOn] = useState<string | null>(null);
  const start = addDays(monday(new Date()), -7 * (weeks - 1));
  const now = today();
  const level = (n: number) => (n === 0 ? 0 : n < 1800 ? 1 : n < 3600 ? 2 : n < 7200 ? 3 : 4);
  const P = 15;
  const cells = Array.from({ length: weeks * 7 }, (_, i) => addDays(start, i)).filter((d) => today(d) <= now);
  const pick = (e: React.SyntheticEvent) => {
    const id = (e.target as SVGElement).dataset.day;
    if (id) setOn(id);
  };
  // 每个月第一次出现的那一列上面写月份
  const months = Array.from({ length: weeks }, (_, w) => addDays(start, w * 7)).map((d, w) => ({ d, w })).filter(({ d, w }) => w === 0 || d.getDate() <= 7);
  const shown = on ? new Date(`${on}T00:00`) : null;
  const active = cells.filter((d) => sum(days[today(d)]) > 0).length;
  return (
    <div className="fp-heat">
      <svg viewBox={`0 0 ${weeks * P - 3} ${7 * P + 15}`} role="img" aria-label={t("最近 {w} 周里有 {n} 天看过", { w: weeks, n: active })} onPointerMove={pick} onClick={pick} onPointerLeave={(e) => e.pointerType === "mouse" && setOn(null)}>
        {months.map(({ d, w }, i) => (i === 0 && months[1] && months[1].w < 3 ? null : <text key={w} x={w * P} y={9} className="fp-month">{fmt(d, { month: "short" })}</text>))}
        {cells.map((d, i) => {
          const id = today(d);
          return <rect key={id} data-day={id} x={Math.floor(i / 7) * P} y={(i % 7) * P + 16} width={P - 3} height={P - 3} rx={3} className={`fp-c fp-l${level(sum(days[id]))}${on === id ? " fp-c-on" : ""}`} />;
        })}
      </svg>
      <div className="fp-legend">
        <span className="fp-when">{shown ? `${fmt(shown, { month: "short", day: "numeric", weekday: "short" })} · ${dur(sum(days[on!]))}` : t("最近 {w} 周里有 {n} 天看过", { w: weeks, n: active })}</span>
        <span className="fp-scale" aria-hidden>
          {t("少")}
          {[0, 1, 2, 3, 4].map((n) => (
            <svg key={n} width="12" height="12">
              <rect width="12" height="12" rx="3" className={`fp-c fp-l${n}`} />
            </svg>
          ))}
          {t("多")}
        </span>
      </div>
    </div>
  );
}

// MiniWeek 是首页上的小样：七根细柱子，不分类。
export function MiniWeek({ days }: { days: Days }) {
  const list = weekOf(addDays(new Date(), -6));
  const max = Math.max(1, ...list.map((d) => sum(days[today(d)])));
  return (
    <svg className="fp-mini" viewBox="0 0 96 44" width="96" height="44" aria-hidden>
      {list.map((d, i) => {
        const n = sum(days[today(d)]);
        const h = n > 0 ? Math.max(4, (n / max) * 44) : 2;
        return <rect key={i} x={i * 14} y={44 - h} width={10} height={h} rx={Math.min(3, h / 2)} className={n > 0 ? "fp-mini-on" : "fp-mini-off"} />;
      })}
    </svg>
  );
}
