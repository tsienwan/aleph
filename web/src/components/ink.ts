import { useLayoutEffect } from "react";
import type { RefObject } from "react";

/**
 * useInkMiddle 让一小段名字看起来在胶囊正中。
 * 行框是照大写字母和汉字居中的：“youtube.png”这种全小写、又带着 y、p、g 尾巴的名字会偏下一点。
 * 这里按这几个字实际占的上下边来放；汉字和大写开头的算出来差不多是 0，不会动。
 */
export function useInkMiddle(ref: RefObject<HTMLElement | null>, text: string) {
  useLayoutEffect(() => {
    let gone = false;
    const put = () => {
      const el = ref.current;
      const pen = document.createElement("canvas").getContext("2d");
      if (gone || !el || !pen) return;
      const s = getComputedStyle(el);
      pen.font = `${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
      const m = pen.measureText(text);
      const low = (m.fontBoundingBoxAscent - m.fontBoundingBoxDescent - (m.actualBoundingBoxAscent - m.actualBoundingBoxDescent)) / 2;
      const dot = window.devicePixelRatio || 1;
      const by = Math.round(low * dot) / dot; // 挪整数个像素，字才不会糊
      el.style.transform = by && Number.isFinite(by) ? `translateY(${-by}px)` : "";
    };
    put();
    void document.fonts?.ready.then(put); // 字体晚到的话，再按真正用的字体量一次
    return () => {
      gone = true;
    };
  }, [ref, text]);
}
