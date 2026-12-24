import { Check } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { Sheet } from "./Sheet";
import { useMedia } from "./ui";

// 一个按钮和它打开的一列事（“更多”、换话题、新建）：电脑上是贴着按钮的小菜单，下面放不下就往上开；手机上是从底部升起的弹窗，分成几块。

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
  anchor: HTMLElement; // 贴着哪个按钮
  label: string; // 念给读屏听的
  title: string; // 手机上弹窗的标题
  sub?: string;
  icon?: ReactNode; // 标题前面的图标
  items: DropItem[];
  side?: "left" | "right"; // 和按钮的哪一边对齐
  onClose: () => void;
}

const EDGE = 12; // 离屏幕边上至少留这么多
const GAP = 6; // 离按钮这么远

export function DropMenu({ anchor, label, title, sub, icon, items, side = "right", onClose }: MenuProps) {
  const wide = useMedia("(min-width: 900px)");
  const pop = useRef<HTMLDivElement>(null);
  const shut = useRef(onClose);
  shut.current = onClose;

  useLayoutEffect(() => {
    const el = pop.current;
    if (!wide || !el) return;
    const b = anchor.getBoundingClientRect();
    const { clientWidth: W, clientHeight: H } = document.documentElement;
    const below = H - b.bottom - GAP - EDGE;
    const above = b.top - GAP - EDGE;
    const up = el.offsetHeight > below && above > below;
    el.style.maxHeight = `${Math.min(460, up ? above : below)}px`;
    const w = el.offsetWidth;
    el.style.left = `${Math.max(EDGE, Math.min(side === "right" ? b.right - w : b.left, W - w - EDGE))}px`;
    el.style.top = `${up ? b.top - GAP - el.offsetHeight : b.bottom + GAP}px`;
    el.style.transformOrigin = `${side} ${up ? "bottom" : "top"}`;
  }, [wide, anchor, side]);

  useEffect(() => {
    const el = pop.current;
    if (!wide || !el) return;
    const all = () => [...el.querySelectorAll<HTMLElement>("[role=menuitem]")];
    // 用键盘打开的，焦点直接到第一项，关掉时还给按钮；用鼠标点开的不动焦点，免得关掉后按钮上留一圈框
    if (anchor.matches(":focus-visible")) all()[0]?.focus();
    const from = anchor.getBoundingClientRect();
    const close = () => shut.current();
    const off = (e: PointerEvent) => !el.contains(e.target as Node) && !anchor.contains(e.target as Node) && close();
    const moved = () => {
      const b = anchor.getBoundingClientRect();
      if (Math.abs(b.top - from.top) + Math.abs(b.left - from.left) > 4) close(); // 页面滚走了，菜单不再贴着按钮
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" || e.key === "Tab") {
        e.preventDefault();
        return close();
      }
      const list = all();
      const i = list.indexOf(document.activeElement as HTMLElement);
      const to = { ArrowDown: i + 1, ArrowUp: i < 0 ? list.length - 1 : i - 1, Home: 0, End: list.length - 1 }[e.key];
      if (to === undefined || !list.length) return;
      e.preventDefault();
      list[(to + list.length) % list.length].focus();
    };
    document.addEventListener("pointerdown", off);
    document.addEventListener("keydown", key);
    document.addEventListener("scroll", moved, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("pointerdown", off);
      document.removeEventListener("keydown", key);
      document.removeEventListener("scroll", moved, true);
      window.removeEventListener("resize", close);
      if (el.contains(document.activeElement)) anchor.focus({ preventScroll: true });
    };
  }, [wide, anchor]);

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
      <a key={x.key ?? i} role="menuitem" className={cls} {...link} onClick={act}>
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
      <div ref={pop} className="drop-menu" role="menu" aria-label={label}>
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
      <div className="drop-sheet" role="menu" aria-label={label}>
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
