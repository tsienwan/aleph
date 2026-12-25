import { Info, Play as PlayIcon } from "lucide-react";
import type { ItemData } from "../../api";
import { fullTitle } from "../../episodes";
import type { Episode } from "../../episodes";
import { t } from "../../i18n";

// EpisodeList 是剧集列表：正在放的那一集标出来，上次看到的之前的算看过。
// 查过资料的在后面写上这一集的标题；给了 onAbout 时，有简介的那几行右边多一个小按钮。
export function EpisodeList({
  parts,
  episodes,
  current,
  savedIndex,
  onPick,
  onAbout,
  nowLabel,
}: {
  parts: ItemData["parts"];
  episodes?: Record<string, Episode>;
  current: string | null;
  savedIndex: number;
  onPick: (id: string) => void;
  onAbout?: (id: string) => void;
  nowLabel?: string; // 正在看的那一集后面写什么；默认“正在播放”
}) {
  // 书可能有几千话，顺着数一次，避免每一行都从头找、再复制前面所有的章节。
  let number = 0;
  return (
    <ol className="eplist">
      {parts.map((p, i) => {
        if (!p.same) number++;
        const on = p.id === current;
        const note = on ? (nowLabel ?? t("正在播放")) : i < savedIndex ? t("看过") : i === savedIndex ? t("看到这里") : "";
        const ep = episodes?.[p.id];
        const title = fullTitle(p.title, ep);
        return (
          <li key={p.id || "-"}>
            <button type="button" className={on ? "ep on" : "ep"} onClick={() => onPick(p.id)} aria-current={on}>
              {/* 同一集的另一个版本不另外编号 */}
              <span className="ep-n">{on ? <PlayIcon size={14} fill="currentColor" strokeWidth={0} aria-hidden /> : p.same ? "" : number}</span>
              <span className="ep-t">
                <strong>{title}</strong>
                {note && <span>{note}</span>}
              </span>
            </button>
            {onAbout && ep?.about && (
              <button type="button" className="ep-about" onClick={() => onAbout(p.id)} aria-haspopup="dialog" aria-label={`${t("这一集讲什么")} ${title}`} title={t("这一集讲什么")}>
                <Info size={18} strokeWidth={1.8} aria-hidden />
              </button>
            )}
          </li>
        );
      })}
    </ol>
  );
}
