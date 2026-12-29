import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { decodeText } from "../../files";
import { t, tError } from "../../i18n";
import { scriptLang } from "../../speech";
import { SpeakBar, useSpeak } from "./Speak";
import { mark, paraEl, rangeOf, reveal, search } from "./find";
import { Notice, Opening } from "./parts";
import type { ViewProps } from "./parts";

// toBlocks 把正文切成几千字一块。每块是一个元素，屏幕外的块浏览器不用排版，几兆的书也滚得动。
function toBlocks(text: string): string[] {
  const blocks: string[] = [];
  let cur: string[] = [];
  let size = 0;
  for (const line of text.split(/\r?\n/)) {
    cur.push(line);
    size += line.length;
    if (size > 3000) {
      blocks.push(cur.join("\n"));
      cur = [];
      size = 0;
    }
  }
  if (cur.length > 0) blocks.push(cur.join("\n"));
  return blocks;
}

// 章节标题：短的一行，像“第一回”“第 3 章”“卷二”“Chapter 4”这样开头，或者是“序章”“后记”这类。
const chapterHead =
  /^\s*(第\s*[0-9０-９零〇一二三四五六七八九十百千两]+\s*[回章节卷部集篇话話]|卷\s*[0-9０-９零〇一二三四五六七八九十百千]+|(序章|序言|楔子|引子|前言|尾声|后记|後記|番外)(\s|$|[：:　])|(chapter|part|book)\s+([0-9]+|[ivxlc]+)\b|prologue\b|epilogue\b)/i;
const isHead = (line: string) => line.trim().length <= 40 && chapterHead.test(line);

// paras 把一块正文按空行分成段落。一段的第一行是章节标题、下面紧跟着正文（标题和正文之间没空行）时，把标题单独拆出来。
function paras(text: string): { text: string; head: boolean }[] {
  const out: { text: string; head: boolean }[] = [];
  for (const p of text.split(/\n[ \t]*\n\s*/)) {
    if (p.trim() === "") continue;
    const nl = p.indexOf("\n");
    if (nl > 0 && isHead(p.slice(0, nl)) && p.slice(nl + 1).trim() !== "") {
      out.push({ text: p.slice(0, nl), head: true }, { text: p.slice(nl + 1), head: false });
    } else out.push({ text: p, head: !p.includes("\n") && isHead(p) });
  }
  return joinWrapped(out);
}

// joinWrapped 接回被拆成一行一段的段落：有的 epub（从固定宽度换行的 txt 转来的）每一行都是单独一段，
// 照原样显示每行到右边多出一两个字、再空一段。原来的行宽按显示宽度算（有的标点算半个字），所以各行的字数差几个。
// 行宽取“落在它附近（行宽的 85% 到行宽）的段最多”的那个长度，同一块里混着正常的长段落也不受影响；
// 落在行宽附近的段够多，才当作是这样拆出来的：到了行宽附近的段和下一段接起来，
// 除非它以句号这类结尾、又明显比行宽短（那是原来的段尾）；有缩进的段（诗、另起的段）照样另起。
const sentenceEnd = /[。！？!?.」』”"…）)]$/;
function joinWrapped(list: { text: string; head: boolean }[]): { text: string; head: boolean }[] {
  const single = list.filter((p) => !p.head && !p.text.includes("\n")).map((p) => [...p.text.trimEnd()].length);
  let width = 0;
  let most = 0;
  for (const w of new Set(single.filter((n) => n >= 20 && n <= 120))) {
    const c = single.filter((n) => n >= w * 0.85 && n <= w).length;
    if (c > most || (c === most && w > width)) [width, most] = [w, c];
  }
  if (most < 8 || most < single.length * 0.3) return list;
  const near = (n: number) => n >= width * 0.85 && n <= width + 1;
  const out: { text: string; head: boolean; last: number; end: boolean }[] = [];
  for (const p of list) {
    const prev = out[out.length - 1];
    const one = !p.head && !p.text.includes("\n");
    if (prev && one && !prev.head && near(prev.last) && !(prev.end && prev.last < width - 2) && !/^\s/.test(p.text)) {
      const a = prev.text.trimEnd();
      prev.text = a + (/[A-Za-z0-9,.;:!?]$/.test(a) && /^[A-Za-z0-9(]/.test(p.text) ? " " : "") + p.text;
      prev.last = [...p.text.trimEnd()].length;
      prev.end = sentenceEnd.test(p.text.trimEnd());
    } else out.push({ ...p, last: one ? [...p.text.trimEnd()].length : 0, end: sentenceEnd.test(p.text.trimEnd()) });
  }
  return out.map(({ text, head }) => ({ text, head }));
}

interface Chapter {
  title: string;
  n: number; // 在第几块
  k: number; // 是这一块里的第几个标题
  pos: number; // 大概的位置（块号加块内比例），判断现在读到哪一章用
}

// chaptersOf 找出全书的章节标题，当目录用。
function chaptersOf(blocks: string[]): Chapter[] {
  const out: Chapter[] = [];
  blocks.forEach((b, n) => {
    let k = 0;
    let at = 0;
    for (const p of paras(b)) {
      if (!p.head) continue;
      at = b.indexOf(p.text, at);
      out.push({ title: p.text.trim().replace(/\s+/g, " "), n, k: k++, pos: n + Math.max(0, at) / Math.max(1, b.length) });
    }
  });
  return out;
}

// chapterIndex 是 pos 落在第几章（之前没有标题时是 -1）。
function chapterIndex(list: Chapter[], pos: number): number {
  let i = -1;
  while (i + 1 < list.length && list[i + 1].pos <= pos + 1e-6) i++;
  return i;
}

// scrollToChapter 跳到一章的标题：标题停在顶栏下面。
function scrollToChapter(c: Chapter) {
  const block = document.querySelector<HTMLElement>(`.novel-block[data-n="${c.n}"]`);
  const head = block?.querySelectorAll<HTMLElement>(".novel-h")[c.k];
  if (!block || !head) return;
  block.classList.add("novel-block-open");
  head.scrollIntoView();
  window.scrollBy(0, -72);
}

// unwrap 接回被硬折行的段落：有的 txt 按固定宽度换行，照原样显示会每行到右边就断开、下一行剩一两个字。
// 一段里大多数行差不多一样长，才当作是折出来的，把没有缩进的行接到上一行后面；
// 有缩进的行（诗、另起的段）照样另起一行。一行一段的书各行长短不一，不会被误接。
function unwrap(p: string): string {
  const lines = p.split("\n");
  const body = lines.filter((l) => !/^\s/.test(l) && l.trim() !== "");
  if (body.length < 3) return p;
  const lens = body.slice(0, -1).map((l) => [...l.trimEnd()].length);
  const max = Math.max(...lens);
  if (max < 20 || lens.filter((n) => n >= max * 0.8).length < lens.length * 0.7) return p;
  const out: string[] = [];
  for (const l of lines) {
    const prev = out.length - 1;
    if (prev < 0 || /^\s/.test(l) || l.trim() === "") out.push(l);
    else out[prev] = out[prev].trimEnd() + (/[A-Za-z0-9,.;:!?]$/.test(out[prev].trimEnd()) && /^[A-Za-z0-9(]/.test(l) ? " " : "") + l;
  }
  return out.join("\n");
}

interface Para {
  text: string;
  head: boolean;
}

// Block 是一块正文，按空行分成段落：段落之间留一点距离，不再空出整整一行；段落里的单个换行照留。
// 只在这一块的内容变了才重画：朗读时页面一直在更新，整本书跟着重画会卡。
const Block = memo(function Block({ n, list }: { n: number; list: Para[] }) {
  return (
    <div data-n={n} className="novel-block">
      {list.map((p, i) => (
        <p key={i} className={p.head ? "novel-p novel-h" : "novel-p"}>
          {p.text}
        </p>
      ))}
    </div>
  );
});

// novelAt 算出现在读到哪：屏幕上方 30% 那条线落在第几块、块里的什么位置。
// 直接按各块的位置二分查找，不等 IntersectionObserver（它是异步的，滚动刚发生时还是旧值）。
function novelAt(): number | null {
  const els = document.querySelectorAll<HTMLElement>(".novel-block");
  if (els.length === 0) return null;
  const line = window.innerHeight * 0.3;
  let lo = 0;
  let hi = els.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (els[mid].getBoundingClientRect().top <= line) lo = mid;
    else hi = mid - 1;
  }
  const r = els[lo].getBoundingClientRect();
  return lo + Math.min(0.999, Math.max(0, (line - r.top) / r.height));
}

// scrollToNovel 回到某个位置：先到那一块，再按块内的比例往下挪。
function scrollToNovel(pos: number, total: number) {
  const el = document.querySelector<HTMLElement>(`.novel-block[data-n="${Math.min(total - 1, Math.floor(pos))}"]`);
  if (!el) return;
  el.classList.add("novel-block-open"); // 屏幕外的块高度是估的，先让这一块排好版才量得准
  el.scrollIntoView();
  window.scrollBy(0, (pos % 1) * el.offsetHeight - window.innerHeight * 0.3);
}

// 正文仍可连续滚动，按屏翻时留一行重叠，避开吸顶标题和底部操作栏。
function turnScreen(direction: number) {
  const header = document.querySelector(".play-novel .play-bar")?.getBoundingClientRect().bottom ?? 0;
  const bottom = document.querySelector(".play-novel .play-tools")?.getBoundingClientRect().top ?? innerHeight;
  const text = document.querySelector(".play-novel .novel");
  const line = (text && parseFloat(getComputedStyle(text).lineHeight)) || 32;
  const lines = Math.max(1, Math.floor((bottom - header) / line) - 1);
  window.scrollBy({ top: direction * line * lines, behavior: "instant" });
}

function useNovelPaging(ready: boolean) {
  const start = useRef<{ x: number; y: number; at: number } | null>(null);
  const skip = (target: EventTarget | null) =>
    !!document.querySelector("dialog[open]") || window.getSelection()?.isCollapsed === false ||
    (target instanceof Element && !!target.closest("button, a, input, textarea, select, [contenteditable], .speak-bar"));
  useEffect(() => {
    if (!ready) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.metaKey || e.altKey || e.ctrlKey || e.shiftKey || skip(e.target)) return;
      if (e.key === "PageDown" || e.key === "ArrowRight") turnScreen(1);
      else if (e.key === "PageUp" || e.key === "ArrowLeft") turnScreen(-1);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [ready]);
  return {
    onPointerDown(e: React.PointerEvent) {
      start.current = e.isPrimary && e.button === 0 && !skip(e.target) ? { x: e.clientX, y: e.clientY, at: e.timeStamp } : null;
    },
    onPointerCancel() { start.current = null; },
    onPointerUp(e: React.PointerEvent) {
      const down = start.current;
      start.current = null;
      if (!down || !e.isPrimary || e.timeStamp - down.at > 500 || skip(e.target)) return;
      const dx = e.clientX - down.x;
      const dy = Math.abs(e.clientY - down.y);
      if (e.pointerType !== "mouse" && Math.abs(dx) > Math.max(50, dy * 1.5)) return turnScreen(dx < 0 ? 1 : -1);
      if (Math.abs(dx) > 10 || dy > 10) return;
      if (e.clientX < innerWidth * 0.3) turnScreen(-1);
      if (e.clientX > innerWidth * 0.7) turnScreen(1);
    },
  };
}

export function NovelView({ query, resume, onProgress, onNext, nextLabel, prefs, ctl }: ViewProps) {
  const [blocks, setBlocks] = useState<string[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const last = useRef(resume); // 最近一次算出的位置，换字号、行距后回到这里
  const chapters = useMemo(() => (blocks ? chaptersOf(blocks) : []), [blocks]);
  const shown = useMemo(() => blocks?.map((b) => paras(b).map((p): Para => ({ head: p.head, text: p.head ? p.text.trim() : unwrap(p.text) }))) ?? null, [blocks]);
  const pages = useMemo(() => shown?.map((list) => list.map((p) => p.text)) ?? null, [shown]);
  const lang = useMemo(() => scriptLang(blocks?.slice(0, 3).join("\n") ?? ""), [blocks]);
  const paging = useNovelPaging(!!blocks);
  const speaker = useSpeak(pages, lang, nextLabel ? null : onNext);

  useEffect(() => {
    const ctl = new AbortController();
    fetch(`/api/v1/text?${query}`, {
      credentials: "same-origin",
      signal: ctl.signal,
    })
      .then(async (res) => {
        if (!res.ok) {
          const data = await res.json().catch(() => null);
          throw new Error(tError(data?.error?.code ?? "", data?.error?.message || t("读不到这本书（{status}）", { status: res.status })));
        }
        return res.arrayBuffer();
      })
      .then((buf) => setBlocks(toBlocks(decodeText(buf))))
      .catch((e: Error) => e.name !== "AbortError" && setError(e.message));
    return () => ctl.abort();
  }, [query]);

  ctl.current = {
    // 书签旁边记下那一行开头的一小段字，列表里好认。
    here: () => {
      const pos = blocks && novelAt();
      if (!blocks || pos === null) return null;
      const text = blocks[Math.floor(pos)];
      const start = text.lastIndexOf("\n", Math.floor((pos % 1) * text.length)) + 1;
      return { pos, total: blocks.length, note: text.slice(start, start + 60).trim() };
    },
    go: (pos) => blocks && scrollToNovel(pos, blocks.length),
    toc: () => ({ items: chapters.map((c) => c.title), current: chapterIndex(chapters, novelAt() ?? last.current) }),
    goChapter: (i) => chapters[i] && scrollToChapter(chapters[i]),
    readText: (max) => {
      const pos = blocks && novelAt();
      if (!blocks || pos === null) return "";
      const n = Math.floor(pos);
      const now = blocks[n].slice(0, Math.floor((pos % 1) * blocks[n].length));
      // 停在最近一个段落末尾，免得把读到一半的那段也算上
      const text = (n > 0 ? blocks[n - 1] + "\n" : "") + now.slice(0, now.lastIndexOf("\n") + 1);
      return text.slice(-max).trim();
    },
    chapterAt: (pos) => chapters[chapterIndex(chapters, pos)]?.title ?? null,
    speak: speaker.start,
    find: (q) => search(pages ?? [], q),
    // 找到的这一段落在块里的什么位置，按前面各段的字数估
    chapterOf: (h) => {
      const list = pages?.[h.n] ?? [];
      const len = (l: string[]) => l.reduce((a, x) => a + x.length + 2, 0);
      return chapters[chapterIndex(chapters, h.n + (len(list.slice(0, h.p)) + h.at) / Math.max(1, len(list)))]?.title ?? null;
    },
    goHit: (h) => {
      const el = paraEl(h.n, h.p);
      const range = el && rangeOf(el, h.at, h.at + h.len);
      if (!range) return;
      reveal(range, true);
      mark("found", range);
    },
  };
  useEffect(() => () => mark("found", null), []);

  // 在新正文挂载以后再定位，切换前提前回顶会把上一卷的阅读位置写成开头。
  useLayoutEffect(() => {
    if (!blocks) return;
    if (resume > 0) scrollToNovel(resume, blocks.length);
    else window.scrollTo(0, 0);
  }, [blocks, resume]);
  // 换了字号、行距，排版变了，回到原来读的那一句。
  useLayoutEffect(() => {
    if (blocks) scrollToNovel(last.current, blocks.length);
  }, [prefs.size, prefs.line]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!blocks) return;
    const onScroll = () => {
      const pos = novelAt();
      if (pos !== null) last.current = pos;
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, [blocks]);

  // 卸载前仍能量到正文的实际位置。快速切卷可能连第一次定时保存都没等到。
  useLayoutEffect(() => {
    if (!blocks) return;
    const total = blocks.length;
    let sent = -1;
    const report = () => {
      const at = novelAt();
      if (at === null) return;
      const atEnd =
        window.innerHeight + window.scrollY >=
        document.documentElement.scrollHeight - 8;
      const pos = atEnd ? total : at;
      if (Math.abs(pos - sent) < 0.01) return;
      sent = pos;
      onProgress(pos, total);
    };
    const hide = () => { if (document.visibilityState === "hidden") report(); };
    document.addEventListener("visibilitychange", hide);
    window.addEventListener("pagehide", report);
    const timer = window.setInterval(report, 5000);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", hide);
      window.removeEventListener("pagehide", report);
      report();
    };
  }, [blocks]); // eslint-disable-line react-hooks/exhaustive-deps

  if (error) return <Notice>{error}</Notice>;
  if (!blocks) return <Opening />;
  const bg = prefs.bg === "eye" ? " novel-eye" : prefs.bg === "night" ? " novel-night" : "";
  return (
    <div className={`novel-wrap${bg}`} {...paging}>
      <div className={`novel novel-${prefs.size} novel-line-${prefs.line}`}>
        {shown?.map((list, n) => <Block key={n} n={n} list={list} />)}
        <div className="play-end">
          {onNext ? (
            <button type="button" className="btn btn-primary" onClick={onNext}>
              {nextLabel ?? t("下一章")}
            </button>
          ) : (
            <span>{t("全文完")}</span>
          )}
        </div>
      </div>
      <SpeakBar sp={speaker} />
    </div>
  );
}
