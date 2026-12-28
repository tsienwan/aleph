import { LoaderCircle, RotateCw } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";
import { useGet } from "../../api";
import { useMedia } from "../../components/ui";
import { t } from "../../i18n";
import { Notice, Opening } from "./parts";
import type { ComicChapter, ReaderCtl, ViewProps } from "./parts";

// useVisible 报告竖着排的一串元素里，现在读到的是第几个（看的是屏幕上方的那一条）。
function useVisible(
  selector: string,
  ready: boolean,
  onChange: (n: number) => void,
  version: unknown = 0, // 元素换了（PDF 的占位换成画好的页）时变一下，重新挂观察
) {
  const cb = useRef(onChange);
  cb.current = onChange;
  useEffect(() => {
    if (!ready) return;
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries)
          if (e.isIntersecting)
            cb.current(Number((e.target as HTMLElement).dataset.n));
      },
      { rootMargin: "-30% 0px -69% 0px" },
    );
    document.querySelectorAll(selector).forEach((el) => io.observe(el));
    return () => io.disconnect();
  }, [selector, ready, version]);
}

// pairUp 把页拼成并排显示的两页一组：封面可以单独一页；本身就是横着的跨页图片（wide）单独一组，不和别的页拼。
function pairUp(count: number, cover: boolean, wide: Record<number, boolean>): number[][] {
  const out: number[][] = [];
  let i = 0;
  if (cover && count > 0) {
    out.push([0]);
    i = 1;
  }
  while (i < count) {
    if (wide[i] || i + 1 >= count || wide[i + 1]) out.push([i++]);
    else {
      out.push([i, i + 1]);
      i += 2;
    }
  }
  return out;
}

// ComicView 是漫画：竖着滚动，或者左右翻（日漫从右往左），宽屏上可以并排显示两页。
// current 是正在看的那一页（两页时是这一组的第一页）；等于 count 时是翻到了最后一页之后的“下一话”。
// PageSource 是漫画阅读器的页从哪来：图片（文件夹、压缩包）每页一个地址；PDF 要先在浏览器里画出来，没画好的页先占位。
interface PageSource {
  count: number;
  chapters?: ComicChapter[];
  loaded: boolean; // 知道一共几页了
  error: string | null;
  src: (n: number) => string | undefined;
  want: (pages: number[]) => void; // 这几页马上要看，PDF 先画它们
  ratio: number; // 占位的宽高比
}

export function ComicView({ onComicToc, ...props }: ViewProps & { onComicToc: (query: string | null) => void }) {
  const { data, error } = useGet<{ count: number; version: string; chapters?: ComicChapter[] }>(`/pages?${props.query}`);
  const hasToc = !error && !!data?.chapters?.length;
  useEffect(() => {
    if (!hasToc) return;
    onComicToc(props.query);
    return () => onComicToc(null);
  }, [hasToc, props.query, onComicToc]);
  const source: PageSource = {
    count: data?.count ?? 0,
    chapters: data?.chapters,
    loaded: !!data,
    error,
    src: (n) => `/api/v1/page?${props.query}&n=${n}&v=${data?.version ?? ""}`,
    want: () => {},
    ratio: 0.7,
  };
  return <ComicPages {...props} source={source} />;
}

// PdfView 是 PDF：漫画库、小说库里的都用漫画阅读器一页一页看。只画正在看的和前后几页，画好的最多留 40 页。
// url 是预览文件时用的（文件页里的 PDF 不在媒体库里）；没给就按媒体库里的那一项取。
export function PdfView(props: ViewProps & { url?: string }) {
  const [doc, setDoc] = useState<import("../../pdf").PdfDoc | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pages, setPages] = useState<Record<number, { url: string; ratio: number }>>({});
  const queue = useRef<{ wanted: number[]; busy: boolean; order: number[] }>({ wanted: [], busy: false, order: [] });
  const [outline, setOutline] = useState<{ title: string; page: number }[]>([]);

  useEffect(() => {
    let live = true;
    let opened: import("../../pdf").PdfDoc | null = null;
    import("../../pdf")
      .then((m) => m.openPdf(props.url ?? `/api/v1/doc?${props.query}`))
      .then((d) => {
        opened = d;
        if (!live) return d.close();
        setDoc(d);
        d.outline().then((o) => live && setOutline(o), () => {});
      })
      .catch(() => live && setError(t("这个 PDF 打不开（可能加了密码，或者文件坏了）。")));
    return () => {
      live = false;
      opened?.close();
    };
  }, [props.query, props.url]);

  const pump = () => {
    const q = queue.current;
    if (!doc || q.busy) return;
    const n = q.wanted.shift();
    if (n === undefined) return;
    q.busy = true;
    const width = Math.min(1800, Math.round(Math.min(window.innerWidth, 1000) * (window.devicePixelRatio || 1)));
    doc
      .render(n, width)
      .then((r) => {
        setPages((m) => {
          const next = { ...m, [n]: r };
          q.order = [...q.order.filter((x) => x !== n), n];
          while (q.order.length > 40) delete next[q.order.shift()!];
          return next;
        });
      })
      .catch(() => {})
      .finally(() => {
        q.busy = false;
        pump();
      });
  };
  const want = (list: number[]) => {
    const fresh = list.filter((n) => n >= 0 && n < (doc?.count ?? 0) && !pages[n]);
    const same = fresh.length === queue.current.wanted.length && fresh.every((n, i) => queue.current.wanted[i] === n);
    if (same) return;
    queue.current.wanted = fresh;
    pump();
  };

  // 有书签式目录（PDF 自带的大纲）时，阅读页的“目录”就用它
  const ctlIn = props.ctl;
  const wrapped = useRef<ReaderCtl | null>(null);
  useEffect(() => {
    const inner = wrapped;
    ctlIn.current = {
      here: () => inner.current?.here() ?? null,
      go: (pos) => inner.current?.go(pos),
      toc: () => {
        const cur = inner.current?.here()?.pos ?? 1;
        let at = -1;
        outline.forEach((o, i) => o.page + 1 <= cur && (at = i));
        return { items: outline.map((o) => o.title), current: at };
      },
      goChapter: (i) => outline[i] && inner.current?.go(outline[i].page + 1),
    };
  });

  const source: PageSource = {
    count: doc?.count ?? 0,
    loaded: !!doc,
    error,
    src: (n) => pages[n]?.url,
    want,
    ratio: doc?.ratio ?? 0.7,
  };
  return <ComicPages {...props} ctl={wrapped} source={source} />;
}

function ComicPages({ resume, onProgress, onNext, prefs, ctl, source }: ViewProps & { source: PageSource }) {
  const { count, error, chapters } = source;
  const data = source.loaded ? source : null;
  const mode = prefs.comicMode;
  const paged = mode !== "scroll";
  const [current, setCurrent] = useState(Math.max(0, Math.round(resume) - 1));
  const [loaded, setLoaded] = useState<Record<number, boolean>>({});
  const [failed, setFailed] = useState<Record<number, boolean>>({});
  const currentImg = useRef<HTMLImageElement>(null);
  const otherImg = useRef<HTMLImageElement>(null);
  const page = Math.min(current, count - 1); // 正在看的那一页（翻到最后之后算最后一页）
  const pageRef = useRef(page);
  pageRef.current = page;
  const src = source.src;
  const wideScreen = useMedia("(min-width: 900px) and (orientation: landscape)");
  const two = paged && (prefs.comicPages === "two" || (prefs.comicPages === "auto" && wideScreen));
  const [wide, setWide] = useState<Record<number, boolean>>({});
  // 图片下载好才知道是不是横着的跨页图。
  const noteWide = (n: number, img: HTMLImageElement) => {
    if (img.naturalWidth > img.naturalHeight * 1.1) setWide((m) => (m[n] ? m : { ...m, [n]: true }));
  };
  const groups = two ? pairUp(count, prefs.comicCover, wide) : null;
  const shown = current >= count ? null : groups ? (groups.find((g) => g.includes(current)) ?? [current]) : [current];

  const scrollTo = (n: number) => document.querySelector(`.comic-page[data-n="${n}"]`)?.scrollIntoView();
  const go = (pos: number) => {
    const n = Math.min(count - 1, Math.max(0, Math.round(pos) - 1));
    setCurrent(n);
    if (!paged) scrollTo(n);
  };
  ctl.current = {
    here: () => (count > 0 ? { pos: page + 1, total: count, note: "" } : null),
    go,
  };
  if (chapters?.length) {
    // 卷和第一话可以从同一页开始，优先标出最后一项。目录和书签共用同一条跳页路径。
    const chapterIndex = (pos: number) => chapters.findLastIndex((c) => c.page <= pos);
    ctl.current.toc = () => ({ items: chapters, current: chapterIndex(page + 1) });
    ctl.current.goChapter = (i) => chapters[i] && go(chapters[i].page);
    ctl.current.chapterAt = (pos) => chapters[chapterIndex(pos)]?.title ?? null;
  }

  // 竖着滚动时回到上次读到的那一页；从左右翻换回竖着滚动时，也停在正在看的那一页。
  useEffect(() => {
    if (count > 0 && !paged && pageRef.current > 0) scrollTo(pageRef.current);
  }, [count, paged]);
  useVisible(".comic-page", count > 0 && !paged, setCurrent, paged ? "" :
    Array.from({ length: count }, (_, n) => (failed[n] ? 2 : src(n) ? 1 : 0)).join(""));

  // 只记真正显示过的页。预读、加载中或失败的图片都不能推进进度。
  // 快速翻页合并写入，退出和切到后台时立即保存最后一次成功显示的位置。
  const pending = useRef<(() => void) | null>(null);
  const flush = useCallback(() => {
    const save = pending.current;
    pending.current = null;
    save?.();
  }, []);
  const currentSrc = page >= 0 && !failed[page] ? src(page) : undefined;
  const other = shown?.find((n) => n !== page);
  const otherSrc = other !== undefined && !failed[other] ? src(other) : undefined;
  useLayoutEffect(() => {
    const img = currentImg.current;
    const pair = otherImg.current;
    if (!img || !currentSrc || !count) return;
    if (other !== undefined && (!pair || !otherSrc)) return;
    let timer: number | undefined;
    let recorded = false;
    const ready = () => {
      if (recorded || !img.complete || !img.naturalWidth || currentImg.current !== img) return;
      if (pair && (!pair.complete || !pair.naturalWidth || otherImg.current !== pair)) return;
      recorded = true;
      // 双页读到末组时，两张都加载成功才算读完。
      const pos = other === count - 1 ? count : page + 1;
      pending.current = () => onProgress(pos, count);
      timer = window.setTimeout(flush, 1200);
    };
    if (img.complete && (!pair || pair.complete)) ready();
    else {
      img.addEventListener("load", ready);
      pair?.addEventListener("load", ready);
    }
    return () => {
      img.removeEventListener("load", ready);
      pair?.removeEventListener("load", ready);
      window.clearTimeout(timer);
    };
  }, [current, page, currentSrc, other, otherSrc, count, paged, flush]); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(() => {
    const hide = () => { if (document.visibilityState === "hidden") flush(); };
    window.addEventListener("pagehide", flush);
    document.addEventListener("visibilitychange", hide);
    return () => {
      window.removeEventListener("pagehide", flush);
      document.removeEventListener("visibilitychange", hide);
      flush();
    };
  }, [flush]);

  const flip = (d: number) => {
    setCurrent((c) => {
      if (!groups) return Math.min(count, Math.max(0, c + d));
      if (c >= count) return d > 0 ? count : groups[groups.length - 1][0];
      const i = groups.findIndex((g) => g.includes(c)) + d;
      return i >= groups.length ? count : groups[Math.max(0, i)][0];
    });
    window.scrollTo(0, 0);
  };
  const flipRef = useRef(flip);
  flipRef.current = flip;
  // 左右翻时：方向键、空格、翻页键换页；从右往左翻时左右方向键反过来。
  useEffect(() => {
    if (!paged || count === 0) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof Element && e.target.closest("input, select, textarea, dialog")) return;
      if (e.key === " " && e.target instanceof Element && e.target.closest("button")) return;
      const fwd = mode === "rtl" ? "ArrowLeft" : "ArrowRight";
      const back = mode === "rtl" ? "ArrowRight" : "ArrowLeft";
      if (e.key === fwd || e.key === " " || e.key === "PageDown") flipRef.current(1);
      else if (e.key === back || e.key === "PageUp") flipRef.current(-1);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [paged, count, mode]); // eslint-disable-line react-hooks/exhaustive-deps
  const prefetched = useRef(new Map<string, HTMLImageElement>());
  // 先把后面几页取好，翻过去不用等；顺便知道它们是不是跨页图，好提前拼对。
  useEffect(() => {
    // PDF：先画正在看的，再画后面几页、前面一页
    const near = [current, current + 1, ...(two || !paged ? [current + 2, current + 3] : []), current - 1];
    source.want(near.filter((n) => n >= 0 && n < count));
    // 仅保留当前窗口的预读任务。重新排版和图片加载引发的渲染不能重复请求同一页。
    const next = new Map<string, HTMLImageElement>();
    if (paged) for (let n = current + 1; n <= current + (two ? 4 : 2) && n < count; n++) {
      const url = src(n);
      if (!url || shown?.includes(n)) continue;
      const img = prefetched.current.get(url) ?? new Image();
      if (!img.src) {
        img.onload = () => noteWide(n, img);
        img.src = url;
      }
      next.set(url, img);
    }
    for (const [url, img] of prefetched.current) {
      if (!next.has(url)) img.onload = null;
    }
    prefetched.current = next;
  }); // eslint-disable-line react-hooks/exhaustive-deps

  // 点屏幕左右两边或者左右滑动翻页，点中间往后翻。
  const down = useRef<{ x: number; y: number } | null>(null);
  const onUp = (e: ReactPointerEvent<HTMLDivElement>) => {
    const s = down.current;
    down.current = null;
    if (!s || e.button !== 0 || (e.target as Element).closest("button")) return;
    const dx = e.clientX - s.x;
    const dy = e.clientY - s.y;
    const rtl = mode === "rtl";
    if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy)) return flip(dx < 0 !== rtl ? 1 : -1);
    if (Math.abs(dx) > 10 || Math.abs(dy) > 10) return;
    const r = e.currentTarget.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width;
    if (x < 0.35) flip(rtl ? 1 : -1);
    else if (x > 0.65) flip(rtl ? -1 : 1);
    else flip(1);
  };

  if (error) return <Notice>{error}</Notice>;
  if (data && count === 0)
    return <Notice>{t("这里面没有能显示的图片。")}</Notice>;
  if (count === 0) return <Opening />;
  const retryPage = (n: number) => (
    <div key={n} data-n={n} className={`${paged ? "comic-sheet" : "comic-page"} comic-retry`}>
      <span>{t("第 {n} 页", { n: n + 1 })}</span>
      <button type="button" className="btn" onClick={() => setFailed((m) => ({ ...m, [n]: false }))}>
        <RotateCw size={16} aria-hidden />{t("重试")}
      </button>
    </div>
  );
  const end = (
    <div className="play-end">
      {onNext ? (
        <button type="button" className="btn btn-primary" onClick={onNext}>
          {t("下一话")}
        </button>
      ) : (
        <span>{t("已经是最后一页了")}</span>
      )}
    </div>
  );
  const pill = (
    <div className="play-pill" aria-live="off">
      {shown && shown.length === 2 ? `${shown[0] + 1}-${shown[1] + 1}` : page + 1} / {count}
    </div>
  );
  if (paged)
    return (
      <div
        className="comic-paged"
        onPointerDown={(e) => (down.current = { x: e.clientX, y: e.clientY })}
        onPointerUp={onUp}
        onPointerCancel={() => (down.current = null)}
      >
        {shown ? (
          <div className={`comic-spread${shown.length === 2 ? " comic-two" : ""}${mode === "rtl" ? " comic-rtl" : ""}`}>
            {shown.map((n) =>
              failed[n] ? retryPage(n) : src(n) ? (
                <img
                  key={n}
                  ref={n === page ? currentImg : otherImg}
                  className="comic-sheet"
                  src={src(n)}
                  alt={t("第 {n} 页", { n: n + 1 })}
                  decoding="async"
                  draggable={false}
                  onLoad={(e) => noteWide(n, e.currentTarget)}
                  onError={() => setFailed((m) => ({ ...m, [n]: true }))}
                />
              ) : (
                <div key={n} className="comic-sheet comic-wait" style={{ aspectRatio: source.ratio }} role="img" aria-label={t("第 {n} 页", { n: n + 1 })}>
                  <LoaderCircle size={22} className="spin" aria-hidden />
                </div>
              ),
            )}
          </div>
        ) : (
          end
        )}
        {pill}
      </div>
    );
  return (
    <div className="comic">
      {Array.from({ length: count }, (_, n) =>
        failed[n] ? retryPage(n) : src(n) ? (
          <img
            key={n}
            ref={n === page ? currentImg : undefined}
            data-n={n}
            className={loaded[n] ? "comic-page loaded" : "comic-page"}
            src={src(n)}
            alt={t("第 {n} 页", { n: n + 1 })}
            loading="lazy"
            decoding="async"
            onLoad={() => setLoaded((m) => ({ ...m, [n]: true }))}
            onError={() => setFailed((m) => ({ ...m, [n]: true }))}
          />
        ) : (
          <div key={n} data-n={n} className="comic-page comic-wait" style={{ aspectRatio: source.ratio }} role="img" aria-label={t("第 {n} 页", { n: n + 1 })} />
        ),
      )}
      {end}
      {pill}
    </div>
  );
}
