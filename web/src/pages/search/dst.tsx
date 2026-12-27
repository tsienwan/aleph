import { useState } from "react";
import { useGet } from "../../api";
import type { Libraries, MediaKind, SettingsData } from "../../api";
import { DestinationRow } from "../../components/SaveFolders";
import { t } from "../../i18n";

// 上次给影视（和别的东西）、漫画、小说各选的目录
const dstKey: Record<MediaKind, string> = { video: "aleph.offline.dst", comic: "aleph.offline.dst.comic", novel: "aleph.offline.dst.novel" };

const inside = (dir: string, libs: string[] = []) => libs.some((l) => dir === l || dir.startsWith(l === "/" ? "/" : `${l}/`));

// usual 是一类东西默认存到哪：上次用的，没用过就放对应的库的第一个目录，漫画、小说还没有库时和影视一样。
// 影视上次用的只属于漫画库或小说库时不用它：没有标记的影片会默认存进去，还被认成漫画。
function usual(kind: MediaKind, libs: Libraries | undefined, scope?: string): string {
  const remembered = scope && localStorage.getItem(`${dstKey[kind]}.v2.${scope}`);
  const shared = localStorage.getItem(dstKey[kind]);
  // 没有连接标记的偏好只在当前库中选择，别把另一台网盘的私人路径带过来。
  const last = remembered || (shared && libs?.[kind]?.includes(shared) ? shared : "");
  if (kind !== "video") return last || libs?.[kind]?.[0] || usual("video", libs, scope);
  const wrong = !!last && !inside(last, libs?.video) && (inside(last, libs?.comic) || inside(last, libs?.novel));
  return (wrong ? "" : last) || libs?.video?.[0] || "/";
}

// useDst 是存到哪个目录：每一类记住上次用的，粘贴链接和找资源共用。自己换过目录以后，换了类型也不动它。
// 还不知道媒体库在哪时是空的；ready 是能不能下载了：默认的目录要等这次读到，不然会真的存到根目录，还记成以后的默认。
export function useDst(kind: MediaKind, suggestion?: string, initial?: string) {
  const [chosen, choose] = useState<string | null>(initial || null);
  const settings = useGet<SettingsData>("/settings", 0, true);
  const libs = settings.data?.lumibox.libraries;
  const scope = settings.data?.lumibox.folder_scope;
  const known = !!settings.data || !!settings.error;
  const recommend = (k: MediaKind, dir?: string) => dir && libs?.[k]?.includes(dir) ? dir : undefined;
  const at = (k: MediaKind, dir = suggestion) => chosen ?? recommend(k, dir) ?? usual(k, libs, scope);
  const dirs = [...new Set([...(libs?.video ?? []), ...(libs?.comic ?? []), ...(libs?.novel ?? []), at(kind)])];
  return {
    dirs,
    recommended: recommend(kind, suggestion),
    dst: chosen ?? (known ? at(kind) : ""),
    ready: chosen !== null || settings.read || !!settings.error,
    at,
    choose,
    keep: () => { if (scope) localStorage.setItem(`${dstKey[kind]}.v2.${scope}`, at(kind)); },
    none: !!libs && kind !== "video" && !libs[kind]?.length, // 还没有选这一类的库
  };
}

// 普通下载可以浏览其他目录，助手的审批只用授权内的路径。
export function DstRow({ value, disabled, floating }: { value: ReturnType<typeof useDst>; disabled: boolean; floating?: boolean }) {
  return <div className="dst-row">
    <strong>{t("保存到")}</strong>
    <DestinationRow current={value.dst} disabled={disabled || !value.dst} dirs={value.dst ? value.dirs : []} recommended={value.recommended} onChange={value.choose} browsing floating={floating} />
  </div>;
}
