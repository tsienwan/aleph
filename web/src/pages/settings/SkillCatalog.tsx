import { ArrowUpCircle, ChevronRight, LoaderCircle, Search, SearchX } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useSearchParams } from "react-router-dom";
import { SkillLogo } from "../../components/SkillLogo";
import { t } from "../../i18n";
import { filterSkills, type CatalogEntry, type SkillFilter } from "../../skillCatalog";

export interface SkillCard extends CatalogEntry {
  preview?: ReactNode;
  badge?: string;
  unavailable?: boolean;
  detail: (close: () => void) => ReactNode;
}

// 目录只负责浏览和选择。每个技能用自己的详情、安装状态和权限流程。
export function SkillCatalog({ items, loading }: { items: SkillCard[]; loading: boolean }) {
  const [query, setQuery] = useState("");
  const [mode, setMode] = useState<SkillFilter>("all");
  const [params, setParams] = useSearchParams();
  const selected = params.get("skill");
  const select = (id?: string) => {
    const next = new URLSearchParams(params);
    if (id) next.set("skill", id); else next.delete("skill");
    setParams(next, { replace: true, preventScrollReset: true });
  };
  const detail = items.find((item) => item.id === selected);
  const hasUpdate = items.some((x) => x.update);
  // 最后一项更新完成后直接回到全部，保留用户输入的搜索词。
  const active = mode === "update" && !hasUpdate ? "all" : mode;
  const shown = filterSkills(items, active, query);
  const choose = (filter: SkillFilter, label: string) => (
    <button type="button" aria-pressed={active === filter} onClick={() => setMode(filter)}>{label}</button>
  );
  const search = t("搜索技能");
  return <div className="skill-catalog">
    {items.length > 1 && <div className="skill-controls">
      {items.length > 4 && <div className="grant-filter">
        <label><Search size={17} aria-hidden />
          <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder={search} aria-label={search} />
        </label>
      </div>}
      <div className="skill-filters" role="group" aria-label={t("技能库")}>
        {choose("all", t("全部技能"))}
        {choose("installed", t("已安装"))}
        {hasUpdate && choose("update", t("可更新"))}
      </div>
    </div>}
    <div className="skill-grid">
      {shown.map((item) => (
        <button type="button" className="skill-card" key={item.id} aria-haspopup="dialog"
          onClick={() => select(item.id)}>
          <span className="skill-art" aria-hidden><SkillLogo id={item.id} /></span>
          <span className="skill-copy">
            <strong>{item.title}</strong>
            <span>{item.summary}</span>
          </span>
          <span className="skill-meta">
            {item.badge ? <span className="skill-pick">{item.badge}</span> : loading ? <LoaderCircle className="spin" size={16} aria-label={t("正在读取…")} /> :
              item.unavailable ? t("状态未知") : item.installed ? <span className="skill-count">{item.preview}{t("已安装到 {n} 位助手", { n: item.installed })}</span>
                : <span className="skill-pick">{t("安装到助手")}</span>}
            {!loading && item.update && <span className="skill-update"><ArrowUpCircle aria-hidden size={15} />{t("可更新")}</span>}
          </span>
          <ChevronRight className="skill-next" size={18} aria-hidden />
        </button>
      ))}
    </div>
    {!shown.length && <div className="skill-empty" role="status">
      <SearchX size={26} aria-hidden />
      {loading ? t("正在读取…") : query.trim() ? t("没有匹配的技能") : t("还没有安装技能")}
      <button type="button" className="link" onClick={() => { setMode("all"); setQuery(""); }}>{t("查看全部技能")}</button>
    </div>}
    {detail?.detail(() => select())}
  </div>;
}
