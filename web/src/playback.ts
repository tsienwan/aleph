import type { Tweak } from "./api";

// 播放的偏好：倍速和字幕大小存在这台设备上；片头片尾、字幕偏移每部剧一份，存在后端。

export const RATES = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3];
export const HOLD_RATE = 2; // 手机上按住画面时用的倍速
export const CUES = 4; // 字幕大小有几档
export const SLEEPS = [15, 30, 45, 60]; // 定时停止能选的分钟数

const rateKey = "aleph.video.rate";
const cueKey = "aleph.video.cue";

export const NO_TWEAK: Tweak = { intro: 0, outro: 0, sub: 0 };
export const MAX_INTRO = 600;
export const MAX_OUTRO = 900;
export const MAX_SHIFT = 120;

export function loadRate(): number {
  const n = Number(localStorage.getItem(rateKey) ?? 1);
  return n >= 0.25 && n <= 4 ? n : 1;
}
export const saveRate = (n: number) => localStorage.setItem(rateKey, String(n));

export function loadCue(): number {
  const n = Number(localStorage.getItem(cueKey) ?? 1);
  return Number.isInteger(n) && n >= 0 && n < CUES ? n : 1;
}
export const saveCue = (n: number) => localStorage.setItem(cueKey, String(n));

// nextRate 是快捷键 > 和 < 换到的下一档。
export function nextRate(cur: number, dir: 1 | -1): number {
  const list = dir > 0 ? RATES : [...RATES].reverse();
  return list.find((r) => (dir > 0 ? r > cur + 0.01 : r < cur - 0.01)) ?? cur;
}

export const rateText = (n: number) => `${Number(n.toFixed(2))}×`;

// Sleep 是定时停止：到某个时刻，或者放完这一集。
export type Sleep = { at: number } | "end" | null;

// 画中画：Chrome 系用标准接口，苹果的用它自己的。
type AppleVideo = HTMLVideoElement & {
  webkitSupportsPresentationMode?: (m: string) => boolean;
  webkitSetPresentationMode?: (m: string) => void;
  webkitPresentationMode?: string;
};

export function canPip(video: HTMLVideoElement): boolean {
  const v = video as AppleVideo;
  return !!document.pictureInPictureEnabled || !!v.webkitSupportsPresentationMode?.("picture-in-picture");
}

export function togglePip(video: HTMLVideoElement) {
  const v = video as AppleVideo;
  if (document.pictureInPictureEnabled) {
    if (document.pictureInPictureElement === video) document.exitPictureInPicture().catch(() => null);
    else video.requestPictureInPicture().catch(() => null);
  } else if (v.webkitSetPresentationMode) {
    v.webkitSetPresentationMode(v.webkitPresentationMode === "picture-in-picture" ? "inline" : "picture-in-picture");
  }
}
