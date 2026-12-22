// 小说正文里的定位：第几块第几段的元素、段里一截文字的范围、标出来、翻到眼前。朗读和书内搜索都用。

export function paraEl(n: number, p: number): HTMLElement | null {
  const block = document.querySelector<HTMLElement>(`.novel-block[data-n="${n}"]`);
  block?.classList.add("novel-block-open"); // 屏幕外的块没排版，量不准位置
  return block?.querySelectorAll<HTMLElement>(".novel-p")[p] ?? null;
}

// rangeOf 是一段里第 a 到第 b 个字的范围（一段只有一个文字节点）。
export function rangeOf(el: HTMLElement, a: number, b: number): Range | null {
  const node = el.firstChild;
  if (!(node instanceof Text)) return null;
  const r = document.createRange();
  r.setStart(node, Math.min(a, node.length));
  r.setEnd(node, Math.min(b, node.length));
  return r;
}

// mark 把一截文字标出来（CSS 自定义高亮，不改动正文的元素）；浏览器不支持时就不标。
export function mark(name: "speak" | "found", range: Range | null) {
  if (!("highlights" in CSS) || typeof Highlight === "undefined") return;
  if (range) CSS.highlights.set(name, new Highlight(range));
  else CSS.highlights.delete(name);
}

let shown: Range | null = null; // 上一次翻到眼前的那一截

const onScreen = (r: DOMRect) => r.bottom > 0 && r.top < window.innerHeight;

// reveal 让 range 看得见。force 为假时只在上一截还在屏幕上的时候才跟着翻：你翻去看别处了，就不拉你回来。
export function reveal(range: Range, force: boolean) {
  const r = range.getBoundingClientRect();
  const follow = force || !shown || !shown.startContainer.isConnected || onScreen(shown.getBoundingClientRect());
  shown = range;
  if (!follow || (r.top >= 80 && r.bottom <= window.innerHeight - 120)) return;
  const calm = matchMedia("(prefers-reduced-motion: reduce)").matches || Math.abs(r.top) > 2 * window.innerHeight;
  window.scrollBy({ top: r.top - window.innerHeight * 0.25, behavior: calm ? "instant" : "smooth" });
}

export interface Hit {
  n: number;
  p: number;
  at: number; // 段里第几个字开始
  len: number;
  before: string; // 前后各带一小段，列表里好认
  text: string;
  after: string;
}

export const maxHits = 200;

// search 在正文里找 q（不分大小写），最多给出前 maxHits 处，total 是一共多少处。
export function search(pages: string[][], q: string): { hits: Hit[]; total: number } {
  const want = q.trim().toLowerCase();
  const hits: Hit[] = [];
  let total = 0;
  if (!want) return { hits, total };
  pages.forEach((list, n) =>
    list.forEach((text, p) => {
      const low = text.toLowerCase();
      if (low.length !== text.length) return; // 极少数字母变小写以后长度会变，位置对不上，跳过
      for (let i = low.indexOf(want); i >= 0; i = low.indexOf(want, i + want.length)) {
        total++;
        if (hits.length >= maxHits) continue;
        const end = i + want.length;
        hits.push({
          n,
          p,
          at: i,
          len: want.length,
          before: (i > 18 ? "…" : "") + text.slice(Math.max(0, i - 18), i).replace(/\s+/g, " ").trimStart(),
          text: text.slice(i, end),
          after: text.slice(end, end + 42).replace(/\s+/g, " ") + (text.length > end + 42 ? "…" : ""),
        });
      }
    }),
  );
  return { hits, total };
}
