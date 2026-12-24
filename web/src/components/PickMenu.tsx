import { Check } from "lucide-react";
import { useRef, useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import { haptic } from "../haptics";
import { SheetHead } from "./Reader";

// PickMenu 是一个按钮，点开从几项里选一项。
// 列表是一个模态 dialog（焦点、Esc、点外面关闭都由浏览器管）：手机上从底部升起，电脑上贴着按钮弹出来。
export function PickMenu<K extends string>({ title, className, label, disabled, value, options, onPick, children }: { title: string; className: string; label?: string; disabled?: boolean; value: K; options: { key: K; label: string; sub?: string }[]; onPick: (v: K) => void; children: ReactNode }) {
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  const show = () => {
    const d = pop.current;
    const r = btn.current?.getBoundingClientRect();
    if (!d || !r) return;
    // 电脑上：右边对齐按钮；下面放得下就往下弹，放不下就往上（手机上的样式不用这几个值）
    const below = window.innerHeight - r.bottom - 14;
    const up = below < 300 && r.top > below;
    d.style.setProperty("--pop-right", `${document.documentElement.clientWidth - r.right}px`);
    d.style.setProperty("--pop-top", up ? "auto" : `${r.bottom + 6}px`);
    d.style.setProperty("--pop-bottom", up ? `${window.innerHeight - r.top + 6}px` : "auto");
    d.style.setProperty("--pop-max", `${Math.min(420, (up ? r.top : window.innerHeight - r.bottom) - 14)}px`);
    d.showModal();
    setOpen(true);
    d.querySelector<HTMLElement>('[aria-checked="true"]')?.focus();
  };
  // 上下键在选项之间走
  const onKey = (e: KeyboardEvent) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const all = [...(pop.current?.querySelectorAll<HTMLElement>("[role=menuitemradio]") ?? [])];
    all[(all.indexOf(document.activeElement as HTMLElement) + step + all.length) % all.length]?.focus();
  };

  return (
    <>
      <button ref={btn} type="button" className={className} disabled={disabled} aria-label={label} aria-haspopup="menu" aria-expanded={open} onClick={show}>
        {children}
      </button>
      <dialog ref={pop} className="lang-pop" aria-label={title} onClose={() => setOpen(false)} onClick={(e) => e.target === pop.current && pop.current?.close()}>
        <SheetHead title={title} onClose={() => pop.current?.close()} />
        <div className="lang-list" role="menu" aria-label={title} onKeyDown={onKey}>
          {options.map((o) => (
            <button
              key={o.key}
              type="button"
              role="menuitemradio"
              aria-checked={value === o.key}
              className="menu-item"
              onClick={() => {
                onPick(o.key);
                haptic("tap");
                pop.current?.close();
              }}
            >
              <span className="lang-name">
                {o.label}
                {o.sub && <small>{o.sub}</small>}
              </span>
              {value === o.key && <Check size={18} aria-hidden />}
            </button>
          ))}
        </div>
      </dialog>
    </>
  );
}
