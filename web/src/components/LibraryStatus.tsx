import { useEffect, useState } from "react";
import { send } from "../api";
import { t } from "../i18n";
import type { SaveAs } from "../saving";

export interface LibraryStatus {
  favorite?: boolean;
  downloaded?: boolean;
  downloading?: boolean;
  other_version?: boolean;
  quality?: string;
  season?: number;
  episodes?: number[];
  pending?: number[];
}

type Results = Record<string, LibraryStatus>;

// 只传网页自己搜到的编号；会话候选有独立的核对入口。
export function useLibraryStatus(ids: string[], revision = 0) {
  const key = [...ids].sort().join(",");
  const [data, setData] = useState<{ key: string; results: Results }>({ key: "", results: {} });
  useEffect(() => {
    const ctl = new AbortController();
    if (key) {
      const all = key.split(",");
      void (async () => {
        for (let i = 0; i < all.length && !ctl.signal.aborted; i += 200) {
          const batch = all.slice(i, i + 200);
          const res = await send<Results>("POST", "/resources/library", { ids: batch }, ctl.signal).catch(() => ({}));
          if (!ctl.signal.aborted) setData((old) => ({ key, results: { ...(i ? old.results : {}), ...res } }));
        }
      })();
    }
    return () => ctl.abort();
  }, [key, revision]);
  return data.key === key ? data.results : {};
}

// 把连续集数合在一起。缺集断开显示，不能把第 1、3 集写成 1–3。
function episodes(list: number[]) {
  const groups: string[] = [];
  for (let i = 0; i < list.length;) {
    if (groups.length === 5) return groups.join(", ") + "…";
    const from = list[i++];
    while (i < list.length && list[i] === list[i - 1] + 1) i++;
    const to = list[i - 1];
    groups.push(from === to ? String(from) : `${from}–${to}`);
  }
  return groups.join(", ");
}

export function LibraryBadge({ status }: { status?: LibraryStatus }) {
  if (!status) return null;
  const parts: string[] = [];
  if (status.favorite) parts.push(t("已收藏"));
  if (status.downloaded) parts.push(t("已下载"));
  if (status.downloading) parts.push(t("正在下载"));
  if (status.other_version && status.quality) parts.push(t("已有 {quality} 版本", { quality: status.quality }));
  if (status.season != null) {
    const season = t("第 {n} 季", { n: status.season });
    if (status.episodes?.length) parts.push(t("{season} 已有第 {n} 集", { season, n: episodes(status.episodes) }));
    if (status.pending?.length && !status.downloading) parts.push(t("{season} 正在下载第 {n} 集", { season, n: episodes(status.pending) }));
  }
  if (!parts.length) return null;
  return <small className="library-status">{parts.join(" · ")}</small>;
}

// 换目录或改名后单独查一次，旧结果不带到下一份预览。
export function PreviewLibrary({ id, name, dst, save }: { id?: string; name?: string; dst: string; save: SaveAs }) {
  const [data, setData] = useState<{ save: SaveAs; dst: string; status?: LibraryStatus }>();
  useEffect(() => {
    const ctl = new AbortController();
    send<Results>("POST", "/resources/library", { id, name, dst, save }, ctl.signal)
      .then((res) => { if (!ctl.signal.aborted) setData({ save, dst, status: res.preview }); })
      .catch(() => null);
    return () => ctl.abort();
  }, [id, name, dst, save]);
  return data?.save === save && data.dst === dst ? <LibraryBadge status={data.status} /> : null;
}
