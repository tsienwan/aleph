// 多语言：界面文案用“原文即键”，代码里把中文原文交给 t 函数，各语言的译文在 locales/<代码>.ts。
// 支持哪些语言只登记在这里的 languages；加一种语言就加一项和一份词典。
// 词典按需加载：用中文的人不用下载英文词典；换到某种语言时才去取它的那一份。
import { useSyncExternalStore } from "react";

type Dict = Record<string, string>;

export const languages = [
  { code: "zh", name: "简体中文", html: "zh-CN", load: null },
  { code: "zh-TW", name: "繁體中文", html: "zh-TW", load: () => import("./locales/zh-TW") },
  { code: "en", name: "English", html: "en", load: () => import("./locales/en") },
  { code: "ja", name: "日本語", html: "ja", load: () => import("./locales/ja") },
  { code: "ko", name: "한국어", html: "ko", load: () => import("./locales/ko") },
  { code: "fr", name: "Français", html: "fr", load: () => import("./locales/fr") },
  { code: "de", name: "Deutsch", html: "de", load: () => import("./locales/de") },
] as const;

export type Lang = (typeof languages)[number]["code"];
export type LangChoice = "system" | Lang;

const storageKey = "aleph.lang";
const listeners = new Set<() => void>();

export function getLangChoice(): LangChoice {
  const v = localStorage.getItem(storageKey);
  return languages.some((l) => l.code === v) ? (v as Lang) : "system";
}

function resolve(choice: LangChoice): Lang {
  if (choice !== "system") return choice;
  // 跟随系统：按浏览器的首选语言依次找支持的；繁体（台湾、香港、澳门、Hant）用繁体，别的中文用简体；都不支持就用英文。
  for (const raw of navigator.languages?.length ? navigator.languages : [navigator.language]) {
    const tag = raw.toLowerCase();
    if (tag.startsWith("zh")) return /hant|-(tw|hk|mo)\b/.test(tag) ? "zh-TW" : "zh";
    const hit = languages.find((l) => l.code === tag.split("-")[0]);
    if (hit) return hit.code;
  }
  return "en";
}

let current: Lang = "zh";
let dict: Dict | null = null;
const loaded: Partial<Record<Lang, Dict>> = {};
let seq = 0;

// apply 切到选定的语言：词典没取过就先取，取到以后再一起换，界面不会先闪一下原文。
// 取词典失败（比如离线又没缓存）时先显示原文，下次切换再试。
async function apply() {
  const want = resolve(getLangChoice());
  const n = ++seq;
  const lang = languages.find((l) => l.code === want)!;
  let d: Dict | null = null;
  if (lang.load) {
    d = loaded[want] ?? null;
    if (!d) {
      try {
        d = (await lang.load()).default as Dict;
        loaded[want] = d;
      } catch {
        d = null;
      }
    }
  }
  if (n !== seq) return; // 等词典的时候又换了语言
  current = want;
  dict = d;
  document.documentElement.lang = lang.html;
  listeners.forEach((fn) => fn());
}

export function setLangChoice(choice: LangChoice) {
  if (choice === "system") localStorage.removeItem(storageKey);
  else localStorage.setItem(storageKey, choice);
  apply();
}

// initLang 在渲染前调用一次并等它取好词典；跟随系统时，系统语言变了会立即生效。
export function initLang(): Promise<void> {
  window.addEventListener("languagechange", apply);
  return apply();
}

// useLang 返回当前语言，语言变化时让组件重新渲染。
export function useLang(): Lang {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => current,
  );
}

// ago 把一个时间（Unix 秒）说成“3 天前”“上个月”这样，用浏览器自带的格式，不需要译文。
// 时间明显不对（0 或 2001 年以前）时返回空字符串。
export function ago(sec: number | undefined): string {
  if (!sec || sec < 1e9) return "";
  const diff = sec - Date.now() / 1000;
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ["year", 365 * 86400],
    ["month", 30 * 86400],
    ["week", 7 * 86400],
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
  ];
  const fmt = new Intl.RelativeTimeFormat(document.documentElement.lang || undefined, { numeric: "auto" });
  for (const [unit, size] of units) if (Math.abs(diff) >= size) return fmt.format(Math.round(diff / size), unit);
  return t("刚刚"); // 浏览器把“0 分钟”写成“此刻”，读着别扭
}

// day 把一个时间（Unix 秒）写成日期，格式跟着语言走。
export function day(sec: number | undefined): string {
  if (!sec || sec < 1e9) return "";
  return new Intl.DateTimeFormat(document.documentElement.lang || undefined, { dateStyle: "medium" }).format(sec * 1000);
}

// t 翻译一句界面文案；{名字} 是占位符。没有译文时显示原文。
export function t(key: string, params?: Record<string, string | number>): string {
  let s = dict?.[key] ?? key;
  if (params) s = s.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name] ?? ""));
  return s;
}

// k 只是标记“这是一个文案的键”，原样返回；用在渲染之前就要写下来的常量里，显示时再用 t 翻译。
export const k = (key: string) => key;

// tError 翻译后端返回的失败：后端只输出中文，英文按错误代码查词典（键是 error.<代码>），查不到就显示后端的原文。
export function tError(code: string, message: string): string {
  return dict?.[`error.${code}`] ?? message;
}
