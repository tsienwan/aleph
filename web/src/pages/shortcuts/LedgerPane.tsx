import { BookOpen, ChevronRight, Plus, Settings2 } from "lucide-react";
import { useState } from "react";
import { t } from "../../i18n";
import { Tile } from "../settings/parts";
import { Ledger } from "./Ledger";

export default function LedgerPane() {
  const [page, setPage] = useState<"new" | "book" | "prefs" | null>(null);
  return <>
    <div className="set-group set-gap">
      <button type="button" className="set-row set-row-btn" onClick={() => setPage("new")}>
        <Tile icon={Plus} />
        <span className="row-text"><strong>{t("随手记账")}</strong></span>
        <ChevronRight size={18} className="set-chev" aria-hidden />
      </button>
      <button type="button" className="set-row set-row-btn" onClick={() => setPage("book")}>
        <Tile icon={BookOpen} />
        <span className="row-text"><strong>{t("明细与分析")}</strong></span>
        <ChevronRight size={18} className="set-chev" aria-hidden />
      </button>
      <button type="button" className="set-row set-row-btn" onClick={() => setPage("prefs")}>
        <Tile icon={Settings2} />
        <span className="row-text"><strong>{t("记账设置")}</strong></span>
        <ChevronRight size={18} className="set-chev" aria-hidden />
      </button>
    </div>
    <p className="set-foot">{t("账本单独加密保存，不包含在普通备份中。请在明细中导出。")}</p>
    {page && <Ledger start={page} text="" onClose={() => setPage(null)} />}
  </>;
}
