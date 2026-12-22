import { Play as PlayIcon } from "lucide-react";
import type { ItemData } from "../../api";
import { t } from "../../i18n";

// EpisodeList 是剧集列表：正在放的那一集标出来，上次看到的之前的算看过。
export function EpisodeList({
  parts,
  current,
  savedIndex,
  onPick,
  nowLabel,
}: {
  parts: ItemData["parts"];
  current: string | null;
  savedIndex: number;
  onPick: (id: string) => void;
  nowLabel?: string; // 正在看的那一集后面写什么；默认“正在播放”
}) {
  return (
    <ol className="eplist">
      {parts.map((p, i) => {
        const on = p.id === current;
        const note = on ? (nowLabel ?? t("正在播放")) : i < savedIndex ? t("看过") : i === savedIndex ? t("看到这里") : "";
        return (
          <li key={p.id || "-"}>
            <button type="button" className={on ? "ep on" : "ep"} onClick={() => onPick(p.id)} aria-current={on}>
              <span className="ep-n">{on ? <PlayIcon size={14} fill="currentColor" strokeWidth={0} aria-hidden /> : i + 1}</span>
              <span className="ep-t">
                <strong>{p.title}</strong>
                {note && <span>{note}</span>}
              </span>
            </button>
          </li>
        );
      })}
    </ol>
  );
}
