import { BookCopy, Bookmark, ChevronLeft, Headphones, List as ListIcon, PencilLine, Search, Settings2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useGet } from "../api";
import type { ItemData, MediaKind } from "../api";
import { useCoverColor, useTint } from "../color";
import { useReadPrefs } from "../components/Reader";
import { ComicTitleSheet } from "../components/ComicTitleSheet";
import { BookVolumes, useBookGroup, volumeLabel } from "../components/BookVolumes";
import type { BookFile } from "../bookSeries";
import { playPath } from "../components/Cover";
import { Sheet } from "../components/Sheet";
import { provideScene } from "../companion/scene";
import { beside, mains, numberOf } from "../episodes";
import { t } from "../i18n";
import { filesLink } from "../files";
import { NO_TWEAK } from "../playback";
import { saveProgress } from "../player";
import { ComicView, PdfView } from "./play/Comic";
import { FindSheet } from "./play/FindSheet";
import { NovelView } from "./play/Novel";
import { BookmarksSheet, PartsSheet, PrefsSheet, TocSheet, useBookmarks } from "./play/ReadSheets";
import type { Bookmark as BookmarkData } from "./play/ReadSheets";
import { Watch } from "./play/Watch";
import { Notice } from "./play/parts";
import type { ReaderCtl } from "./play/parts";

const readers = { comic: ComicView, novel: NovelView };

// Play 是播放和阅读的页面：占满整个屏幕，上面一条细的标题栏。地址里可以带 part，指定从哪一集（一话、一章）开始。
export default function Play() {
  const { kind = "", name = "" } = useParams();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const dir = params.get("dir") ?? "";
  const urlPart = params.get("part");
  const base = `kind=${encodeURIComponent(kind)}&dir=${encodeURIComponent(dir)}&name=${encodeURIComponent(name)}`;
  const loose = kind === "file";
  const [revision, setRevision] = useState(0);
  const { data, error } = useGet<ItemData>(loose ? null : `/item?${base}`, revision);
  // 顶栏和视频在不同层，共用外层的封面色。文件播放没有封面时沿用主题色。
  const page = useRef<HTMLDivElement>(null);
  useTint(page, useCoverColor(kind === "video" ? data?.cover : undefined));
  const editable = kind === "comic" && !!data?.title_revision;
  const group = useBookGroup(data, revision);
  const bookTitle = group ? group.current.title + " · " + volumeLabel(group.current) : data?.title ?? name;
  const [chosen, setChosen] = useState<string | null>(null);
  const [jump, setJump] = useState<{ part: string; pos: number } | null>(null); // 跳到别的章节里的书签
  const [prefs, setPrefs] = useReadPrefs();
  const [sheet, setSheet] = useState<"prefs" | "bookmarks" | "toc" | "parts" | "find" | "title" | "volumes" | null>(null);
  const [comicToc, setComicToc] = useState<string | null>(null);
  const [findText, setFindText] = useState("");
  const marks = useBookmarks(kind === "comic" || kind === "novel" ? base : null);
  const ctl = useRef<ReaderCtl | null>(null);

  const parts = data?.parts ?? [];
  const saved = data?.progress && !data.finished && parts.some((p) => p.id === data.progress!.part) ? data.progress : null;
  const wanted = urlPart !== null && parts.some((p) => p.id === urlPart) ? urlPart : null;
  const part = chosen ?? wanted ?? saved?.part ?? parts[0]?.id ?? "";
  const query = `${base}&part=${encodeURIComponent(part)}`;
  const index = parts.findIndex((p) => p.id === part);
  const many = parts.length > 1 && index >= 0; // 不止一卷（一话），或者有别的格式：顶上写出正在看哪一卷，右边能换
  const count = mains(parts).length;
  const next = beside(parts, part, 1);
  const following = !many ? group?.next : undefined;
  const isPdf = /\.pdf$/i.test(part || (data?.name ?? ""));
  const View = kind === "video" ? null : isPdf ? PdfView : readers[kind as Exclude<MediaKind, "video">];
  const hasToc = kind === "novel" || isPdf || comicToc === query;
  const readKind = isPdf ? "comic" : kind; // PDF 用漫画的阅读设置
  const back = () => (window.history.length > 1 ? navigate(-1) : navigate(loose ? filesLink(dir) : `/media?kind=${kind}`));
  const resume =
    jump && jump.part === part ? jump.pos : part === saved?.part && (chosen === null || chosen === saved.part) ? saved.pos : 0;
  // 看漫画、小说时告诉小葵在看什么（视频由 Watch 登记）；正文只有你同意以后才给
  const about = { kind, title: bookTitle, part: parts.length > 1 ? (parts[index]?.title ?? "") : "" };
  const aboutRef = useRef(about);
  aboutRef.current = about;
  useEffect(() => {
    if (kind === "video" || kind === "file") return;
    return provideScene((withText) => {
      const a = aboutRef.current;
      const here = ctl.current?.here();
      const at = here ? here.pos : 0;
      return {
        kind: kind === "novel" ? "novel" : "comic",
        title: a.title,
        part: ctl.current?.chapterAt?.(at) ?? a.part,
        pos: at,
        clock: here && here.total ? readKind === "comic" ? t("第 {n} 页", { n: at }) : `${Math.min(100, Math.round((at / here.total) * 100))}%` : "",
        dir,
        name,
        file: part,
        excerpt: withText ? (ctl.current?.readText?.(1500) ?? "") : "",
      };
    });
  }, [kind, dir, name, part, readKind]);
  const pick = (id: string) => {
    if (kind !== "novel") window.scrollTo(0, 0);
    setJump(null);
    setChosen(id);
  };
  const readFile = (file: BookFile) => {
    setSheet(null);
    if (file.item.id === name) return;
    if (kind !== "novel") window.scrollTo(0, 0);
    setJump(null);
    setChosen(null);
    setComicToc(null);
    setFindText("");
    navigate(playPath(file.item), { replace: true });
  };
  const toBookmark = (b: BookmarkData) => {
    setSheet(null);
    if (b.part === part) ctl.current?.go(b.pos);
    else {
      if (kind !== "novel") window.scrollTo(0, 0);
      setJump({ part: b.part, pos: b.pos });
      setChosen(b.part);
    }
  };

  return (
    <div ref={page} className={`play play-${loose ? "video" : kind}${comicToc === query ? " play-with-chapters" : ""}`}>
      <header className="play-bar">
        <button type="button" className="icon-btn" onClick={back} aria-label={t("返回")} title={t("返回")}>
          <ChevronLeft size={24} strokeWidth={1.8} aria-hidden />
        </button>
        {/* 等读到作品再写：先写网址里的文件名，过一会儿又得换成标题、多出第几话。读不出来才写文件名 */}
        {View && (data || error) && (
          <h1 className={editable ? "play-name play-name-editable" : "play-name"}>
            <span className="play-title">{bookTitle}</span>
            {editable && <button className="play-name-edit" type="button" onClick={() => setSheet("title")}
              title={t("修改书名")} aria-label={t("修改书名")} aria-haspopup="dialog">
              <PencilLine size={14} aria-hidden />
            </button>}
            {many && (
              <span className="play-at">
                {count > 1 && (
                  <span>
                    {numberOf(parts, part) + 1}/{count}
                  </span>
                )}
                <span className="ellipsis">{parts[index].title}</span>
              </span>
            )}
          </h1>
        )}
        {View && !many && group && group.files.length > 1 && (
          <button type="button" className="icon-btn" onClick={() => setSheet("volumes")} aria-haspopup="dialog" aria-label={t("切换分卷")} title={t("切换分卷")}>
            <BookCopy size={19} strokeWidth={1.8} aria-hidden />
          </button>
        )}
        {View && many && (
          <button type="button" className="icon-btn" onClick={() => setSheet("parts")} aria-haspopup="dialog" aria-label={t("选集：{part}", { part: parts[index].title })} title={t("选集")}>
            <BookCopy size={19} strokeWidth={1.8} aria-hidden />
          </button>
        )}
      </header>
      {error && <Notice>{error}</Notice>}
      {loose && <Watch loose data={{ dir, name, title: name, parts: [{ id: "", title: name }], cover: "", tweak: NO_TWEAK, playback_key: params.get("playback_key") ?? undefined }} urlPart={null} />}
      {data && parts.length === 0 && <Notice>{t("此格式暂时打不开。漫画支持图片文件夹、CBZ、ZIP 和 PDF，小说支持 TXT、MD、EPUB 和 PDF。未加密的 AZW3 和 MOBI 也可以尝试打开。")}</Notice>}
      {data && kind === "video" && parts.length > 0 && <Watch data={data} urlPart={urlPart} />}
      {data && View && index >= 0 && (
        <>
          <View
            key={query}
            query={query}
            onComicToc={setComicToc}
            resume={resume}
            onProgress={(pos, total) => saveProgress(kind, dir, name, part, pos, total, data.title, next === null)}
            onNext={next ? () => pick(next.id) : following ? () => readFile(following) : null}
            nextLabel={following ? t("阅读 {range}", { range: volumeLabel(following) }) : undefined}
            prefs={prefs}
            ctl={ctl}
          />
          <div className="play-tools">
            {hasToc && (
              <button type="button" className="icon-btn" onClick={() => setSheet("toc")} aria-haspopup="dialog" aria-label={t("目录")} title={t("目录")}>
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
      {sheet === "volumes" && group && (
        <Sheet title={t("切换分卷")} sub={group.current.title} onClose={() => setSheet(null)}>
          <BookVolumes group={group} onRead={readFile} />
        </Sheet>
      )}
      {sheet === "title" && editable && data && <ComicTitleSheet data={data} onClose={() => setSheet(null)}
        onSaved={() => { setSheet(null); setRevision(v => v + 1); }} />}
      {sheet === "prefs" && (readKind === "comic" || readKind === "novel") && (
        <PrefsSheet kind={readKind} prefs={prefs} onChange={setPrefs} onClose={() => setSheet(null)} />
      )}
      {sheet === "bookmarks" && (kind === "comic" || kind === "novel") && (
        <BookmarksSheet
          kind={kind}
          part={part}
          parts={parts}
          marks={marks}
          chapterAt={!isPdf ? (pos) => ctl.current?.chapterAt?.(pos) ?? null : undefined}
          onAdd={() => {
            const here = ctl.current?.here();
            if (here) marks.add({ kind, dir, name, part, ...here });
          }}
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
      {sheet === "toc" && hasToc && (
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
