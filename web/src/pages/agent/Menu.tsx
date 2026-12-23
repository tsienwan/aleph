import { Check, ChevronDown } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Tile } from "../../components/Logos";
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

// Option 是菜单里的一项：名字都从同一条线开始，选中的在最右边打勾；side 是勾前面的一句小字，tag 是名字后面的小标签。
// 名字和说明写不下就折行，不截断。
export function Option({ on, title, tag, hint, side, icon, disabled, onPick }: { on: boolean; title: string; tag?: string; hint?: string; side?: string; icon?: IconType; disabled?: boolean; onPick: () => void }) {
  return (
    <button type="button" role="menuitemradio" aria-checked={on} disabled={disabled} className={`mpick-opt ${on ? "mpick-on" : ""}`} onClick={onPick}>
      {icon && <Tile icon={icon} />}
      <span className="mpick-opt-text">
        <span className="mpick-name">
          {title}
          {tag && <span className="mpick-tag">{tag}</span>}
        </span>
        {hint && <small>{hint}</small>}
      </span>
      {side && <span className="mpick-side">{side}</span>}
      <span className="mpick-tick">{on && <Check size={17} strokeWidth={2.4} aria-hidden />}</span>
    </button>
  );
}

// Action 是菜单最下面的一件事，和上面的选项隔开。
export function Action({ icon: Icon, title, hint, disabled, onPick }: { icon: IconType; title: string; hint: string; disabled?: boolean; onPick: () => void }) {
  return (
    <button type="button" role="menuitem" className="mpick-opt mpick-act" disabled={disabled} onClick={onPick}>
      <Tile icon={Icon} />
      <span className="mpick-opt-text">
        <span>{title}</span>
        <small>{hint}</small>
      </span>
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
