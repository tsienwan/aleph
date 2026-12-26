import { Sparkles } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { KeyboardEvent, PointerEvent } from "react";
import { useMedia } from "../../components/ui";
import { k, t } from "../../i18n";
import { Illustration } from "./Illustration";

const picks = [
  { id: "bill", title: k("随手记账"), lead: k("截屏识别，或输入文字。"), end: k("可开启自动入账。") },
  { id: "today", title: k("今日安排"), lead: k("今天的日程和待办，"), end: k("一张清单看清楚。") },
  { id: "files", title: k("存到 Lumibox"), lead: k("分享照片或文件，"), end: k("存进指定目录。") },
  { id: "idea", title: k("灵感速记"), lead: k("说一句，或写下来。"), end: k("交给助手整理。") },
] as const;

const holdMs = 400;

export function Featured({ onOpen, covered }: { onOpen: (id: string) => void; covered: boolean }) {
  const root = useRef<HTMLElement>(null);
  const touch = useRef<{ x: number; y: number; id: number; at: number } | null>(null);
  const ignoreTap = useRef(false);
  const [index, setIndex] = useState(0);
  const [visible, setVisible] = useState(false);
  const [holding, setHolding] = useState(false);
  const reduce = useMedia("(prefers-reduced-motion: reduce)");
  const running = visible && !covered && !holding && !reduce;

  useEffect(() => {
    let inView = true;
    const update = () => setVisible(inView && !document.hidden);
    update();
    const observer = new IntersectionObserver(([entry]) => {
      inView = entry.isIntersecting;
      update();
    });
    observer.observe(root.current!);
    document.addEventListener("visibilitychange", update);
    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", update);
    };
  }, []);
  useEffect(() => {
    if (!running) return;
    const timer = window.setTimeout(() => {
      if (!touch.current) setIndex((index + 1) % picks.length);
    }, 6000);
    return () => clearTimeout(timer);
  }, [index, running]);

  const step = (direction: number) => (index + direction + picks.length) % picks.length;
  const keyDown = (e: KeyboardEvent<HTMLElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    const next = e.key === "ArrowLeft" ? step(-1) : e.key === "ArrowRight" ? step(1) :
      e.key === "Home" ? 0 : e.key === "End" ? picks.length - 1 : null;
    if (next === null) return;
    e.preventDefault();
    setIndex(next);
  };
  const press = (e: PointerEvent<HTMLButtonElement>) => {
    if (!e.isPrimary || e.button !== 0) return;
    ignoreTap.current = false;
    touch.current = { id: e.pointerId, x: e.clientX, y: e.clientY, at: performance.now() };
    e.currentTarget.setPointerCapture(e.pointerId);
    setHolding(true);
  };
  const move = (e: PointerEvent<HTMLButtonElement>) => {
    const start = touch.current;
    if (start?.id === e.pointerId && Math.hypot(e.clientX - start.x, e.clientY - start.y) > 10) ignoreTap.current = true;
  };
  const release = (e: PointerEvent<HTMLButtonElement>) => {
    const start = touch.current;
    if (start?.id !== e.pointerId) return;
    touch.current = null;
    setHolding(false);
    const x = e.clientX - start.x, y = e.clientY - start.y;
    // 长按松手后浏览器仍可能派发 click。只恢复轮播，不能顺便打开详情。
    if (e.type !== "pointerup" || performance.now() - start.at >= holdMs || Math.hypot(x, y) > 10) ignoreTap.current = true;
    if (e.type === "pointerup" && Math.abs(x) > Math.max(32, Math.abs(y) * 1.3)) setIndex(step(x < 0 ? 1 : -1));
  };
  const label = t("第 {n} 项，共 {total} 项，{name}", { n: index + 1, total: picks.length, name: t(picks[index].title) });
  return (
    <section className="shortcut-feature" ref={root} aria-label={t("推荐的快捷指令")} onKeyDown={keyDown}>
      <button type="button" className="sf-open" aria-haspopup="dialog" aria-label={t("查看指令") + " · " + label}
        onPointerDown={press} onPointerMove={move} onPointerUp={release}
        onPointerCancel={release} onLostPointerCapture={release}
        onClick={(e) => {
          if (e.detail && ignoreTap.current) return;
          onOpen(picks[index].id);
        }}>
        {picks.map(({ id, title, lead, end }, i) => (
          <span key={id} className={"sf-slide sf-" + id} aria-hidden={i !== index} inert={i !== index}>
            <span className="sf-label"><Sparkles size={15} aria-hidden />{t("推荐")}</span>
            <strong>{t(title)}</strong>
            <span className="sf-copy">{t(lead)} <span>{t(end)}</span></span>
            <Illustration action={id} />
          </span>
        ))}
        <span className="sf-cta">{t("查看指令")}</span>
        <span className="sf-dots" aria-hidden>
          {picks.map(({ id }, i) => <span key={id} className={index === i ? "current" : undefined} />)}
        </span>
      </button>
    </section>
  );
}
