import { BookCopy, Bookmark, ChevronLeft, Headphones, List as ListIcon, Search, Settings2 } from "lucide-react";
import type { Bookmark as BookmarkData } from "../components/Reader";
import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useGet } from "../api";
import type { ItemData, MediaKind } from "../api";
import { BookmarksSheet, PrefsSheet, SheetHead, TocSheet, useReadPrefs, useSheet } from "../components/Reader";
import { provideScene } from "../companion/scene";
import { t } from "../i18n";
import { saveProgress } from "../player";
import { ComicView, PdfView } from "./play/Comic";
import { EpisodeList } from "./play/Episodes";
import { FindSheet } from "./play/FindSheet";
import { NovelView } from "./play/Novel";
import { Watch } from "./play/Watch";
import { Notice } from "./play/parts";
import type { ReaderCtl } from "./play/parts";

const readers = { comic: ComicView, novel: NovelView };

// PartsSheet 是阅读页右上角的按钮打开的选集：和详情页的剧集列表一个样子，打开时滚到正在看的那一话。
function PartsSheet({
  title,
  parts,
  current,
  savedIndex,
  onPick,
  onClose,
}: {
  title: string;
  parts: ItemData["parts"];
  current: string;
  savedIndex: number;
  onPick: (id: string) => void;
  onClose: () => void;
}) {
  const ref = useSheet();
  useEffect(() => {
    ref.current?.querySelector<HTMLElement>("[aria-current='true']")?.scrollIntoView({ block: "center" });
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <dialog ref={ref} className="sheet reader-sheet parts-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className="sheet-body">
        <SheetHead title={t("选集")} sub={title} onClose={onClose} />
        <EpisodeList parts={parts} current={current} savedIndex={savedIndex} onPick={onPick} nowLabel={t("正在看")} />
      </div>
    </dialog>
  );
}

// Play 是播放和阅读的页面：占满整个屏幕，上面一条细的标题栏。地址里可以带 part，指定从哪一集（一话、一章）开始。
export default function Play() {
  const { kind = "", name = "" } = useParams();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const dir = params.get("dir") ?? "";
  const urlPart = params.get("part");
  const base = `kind=${encodeURIComponent(kind)}&dir=${encodeURIComponent(dir)}&name=${encodeURIComponent(name)}`;
  const { data, error } = useGet<ItemData>(`/item?${base}`);
  const [chosen, setChosen] = useState<string | null>(null);
  const [jump, setJump] = useState<{ part: string; pos: number } | null>(null); // 跳到别的章节里的书签
  const [prefs, setPrefs] = useReadPrefs();
  const [sheet, setSheet] = useState<"prefs" | "bookmarks" | "toc" | "parts" | "find" | null>(null);
  const [findText, setFindText] = useState("");
  const ctl = useRef<ReaderCtl | null>(null);

  const parts = data?.parts ?? [];
  const saved = data?.progress && !data.finished && parts.some((p) => p.id === data.progress!.part) ? data.progress : null;
  const wanted = urlPart !== null && parts.some((p) => p.id === urlPart) ? urlPart : null;
  const part = chosen ?? wanted ?? saved?.part ?? parts[0]?.id ?? "";
  const index = parts.findIndex((p) => p.id === part);
  const many = parts.length > 1 && index >= 0; // 不止一卷（一话）：顶上写出正在看哪一卷，右边能换
  const isPdf = /\.pdf$/i.test(part || (data?.name ?? ""));
  const View = kind === "video" ? null : isPdf ? PdfView : readers[kind as Exclude<MediaKind, "video">];
  const readKind = isPdf ? "comic" : kind; // PDF 用漫画的阅读设置
  const back = () => (window.history.length > 1 ? navigate(-1) : navigate(`/media?kind=${kind}`));
  const resume =
    jump && jump.part === part ? jump.pos : part === saved?.part && (chosen === null || chosen === saved.part) ? saved.pos : 0;
  // 看漫画、小说时告诉小葵在看什么（视频由 Watch 登记）；正文只有你同意以后才给
  const about = { kind, title: data?.title ?? name, part: parts.length > 1 ? (parts[index]?.title ?? "") : "" };
  const aboutRef = useRef(about);
  aboutRef.current = about;
  useEffect(() => {
    if (kind === "video") return;
    return provideScene((withText) => {
      const a = aboutRef.current;
      const here = ctl.current?.here();
      const at = here ? here.pos : 0;
      return {
        kind: kind === "novel" ? "novel" : "comic",
        title: a.title,
        part: ctl.current?.chapterAt?.(at) ?? a.part,
        pos: at,
        clock: here && here.total ? `${Math.min(100, Math.round((at / here.total) * 100))}%` : "",
        dir,
        name,
        file: part,
        excerpt: withText ? (ctl.current?.readText?.(1500) ?? "") : "",
      };
    });
  }, [kind, dir, name, part]);
  const pick = (id: string) => {
    window.scrollTo(0, 0);
    setJump(null);
    setChosen(id);
  };
  const toBookmark = (b: BookmarkData) => {
    setSheet(null);
    if (b.part === part) ctl.current?.go(b.pos);
    else {
      window.scrollTo(0, 0);
      setJump({ part: b.part, pos: b.pos });
      setChosen(b.part);
    }
  };

  return (
    <div className={`play play-${kind}`}>
      <header className="play-bar">
        <button type="button" className="icon-btn" onClick={back} aria-label={t("返回")} title={t("返回")}>
          <ChevronLeft size={24} strokeWidth={1.8} aria-hidden />
        </button>
        {/* 等读到作品再写：先写网址里的文件名，过一会儿又得换成标题、多出第几话。读不出来才写文件名 */}
        {View && (data || error) && (
          <h1 className="play-name">
            <span className="play-title">{data?.title ?? name}</span>
            {many && (
              <span className="play-at">
                <span>
                  {index + 1}/{parts.length}
                </span>
                <span className="ellipsis">{parts[index].title}</span>
              </span>
            )}
          </h1>
        )}
        {View && many && (
          <button type="button" className="icon-btn" onClick={() => setSheet("parts")} aria-haspopup="dialog" aria-label={t("选集：{part}", { part: parts[index].title })} title={t("选集")}>
            <BookCopy size={19} strokeWidth={1.8} aria-hidden />
          </button>
        )}
      </header>
      {error && <Notice>{error}</Notice>}
      {data && parts.length === 0 && <Notice>{t("这种格式暂时打不开。视频要是视频文件，漫画要是图片文件夹或 cbz、zip，小说要是 txt、md 或 epub。")}</Notice>}
      {data && kind === "video" && parts.length > 0 && <Watch data={data} urlPart={urlPart} />}
      {data && View && index >= 0 && (
        <>
          <View
            key={part}
            query={`${base}&part=${encodeURIComponent(part)}`}
            resume={resume}
            onProgress={(pos, total) => saveProgress(kind, dir, name, part, pos, total, data.title, index === parts.length - 1)}
            onNext={index < parts.length - 1 ? () => pick(parts[index + 1].id) : null}
            prefs={prefs}
            ctl={ctl}
          />
          <div className="play-tools">
            {(kind === "novel" || isPdf) && (
              <button type="button" className="icon-btn" onClick={() => setSheet("toc")} aria-label={t("目录")} title={t("目录")}>
                <ListIcon size={20} strokeWidth={1.8} aria-hidden />
              </button>
            )}
            {kind === "novel" && !isPdf && (
              <>
                <button type="button" className="icon-btn" onClick={() => setSheet("find")} aria-label={t("在书里找")} title={t("在书里找")}>
                  <Search size={20} strokeWidth={1.8} aria-hidden />
                </button>
                <button type="button" className="icon-btn" onClick={() => ctl.current?.speak?.()} aria-label={t("朗读")} title={t("朗读")}>
                  <Headphones size={20} strokeWidth={1.8} aria-hidden />
                </button>
              </>
            )}
            <button type="button" className="icon-btn" onClick={() => setSheet("bookmarks")} aria-label={t("书签")} title={t("书签")}>
              <Bookmark size={20} strokeWidth={1.8} aria-hidden />
            </button>
            <button type="button" className="icon-btn" onClick={() => setSheet("prefs")} aria-label={t("阅读设置")} title={t("阅读设置")}>
              <Settings2 size={20} strokeWidth={1.8} aria-hidden />
            </button>
          </div>
        </>
      )}
      {sheet === "prefs" && (readKind === "comic" || readKind === "novel") && (
        <PrefsSheet kind={readKind} prefs={prefs} onChange={setPrefs} onClose={() => setSheet(null)} />
      )}
      {sheet === "bookmarks" && (kind === "comic" || kind === "novel") && (
        <BookmarksSheet
          kind={kind}
          dir={dir}
          name={name}
          part={part}
          parts={parts}
          here={() => ctl.current?.here() ?? null}
          chapterAt={kind === "novel" && !isPdf ? (pos) => ctl.current?.chapterAt?.(pos) ?? null : undefined}
          onJump={toBookmark}
          onClose={() => setSheet(null)}
        />
      )}
      {sheet === "parts" && (
        <PartsSheet
          title={data?.title ?? name}
          parts={parts}
          current={part}
          savedIndex={saved ? parts.findIndex((p) => p.id === saved.part) : -1}
          onPick={(id) => {
            setSheet(null);
            if (id !== part) pick(id);
          }}
          onClose={() => setSheet(null)}
        />
      )}
      {sheet === "find" && (
        <FindSheet
          value={findText}
          onChange={setFindText}
          find={(q) => ctl.current?.find?.(q) ?? { hits: [], total: 0 }}
          chapterOf={(h) => ctl.current?.chapterOf?.(h) ?? null}
          onPick={(h) => {
            setSheet(null);
            ctl.current?.goHit?.(h);
          }}
          onClose={() => setSheet(null)}
        />
      )}
      {sheet === "toc" && (kind === "novel" || isPdf) && (
        <TocSheet
          {...(ctl.current?.toc?.() ?? { items: [], current: -1 })}
          onPick={(i) => {
            setSheet(null);
            ctl.current?.goChapter?.(i);
          }}
          onClose={() => setSheet(null)}
        />
      )}
    </div>
  );
}
