import { Check, ChevronsUpDown } from "lucide-react";
import { useRef, useState } from "react";
import { SheetHead } from "../../components/Reader";
import { haptic } from "../../haptics";
import { getLangChoice, languages, setLangChoice, t, useLang } from "../../i18n";
import type { LangChoice } from "../../i18n";

// 语言：平时只占一行，右边写着现在用的；点开再选，语言再多也只在列表里滚动，不把设置页撑长。
// 列表是一个模态 dialog（焦点、Esc、点外面关闭都由浏览器管）：手机上从底部升起，电脑上贴着这一行弹出来。
export function LangRow() {
  const lang = useLang();
  const row = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const choice = getLangChoice();
  // 语言的名字用它自己的语言写，不翻译
  const now = languages.find((l) => l.code === lang)?.name ?? "";
  const options: { key: LangChoice; label: string }[] = [{ key: "system", label: t("跟随系统") }, ...languages.map((l) => ({ key: l.code, label: l.name }))];

  const show = () => {
    const d = pop.current;
    const r = row.current?.getBoundingClientRect();
    if (!d || !r) return;
    // 电脑上：右边对齐这一行；下面放得下就往下弹，放不下就往上（手机上的样式不用这几个值）
    const below = window.innerHeight - r.bottom - 14;
    const up = below < 300 && r.top > below;
    d.style.setProperty("--pop-right", `${document.documentElement.clientWidth - r.right}px`);
    d.style.setProperty("--pop-top", up ? "auto" : `${r.bottom + 6}px`);
    d.style.setProperty("--pop-bottom", up ? `${window.innerHeight - r.top + 6}px` : "auto");
    d.style.setProperty("--pop-max", `${Math.min(420, (up ? r.top : window.innerHeight - r.bottom) - 14)}px`);
    d.showModal();
    setOpen(true);
    d.querySelector<HTMLElement>('[aria-checked="true"]')?.focus();
  };
  // 上下键在选项之间走
  const onKey = (e: React.KeyboardEvent) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const all = [...(pop.current?.querySelectorAll<HTMLElement>("[role=menuitemradio]") ?? [])];
    all[(all.indexOf(document.activeElement as HTMLElement) + step + all.length) % all.length]?.focus();
  };

  return (
    <>
      <button ref={row} type="button" className="set-row set-row-btn" aria-haspopup="menu" aria-expanded={open} onClick={show}>
        <span className="row-text">
          <strong>{t("语言")}</strong>
        </span>
        <span className="set-val">{choice === "system" ? `${t("跟随系统")} · ${now}` : now}</span>
        <ChevronsUpDown size={16} className="set-chev" aria-hidden />
      </button>
      <dialog ref={pop} className="lang-pop" aria-label={t("语言")} onClose={() => setOpen(false)} onClick={(e) => e.target === pop.current && pop.current?.close()}>
        <SheetHead title={t("语言")} onClose={() => pop.current?.close()} />
        <div className="lang-list" role="menu" aria-label={t("语言")} onKeyDown={onKey}>
          {options.map((o) => (
            <button
              key={o.key}
              type="button"
              role="menuitemradio"
              aria-checked={choice === o.key}
              className="menu-item"
              onClick={() => {
                setLangChoice(o.key);
                haptic("tap");
                pop.current?.close();
              }}
            >
              <span className="lang-name">
                {o.label}
                {o.key === "system" && <small>{t("按这台设备浏览器的语言显示")}</small>}
              </span>
              {choice === o.key && <Check size={18} aria-hidden />}
            </button>
          ))}
        </div>
      </dialog>
    </>
  );
}
