import { Check, LoaderCircle, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { MutableRefObject, ReactNode } from "react";
import { useFit } from "../../components/fit";
import type { Here, ReadPrefs } from "../../components/Reader";
import { t } from "../../i18n";
import { langName } from "../../subs";
import type { SubInfo } from "../../subs";
import type { Hit } from "./find";

export interface ViewProps {
  query: string; // kind、name、part 拼好的查询串
  resume: number; // 上次看到的位置；0 表示从头开始
  onProgress: (pos: number, total: number) => void;
  onNext: (() => void) | null; // 有下一集、下一话时才有
  prefs: ReadPrefs;
  ctl: MutableRefObject<ReaderCtl | null>; // 页面通过它问现在读到哪、跳到书签的位置
}

export interface ReaderCtl {
  here: () => Here | null;
  go: (pos: number) => void;
  // 小说才有：目录（认出来的章节标题）、跳到第几章、某个位置在哪一章
  toc?: () => { items: string[]; current: number };
  goChapter?: (i: number) => void;
  chapterAt?: (pos: number) => string | null;
  // 小说才有：刚读过的正文（到屏幕上这条阅读线为止，后面的不给），给小葵看
  readText?: (max: number) => string;
  // 小说才有：从屏幕上的第一句开始朗读；在书里找字、找到的在哪一章、跳过去
  speak?: () => void;
  find?: (q: string) => { hits: Hit[]; total: number };
  chapterOf?: (h: Hit) => string | null;
  goHit?: (h: Hit) => void;
}

// subName 是字幕菜单里的一项：外挂字幕写文件名里的语言和格式，内嵌的写“内嵌 · 英语 · 字幕轨名”。
export function subName(s: SubInfo): string {
  if (s.embedded) {
    const lang = langName(s.label, document.documentElement.lang);
    const bits = [lang, s.name && s.name !== lang ? s.name : ""].filter(Boolean);
    return [t("内嵌"), ...(bits.length ? bits : [t("字幕")])].join(" · ");
  }
  return s.label ? `${s.label} · ${s.format.toUpperCase()}` : t("字幕 · {format}", { format: s.format.toUpperCase() });
}

// Opening 是书和漫画还没取回来时的样子：网盘在远处时要等几秒，不能一片空白。
export function Opening() {
  return (
    <div className="play-opening" role="status">
      <LoaderCircle size={22} strokeWidth={1.8} className="spin" aria-hidden />
      <span>{t("正在打开…")}</span>
    </div>
  );
}

export function Notice({ children }: { children: string }) {
  return (
    <div
      className="card card-note card-note-icon alert play-notice"
      role="alert"
    >
      <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
      <span>{children}</span>
    </div>
  );
}

// Ambient 是播放器后面的环境光（参考 YouTube）：把画面缩成 32×18 画到画布上，再用 CSS 放大、模糊。
// 还没有画面时用封面顶着。
export function Ambient({ video, cover }: { video: HTMLVideoElement; cover: string }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const [noCover, setNoCover] = useState(false);
  useEffect(() => {
    const c = ref.current;
    const ctx = c?.getContext("2d");
    if (!c || !ctx) return;
    const draw = () => {
      if (video.readyState < 2 || document.visibilityState === "hidden") return;
      try {
        ctx.drawImage(video, 0, 0, c.width, c.height);
        c.classList.add("on");
      } catch {
        // 画不了就一直用封面
      }
    };
    const id = window.setInterval(() => !video.paused && draw(), 500);
    video.addEventListener("loadeddata", draw);
    video.addEventListener("seeked", draw);
    draw();
    return () => {
      window.clearInterval(id);
      video.removeEventListener("loadeddata", draw);
      video.removeEventListener("seeked", draw);
    };
  }, [video]);
  return (
    <>
      {cover && !noCover && <img className="ambient ambient-cover" src={cover} alt="" aria-hidden onError={() => setNoCover(true)} />}
      <canvas ref={ref} className="ambient" width={32} height={18} aria-hidden />
    </>
  );
}

// Menu 是一个按钮加一张弹出的选项单（代替系统的下拉框）：选中的那项打勾；点外面、按 Esc 收起，方向键在选项间移动。
export function Menu({
  label,
  className,
  disabled,
  trigger,
  value,
  options,
  onPick,
}: {
  label: string;
  className: string;
  disabled?: boolean;
  trigger: ReactNode;
  value: string;
  options: { value: string; label: string }[];
  onPick: (v: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  useFit(pop, open);
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      const items = [...(box.current?.querySelectorAll<HTMLButtonElement>("[role=menuitemradio]") ?? [])];
      const i = items.indexOf(document.activeElement as HTMLButtonElement);
      items[(i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length]?.focus();
      e.preventDefault();
    };
    document.addEventListener("pointerdown", away);
    document.addEventListener("keydown", key);
    box.current?.querySelector<HTMLElement>("[aria-checked=true]")?.focus();
    return () => {
      document.removeEventListener("pointerdown", away);
      document.removeEventListener("keydown", key);
    };
  }, [open]);
  return (
    <div className="menu" ref={box}>
      <button type="button" className={className} disabled={disabled} aria-haspopup="menu" aria-expanded={open} aria-label={label} title={label} onClick={() => setOpen(!open)}>
        {trigger}
      </button>
      {open && (
        <div className="menu-pop" ref={pop} role="menu" aria-label={label}>
          {options.map((o) => (
            <button
              key={o.value}
              type="button"
              role="menuitemradio"
              aria-checked={o.value === value}
              className="menu-item"
              onClick={() => {
                setOpen(false);
                onPick(o.value);
              }}
            >
              <span className="ellipsis">{o.label}</span>
              {o.value === value && <Check size={16} strokeWidth={2.4} aria-hidden />}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

// Desc 是简介：先显示三行，长的可以展开。
export function Desc({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const long = text.length > 90 || text.includes("\n");
  return (
    <div className={open ? "desc open" : "desc"}>
      <p>{text}</p>
      {long && (
        <button type="button" className="desc-more" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? t("收起") : t("展开")}
        </button>
      )}
    </div>
  );
}
