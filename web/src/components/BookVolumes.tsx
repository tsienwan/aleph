import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { BookOpen, Check, ChevronDown, ChevronUp, Info } from "lucide-react";
import { useGet, type Item, type ItemData } from "../api";
import { bookCards, bookFile, bookGroup, type BookFile, type BookGroup, type BookIndex } from "../bookSeries";
import { t } from "../i18n";
import { detailPath, playPath } from "./Cover";

export function volumeLabel(file: Pick<BookFile, "from" | "to" | "unit">) {
  const n = file.from === file.to ? String(file.from) : file.from + "–" + file.to;
  if (file.unit === "chapter") return t("第 {n} 话", { n });
  if (file.unit === "section") return t("第 {n} 章", { n });
  if (file.unit === "part") return t("第 {n} 部", { n });
  return t("第 {n} 卷", { n });
}

export function shelfCards(items: Item[], recent: Item[], inventory?: BookIndex) {
  return bookCards(items, recent, volumeLabel, inventory);
}

// 书本和同目录的分卷独立加载。断网、无卷号或没有同系列文件时，仍能打开这一本。
export function useBookGroup(data: ItemData | null, rev: number) {
  const selected = useMemo(() => data && bookFile({
    id: data.name, dir: data.dir, kind: data.kind, folder: data.is_dir, title: data.title, custom_title: data.custom_title,
    book_title: data.book_title, book_volumes: data.book_volumes, book_author: data.info?.author, added: data.added,
    finished: data.finished, subtitle: "", cover: data.cover, progress: 0,
  }), [data]);
  const path = selected ? "/media?kind=" + selected.item.kind + "&book_dir=" + encodeURIComponent(selected.item.dir) : null;
  const { data: listing } = useGet<{ items: Item[] }>(path, rev);
  return useMemo(() => selected && bookGroup(selected, listing?.items ?? []), [selected, listing]);
}

export function BookVolumes({ group, onRead }: { group: BookGroup; onRead?: (file: BookFile) => void }) {
  const [expanded, setExpanded] = useState(false);
  const { files, current, gaps, overlap } = group;
  const limit = 8;
  const start = Math.max(0, Math.min(files.length - limit, files.indexOf(current) - 2));
  const shown = expanded ? files : files.slice(start, start + limit);
  const gapText = gaps.slice(0, expanded ? gaps.length : 3).map(g => volumeLabel({ ...g, unit: current.unit })).join(" · ") +
    (!expanded && gaps.length > 3 ? " …" : "");
  return (
    <div className="book-volumes">
      {(gaps.length > 0 || overlap) && <div className="volume-notes">
        <Info size={16} aria-hidden />
        <div>
          {gaps.length > 0 && <p>{t("可能缺少 {range}", { range: gapText })}</p>}
          {overlap && <p>{t("部分文件的收录范围重叠，请按需选择。")}</p>}
        </div>
      </div>}
      <ul className="volume-list">
        {shown.map(file => {
          const { item } = file;
          const ext = item.id.slice(item.id.lastIndexOf(".") + 1).toUpperCase();
          const percent = Math.min(99, Math.max(1, Math.round(item.progress * 100)));
          const state = item.finished ? t("已读完") : item.progress ? t("已读 {n}%", { n: percent }) : t("未读");
          const at = volumeLabel(file);
          const body = <>
            <strong>{at}{file === current && <Check size={16} strokeWidth={2.5} aria-hidden />}</strong>
            <small>{ext} · {state}</small>
            {overlap && <small className="ellipsis">{item.id}</small>}
          </>;
          return (
            <li key={item.id} aria-current={file === current ? "true" : undefined} title={item.id}>
              {onRead ? (
                <button type="button" className="volume-pick" onClick={() => onRead(file)}>{body}</button>
              ) : <>
                <Link className="volume-pick" to={detailPath(item)} replace>{body}</Link>
                <Link className="volume-open" to={playPath(item)} aria-label={t("阅读 {range}", { range: at })}>
                  <BookOpen size={18} strokeWidth={1.8} aria-hidden />
                </Link>
              </>}
            </li>
          );
        })}
      </ul>
      {files.length > limit && <button type="button" className="volume-more" aria-expanded={expanded} onClick={() => setExpanded(v => !v)}>
        {expanded ? t("收起") : t("查看全部 {n} 个文件", { n: files.length })}
        {expanded ? <ChevronUp size={16} aria-hidden /> : <ChevronDown size={16} aria-hidden />}
      </button>}
    </div>
  );
}
