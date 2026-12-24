import { useEffect, useId, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { CornerDownLeft, Search } from "lucide-react";
import { t } from "../i18n";
import { QuickIcon, QuickRow, useQuick } from "./Quick";

// TopSearch 是电脑顶栏里的搜索框：按 ⌘K / Ctrl+K 或点它展开。没打字时列出常去的地方；
// 打字时第一行是去搜索（直接回车就是它，和以前一样），下面是对得上的页面和设置、作品、会话、主机，上下键选、回车打开。
export function TopSearch() {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const [at, setAt] = useState(0);
  const navigate = useNavigate();
  const { key } = useLocation();
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const groups = useQuick(q, open);
  const text = q.trim();
  const first = text ? 1 : 0; // 有字时第 0 行是“搜索”
  const flat = groups.flatMap((g) => g.entries);
  const count = first + flat.length;
  const cur = Math.min(at, count - 1);

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        input.current?.focus();
        input.current?.select();
        setOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  // 换了页面就收起来
  useEffect(() => setOpen(false), [key]);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("pointerdown", onDown);
    return () => document.removeEventListener("pointerdown", onDown);
  }, [open]);
  useEffect(() => {
    if (open) box.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [cur, open]);

  const search = () => {
    if (text) navigate(`/search?q=${encodeURIComponent(text)}`);
    done();
  };
  const done = () => {
    setOpen(false);
    input.current?.blur();
  };
  const run = (i: number) => {
    if (i < first) return search();
    const e = flat[i - first];
    if (!e) return;
    setQ("");
    done();
    e.run();
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return; // 正在用输入法选字
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!open) return setOpen(true);
      setAt((cur + (e.key === "ArrowDown" ? 1 : count - 1)) % Math.max(1, count));
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (open || text) run(open ? cur : 0);
    } else if (e.key === "Escape") {
      e.preventDefault();
      if (open) setOpen(false);
      else input.current?.blur();
    } else if (e.key === "Tab") setOpen(false);
  };
  const option = (i: number, entryKey: string, body: React.ReactNode) => (
    <button
      key={entryKey}
      id={`${id}-${i}`}
      type="button"
      role="option"
      tabIndex={-1}
      aria-selected={i === cur}
      className="quick-row"
      onPointerMove={() => i !== cur && setAt(i)}
      onPointerDown={(e) => e.preventDefault()} // 输入框不丢焦点
      onClick={() => run(i)}
    >
      {body}
    </button>
  );
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);
  const enter = <CornerDownLeft size={15} className="quick-enter" aria-hidden />;
  let n = first;
  return (
    <div className="quick" ref={box}>
      <div className="search" role="search">
        <Search size={18} strokeWidth={1.8} aria-hidden />
        <input
          ref={input}
          type="search"
          role="combobox"
          aria-expanded={open}
          aria-controls={`${id}-list`}
          aria-autocomplete="list"
          aria-activedescendant={open ? `${id}-${cur}` : undefined}
          autoComplete="off"
          spellCheck={false}
          value={q}
          placeholder={t("搜索，或粘贴链接")}
          aria-label={t("搜索，或粘贴链接")}
          onChange={(e) => {
            setQ(e.target.value);
            setAt(0);
            setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onClick={() => setOpen(true)}
          onKeyDown={onKeyDown}
        />
        <kbd aria-hidden>{mac ? "⌘K" : "Ctrl K"}</kbd>
      </div>
      {open && (
        <div className="quick-pop" id={`${id}-list`} role="listbox" aria-label={t("快速打开")}>
          {text &&
            option(
              0,
              "search",
              <QuickRow
                icon={
                  <span className="quick-icon" aria-hidden>
                    <Search size={18} strokeWidth={1.8} />
                  </span>
                }
                label={t("搜索“{q}”", { q: text })}
                tail={cur === 0 && enter}
              />,
            )}
          {groups.map((g) => (
            <div key={g.title} role="group" aria-label={g.title}>
              <div className="quick-title" aria-hidden>
                {g.title}
              </div>
              {g.entries.map((e) => {
                const i = n++;
                return option(i, e.key, <QuickRow icon={<QuickIcon e={e} />} label={e.label} sub={e.sub} whole={e.whole} tail={i === cur && enter} />);
              })}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
