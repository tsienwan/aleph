import type { ItemData } from "./api";

// 离线保存的 /item 响应会跨版本沿用，联网后也可能先读到它。
// 只在解码时补齐后来增加的字段，保留下载时的内容、进度和原有离线文件。
export function itemData(data: ItemData): ItemData {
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
