import { Check } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { Sheet } from "../../components/Sheet";
import { useMedia } from "../../components/ui";

// Drop 是一个按钮和它打开的一列事：电脑上是贴着按钮往下的小菜单，手机上是从底部升起的弹窗。

export interface DropItem {
  key?: string;
  icon?: LucideIcon;
  label: string;
  side?: string; // 右边一句小字
  on?: boolean; // 现在就是它
  dot?: boolean; // 有没看过的
  danger?: boolean;
  line?: boolean; // 和上面隔一条线
  href?: string; // 在新标签页里打开
  act?: () => void;
}

export function Drop({ label, title = label, items, className = "", side = "right", children }: { label: string; title?: string; items: DropItem[]; className?: string; side?: "left" | "right"; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const wide = useMedia("(min-width: 900px)");
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState({ left: 0, top: 0 });
  useLayoutEffect(() => {
    if (!open || !wide || !btn.current || !pop.current) return;
    const b = btn.current.getBoundingClientRect();
    const w = pop.current.offsetWidth;
    const left = side === "right" ? b.right - w : b.left;
    setAt({ left: Math.max(12, Math.min(left, document.documentElement.clientWidth - w - 12)), top: b.bottom + 6 });
  }, [open, wide, side]);
  useEffect(() => {
    if (!open || !wide) return;
    const shut = () => setOpen(false);
    const off = (e: PointerEvent) => !pop.current?.contains(e.target as Node) && !btn.current?.contains(e.target as Node) && shut();
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") shut();
      const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
      const all = [...(pop.current?.querySelectorAll<HTMLElement>("[role=menuitem]") ?? [])];
      if (!step || !all.length) return;
      e.preventDefault();
      const i = all.indexOf(document.activeElement as HTMLElement);
      all[i < 0 ? (step > 0 ? 0 : all.length - 1) : (i + step + all.length) % all.length].focus();
    };
    document.addEventListener("pointerdown", off);
    document.addEventListener("keydown", key);
    window.addEventListener("resize", shut);
    return () => {
      document.removeEventListener("pointerdown", off);
      document.removeEventListener("keydown", key);
      window.removeEventListener("resize", shut);
    };
  }, [open, wide]);

  const row = (x: DropItem, i: number) => {
    const cls = `drop-item${x.on ? " on" : ""}${x.danger ? " danger" : ""}${x.line ? " line" : ""}`;
    const body = (
      <>
        {x.icon && <x.icon size={wide ? 17 : 21} strokeWidth={1.8} aria-hidden />}
        <span className="drop-text">{x.label}</span>
        {x.dot && <i className="p-dot" />}
        {x.side && <small>{x.side}</small>}
        {x.on && <Check size={16} strokeWidth={2.4} aria-hidden />}
      </>
    );
    const act = () => {
      setOpen(false);
      x.act?.();
    };
    return x.href ? (
      <a key={x.key ?? i} role="menuitem" className={cls} href={x.href} target="_blank" rel="noopener noreferrer" onClick={act}>
        {body}
      </a>
    ) : (
      <button key={x.key ?? i} type="button" role="menuitem" aria-current={x.on || undefined} className={cls} onClick={act}>
        {body}
      </button>
    );
  };
  return (
    <>
      <button ref={btn} type="button" className={`${className}${open ? " open" : ""}`} aria-label={label} title={title} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        {children}
      </button>
      {open &&
        (wide ? (
          createPortal(
            <div ref={pop} className="drop-menu" role="menu" aria-label={label} style={at}>
              {items.map(row)}
            </div>,
            document.body,
          )
        ) : (
          <Sheet title={title} narrow onClose={() => setOpen(false)}>
            <div className="acts" role="menu">
              {items.map(row)}
            </div>
          </Sheet>
        ))}
    </>
  );
}
