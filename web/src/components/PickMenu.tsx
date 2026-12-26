import { Check, ChevronsUpDown } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import { haptic } from "../haptics";
import { SheetHead } from "./Reader";
import { giveBack, popAt, POPS, walk } from "./menu";

// PickMenu 是一个按钮，点开从几项里选一项。
// 列表是一个模态 dialog（焦点、Esc、点外面关闭都由浏览器管）：手机上从底部升起，电脑上贴着按钮弹出来。
export interface PickOption<K extends string> {
  key: K;
  label: string;
  leading?: ReactNode;
  sub?: string;
  group?: string; // 选项多时分成几组：同一组的挨着放，第一项上面写组名
}

export function PickMenu<K extends string>({ title, className, label, disabled, value, options, onPick, children }: { title: string; className: string; label?: string; disabled?: boolean; value: K; options: PickOption<K>[]; onPick: (v: K) => void; children: ReactNode }) {
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const keys = useRef(false); // 是不是用键盘在操作

  const show = () => {
    const d = pop.current;
    const b = btn.current;
    if (!d || !b) return;
    keys.current = b.matches(":focus-visible");
    d.style.removeProperty("--pop-max");
    d.showModal();
    // 电脑上：右边对齐按钮；下面放得下就往下弹，放不下就往上。打开以后才量得到有多高，画出来之前就摆好（手机上的样式不用这几个值）
    const at = popAt(b.getBoundingClientRect(), d.offsetWidth, d.offsetHeight, "right", 420);
    d.style.setProperty("--pop-left", `${at.left}px`);
    d.style.setProperty("--pop-top", `${at.top}px`);
    d.style.setProperty("--pop-max", `${at.room}px`);
    setOpen(true);
    d.querySelector<HTMLElement>('[aria-checked="true"]')?.focus();
  };
  const onKey = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key === "Tab" && window.matchMedia(POPS).matches) {
      e.preventDefault();
      pop.current?.close();
    } else if (walk(e, e.currentTarget)) keys.current = true;
  };
  // 电脑上贴着按钮：页面滚走了、窗口变了就收起来，不留它一个悬在那里
  useEffect(() => {
    if (!open || !window.matchMedia(POPS).matches) return;
    const from = btn.current!.getBoundingClientRect().top;
    const shut = () => pop.current?.close();
    const moved = () => Math.abs((btn.current?.getBoundingClientRect().top ?? 0) - from) > 4 && shut();
    document.addEventListener("scroll", moved, true);
    window.addEventListener("resize", shut);
    return () => {
      document.removeEventListener("scroll", moved, true);
      window.removeEventListener("resize", shut);
    };
  }, [open]);

  return (
    <>
      <button ref={btn} type="button" className={className} disabled={disabled} aria-label={label} aria-haspopup="menu" aria-expanded={open} onClick={show}>
        {children}
      </button>
      <dialog ref={pop} className="lang-pop" aria-label={title} onClose={() => (setOpen(false), btn.current && giveBack(btn.current, keys.current))} onClick={(e) => e.target === pop.current && pop.current?.close()}>
        <SheetHead title={title} onClose={() => pop.current?.close()} />
        <div className="lang-list" role="menu" aria-label={title} onKeyDown={onKey}>
          {options.map((o, i) => (
            <Fragment key={o.key}>
              {o.group && o.group !== options[i - 1]?.group && <span className="lang-group">{o.group}</span>}
              <button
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
                {o.leading}
                <span className="lang-name">
                  {o.label}
                  {o.sub && <small>{o.sub}</small>}
                </span>
                {value === o.key && <Check size={18} aria-hidden />}
              </button>
            </Fragment>
          ))}
        </div>
      </dialog>
    </>
  );
}

// PickRow 是分组里的一行：左边名字和说明，右边现在选的，整行点开再选。now 不给就写选中那一项的名字。
export function PickRow<K extends string>({ title, hint, now, disabled, value, options, onPick }: { title: string; hint?: string; now?: string; disabled?: boolean; value: K; options: PickOption<K>[]; onPick: (v: K) => void }) {
  return (
    <PickMenu title={title} className="set-row set-row-btn" disabled={disabled} value={value} options={options} onPick={onPick}>
      <span className="row-text">
        <strong>{title}</strong>
        {hint && <span>{hint}</span>}
      </span>
      <span className="set-val">{now ?? options.find((o) => o.key === value)?.label}</span>
      <ChevronsUpDown size={16} className="set-chev" aria-hidden />
    </PickMenu>
  );
}
