import { Check, ChevronDown } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Tile } from "../../components/Logos";
import type { IconType } from "../../components/Logos";
import { useFit } from "../../components/fit";
import { giveBack, popAt, walk } from "../../components/menu";
import { Sheet } from "../../components/Sheet";
import { useMedia } from "../../components/ui";

const TALL = 560; // 菜单最高多少：再长就在里面滚

// Menu 是输入框里的一个选项按钮：手机上点开是从底部升起的弹窗（和别处一样），电脑上是贴着按钮的小菜单，点外面就关。
// row 是表单里的写法：占一整行，左边写这一项叫什么，右边写现在选的；菜单和这一行一样宽，放在最上层，表单在弹窗里滚也不会被裁掉。
// tail 接在 value 后面（现在是哪个模型），一行写不下就整个折下去，不从名字中间断开。
export function Menu({ label, icon, value, tail, row, disabled, className = "", children }: { label: string; icon: ReactNode; value: string; tail?: string; row?: string; disabled?: boolean; className?: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false);
  const wide = useMedia("(min-width: 900px)");
  const box = useRef<HTMLDivElement>(null);
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  useFit(pop, open && wide && !row);
  // 平时往上弹（输入框在最下面）；表单里的那几行上下都可能有地方，哪边放得下就往哪边
  useLayoutEffect(() => {
    const el = pop.current;
    const b = btn.current;
    if (!open || !wide || !el || !b) return;
    const r = b.getBoundingClientRect();
    if (!row) {
      const head = document.querySelector(".topbar")?.getBoundingClientRect().bottom ?? 0;
      el.style.maxHeight = `${Math.min(TALL, Math.max(160, r.top - head - 22))}px`;
      return;
    }
    el.showPopover();
    el.style.width = `${r.width}px`;
    const at = popAt(r, r.width, el.offsetHeight, "left", TALL);
    el.style.left = `${at.left}px`;
    el.style.top = `${at.top}px`;
    el.style.maxHeight = `${at.room}px`;
    // 贴着这一行：表单滚走了、窗口变了就收起来，不留它一个悬在那里
    const moved = () => Math.abs(b.getBoundingClientRect().top - r.top) > 4 && shut.current();
    const resized = () => shut.current();
    document.addEventListener("scroll", moved, true);
    window.addEventListener("resize", resized);
    return () => {
      document.removeEventListener("scroll", moved, true);
      window.removeEventListener("resize", resized);
    };
  }, [open, wide, row]);
  // 选项多的时候，一打开就能看见现在选的是哪个（弹窗在自己的 effect 里显示，比这里早，量得到位置）
  useEffect(() => {
    const el = pop.current;
    const on = open && el?.querySelector<HTMLElement>(".mpick-on");
    if (el && on) el.scrollTop = on.offsetTop - (el.clientHeight - on.offsetHeight) / 2;
  }, [open]);
  const keys = useRef(false); // 是不是用键盘在操作
  // 焦点要在菜单拿掉之前还给按钮，拿掉以后就看不出焦点原来在里面了。弹窗关掉时浏览器自己会还
  const close = () => {
    const b = btn.current;
    if (b && wide && (b === document.activeElement || pop.current?.contains(document.activeElement))) giveBack(b, keys.current);
    setOpen(false);
  };
  const shut = useRef(close);
  shut.current = close;
  useEffect(() => {
    const el = pop.current;
    const b = btn.current;
    if (!open || !wide || !el || !b) return;
    keys.current = b.matches(":focus-visible");
    if (keys.current) (el.querySelector<HTMLElement>("[aria-checked=true]") ?? el.querySelector<HTMLElement>("[role^=menuitem]"))?.focus({ preventScroll: true });
    const off = (e: PointerEvent) => {
      if (!box.current?.contains(e.target as Node)) shut.current();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" || e.key === "Tab") {
        e.preventDefault();
        shut.current();
      } else if (walk(e, el)) keys.current = true;
      else return;
      e.stopPropagation(); // 菜单用掉的键，页面别再当快捷键
    };
    document.addEventListener("pointerdown", off);
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("pointerdown", off);
      document.removeEventListener("keydown", key, true);
    };
  }, [open, wide]);
  return (
    <div className={`mpick ${row ? "mpick-row" : ""} ${className}`} ref={box}>
      <button ref={btn} type="button" className="mpick-btn" aria-haspopup={wide ? "menu" : "dialog"} aria-expanded={open} aria-label={row && value ? [label, value, tail].filter(Boolean).join(" ") : label} title={row ? undefined : label} disabled={disabled} onClick={() => setOpen(!open)}>
        {icon}
        {row && <span className="mpick-what">{row}</span>}
        <span className="ellipsis">
          {value}
          {tail && (
            <>
              {" · "}
              <span className="mpick-tail">{tail}</span>
            </>
          )}
        </span>
        <ChevronDown size={row ? 16 : 14} aria-hidden />
      </button>
      {open && wide && (
        <div className="mpick-menu" ref={pop} popover={row ? "manual" : undefined} role="menu" aria-label={label}>
          {children(close)}
        </div>
      )}
      {open && !wide && (
        <Sheet title={label} cover={!!box.current?.closest("dialog")} onClose={close}>
          <div className="mpick-sheet" ref={pop} role="menu" aria-label={label} onKeyDown={(e) => walk(e, e.currentTarget)}>
            {children(close)}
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
