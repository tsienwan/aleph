import { ChevronLeft, ChevronRight, Maximize, Minimize, NotebookText } from "lucide-react";
import { memo, useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties } from "react";
import { t } from "../i18n";
import type { Deck, Shape, Slide, Text } from "../slides";

// 看 PPT：中间是当前这一页，旁边（手机上是下面）排着每一页的小图，点哪个看哪个；方向键、左右滑也能翻，可以全屏。
// 一页的宽度是 100cqw（styles 里把 .slide 设成容器），所有字号和间距按页宽换算，画成多大版式都不变，小图和大图是同一套画法。

type Pt = (n: number) => string;
export const ptOf =
  (deck: Deck): Pt =>
  (n) =>
    `${((n / deck.width) * 100).toFixed(4)}cqw`;

const KEYS: Record<string, number> = { ArrowRight: 1, ArrowDown: 1, PageDown: 1, ArrowLeft: -1, ArrowUp: -1, PageUp: -1, Home: -Infinity, End: Infinity };

export function Slides({ deck }: { deck: Deck }) {
  const total = deck.slides.length;
  const ratio = deck.width / deck.height;
  const pt = useMemo(() => ptOf(deck), [deck]);
  const [cur, setCur] = useState(0);
  const [notes, setNotes] = useState(false);
  const [full, setFull] = useState(false);
  const main = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLOListElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const touch = useRef<number | null>(null);
  const go = (d: number) => setCur((n) => Math.max(0, Math.min(total - 1, n + d)));

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (!(e.key in KEYS) || e.ctrlKey || e.metaKey || e.altKey) return;
      e.preventDefault();
      setCur((n) => Math.max(0, Math.min(total - 1, n + KEYS[e.key])));
    };
    const size = () => setFull(!!document.fullscreenElement);
    window.addEventListener("keydown", key);
    document.addEventListener("fullscreenchange", size);
    return () => {
      window.removeEventListener("keydown", key);
      document.removeEventListener("fullscreenchange", size);
    };
  }, [total]);

  useEffect(() => box.current?.focus({ preventScroll: true }), []); // 打开就能用方向键，焦点框也不会出现在“关闭”上

  // 当前页的小图一直露着
  useEffect(() => {
    list.current?.children[cur]?.scrollIntoView({ block: "nearest", inline: "center", behavior: "smooth" });
  }, [cur]);

  const s = deck.slides[cur];
  if (!s) return <p className="preview-note">{t("这个文件是空的。")}</p>;
  return (
    <div className="deck" ref={box} tabIndex={-1}>
      {total > 1 && (
        <ol className="deck-list" ref={list} aria-label={t("所有页")}>
          {deck.slides.map((x, i) => (
            <li key={i}>
              <button type="button" className="deck-thumb" aria-current={i === cur || undefined} aria-label={t("第 {n} 页", { n: i + 1 })} onClick={() => setCur(i)}>
                <span className="deck-no">{i + 1}</span>
                <span className="deck-mini" style={{ aspectRatio: ratio }} inert>
                  <SlideView s={x} ratio={ratio} pt={pt} />
                </span>
              </button>
            </li>
          ))}
        </ol>
      )}
      <div className="deck-main" ref={main}>
        <div
          className="deck-stage"
          onClick={full ? () => go(1) : undefined}
          onTouchStart={(e) => (touch.current = e.touches.length === 1 ? e.touches[0].clientX : null)}
          onTouchEnd={(e) => {
            if (touch.current === null) return;
            const dx = e.changedTouches[0].clientX - touch.current;
            touch.current = null;
            if (Math.abs(dx) > 48) go(dx < 0 ? 1 : -1);
          }}
        >
          <div className="deck-page" style={{ "--ratio": ratio } as CSSProperties} role="img" aria-label={t("第 {n} 页", { n: cur + 1 })}>
            <SlideView s={s} ratio={ratio} pt={pt} />
          </div>
        </div>
        {notes && (
          <div className="slide-notes">
            {s.notes.length ? s.notes.map((n, i) => <p key={i}>{n}</p>) : <p className="slide-none">{t("这一页没有备注。")}</p>}
          </div>
        )}
        <div className="deck-foot">
          <div className="deck-turn">
            <button type="button" className="deck-btn" disabled={cur === 0} onClick={() => go(-1)} aria-label={t("上一页")} title={t("上一页")}>
              <ChevronLeft size={20} strokeWidth={2} aria-hidden />
            </button>
            <span className="deck-at" aria-live="polite">
              {cur + 1} / {total}
            </span>
            <button type="button" className="deck-btn" disabled={cur === total - 1} onClick={() => go(1)} aria-label={t("下一页")} title={t("下一页")}>
              <ChevronRight size={20} strokeWidth={2} aria-hidden />
            </button>
          </div>
          <div className="deck-side">
            {deck.slides.some((x) => x.notes.length) && (
              <button type="button" className="deck-btn" aria-pressed={notes} onClick={() => setNotes(!notes)} aria-label={t("备注")} title={t("备注")}>
                <NotebookText size={18} strokeWidth={1.9} aria-hidden />
              </button>
            )}
            {document.fullscreenEnabled && (
              <button type="button" className="deck-btn" onClick={() => (full ? document.exitFullscreen() : main.current?.requestFullscreen())} aria-label={full ? t("退出全屏") : t("全屏")} title={full ? t("退出全屏") : t("全屏")}>
                {full ? <Minimize size={18} strokeWidth={1.9} aria-hidden /> : <Maximize size={18} strokeWidth={1.9} aria-hidden />}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

const CLIPS: Record<string, string> = {
  triangle: "polygon(50% 0, 100% 100%, 0 100%)",
  rtTriangle: "polygon(0 0, 100% 100%, 0 100%)",
  diamond: "polygon(50% 0, 100% 50%, 50% 100%, 0 50%)",
  hexagon: "polygon(25% 0, 75% 0, 100% 50%, 75% 100%, 25% 100%, 0 50%)",
  parallelogram: "polygon(25% 0, 100% 0, 75% 100%, 0 100%)",
  trapezoid: "polygon(25% 0, 75% 0, 100% 100%, 0 100%)",
  homePlate: "polygon(0 0, 75% 0, 100% 50%, 75% 100%, 0 100%)",
  chevron: "polygon(0 0, 75% 0, 100% 50%, 75% 100%, 0 100%, 25% 50%)",
  rightArrow: "polygon(0 25%, 60% 25%, 60% 0, 100% 50%, 60% 100%, 60% 75%, 0 75%)",
  leftArrow: "polygon(100% 25%, 40% 25%, 40% 0, 0 50%, 40% 100%, 40% 75%, 100% 75%)",
  downArrow: "polygon(25% 0, 75% 0, 75% 60%, 100% 60%, 50% 100%, 0 60%, 25% 60%)",
  upArrow: "polygon(25% 100%, 75% 100%, 75% 40%, 100% 40%, 50% 0, 0 40%, 25% 40%)",
};

// 用 memo：翻页时旁边那一列小页面不用跟着重画
export const SlideView = memo(function SlideView({ s, ratio, pt }: { s: Slide; ratio: number; pt: Pt }) {
  return (
    <div className="slide" style={{ aspectRatio: ratio, background: s.back }}>
      {s.image && <img className="slide-back" src={s.image} alt="" />}
      {s.shapes.map((x, i) => (
        <ShapeView key={i} s={x} ratio={ratio} pt={pt} />
      ))}
    </div>
  );
});

function ShapeView({ s, ratio, pt }: { s: Shape; ratio: number; pt: Pt }) {
  const at: CSSProperties = { left: `${s.x}%`, top: `${s.y}%`, width: `${s.w}%`, height: `${s.h}%`, transform: s.turn ? `rotate(${s.turn}deg)` : undefined };
  if (/line|connector/i.test(s.geom))
    return (
      <svg className="slide-line" style={at} viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden>
        <line x1="0" y1={s.flip ? 100 : 0} x2="100" y2={s.flip ? 0 : 100} style={{ stroke: s.edge?.color, strokeWidth: pt(s.edge?.width ?? 1) }} vectorEffect="non-scaling-stroke" />
      </svg>
    );
  const side = Math.min(s.w, s.h / ratio); // 短边，换算成页宽的百分之几
  const look: CSSProperties = {
    background: s.fill,
    border: s.edge ? `${pt(s.edge.width)} solid ${s.edge.color}` : undefined,
    borderRadius: s.geom === "ellipse" ? "50%" : s.round ? `${((side * s.round) / 100).toFixed(3)}cqw` : undefined,
    clipPath: CLIPS[s.geom],
  };
  return (
    <div className="slide-shape" style={at}>
      {(s.fill || s.edge || s.image) && (
        <div className="slide-look" style={look}>
          {s.image && <Cropped {...s.image} />}
        </div>
      )}
      {s.text && <TextBox text={s.text} pt={pt} />}
      {s.table && (
        <table className="slide-table">
          <colgroup>
            {s.table.cols.map((w, i) => (
              <col key={i} style={{ width: `${w}%` }} />
            ))}
          </colgroup>
          <tbody>
            {s.table.rows.map((r, i) => (
              <tr key={i}>
                {r.map((c, j) => (
                  <td key={j} style={{ background: c.fill, padding: c.text.inset.map(pt).join(" ") }}>
                    <Paras text={c.text} pt={pt} />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

function Cropped({ src, crop: [top, right, bottom, left] }: { src: string; crop: [number, number, number, number] }) {
  const w = 1 - left - right || 1;
  const h = 1 - top - bottom || 1;
  return <img src={src} alt="" style={{ width: `${100 / w}%`, height: `${100 / h}%`, left: `${(-left / w) * 100}%`, top: `${(-top / h) * 100}%` }} />;
}

function TextBox({ text, pt }: { text: Text; pt: Pt }) {
  return (
    <div className="slide-text" style={{ justifyContent: text.anchor, padding: text.inset.map(pt).join(" ") }}>
      <Paras text={text} pt={pt} />
    </div>
  );
}

function Paras({ text, pt }: { text: Text; pt: Pt }) {
  return (
    <>
      {text.paras.map((p, i) => (
        <p key={i} style={{ textAlign: p.align, paddingLeft: pt(p.indent), marginTop: i ? pt(p.before) : undefined, lineHeight: 1.2 * p.line, fontSize: pt(p.runs[0].size) }}>
          {p.bullet && p.runs.some((r) => r.text) && (
            <span className="slide-bullet" style={{ marginLeft: pt(-Math.max(p.hang, 0)), minWidth: pt(Math.max(p.hang, 0)), color: p.runs[0].color }}>
              {p.bullet}
            </span>
          )}
          {p.runs.map((r, j) => (
            <span key={j} style={{ fontSize: pt(r.size), fontWeight: r.bold ? 700 : 400, fontStyle: r.italic ? "italic" : undefined, textDecoration: r.under ? "underline" : undefined, color: r.color }}>
              {r.text || "\u200b"}
            </span>
          ))}
        </p>
      ))}
    </>
  );
}
