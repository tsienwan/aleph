import { useSyncExternalStore } from "react";

// 小葵的开关，只存在这台设备上。设置页改了，正在显示的她马上跟着变。
// 前几个默认开；context（让她看字幕和正文）、pages（让她看漫画的画面）默认关：内容会发给你接的模型，要你同意过才开。
const defs = {
  show: ["aleph.sunny", true],
  talk: ["aleph.sunny.talk", true],
  everywhere: ["aleph.sunny.everywhere", true],
  react: ["aleph.sunny.react", true],
  context: ["aleph.sunny.context", false],
  pages: ["aleph.sunny.pages", false],
} as const;

export type Pref = keyof typeof defs;

const subs = new Set<() => void>();

export function pref(p: Pref): boolean {
  const [key, on] = defs[p];
  const v = localStorage.getItem(key);
  return v === null ? on : v === "1";
}

export function setPref(p: Pref, v: boolean) {
  const [key, on] = defs[p];
  if (v === on) localStorage.removeItem(key);
  else localStorage.setItem(key, v ? "1" : "0");
  subs.forEach((f) => f());
}

export function onPrefs(f: () => void) {
  subs.add(f);
  return () => {
    subs.delete(f);
  };
}

export const usePref = (p: Pref) => useSyncExternalStore(onPrefs, () => pref(p));
