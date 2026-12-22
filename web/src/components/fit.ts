import { useLayoutEffect } from "react";
import type { RefObject } from "react";

const EDGE = 12; // 离屏幕两边至少留这么多

/** 菜单要往左右挪多少，才整个落在屏幕里；比屏幕还宽时以左边为准。 */
export function shiftInto(left: number, right: number, width: number): number {
  const over = Math.min(0, width - EDGE - right);
  return Math.max(over, EDGE - left);
}

/** 菜单打开时量一下位置，超出屏幕就挪回来；画出来之前就挪好，不会闪。 */
export function useFit(ref: RefObject<HTMLElement | null>, open: boolean) {
  useLayoutEffect(() => {
    if (!open) return;
    const fit = () => {
      const el = ref.current;
      if (!el) return;
      el.style.marginLeft = "";
      // 弹出时的动画会缩放，按布局的宽度算，不用动画中间的尺寸
      const left = (el.offsetParent?.getBoundingClientRect().left ?? 0) + el.offsetLeft;
      const by = shiftInto(left, left + el.offsetWidth, document.documentElement.clientWidth);
      if (by) el.style.marginLeft = `${by}px`;
    };
    fit();
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, [ref, open]);
}
