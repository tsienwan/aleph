import { LoaderCircle, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { MutableRefObject } from "react";
import type { Here, ReadPrefs } from "../../components/Reader";
import { t } from "../../i18n";
import { langName, subLang } from "../../subs";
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

// subNames 是字幕菜单里的每一项：外挂字幕写语言的名字，几条重名时才带上格式；认不出语言的写文件名里原来那一段。内嵌的写“内嵌 · 英语 · 字幕轨名”。
export function subNames(subs: SubInfo[]): string[] {
  const names = subs.map(subName);
  return names.map((name, i) => (!subs[i].embedded && names.indexOf(name) !== names.lastIndexOf(name) ? `${name} · ${subs[i].format.toUpperCase()}` : name));
}

function subName(s: SubInfo): string {
  if (s.embedded) {
    const lang = langName(s.label, document.documentElement.lang);
    const bits = [lang, s.name && s.name !== lang ? s.name : ""].filter(Boolean);
    return [t("内嵌"), ...(bits.length ? bits : [t("字幕")])].join(" · ");
  }
  const known = subLang(s.label, document.documentElement.lang);
  return known || (s.label ? `${s.label} · ${s.format.toUpperCase()}` : t("字幕 · {format}", { format: s.format.toUpperCase() }));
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
