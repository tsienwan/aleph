import { useDeferredValue, useEffect, useMemo, useRef } from "react";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { maxHits } from "./find";
import type { Hit } from "./find";

// FindSheet 是小说的“在书里找”：边打字边列出找到的地方，点一条跳过去。
export function FindSheet({
  value,
  onChange,
  find,
  chapterOf,
  onPick,
  onClose,
}: {
  value: string; // 上次找的词，关掉再打开还在
  onChange: (v: string) => void;
  find: (q: string) => { hits: Hit[]; total: number };
  chapterOf: (h: Hit) => string | null;
  onPick: (h: Hit) => void;
  onClose: () => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const q = useDeferredValue(value);
  const { hits, total } = useMemo(() => find(q), [q]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    input.current?.focus();
    input.current?.select();
  }, []);
  return (
    <Sheet title={t("在书里找")} onClose={onClose}>
      <form
        className="field"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          input.current?.blur(); // 收起键盘，看得到结果
        }}
      >
        <input ref={input} type="search" enterKeyHint="search" autoComplete="off" autoCapitalize="off" spellCheck={false} maxLength={60} placeholder={t("人名、地名、记得的一句话")} aria-label={t("在书里找")} value={value} onChange={(e) => onChange(e.target.value)} />
      </form>
      {q.trim() && (
        <p className="form-hint find-count" role="status">
          {total === 0 ? t("书里没有找到。") : total > maxHits ? t("一共 {n} 处，这里列出前 {max} 处。", { n: total, max: maxHits }) : t("一共 {n} 处。", { n: total })}
        </p>
      )}
      {hits.length > 0 && (
        <ul className="toc finds">
          {hits.map((h, i) => {
            const where = chapterOf(h);
            return (
              <li key={i}>
                <button type="button" className="toc-item find-item" onClick={() => onPick(h)}>
                  <span className="find-text">
                    {h.before}
                    <mark>{h.text}</mark>
                    {h.after}
                  </span>
                  {where && <small className="ellipsis">{where}</small>}
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </Sheet>
  );
}
