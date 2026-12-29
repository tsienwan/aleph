// 滚动位置和占位高度共用这份表。尺寸用页宽作单位，旋转屏幕不需要重算整本书。
export function pageOffsets(count: number, ratios: Record<number, number>, fallback: number) {
  const sums = [0];
  for (let n = 0; n < count; n++) sums.push(sums[n] + 1 / (ratios[n] || fallback));
  return sums;
}

export function pageAt(offsets: number[], at: number) {
  let lo = 0, hi = offsets.length - 1;
  while (lo + 1 < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (offsets[mid] <= at) lo = mid;
    else hi = mid;
  }
  return lo;
}

// 保留已加载的相邻页，每次只追加一张。给再次跳转或其他页面的请求留出网盘读取名额。
export function pageWindow(page: number, count: number, loaded: number[], failed: Record<number, boolean>) {
  const keep = loaded.filter(n => n >= page - 1 && n <= page + 3 && n < count);
  const pages = new Set([...keep, page]);
  if (keep.includes(page)) {
    for (const n of [page + 1, page - 1, page + 2, page + 3]) {
      if (n < 0 || n >= count || pages.has(n)) continue;
      pages.add(n);
      if (!failed[n]) break;
    }
  }
  return pages;
}
