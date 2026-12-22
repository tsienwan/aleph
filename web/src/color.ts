import { useEffect, useState } from "react";
import type { RefObject } from "react";

// 封面取色：把封面缩成 24×24 读像素，偏向颜色鲜明的像素取一个加权平均，再把亮度和饱和度压到一个范围里，
// 不管封面多亮多灰，拿来当底色都不刺眼、白字也看得清。封面和页面同源，画布读得到像素。
// 结果按地址记在内存里，同一张封面只算一次。

const cache = new Map<string, string | null>();

function dominant(img: HTMLImageElement): string | null {
  const n = 24;
  const canvas = document.createElement("canvas");
  canvas.width = n;
  canvas.height = n;
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  if (!ctx) return null;
  ctx.drawImage(img, 0, 0, n, n);
  let data: Uint8ClampedArray;
  try {
    data = ctx.getImageData(0, 0, n, n).data;
  } catch {
    return null;
  }
  let r = 0,
    g = 0,
    b = 0,
    w = 0;
  for (let i = 0; i < data.length; i += 4) {
    const [pr, pg, pb, pa] = [data[i], data[i + 1], data[i + 2], data[i + 3]];
    if (pa < 128) continue;
    const max = Math.max(pr, pg, pb);
    const min = Math.min(pr, pg, pb);
    const sat = max === 0 ? 0 : (max - min) / max;
    const val = max / 255;
    if (val < 0.08) continue; // 纯黑的边不算
    const weight = sat * sat * val + 0.03;
    r += pr * weight;
    g += pg * weight;
    b += pb * weight;
    w += weight;
  }
  if (w === 0) return null;
  return clamp(r / w, g / w, b / w);
}

// clamp 把颜色换成 HSL，亮度压到 28%–40%、饱和度压到 15%–55%。
function clamp(r: number, g: number, b: number): string {
  r /= 255;
  g /= 255;
  b /= 255;
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const l = (max + min) / 2;
  let h = 0;
  let s = 0;
  if (max !== min) {
    const d = max - min;
    s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
    h = max === r ? (g - b) / d + (g < b ? 6 : 0) : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
    h *= 60;
  }
  const ls = Math.min(40, Math.max(28, l * 100));
  const ss = Math.min(55, Math.max(15, s * 100));
  return `hsl(${Math.round(h)} ${Math.round(ss)}% ${Math.round(ls)}%)`;
}

// useCoverColor 返回一张封面的主色；还没算出来、没有封面或封面读不到时是 null。
export function useCoverColor(src: string | undefined): string | null {
  const [state, setState] = useState<{ src: string; color: string | null }>({ src: "", color: null });
  useEffect(() => {
    if (!src || cache.has(src)) return;
    let live = true;
    const img = new Image();
    img.decoding = "async";
    img.onload = () => {
      const c = dominant(img);
      cache.set(src, c);
      if (live) setState({ src, color: c });
    };
    img.onerror = () => cache.set(src, null);
    img.src = src;
    return () => {
      live = false;
    };
  }, [src]);
  if (!src) return null;
  if (cache.has(src)) return cache.get(src) ?? null;
  return state.src === src ? state.color : null;
}

// useTint 把颜色写到元素的 --tint 变量上。用 CSSOM 写（内容安全策略不允许内联 style 属性）。
export function useTint(ref: RefObject<HTMLElement | null>, color: string | null) {
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (color) {
      el.style.setProperty("--tint", color);
      el.classList.add("tinted");
    } else {
      el.style.removeProperty("--tint");
      el.classList.remove("tinted");
    }
  }, [ref, color]);
}
