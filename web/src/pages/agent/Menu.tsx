import { Check, ChevronDown } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { IconType } from "../../components/Logos";
import { useFit } from "../../components/fit";
import { Sheet } from "../../components/Sheet";
import { useMedia } from "../../components/ui";

// Menu 是输入框里的一个选项按钮：手机上点开是从底部升起的弹窗（和别处一样），电脑上是贴着按钮的小菜单，点外面就关。
export function Menu({ label, icon, value, className = "", children }: { label: string; icon: ReactNode; value: string; className?: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false);
  const wide = useMedia("(min-width: 900px)");
  const box = useRef<HTMLDivElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  useFit(pop, open && wide);
  // 选项多的时候，一打开就能看见现在选的是哪个（弹窗在自己的 effect 里显示，比这里早，量得到位置）
  useEffect(() => {
    const el = pop.current;
    const on = open && el?.querySelector<HTMLElement>(".mpick-on");
    if (el && on) el.scrollTop = on.offsetTop - (el.clientHeight - on.offsetHeight) / 2;
  }, [open]);
  useEffect(() => {
    if (!open || !wide) return;
    const off = (e: PointerEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", off);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("pointerdown", off);
      document.removeEventListener("keydown", esc);
    };
  }, [open, wide]);
  return (
    <div className={`mpick ${className}`} ref={box}>
      <button type="button" className="mpick-btn" aria-haspopup={wide ? "menu" : "dialog"} aria-expanded={open} aria-label={label} title={label} onClick={() => setOpen(!open)}>
        {icon}
        <span className="ellipsis">{value}</span>
        <ChevronDown size={14} aria-hidden />
      </button>
      {open && wide && (
        <div className="mpick-menu" ref={pop} role="menu" aria-label={label}>
          {children(() => setOpen(false))}
        </div>
      )}
      {open && !wide && (
        <Sheet title={label} onClose={() => setOpen(false)}>
          <div className="mpick-sheet" ref={pop} role="menu" aria-label={label}>
            {children(() => setOpen(false))}
          </div>
        </Sheet>
      )}
    </div>
  );
}

// Option 是菜单里的一项：打勾固定在最左边一列，名字从同一条线开始；side 是右边靠右对齐的一句小字。
// 名字和说明写不下就折行，不截断。
export function Option({ on, title, hint, side, icon: Icon, disabled, onPick }: { on: boolean; title: string; hint?: string; side?: string; icon?: IconType; disabled?: boolean; onPick: () => void }) {
  return (
    <button type="button" role="menuitemradio" aria-checked={on} disabled={disabled} className={`mpick-opt ${on ? "mpick-on" : ""}`} onClick={onPick}>
      <span className="mpick-tick">{on && <Check size={16} strokeWidth={2.4} aria-hidden />}</span>
      {Icon && <Icon size={18} aria-hidden />}
      <span className="mpick-opt-text">
        <span>{title}</span>
        {hint && <small>{hint}</small>}
      </span>
      {side && <span className="mpick-side">{side}</span>}
    </button>
  );
}

// Group 是菜单里的一组：上面一行小标题，side 靠右。
export function Group({ label, side, children }: { label: string; side?: string; children: ReactNode }) {
  return (
    <div className="mpick-group">
      <p className="mpick-label">
        <span>{label}</span>
        {side && <span>{side}</span>}
      </p>
      {children}
    </div>
  );
}
