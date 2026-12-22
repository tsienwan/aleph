import { ChevronsUpDown } from "lucide-react";
import { PickMenu } from "../../components/PickMenu";
import { getLangChoice, languages, setLangChoice, t, useLang } from "../../i18n";
import type { LangChoice } from "../../i18n";

// langOptions 是可选的语言。语言的名字用它自己的语言写，不翻译。
export const langOptions = (): { key: LangChoice; label: string; sub?: string }[] => [
  { key: "system", label: t("跟随系统"), sub: t("按这台设备浏览器的语言显示") },
  ...languages.map((l) => ({ key: l.code, label: l.name })),
];

// 语言：平时只占一行，右边写着现在用的；点开再选，语言再多也只在列表里滚动，不把设置页撑长。
export function LangRow() {
  const lang = useLang();
  const choice = getLangChoice();
  const now = languages.find((l) => l.code === lang)?.name ?? "";
  return (
    <PickMenu title={t("语言")} className="set-row set-row-btn" value={choice} options={langOptions()} onPick={setLangChoice}>
      <span className="row-text">
        <strong>{t("语言")}</strong>
      </span>
      <span className="set-val">{choice === "system" ? `${t("跟随系统")} · ${now}` : now}</span>
      <ChevronsUpDown size={16} className="set-chev" aria-hidden />
    </PickMenu>
  );
}
