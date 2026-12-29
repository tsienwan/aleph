import { LoaderCircle, Minus, Plus, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { MutableRefObject, ReactNode } from "react";
import { PickRow } from "../../components/PickMenu";
import type { ReadPrefs } from "../../components/Reader";
import { t } from "../../i18n";
import { SLEEPS } from "../../playback";
import type { Sleep } from "../../playback";
import { langName, subLang } from "../../subs";
import type { SubInfo } from "../../subs";
import type { Hit } from "./find";

export interface ViewProps {
  query: string; // kind、name、part 拼好的查询串
  resume: number; // 上次看到的位置；0 表示从头开始
  onProgress: (pos: number, total: number) => void;
  onNext: (() => void) | null; // 有下一集、下一话时才有
  nextLabel?: string; // 跨文件继续读时写明下一份收录的范围
  prefs: ReadPrefs;
  ctl: MutableRefObject<ReaderCtl | null>; // 页面通过它问现在读到哪、跳到书签的位置
}

// Here 是现在读到的位置，存书签用。
export interface Here {
  pos: number;
  total: number;
  note: string;
}

// 漫画内嵌目录按实际页码定位，页码从 1 起，最外层深度为 0。
export interface ComicChapter {
  title: string;
  page: number;
  depth: number;
}

export interface ReaderCtl {
  here: () => Here | null;
  go: (pos: number) => void;
  // 目录、跳到第几章、某个位置在哪一章。小说和 PDF 的目录只显示标题。
  toc?: () => { items: (string | ComicChapter)[]; current: number };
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

// StepRow 是分组里一格一格调的一行：左边名字，右边减、现在的值、加。children 放在减号左边（比如“复原”），要一直占着地方，按钮才不挪。
export function StepRow({ title, less, more, now, canLess = true, canMore = true, onStep, children }: { title: string; less: string; more: string; now: string; canLess?: boolean; canMore?: boolean; onStep: (d: 1 | -1) => void; children?: ReactNode }) {
  return (
    <div className="set-row step-row" role="group" aria-label={title}>
      <span className="row-text">
        <strong>{title}</strong>
      </span>
      <span className="stepper">
        {children}
        <button type="button" className="icon-btn" disabled={!canLess} onClick={() => onStep(-1)} aria-label={less} title={less}>
          <Minus size={18} strokeWidth={2} aria-hidden />
        </button>
        <output>{now}</output>
        <button type="button" className="icon-btn" disabled={!canMore} onClick={() => onStep(1)} aria-label={more} title={more}>
          <Plus size={18} strokeWidth={2} aria-hidden />
        </button>
      </span>
    </div>
  );
}

// Stepper 在几档之间调（字号、行距、字幕大小），到头了那一边就点不了。
export function Stepper({ title, values, at, onStep }: { title: string; values: string[]; at: number; onStep: (i: number) => void }) {
  return <StepRow title={title} less={t("调小")} more={t("调大")} now={values[at]} canLess={at > 0} canMore={at < values.length - 1} onStep={(d) => onStep(at + d)} />;
}

// SleepRow 是“定时停止”那一行，看片和朗读都用。end 是能选“放完这一集”；hint 说到点以后怎么停。
export function SleepRow({ value, end, hint, onPick }: { value: Sleep; end?: boolean; hint: string; onPick: (v: Sleep) => void }) {
  const [picked, setPicked] = useState(""); // 刚选了几分钟；重新打开时只说还剩多久，不勾哪一个
  const left = value && value !== "end" ? Math.max(1, Math.ceil((value.at - Date.now()) / 60000)) : 0;
  return (
    <PickRow<string>
      title={t("定时停止")}
      hint={hint}
      now={left ? t("{n} 分钟后停", { n: left }) : undefined}
      value={left ? picked : (value as "end" | null) ?? "off"}
      options={[{ key: "off", label: t("不停") }, ...(end ? [{ key: "end", label: t("放完这一集") }] : []), ...SLEEPS.map((n) => ({ key: String(n), label: t("{n} 分钟", { n }) }))]}
      onPick={(v) => {
        setPicked(v);
        onPick(v === "off" ? null : v === "end" ? "end" : { at: Date.now() + Number(v) * 60000 });
      }}
    />
  );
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
