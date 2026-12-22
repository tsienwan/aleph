import { useId } from "react";

// BrandMark 是 Aleph 的标志（日食：一圈光，边上一颗最亮的珠子），没有底框，直接放在页面上。
// 珠子用文字颜色：深色界面是白的，浅色界面是黑的。live 时珠子绕着光圈转，表示 Agent 正在想。
// 装到桌面和浏览器标签页上的图标是 public/icon.svg，那里要有不透明的底。
export function BrandMark({ size = 26, live = false, className = "" }: { size?: number; live?: boolean; className?: string }) {
  const id = useId().replace(/:/g, "");
  return (
    <svg className={`brand-mark ${live ? "brand-mark-live" : ""} ${className}`} width={size} height={size} viewBox="8 8 48 48" aria-hidden focusable="false">
      <defs>
        <linearGradient id={`r${id}`} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#38bdf8" />
          <stop offset=".5" stopColor="#6d5cff" />
          <stop offset="1" stopColor="#ff5fa2" />
        </linearGradient>
        <filter id={`g${id}`} x="-50%" y="-50%" width="200%" height="200%">
          <feGaussianBlur stdDeviation="2.4" />
        </filter>
      </defs>
      <circle cx="32" cy="32" r="17" fill="none" stroke={`url(#r${id})`} strokeWidth="8" filter={`url(#g${id})`} opacity=".45" />
      <circle cx="32" cy="32" r="17" fill="none" stroke={`url(#r${id})`} strokeWidth="6.5" />
      <g className="brand-bead">
        <circle cx="45" cy="21" r="6.5" filter={`url(#g${id})`} opacity=".55" />
        <circle cx="45" cy="21" r="5" />
      </g>
    </svg>
  );
}
