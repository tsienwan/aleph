import type { FormEvent, ReactNode } from "react";
import { useEffect, useRef, useState } from "react";
import { haptic } from "../haptics";
import { Link, useNavigate } from "react-router-dom";
import { Search } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { t } from "../i18n";

// Page 是每个页面的外框：标题、右上角的动作和内容。
export function Page({ title, action, children }: { title?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="page">
      {title && (
        <header className="page-head">
          <h1>{title}</h1>
          {action}
        </header>
      )}
      {children}
    </div>
  );
}

// Section 是页面里带小标题的一段。
export function Section({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section className="section">
      <div className="section-head">
        <h2>{title}</h2>
        {aside && <span className="section-aside">{aside}</span>}
      </div>
      {children}
    </section>
  );
}

// Empty 是还没有内容时的占位：说明缺什么，并给出去设置的入口。
export function Empty({ icon: Icon, title, hint, to = "/settings/lumibox", action }: { icon: LucideIcon; title: string; hint: string; to?: string; action?: string }) {
  return (
    <div className="empty">
      <Icon size={34} strokeWidth={1.5} aria-hidden />
      <strong>{title}</strong>
      <p>{hint}</p>
      <Link to={to} className="btn btn-primary">
        {action ?? t("去设置")}
      </Link>
    </div>
  );
}

// Segments 是页面内的分段切换。label 是已经翻译好的文字。
export function Segments<T extends string>({ value, options, onChange }: { value: T; options: { key: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="segments" role="tablist">
      {options.map((o) => (
        <button key={o.key} type="button" role="tab" aria-selected={o.key === value} className="segment" onClick={() => onChange(o.key)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}

// useMedia 报告一个媒体查询现在是否成立，屏幕转过来、窗口拉宽时跟着变。
export function useMedia(query: string): boolean {
  const [on, setOn] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const mq = window.matchMedia(query);
    const change = () => setOn(mq.matches);
    change();
    mq.addEventListener("change", change);
    return () => mq.removeEventListener("change", change);
  }, [query]);
  return on;
}

// Pill 用文字加圆点表达状态，不只靠颜色。
export function Pill({ ok, children }: { ok: boolean; children: ReactNode }) {
  return <span className={ok ? "pill pill-ok" : "pill"}>{children}</span>;
}

// SearchBar 是全局的输入框：输入后回车进入搜索页。
// shortcut 为真时（电脑顶栏里那一个）按 ⌘K / Ctrl+K 聚焦；web 是搜索页正看着“网上的资源”，换个词还在那里搜。
export function SearchBar({ initial = "", shortcut = false, autoFocus = false, web = false }: { initial?: string; shortcut?: boolean; autoFocus?: boolean; web?: boolean }) {
  const [q, setQ] = useState(initial);
  const navigate = useNavigate();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!shortcut) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        input.current?.focus();
        input.current?.select();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [shortcut]);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const v = q.trim();
    if (v) navigate(`/search?q=${encodeURIComponent(v)}${web ? "&in=web" : ""}`);
  };
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);
  return (
    <form className="search" role="search" onSubmit={submit}>
      <Search size={18} strokeWidth={1.8} aria-hidden />
      <input
        ref={input}
        type="search"
        enterKeyHint="search"
        autoFocus={autoFocus}
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder={t("搜索，或粘贴链接")}
        aria-label={t("搜索，或粘贴链接")}
      />
      {shortcut && <kbd aria-hidden>{mac ? "⌘K" : "Ctrl K"}</kbd>}
    </form>
  );
}

// Chips 是 YouTube 式的一排筛选标签：选中的那个反色。sep 之后的几项和前面的分开，中间画一条竖线。
export function Chips<T extends string>({
  value,
  options,
  onChange,
  className = "",
}: {
  value: T;
  options: { key: T; label: string; sep?: boolean; className?: string }[];
  onChange: (v: T) => void;
  className?: string;
}) {
  return (
    <div className={`chips ${className}`} role="tablist">
      {options.map((o, i) => (
        <span key={`${o.key}#${i}`} className={o.className ? `chip-wrap ${o.className}` : "chip-wrap"}>
          {o.sep && <span className="chip-sep" aria-hidden />}
          <button type="button" role="tab" aria-selected={o.key === value} className="chip" onClick={() => (haptic("tap"), onChange(o.key))}>
            {o.label}
          </button>
        </span>
      ))}
    </div>
  );
}
