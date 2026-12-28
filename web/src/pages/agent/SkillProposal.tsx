import { Puzzle } from "lucide-react";
import { useState } from "react";
import { t } from "../../i18n";
import type { SkillDraft } from "../../skillCredentials";
import { CustomSkillSheet } from "../settings/CustomSkillSheet";

// 模型只能提供草稿。点开后再由用户核对说明和所需服务，保存沿用设置页的流程。
export function SkillProposal({ draft }: { draft: SkillDraft }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="bub skill-proposal">
      <strong dir="auto">{draft.name}</strong>
      <p dir="auto">{draft.description}</p>
      <button type="button" className="btn btn-soft btn-sm" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Puzzle size={16} aria-hidden />{t("预览技能")}
      </button>
      {open && <CustomSkillSheet initial={draft} onClose={() => setOpen(false)} />}
    </div>
  );
}
