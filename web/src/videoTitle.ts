// 从文件夹复制片名时只拆末尾明确的四位年份，不把《1984》这样的数字片名拆掉。
export function videoTitle(value: string, year: number) {
  let title = value.trim();
  let conflict = false;
  while (title) {
    const suffix = /[（(]\s*((?:19|20)\d\d)\s*[）)]$/.exec(title);
    if (!suffix || !title.slice(0, suffix.index).trim()) break;
    if (year && year !== Number(suffix[1])) {
      conflict = true;
      break;
    }
    year = Number(suffix[1]);
    title = title.slice(0, suffix.index).trim();
  }
  return { title, year, conflict };
}
