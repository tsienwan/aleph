import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { BookmarkPlus, Trash2, X } from "lucide-react";
import { get, send } from "../api";
import { haptic } from "../haptics";
import { ago, t } from "../i18n";
import { Segments } from "./ui";
import { openDialog } from "./dialog";

// 阅读设置只存在这台设备上（手机和电脑的屏幕不一样，各用各的）；书签存在 Aleph 后端，换台设备也在。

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

export function PrefsSheet({ kind, prefs, onChange, onClose }: { kind: "comic" | "novel"; prefs: ReadPrefs; onChange: (p: Partial<ReadPrefs>) => void; onClose: () => void }) {
  const ref = useSheet();
  return (
    <dialog ref={ref} className="sheet reader-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className="sheet-body">
        <SheetHead title={t("阅读设置")} onClose={onClose} />
        {kind === "comic" ? (
          <div className="reader-field">
            <h4>{t("翻页方式")}</h4>
            <Segments<ComicMode>
              value={prefs.comicMode}
              options={[
                { key: "scroll", label: t("竖着滚动") },
                { key: "ltr", label: t("从左往右翻") },
                { key: "rtl", label: t("从右往左翻") },
              ]}
              onChange={(comicMode) => onChange({ comicMode })}
            />
            <p className="form-hint">{t("左右翻页时，点屏幕两边或者左右滑动换页；日漫一般是从右往左。")}</p>
          </div>
        ) : null}
        {kind === "comic" && prefs.comicMode !== "scroll" && (
          <div className="reader-field">
            <h4>{t("一次显示")}</h4>
            <Segments<ComicPages>
              value={prefs.comicPages}
              options={[
                { key: "auto", label: t("自动") },
                { key: "one", label: t("一页") },
                { key: "two", label: t("两页") },
              ]}
              onChange={(comicPages) => onChange({ comicPages })}
            />
            <p className="form-hint">{t("自动：屏幕横着、够宽时并排显示两页，像摊开的书。本身就是横着的跨页图片单独显示。")}</p>
          </div>
        )}
        {kind === "comic" && prefs.comicMode !== "scroll" && prefs.comicPages !== "one" && (
          <div className="reader-field">
            <h4>{t("封面单独一页")}</h4>
            <Segments<string>
              value={prefs.comicCover ? "1" : "0"}
              options={[
                { key: "1", label: t("单独") },
                { key: "0", label: t("和第二页并排") },
              ]}
              onChange={(v) => onChange({ comicCover: v === "1" })}
            />
            <p className="form-hint">{t("两页拼错了（左右颠倒、跨页图被拆开）时换一下这个。")}</p>
          </div>
        )}
        {kind === "novel" && (
          <>
            <div className="reader-field">
              <h4>{t("字号")}</h4>
              <Segments<string>
                value={String(prefs.size)}
                options={[t("小"), t("较小"), t("标准"), t("较大"), t("特大")].map((label, i) => ({ key: String(i), label }))}
                onChange={(v) => onChange({ size: Number(v) })}
              />
            </div>
            <div className="reader-field">
              <h4>{t("行距")}</h4>
              <Segments<string>
                value={String(prefs.line)}
                options={[t("紧凑"), t("标准"), t("宽松")].map((label, i) => ({ key: String(i), label }))}
                onChange={(v) => onChange({ line: Number(v) })}
              />
            </div>
            <div className="reader-field">
              <h4>{t("背景")}</h4>
              <Segments<NovelBg>
                value={prefs.bg}
                options={[
                  { key: "auto", label: t("跟随外观") },
                  { key: "eye", label: t("护眼") },
                  { key: "night", label: t("黑底") },
                ]}
                onChange={(bg) => onChange({ bg })}
              />
            </div>
          </>
        )}
        <p className="form-hint">{t("这些设置只存在这台设备上。")}</p>
      </div>
    </dialog>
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

export interface Here {
  pos: number;
  total: number;
  note: string;
}

// stem 去掉扩展名，当作章节名显示。
function stem(id: string): string {
  const i = id.lastIndexOf(".");
  return i > 0 ? id.slice(0, i) : id;
}

// TocSheet 是小说的目录：书里认出来的章节标题，正在读的那一章高亮，打开时滚到它。
export function TocSheet({
  items,
  current,
  onPick,
  onClose,
}: {
  items: string[];
  current: number; // 正在读第几章，-1 表示还在第一章前面
  onPick: (i: number) => void;
  onClose: () => void;
}) {
  const ref = useSheet();
  const list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    list.current?.querySelector<HTMLElement>("[aria-current]")?.scrollIntoView({ block: "center" });
  }, []);
  return (
    <dialog ref={ref} className="sheet reader-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className="sheet-body">
        <SheetHead title={t("目录")} onClose={onClose} />
        {items.length === 0 ? (
          <p className="form-hint">{t("这本书里没认出章节标题（像“第一章”“第 3 回”“Chapter 4”这样单独的一行）。可以用书签记下读到的地方。")}</p>
        ) : (
          <ul className="toc" ref={list}>
            {items.map((title, i) => (
              <li key={i}>
                <button type="button" className="toc-item" aria-current={i === current ? "true" : undefined} onClick={() => onPick(i)}>
                  <span className="ellipsis">{title}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </dialog>
  );
}

export function BookmarksSheet({
  kind,
  dir,
  name,
  part,
  parts,
  here,
  chapterAt,
  onJump,
  onClose,
}: {
  kind: "comic" | "novel";
  dir: string;
  name: string;
  part: string; // 正在读的这一话（一章）
  parts: { id: string; title: string }[];
  here: () => Here | null; // 现在读到的位置
  chapterAt?: (pos: number) => string | null; // 小说：正在读的这个文件里，某个位置在哪一章
  onJump: (b: Bookmark) => void;
  onClose: () => void;
}) {
  const ref = useSheet();
  const q = new URLSearchParams({ kind, dir, name }).toString();
  const [list, setList] = useState<Bookmark[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const ctl = new AbortController();
    get<{ bookmarks: Bookmark[] }>(`/bookmarks?${q}`, ctl.signal)
      .then((r) => setList(r.bookmarks))
      .catch((e: Error) => e.name !== "AbortError" && setError(e.message));
    return () => ctl.abort();
  }, [q]);

  const run = async (f: () => Promise<{ bookmarks: Bookmark[] }>) => {
    setBusy(true);
    setError(null);
    try {
      setList((await f()).bookmarks);
      haptic("done");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const add = () => {
    const h = here();
    if (h) run(() => send("POST", "/bookmarks", { kind, dir, name, part, ...h }));
  };
  const remove = (id: string) => run(() => send("DELETE", `/bookmarks/${encodeURIComponent(id)}`));

  // 小说的书签写在哪一章（认得出章节时），后面跟着读到这个文件的百分之几
  const where = (b: Bookmark) => {
    if (kind === "comic") return t("第 {n} 页", { n: Math.max(1, Math.round(b.pos)) });
    const pct = b.total > 0 ? `${Math.min(100, Math.round((b.pos / b.total) * 100))}%` : "";
    const ch = b.part === part ? chapterAt?.(b.pos) : null;
    return ch ? [ch, pct].filter(Boolean).join(" · ") : pct;
  };
  const titleOf = (id: string) => parts.find((p) => p.id === id)?.title ?? stem(id);

  return (
    <dialog ref={ref} className="sheet reader-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className="sheet-body">
        <SheetHead title={t("书签")} onClose={onClose} />
        <button type="button" className="btn btn-primary" onClick={add} disabled={busy || list === null}>
          <BookmarkPlus size={16} aria-hidden /> {t("在这里加书签")}
        </button>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        {list?.length === 0 && <p className="form-hint">{t("还没有书签。读到想回来的地方，点上面的按钮记下来。")}</p>}
        {list && list.length > 0 && (
          <ul className="bookmarks">
            {list.map((b) => {
              const gone = !parts.some((p) => p.id === b.part);
              return (
                <li key={b.id}>
                  <button type="button" className="bookmark" disabled={gone} onClick={() => onJump(b)}>
                    <strong className="ellipsis">
                      {parts.length > 1 || gone ? `${titleOf(b.part)} · ` : ""}
                      {where(b)}
                    </strong>
                    {b.note && <span className="bookmark-note">{b.note}</span>}
                    <span className="bookmark-when">{gone ? t("找不到这一章了") : ago(b.added)}</span>
                  </button>
                  <button type="button" className="icon-btn" onClick={() => remove(b.id)} disabled={busy} aria-label={t("删掉这个书签")} title={t("删掉这个书签")}>
                    <Trash2 size={18} strokeWidth={1.8} aria-hidden />
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </dialog>
  );
}
