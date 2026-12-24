import { useState } from "react";
import { useGet } from "../../api";
import type { Libraries, MediaKind, SettingsData } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { t } from "../../i18n";

// 上次给影视（和别的东西）、漫画、小说各选的目录
const dstKey: Record<MediaKind, string> = { video: "aleph.offline.dst", comic: "aleph.offline.dst.comic", novel: "aleph.offline.dst.novel" };

const inside = (dir: string, libs: string[] = []) => libs.some((l) => dir === l || dir.startsWith(l === "/" ? "/" : `${l}/`));

// usual 是一类东西默认存到哪：上次用的，没用过就放对应的库的第一个目录，漫画、小说还没有库时和影视一样。
// 影视上次用的只属于漫画库或小说库时不用它：没有标记的影片会默认存进去，还被认成漫画。
function usual(kind: MediaKind, libs: Libraries | undefined): string {
  const last = localStorage.getItem(dstKey[kind]);
  if (kind !== "video") return last || libs?.[kind]?.[0] || usual("video", libs);
  const wrong = !!last && !inside(last, libs?.video) && (inside(last, libs?.comic) || inside(last, libs?.novel));
  return (wrong ? "" : last) || libs?.video?.[0] || "/";
}

// useDst 是存到哪个目录：每一类记住上次用的，粘贴链接和找资源共用。自己换过目录以后，换了类型也不动它。
// 还不知道媒体库在哪时是空的；ready 是能不能下载了：默认的目录要等这次读到，不然会真的存到根目录，还记成以后的默认。
export function useDst(kind: MediaKind) {
  const [chosen, choose] = useState<string | null>(null);
  const settings = useGet<SettingsData>("/settings", 0, true);
  const libs = settings.data?.lumibox.libraries;
  const known = !!settings.data || !!settings.error;
  const at = (k: MediaKind) => chosen ?? usual(k, libs);
  return {
    dst: chosen ?? (known ? at(kind) : ""),
    ready: chosen !== null || settings.read || !!settings.error,
    at,
    choose,
    keep: () => localStorage.setItem(dstKey[kind], at(kind)),
    none: !!libs && kind !== "video" && !libs[kind]?.length, // 还没有选这一类的库
  };
}

// DstRow 是“保存到”那一行，点“换目录”打开目录对话框。
export function DstRow({ dst, onChange }: { dst: string; onChange: (path: string) => void }) {
  const [picking, setPicking] = useState(false);
  return (
    <>
      <div className="row dst-row">
        <div className="row-text">
          <strong>{t("保存到")}</strong>
          <span className={dst ? "mono" : undefined}>{dst || t("正在读取…")}</span>
        </div>
        <button type="button" className="btn btn-soft btn-sm" disabled={!dst} onClick={() => setPicking(true)}>
          {t("换目录")}
        </button>
      </div>
      {picking && (
        <DirPicker
          title={t("下载到哪个目录")}
          initial={dst}
          onClose={() => setPicking(false)}
          onPick={(p) => {
            onChange(p);
            setPicking(false);
          }}
        />
      )}
    </>
  );
}
