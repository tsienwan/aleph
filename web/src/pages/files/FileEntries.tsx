import { useEffect, useRef } from "react";
import type { ReactNode } from "react";

interface Props {
  grid: boolean;
  children: ReactNode;
  onMenu: (index: number, at: HTMLElement, point?: { x: number; y: number }) => void;
}

// 整个目录共用一套手势监听。点按仍交给链接或按钮，长按后只拦下这次手势合成的点击。
export function FileEntries({ grid, children, onMenu }: Props) {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = root.current!;
    let hold: { pointer: number; x: number; y: number; at: HTMLElement; timer: number } | undefined;
    let consumed = false;
    const entry = (event: Event) => {
      const at = event.target instanceof Element && event.target.closest<HTMLElement>("[data-file-index]");
      return at && el.contains(at) ? at : null;
    };
    const cancel = () => {
      if (hold) window.clearTimeout(hold.timer);
      hold = undefined;
    };
    const show = () => {
      const press = hold;
      cancel();
      if (!press || !el.contains(press.at)) return;
      consumed = true;
      onMenu(Number(press.at.dataset.fileIndex), press.at, { x: press.x, y: press.y });
    };
    const start = (event: PointerEvent) => {
      cancel();
      consumed = false;
      if (!event.isPrimary || event.button !== 0 || event.pointerType === "mouse") return;
      const at = entry(event);
      if (!at) return;
      hold = { pointer: event.pointerId, x: event.clientX, y: event.clientY, at, timer: window.setTimeout(show, 450) };
    };
    const move = (event: PointerEvent) => {
      if (hold && (event.pointerId !== hold.pointer || Math.hypot(event.clientX - hold.x, event.clientY - hold.y) > 10)) cancel();
    };
    const context = (event: MouseEvent) => {
      const at = entry(event);
      if (!at) return;
      event.preventDefault();
      if (consumed) return;
      if (hold) return show();
      if ("pointerType" in event && event.pointerType === "touch") return;
      onMenu(Number(at.dataset.fileIndex), at, { x: event.clientX, y: event.clientY });
    };
    const key = (event: KeyboardEvent) => {
      if (event.key !== "ContextMenu" && !(event.shiftKey && event.key === "F10")) return;
      const at = entry(event);
      if (!at) return;
      event.preventDefault();
      cancel();
      onMenu(Number(at.dataset.fileIndex), at);
    };
    const click = (event: MouseEvent) => {
      if (!consumed || event.detail === 0) return;
      consumed = false;
      event.preventDefault();
      event.stopPropagation();
    };

    const listeners = new AbortController();
    const opts = { signal: listeners.signal, capture: true };
    document.addEventListener("pointerdown", start, opts);
    document.addEventListener("pointermove", move, opts);
    document.addEventListener("pointerup", cancel, opts);
    document.addEventListener("pointercancel", cancel, opts);
    document.addEventListener("scroll", cancel, opts);
    document.addEventListener("visibilitychange", cancel, opts);
    window.addEventListener("blur", cancel, opts);
    // 底部菜单已经盖住原条目，松手时浏览器可能把点击送到遮罩。
    document.addEventListener("click", click, opts);
    el.addEventListener("contextmenu", context, opts);
    el.addEventListener("keydown", key, opts);
    return () => {
      cancel();
      listeners.abort();
    };
  }, [grid, onMenu]);

  return <div className={grid ? "tile-grid" : "card list file-list"} ref={root}>{children}</div>;
}
