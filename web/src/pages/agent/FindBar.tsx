import { ChevronDown, ChevronUp, Search } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import type { RefObject } from "react";
import { t } from "../../i18n";

// 在聊天中查找：把找到的每一处标亮（CSS 的 highlight，不动页面里的元素），上一处、下一处跳着看。

// FindIn 是要找的字；mark 是先跳到哪一条（从搜索结果点进来时有，见 data-mark）。
export interface FindIn {
  word: string;
  mark?: string;
}

const Marks = (globalThis as { Highlight?: new (...r: Range[]) => unknown }).Highlight;
const registry = (globalThis.CSS as unknown as { highlights?: Map<string, unknown> } | undefined)?.highlights;
const BLOCK = "p, li, td, th, h1, h2, h3, h4, pre, .msg-bubble";

// findRanges 找出 word 在对话里的每一处。同一段里跨着加粗、链接的也算；按钮和提示里的不算。
function findRanges(root: HTMLElement, word: string): Range[] {
  const w = word.trim().toLowerCase();
  const out: Range[] = [];
  if (!w) return out;
  let block: Element | null = null;
  let nodes: Text[] = [];
  let text = "";
  const flush = () => {
    const low = text.toLowerCase();
    const hay = low.length === text.length ? low : text; // 个别字母变小写会变长，位置就对不上了
    for (let i = hay.indexOf(w); i >= 0; i = hay.indexOf(w, i + w.length)) {
      const range = document.createRange();
      const end = i + w.length;
      let from = 0;
      for (const n of nodes) {
        if (i >= from && i < from + n.length) range.setStart(n, i - from);
        if (end > from && end <= from + n.length) range.setEnd(n, end - from);
        from += n.length;
      }
      out.push(range);
    }
    nodes = [];
    text = "";
  };
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const n = walk.currentNode as Text;
    const b = n.parentElement?.closest("[data-nofind]") ? null : n.parentElement?.closest(BLOCK);
    if (!b) continue;
    if (b !== block) {
      flush();
      block = b;
    }
    nodes.push(n);
    text += n.data;
  }
  flush();
  return out;
}

export function FindBar({ root, find, onClose }: { root: RefObject<HTMLElement | null>; find: FindIn; onClose: () => void }) {
  const [q, setQ] = useState(find.word);
  const [ranges, setRanges] = useState<Range[]>([]);
  const [i, setI] = useState(-1);
  const [again, setAgain] = useState(0); // 只有一处时再按一下，也要能滚回去
  const bar = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const to = useRef(find.mark);
  const scan = useCallback(() => {
    if (root.current) setRanges(findRanges(root.current, q));
  }, [root, q]);
  useEffect(() => {
    if (!find.word) input.current?.focus(); // 从搜索结果进来的先看，不弹键盘
  }, [find]);
  useEffect(() => {
    setQ(find.word);
    to.current = find.mark;
  }, [find]);
  useEffect(() => {
    setI(-1);
    scan();
    if (!root.current) return;
    let timer = 0;
    const seen = new MutationObserver(() => {
      window.clearTimeout(timer);
      timer = window.setTimeout(scan, 120); // 内容取回来了，回答又长了
    });
    seen.observe(root.current, { childList: true, subtree: true, characterData: true });
    return () => {
      window.clearTimeout(timer);
      seen.disconnect();
    };
  }, [scan, root]);
  // 一开始停在最近的一处；从搜索结果来的停在那一条里的第一处。那一条还没取回来就先留着 to，内容换了再找
  useEffect(() => {
    if (!ranges.length) return setI(-1);
    const want = to.current;
    const at = want ? ranges.findIndex((r) => r.startContainer.parentElement?.closest("[data-mark]")?.getAttribute("data-mark") === want) : -1;
    if (at >= 0) {
      to.current = undefined;
      return setI(at);
    }
    if (i < 0 || i >= ranges.length) setI(ranges.length - 1);
  }, [ranges, i]);
  useEffect(() => {
    if (Marks && registry) {
      registry.set("chat-find", new Marks(...ranges));
      registry.set("chat-find-now", new Marks(...(ranges[i] ? [ranges[i]] : [])));
    }
    const r = ranges[i]?.getBoundingClientRect();
    const head = document.querySelector(".talk-head")?.getBoundingClientRect().bottom ?? 0;
    const foot = bar.current?.getBoundingClientRect().top ?? window.innerHeight;
    if (r && (r.top < head + 16 || r.bottom > foot - 16)) window.scrollTo({ top: window.scrollY + r.top - window.innerHeight * 0.4 });
  }, [ranges, i, again]);
  useEffect(
    () => () => {
      registry?.delete("chat-find");
      registry?.delete("chat-find-now");
    },
    [],
  );
  const n = ranges.length;
  const step = (d: number) => {
    to.current = undefined; // 自己翻起来了，就不再跳回那一条
    if (!n) return;
    setI((i + d + n) % n);
    setAgain((x) => x + 1);
  };
  return (
    <div className="find-bar" role="search" ref={bar}>
      <label className="find-box">
        <Search size={16} strokeWidth={1.9} aria-hidden />
        <input
          ref={input}
          value={q}
          onChange={(e) => {
            to.current = undefined;
            setQ(e.target.value);
          }}
          placeholder={t("在聊天中查找")}
          aria-label={t("在聊天中查找")}
          autoComplete="off"
          enterKeyHint="search"
          onKeyDown={(e) => {
            if (e.key === "Escape") onClose();
            else if (e.key === "Enter" && !e.nativeEvent.isComposing) {
              e.preventDefault();
              step(e.shiftKey ? 1 : -1);
            }
          }}
        />
        {q.trim() && <span className="find-n" aria-live="polite">{n ? `${i + 1}/${n}` : t("没有")}</span>}
      </label>
      <button type="button" className="find-go" disabled={!n} onClick={() => step(-1)} title={t("上一处")} aria-label={t("上一处")}>
        <ChevronUp size={18} aria-hidden />
      </button>
      <button type="button" className="find-go" disabled={!n} onClick={() => step(1)} title={t("下一处")} aria-label={t("下一处")}>
        <ChevronDown size={18} aria-hidden />
      </button>
      <button type="button" className="find-done" onClick={onClose}>
        {t("完成")}
      </button>
    </div>
  );
}
