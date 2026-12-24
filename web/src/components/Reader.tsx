import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { X } from "lucide-react";
import { t } from "../i18n";
import { openDialog } from "./dialog";

// 阅读设置只存在这台设备上（手机和电脑的屏幕不一样，各用各的）。改它们的弹窗在 pages/play/ReadSheets.tsx。

export type ComicMode = "scroll" | "ltr" | "rtl";
export type NovelBg = "auto" | "eye" | "night";
export type ComicPages = "auto" | "one" | "two";

export interface ReadPrefs {
  comicMode: ComicMode;
  comicPages: ComicPages; // 左右翻时一次显示几页；auto 是横着的宽屏显示两页
  comicCover: boolean; // 显示两页时第一页（封面）单独占一页
  size: number; // 小说字号，0 到 4
  line: number; // 小说行距，0 到 2
  bg: NovelBg;
}

const keys = {
  comicMode: "aleph.comic.mode",
  comicPages: "aleph.comic.pages",
  comicCover: "aleph.comic.cover",
  size: "aleph.novel.size",
  line: "aleph.novel.line",
  bg: "aleph.novel.bg",
};

function clampInt(v: string | null, max: number, def: number): number {
  const n = Number(v ?? def);
  return Number.isInteger(n) ? Math.min(max, Math.max(0, n)) : def;
}

function loadPrefs(): ReadPrefs {
  const mode = localStorage.getItem(keys.comicMode);
  const bg = localStorage.getItem(keys.bg);
  const pages = localStorage.getItem(keys.comicPages);
  return {
    comicMode: mode === "ltr" || mode === "rtl" ? mode : "scroll",
    comicPages: pages === "one" || pages === "two" ? pages : "auto",
    comicCover: localStorage.getItem(keys.comicCover) !== "false",
    size: clampInt(localStorage.getItem(keys.size), 4, 2),
    line: clampInt(localStorage.getItem(keys.line), 2, 1),
    // 以前只有“护眼模式”一个开关，打开过的照样是护眼。
    bg: bg === "eye" || bg === "night" ? bg : bg === null && localStorage.getItem("aleph.novel.eye") === "1" ? "eye" : "auto",
  };
}

export function useReadPrefs(): [ReadPrefs, (p: Partial<ReadPrefs>) => void] {
  const [prefs, setPrefs] = useState(loadPrefs);
  const update = (p: Partial<ReadPrefs>) => {
    for (const [k, v] of Object.entries(p)) localStorage.setItem(keys[k as keyof ReadPrefs], String(v));
    setPrefs((old) => ({ ...old, ...p }));
  };
  return [prefs, update];
}

// useSheet 让 <dialog> 一挂上就以模态打开，卸下时关掉。
export function useSheet() {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    openDialog(el);
    return () => el?.close();
  }, []);
  return ref;
}

export function SheetHead({ title, sub, icon, onClose }: { title: string; sub?: string; icon?: ReactNode; onClose: () => void }) {
  return (
    <div className="dispatch-head">
      {icon && <span className="head-icon">{icon}</span>}
      <div className="head-text">
        <h3>{title}</h3>
        {sub && <span>{sub}</span>}
      </div>
      <button type="button" className="icon-btn" onClick={onClose} aria-label={t("关闭")} title={t("关闭")}>
        <X size={20} aria-hidden />
      </button>
    </div>
  );
}
