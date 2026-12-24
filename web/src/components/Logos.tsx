import { useId } from "react";
import type { ComponentType, CSSProperties } from "react";
import antigravityURL from "../assets/brands/antigravity.svg?url";
import claudeURL from "../assets/brands/claude.svg?url";
import codexURL from "../assets/brands/codex.png?url";
import hermesURL from "../assets/brands/hermes.png?url";
import hermesDarkURL from "../assets/brands/hermes-dark.png?url";
import lumiboxURL from "../assets/brands/lumibox.svg?url";
import openclawURL from "../assets/brands/openclaw.svg?url";

// 接在 Aleph 上的几个服务的标志，都是各家的原图，不改形状、不改颜色（Codex 的黑白跟着深浅色走），不带底色和框，随程序打包，不从外部地址加载：
//   Hermes —— NousResearch/hermes-agent 桌面应用的图标，去掉外面的底，缩到 240 像素。官方本来就有深浅两张：深色的那张沿着头发有一圈白线
//   Codex —— OpenAI 官方的 Codex 编辑器扩展的图标，去掉外面的底；深色主题下是白花，浅色主题下是黑花（OpenAI 的标志本来就有这两种）
//   OpenClaw —— 官网的龙虾
//   Hostower —— 自家的灯塔；和 Hostower 页面上一样，深色主题下塔身是白的，浅色主题下是深色的，所以画成内联的 SVG
//   Lumibox —— 自家的玻璃方块
//   Claude Code、Antigravity CLI —— 经 Hostower 聊的助手，和 Hostower 应用目录里的是同一份
//     （前者来自 Simple Icons，CC0；后者照官网的图标做的，颜色和原图接近但不完全一样）
// 名称和标志是各自所有者的商标，这里只用来标明是哪个服务，不表示所有者认可或赞助本项目。

// IconType 是能当图标用的组件：lucide 的图标和这里的标志都符合。
export type IconType = ComponentType<{ size?: number; strokeWidth?: number; className?: string; "aria-hidden"?: boolean }>;

export type Props = { size?: number; className?: string };

// 标志比同样大小的线条图标看着小，画的时候大两个像素，两种放在一起才一样大。
export const box = (size = 24) => ({ "--logo": `${size + 2}px` }) as CSSProperties;
export const cls = (base: string, more?: string) => (more ? `${base} ${more}` : base);

// 两张都放着，跟着主题只显示一张
export const HermesLogo = ({ size, className }: Props) => (
  <span className={cls("logo logo-duo", className)} style={box(size)} aria-hidden>
    <img src={hermesURL} alt="" draggable={false} />
    <img src={hermesDarkURL} alt="" draggable={false} />
  </span>
);
export const CodexLogo = ({ size, className }: Props) => <img className={cls("logo logo-mono", className)} style={box(size)} src={codexURL} alt="" draggable={false} aria-hidden />;

export const OpenClawLogo = ({ size, className }: Props) => <img className={cls("logo", className)} style={box(size)} src={openclawURL} alt="" draggable={false} aria-hidden />;
export const LumiboxLogo = ({ size, className }: Props) => <img className={cls("logo logo-wide", className)} style={box(size)} src={lumiboxURL} alt="" draggable={false} aria-hidden />;

export const ClaudeLogo = ({ size, className }: Props) => <img className={cls("logo", className)} style={box(size)} src={claudeURL} alt="" draggable={false} aria-hidden />;
export const AntigravityLogo = ({ size, className }: Props) => <img className={cls("logo", className)} style={box(size)} src={antigravityURL} alt="" draggable={false} aria-hidden />;

export function HostowerLogo({ size, className }: Props) {
  // 同一页上有好几个，渐变和裁剪的编号不能重复
  const id = useId().replace(/:/g, "");
  return (
    <svg className={cls("logo logo-wide logo-tower", className)} style={box(size)} viewBox="6 4 88 88" aria-hidden focusable="false">
      <defs>
        <linearGradient id={`${id}r`} x1="58" y1="0" x2="92" y2="0" gradientUnits="userSpaceOnUse">
          <stop offset="0" style={{ stopColor: "var(--tw-beam)", stopOpacity: "var(--tw-beam-a)" }} />
          <stop offset="1" style={{ stopColor: "var(--tw-beam)", stopOpacity: 0 }} />
        </linearGradient>
        <linearGradient id={`${id}l`} x1="42" y1="0" x2="8" y2="0" gradientUnits="userSpaceOnUse">
          <stop offset="0" style={{ stopColor: "var(--tw-beam)", stopOpacity: "calc(var(--tw-beam-a) * 0.6)" }} />
          <stop offset="1" style={{ stopColor: "var(--tw-beam)", stopOpacity: 0 }} />
        </linearGradient>
        <clipPath id={`${id}s`}>
          <path d="M8 80c7-5.4 14-5.4 21 0s14 5.4 21 0 14-5.4 21 0 14 5.4 21 0V0H8z" />
        </clipPath>
      </defs>
      <path d="M58 26.5 96 14.3v30.7z" fill={`url(#${id}r)`} />
      <path d="M42 26.5 4 17.9v23.6z" fill={`url(#${id}l)`} />
      <path d="M13 70c6.2-4.6 12.3-4.6 18.5 0s12.3 4.6 18.5 0 12.3-4.6 18.5 0 12.3 4.6 18.5 0" fill="none" stroke="var(--tw-wave)" strokeWidth="5.5" strokeLinecap="round" style={{ opacity: "var(--tw-wave-a)" }} />
      <g fill="var(--tw-tower)">
        <path d="M37 23.5 50 12.5l13 11z" stroke="var(--tw-tower)" strokeWidth="1.5" strokeLinejoin="round" />
        <circle cx="50" cy="10.6" r="2.3" />
        <rect x="35.5" y="34" width="29" height="5" rx="2.5" />
      </g>
      <rect x="40" y="23.5" width="20" height="11" rx="1" fill="var(--tw-lamp)" />
      <g clipPath={`url(#${id}s)`}>
        <path d="M40 39h20l5.2 47H34.8z" fill="var(--tw-tower)" />
        <path d="M38.6 51.5h22.8l.7 6H37.9z" fill="var(--tw-sea)" />
      </g>
      <path d="M8 80c7-5.4 14-5.4 21 0s14 5.4 21 0 14-5.4 21 0 14 5.4 21 0" fill="none" stroke="var(--tw-sea)" strokeWidth="7" strokeLinecap="round" />
    </svg>
  );
}

// Tile 是列表里垫着标志或图标的小方块；自带底色的标志铺满它。
export function Tile({ icon: Icon, big }: { icon: IconType; big?: boolean }) {
  return (
    <span className={big ? "set-tile set-tile-big" : "set-tile"} aria-hidden>
      <Icon size={big ? 26 : 18} strokeWidth={1.8} />
    </span>
  );
}
