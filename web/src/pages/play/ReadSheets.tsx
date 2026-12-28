import { BookmarkPlus, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send, useGet } from "../../api";
import type { ItemData } from "../../api";
import { PickRow } from "../../components/PickMenu";
import type { ComicMode, ComicPages, NovelBg, ReadPrefs } from "../../components/Reader";
import { Sheet, toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { ago, t } from "../../i18n";
import { Label, Switch } from "../settings/parts";
import { EpisodeList } from "./Episodes";
import { Stepper } from "./parts";
import type { ComicChapter, Here } from "./parts";

// 看书、看漫画时打开的几个弹窗：阅读设置、目录、选集、书签。

// PrefsSheet 是阅读设置。漫画竖着滚动时，左右翻页才用得上的几行照样在，只是点不了：换翻页方式时上下都不挪。
export function PrefsSheet({ kind, prefs, onChange, onClose }: { kind: "comic" | "novel"; prefs: ReadPrefs; onChange: (p: Partial<ReadPrefs>) => void; onClose: () => void }) {
  const flip = prefs.comicMode !== "scroll";
  return (
    <Sheet title={t("阅读设置")} onClose={onClose}>
      {kind === "comic" ? (
        <div className="sheet-set">
          <div className="set-group">
            <PickRow<ComicMode>
              title={t("翻页方式")}
              value={prefs.comicMode}
              options={[
                { key: "scroll", label: t("竖着滚动") },
                { key: "ltr", label: t("从左往右翻") },
                { key: "rtl", label: t("从右往左翻"), sub: t("日漫一般是这样") },
              ]}
              onPick={(comicMode) => onChange({ comicMode })}
            />
          </div>
          <Label>{t("左右翻页时")}</Label>
          <div className="set-group">
            <PickRow<ComicPages>
              title={t("一次显示")}
              disabled={!flip}
              value={prefs.comicPages}
              options={[
                { key: "auto", label: t("自动"), sub: t("屏幕横着、够宽时并排显示两页，像摊开的书") },
                { key: "one", label: t("一页") },
                { key: "two", label: t("两页") },
              ]}
              onPick={(comicPages) => onChange({ comicPages })}
            />
            <div className={flip && prefs.comicPages !== "one" ? "set-row" : "set-row set-row-off"}>
              <span className="row-text">
                <strong>{t("封面单独一页")}</strong>
                <span>{t("两页拼错了（左右颠倒、跨页图被拆开）时换一下这个。")}</span>
              </span>
              <Switch on={prefs.comicCover} disabled={!flip || prefs.comicPages === "one"} label={t("封面单独一页")} onChange={(comicCover) => onChange({ comicCover })} />
            </div>
          </div>
          <p className="set-foot">{flip ? t("点屏幕两边或者左右滑动换页。这些设置只存在这台设备上。") : t("这些设置只存在这台设备上。")}</p>
        </div>
      ) : (
        <div className="sheet-set">
          <div className="set-group">
            <Stepper title={t("字号")} values={[t("小"), t("较小"), t("标准"), t("较大"), t("特大")]} at={prefs.size} onStep={(size) => onChange({ size })} />
            <Stepper title={t("行距")} values={[t("紧凑"), t("标准"), t("宽松")]} at={prefs.line} onStep={(line) => onChange({ line })} />
            <PickRow<NovelBg>
              title={t("背景")}
              value={prefs.bg}
              options={[
                { key: "auto", label: t("跟随外观") },
                { key: "eye", label: t("护眼") },
                { key: "night", label: t("黑底") },
              ]}
              onPick={(bg) => onChange({ bg })}
            />
          </div>
          <p className="set-foot">{t("点屏幕两边或者左右滑动换页。这些设置只存在这台设备上。")}</p>
        </div>
      )}
    </Sheet>
  );
}

// PartsSheet 是右上角的按钮打开的选集：和详情页的剧集列表一个样子，打开时滚到正在看的那一话。
export function PartsSheet({ title, parts, current, savedIndex, onPick, onClose }: { title: string; parts: ItemData["parts"]; current: string; savedIndex: number; onPick: (id: string) => void; onClose: () => void }) {
  useEffect(() => {
    document.querySelector<HTMLElement>(".pop-sheet .ep.on")?.scrollIntoView({ block: "center" });
  }, []);
  return (
    <Sheet title={t("选集")} sub={title} onClose={onClose}>
      <EpisodeList parts={parts} current={current} savedIndex={savedIndex} onPick={onPick} nowLabel={t("正在看")} />
    </Sheet>
  );
}

// 目录打开时滚到正在读的那一章。current 为 -1 表示还在第一章前面。
export function TocSheet({ items, current, onPick, onClose }: { items: (string | ComicChapter)[]; current: number; onPick: (i: number) => void; onClose: () => void }) {
  const list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    list.current?.querySelector<HTMLElement>("[aria-current]")?.scrollIntoView({ block: "center" });
  }, []);
  return (
    <Sheet title={t("目录")} onClose={onClose}>
      {items.length === 0 ? (
        <p className="form-hint">{t("这本书里没认出章节标题（像“第一章”“第 3 回”“Chapter 4”这样单独的一行）。可以用书签记下读到的地方。")}</p>
      ) : (
        <ul className="toc" ref={list}>
          {items.map((item, i) => (
            <li key={i}>
              <button type="button" className="toc-item" aria-current={i === current ? "true" : undefined}
                data-page={typeof item === "string" ? undefined : item.page} onClick={() => onPick(i)}>
                {typeof item === "string" ? <span className="ellipsis">{item}</span> : <>
                  <span className="toc-title" title={item.title} style={{ paddingInlineStart: Math.min(item.depth, 4) * 14 }}>{item.title}</span>
                  <small>{t("第 {n} 页", { n: item.page })}</small>
                </>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </Sheet>
  );
}

export interface Bookmark {
  id: string;
  part: string;
  pos: number;
  total: number;
  note: string;
  added: number;
}

interface Marks {
  bookmarks: Bookmark[];
}

// useBookmarks 是这部作品的书签，存在 Aleph 后端，换台设备也在。翻开书时就读好，点开弹窗时直接是一整列，不会先空着再长高。
// query 是 kind、dir、name 拼好的查询串；null 表示用不着（视频）。
export function useBookmarks(query: string | null) {
  const { data, error } = useGet<Marks>(query && `/bookmarks?${query}`);
  const [mine, setMine] = useState<{ query: string | null; list: Bookmark[] } | null>(null); // 加过、删过以后的那一份
  const [busy, setBusy] = useState(false);
  const run = async (f: () => Promise<Marks>) => {
    setBusy(true);
    try {
      setMine({ query, list: (await f()).bookmarks });
      haptic("done");
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return {
    list: mine?.query === query ? mine.list : (data?.bookmarks ?? null),
    error,
    busy,
    add: (b: { kind: string; dir: string; name: string; part: string } & Here) => run(() => send("POST", "/bookmarks", b)),
    remove: (id: string) => run(() => send("DELETE", `/bookmarks/${encodeURIComponent(id)}`)),
  };
}

// stem 去掉认得的扩展名，当作章节名显示。文件夹“Ch.007.5”里的点不是扩展名。
function stem(id: string): string {
  return id.replace(/\.(cbz|cbr|cb7|zip|rar|7z|pdf|epub|mobi|azw3|txt|md)$/i, "");
}

export function BookmarksSheet({
  kind,
  part,
  parts,
  marks,
  chapterAt,
  onAdd,
  onJump,
  onClose,
}: {
  kind: "comic" | "novel";
  part: string; // 正在读的这一话（一章）
  parts: { id: string; title: string }[];
  marks: ReturnType<typeof useBookmarks>;
  chapterAt?: (pos: number) => string | null; // 正在读的这个文件里，某个位置在哪一章
  onAdd: () => void;
  onJump: (b: Bookmark) => void;
  onClose: () => void;
}) {
  const { list, error, busy } = marks;
  // 名字是哪一卷、哪一章；页码、读到百分之几和时间在下面一行，名字再长也不会把它挤没了
  const describe = (b: Bookmark) => {
    const gone = !parts.some((p) => p.id === b.part);
    const spot = kind === "comic" ? t("第 {n} 页", { n: Math.max(1, Math.round(b.pos)) }) : b.total > 0 ? `${Math.min(100, Math.round((b.pos / b.total) * 100))}%` : "";
    const book = parts.length > 1 || gone ? (parts.find((p) => p.id === b.part)?.title ?? stem(b.part)) : "";
    const chapter = b.part === part ? chapterAt?.(b.pos) : null;
    const name = [book, chapter].filter(Boolean).join(" · ");
    return { gone, name: name || spot, line: [name ? spot : "", gone ? t("找不到这一章了") : ago(b.added)].filter(Boolean).join(" · ") };
  };

  return (
    <Sheet title={t("书签")} onClose={onClose}>
      {list?.length ? (
        <ul className="set-group bookmarks">
          {list.map((b) => {
            const { gone, name, line } = describe(b);
            return (
              <li key={b.id} className="set-row">
                <button type="button" className="bookmark" disabled={gone} onClick={() => onJump(b)}>
                  <strong>{name}</strong>
                  <small>{line}</small>
                  {b.note && <span>{b.note}</span>}
                </button>
                <button type="button" className="icon-btn" onClick={() => marks.remove(b.id)} disabled={busy} aria-label={t("删掉这个书签")} title={t("删掉这个书签")}>
                  <Trash2 size={18} strokeWidth={1.8} aria-hidden />
                </button>
              </li>
            );
          })}
        </ul>
      ) : (
        <p className="form-hint" role={error ? "alert" : undefined}>
          {list ? t("还没有书签。读到想回来的地方，点下面的按钮记下来。") : (error ?? t("正在读取…"))}
        </p>
      )}
      <div className="sheet-actions">
        <button type="button" className="btn btn-primary" onClick={onAdd} disabled={busy || list === null}>
          <BookmarkPlus size={16} aria-hidden /> {t("在这里加书签")}
        </button>
      </div>
    </Sheet>
  );
}
