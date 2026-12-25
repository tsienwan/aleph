import { Check } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { Sheet } from "./Sheet";
import { EDGE, giveBack, popAt, POPS, walk } from "./menu";
import { useMedia } from "./ui";

// 一个按钮和它打开的一列事（“更多”、换话题、新建）：电脑上是贴着按钮的小菜单，下面放不下就往上开；手机上是从底部升起的弹窗，分成几块。
// 横着拿的手机太矮，也用贴着按钮的小菜单。

export interface DropItem {
  key?: string;
  icon?: LucideIcon;
  label: string;
  side?: string; // 右边一句小字
  on?: boolean; // 现在就是它
  dot?: boolean; // 有没看过的
  danger?: boolean; // 会丢东西的，用红字
  line?: boolean; // 和上面隔开
  href?: string; // 在新标签页里打开
  download?: { url: string; name: string }; // 是一个下载链接
  act?: () => void;
}

interface MenuProps {
  point?: { x: number; y: number }; // 右键菜单跟着指针，其余菜单贴着按钮
  anchor: HTMLElement; // 是哪个按钮打开的
  near?: HTMLElement; // 贴着谁摆，默认就是那个按钮；按钮嵌在一个框里时给那个框，菜单才不压着框
  label: string; // 念给读屏听的
  title: string; // 手机上弹窗的标题
  sub?: string;
  icon?: ReactNode; // 标题前面的图标
  items: DropItem[];
  top?: ReactNode; // 这一列上面自己画的一块（小葵站在哪里）
  className?: string;
  side?: "left" | "right"; // 和按钮的哪一边对齐
  onClose: () => void;
}

export function DropMenu({ anchor, near = anchor, point, label, title, sub, icon, items, top, className = "", side = "right", onClose }: MenuProps) {
  const wide = useMedia(POPS);
  const pop = useRef<HTMLDivElement>(null);
  const shut = useRef(onClose);
  shut.current = onClose;

  useLayoutEffect(() => {
    const el = pop.current;
    if (!wide || !el) return;
    const rect = point ? new DOMRect(point.x, point.y, 0, 0) : near.getBoundingClientRect();
    const edge = point ? (point.x + el.offsetWidth > document.documentElement.clientWidth - EDGE ? "right" : "left") : side;
    const at = popAt(rect, el.offsetWidth, el.offsetHeight, edge);
    el.style.maxHeight = `${at.room}px`;
    el.style.left = `${at.left}px`;
    el.style.top = `${at.top}px`;
    el.style.transformOrigin = `${edge} ${at.up ? "bottom" : "top"}`;
  }, [wide, near, point, side]);

  // 小屏外接键盘也能直接走菜单项。底部弹窗卸载时浏览器可能把焦点留在页面上。
  const byKey = useRef(false);
  useLayoutEffect(() => {
    byKey.current = !wide && !point && anchor.matches(":focus-visible");
  }, [wide, anchor, point]);
  useEffect(() => {
    const el = pop.current;
    if (wide || !el || !byKey.current) return;
    el.querySelector<HTMLElement>("[role^=menuitem]")?.focus({ preventScroll: true });
    return () => {
      if (document.activeElement === document.body && anchor.isConnected) giveBack(anchor, true);
    };
  }, [wide, anchor, point]);

  // 菜单从页面上拿掉之前就要还焦点，等拿掉以后就看不出焦点原来在里面了，所以不用 useEffect
  useLayoutEffect(() => {
    const el = pop.current;
    if (!wide || !el) return;
    // 用键盘打开的，焦点直接到第一项（有现在选的就到那一项）；用鼠标点开的先不动焦点
    let keys = anchor.matches(":focus-visible");
    if (keys) (el.querySelector<HTMLElement>("[aria-checked=true]") ?? el.querySelector<HTMLElement>("[role^=menuitem]"))?.focus({ preventScroll: true });
    const from = anchor.getBoundingClientRect();
    const close = () => shut.current();
    const off = (e: PointerEvent) => !el.contains(e.target as Node) && (point || !anchor.contains(e.target as Node)) && close();
    const moved = () => {
      const b = anchor.getBoundingClientRect();
      if (Math.abs(b.top - from.top) + Math.abs(b.left - from.left) > 4) close(); // 页面滚走了，菜单不再贴着按钮
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" || e.key === "Tab") {
        e.preventDefault();
        close();
      } else if (walk(e, el)) keys = true;
      else return;
      e.stopPropagation(); // 菜单用掉的键，页面别再当快捷键（播放器的方向键、关弹窗的 Esc）
    };
    document.addEventListener("pointerdown", off);
    document.addEventListener("keydown", key, true);
    document.addEventListener("scroll", moved, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("pointerdown", off);
      document.removeEventListener("keydown", key, true);
      document.removeEventListener("scroll", moved, true);
      window.removeEventListener("resize", close);
      if (el.contains(document.activeElement) || document.activeElement === anchor) giveBack(anchor, keys);
    };
  }, [wide, anchor, point]);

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
      onClose();
      x.act?.();
    };
    const link = x.download ? { href: x.download.url, download: x.download.name } : x.href ? { href: x.href, target: "_blank", rel: "noopener noreferrer" } : null;
    return link ? (
      <a
        key={x.key ?? i}
        role="menuitem"
        className={cls}
        {...link}
        onClick={act}
        onKeyDown={(e) => {
          // 链接原生只响应回车。作为菜单项时也允许用空格执行，避免滚动页面。
          if (e.key !== " ") return;
          e.preventDefault();
          if (!e.repeat) e.currentTarget.click();
        }}
      >
        {body}
      </a>
    ) : (
      <button key={x.key ?? i} type="button" role="menuitem" aria-current={x.on || undefined} className={cls} onClick={act}>
        {body}
      </button>
    );
  };

  if (wide)
    return createPortal(
      <div ref={pop} className={`drop-menu ${className}`} role="menu" aria-label={label}>
        {top}
        {items.map(row)}
      </div>,
      anchor.closest("dialog") ?? document.body,
    );
  // 每遇到一项要隔开的（line），就另起一块
  const blocks: DropItem[][] = [];
  for (const x of items) {
    if (x.line || !blocks.length) blocks.push([]);
    blocks[blocks.length - 1].push(x);
  }
  return (
    <Sheet title={title} sub={sub} icon={icon} narrow onClose={onClose}>
      <div ref={pop} className={`drop-sheet ${className}`} role="menu" aria-label={label} onKeyDown={(e) => walk(e, e.currentTarget)}>
        {top}
        {blocks.map((b, i) => (
          <div key={i} className="drop-block" role="none">
            {b.map(row)}
          </div>
        ))}
      </div>
    </Sheet>
  );
}

// Drop 是带着自己那个按钮的菜单。tip 是鼠标指着按钮时的提示。
export function Drop({ label, tip = label, title = label, items, className = "", side, tabIndex, children }: Pick<MenuProps, "label" | "items" | "side"> & { tip?: string; title?: string; className?: string; tabIndex?: number; children: ReactNode }) {
  const [at, setAt] = useState<HTMLElement | null>(null);
  return (
    <>
      <button type="button" className={`${className}${at ? " open" : ""}`} aria-label={label} title={tip} tabIndex={tabIndex} aria-haspopup="menu" aria-expanded={!!at} onClick={(e) => setAt(at ? null : e.currentTarget)}>
        {children}
      </button>
      {at && <DropMenu anchor={at} label={label} title={title} items={items} side={side} onClose={() => setAt(null)} />}
    </>
  );
}
