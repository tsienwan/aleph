import type { ItemData } from "./api";

// 仅在使用本机副本时合并 player.tsx 尚未补报的进度。联网时以服务端为准。
function resumeComic(data: ItemData) {
  const key = `comic\x00${data.dir}\x00${data.name}`;
  try {
    const p = JSON.parse(localStorage.getItem("aleph.progress.late") ?? "{}")?.[key];
    if (!p || !Number.isSafeInteger(p.pos) || !Number.isSafeInteger(p.total) || p.pos < 1 || p.pos > p.total) return;
    const at = data.parts.findIndex((part) => part.id === p.part);
    if (at < 0) return;
    const next = p.pos === p.total && data.parts.slice(at + 1).find((part) => !part.same);
    data.finished = p.pos === p.total && !next;
    data.progress = next ? { part: next.id, pos: 0, total: 0 } : { part: p.part, pos: p.pos, total: p.total };
  } catch {
    // 无法读取本机记录时沿用下载时的页码
  }
}

// 离线保存的 /item 响应会跨版本沿用。保留下载时的内容和原有离线文件。
export function itemData(data: ItemData, offline = false): ItemData {
  if (data.kind === "comic" && offline) {
    // 旧副本会把最后 3% 的页面误记为已看完。
    if (data.progress && data.progress.pos < data.progress.total) data.finished = false;
    resumeComic(data);
  }
  const info = data.info;
  if (info) {
    info.original ??= "";
    info.author ??= "";
    info.minutes ??= 0;
    info.countries ??= [];
    info.overview_lang ??= "";
    info.episodes ??= {};
    info.genres ??= [];
    info.people ??= [];
    for (const person of info.people) {
      person.ref ??= "";
      person.about ??= "";
      person.works ??= [];
    }
  }
  return data;
}
