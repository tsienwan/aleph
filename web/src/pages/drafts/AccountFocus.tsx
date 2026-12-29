import { ChevronDown, Plus } from "lucide-react";
import { useGet } from "../../api";
import { hasCreatorPage } from "../../creatorSites";
import { t } from "../../i18n";
import type { Capabilities } from "../../publication";
import type { Channel } from "./stages";

// 只把用户选中的方向加到可编辑文本。别名、实际登录名和账号编号不发给创作助手，
// 制作时也不替用户预选发布账号。
export function AccountFocus({ platform, text, limit, change }: { platform: Channel; text: string; limit: number; change: (next: string) => void }) {
  const { data } = useGet<Capabilities>(hasCreatorPage(platform) ? "/publisher" : null);
  const choices = data?.accounts?.filter((a) => a.platform === platform && a.focus);
  if (!choices?.length) return null;
  return (
    <details className="make-focus">
      <summary>
        {t("从账号添加内容方向")}
        <ChevronDown size={15} aria-hidden />
      </summary>
      <div>
        {choices.map(({ id, alias, focus = "" }) => {
          const next = [text.trimEnd(), focus].filter(Boolean).join("\n");
          const tooLong = next.length > limit;
          return (
            <button
              type="button"
              key={id}
              disabled={tooLong || text.split("\n").includes(focus)}
              onClick={(e) => {
                e.currentTarget.closest("details")?.removeAttribute("open");
                change(next);
              }}
            >
              <span>
                <strong dir="auto">{alias}</strong>
                <small dir="auto">{focus}</small>
              </span>
              {tooLong ? <small>{t("超出字数限制")}</small> : <Plus size={16} aria-hidden />}
            </button>
          );
        })}
      </div>
    </details>
  );
}
