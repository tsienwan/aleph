import { Check, ChevronsUpDown } from "lucide-react";
import { useState } from "react";
import { Sheet } from "../../components/Sheet";
import { CreatorLogo } from "../../components/CreatorLogo";
import { platformName } from "../../draft";
import type { CreatorAccount } from "../../creatorSites";
import { t } from "../../i18n";

export function CreatorTarget({ accounts, target, choose }: { accounts: CreatorAccount[]; target?: CreatorAccount; choose: (id: string) => void }) {
  const [open, setOpen] = useState(false);
  if (!accounts.length) return null;
  const platform = accounts[0].platform;
  return (
    <>
      <button
        type="button"
        className="creator-pick"
        aria-label={t("选择发布账号")}
        aria-haspopup="dialog"
        disabled={accounts.length === 1 && !!target}
        onClick={() => setOpen(true)}
      >
        <CreatorLogo platform={platform} size={42} />
        <span className="row-text">
          <span className="creator-alias">
            <strong dir="auto">{target?.alias || t("选择发布账号")}</strong>
            <small>{platformName(platform)}</small>
          </span>
          {target?.focus && (
            <span className="creator-topic" dir="auto">
              {target.focus}
            </span>
          )}
        </span>
        {(accounts.length > 1 || !target) && (
          <span className="creator-switch">
            <ChevronsUpDown size={17} aria-hidden />
          </span>
        )}
      </button>
      {open && (
        <Sheet title={t("选择发布账号")} icon={<CreatorLogo platform={platform} size={44} />} narrow quiet cover onClose={() => setOpen(false)}>
          <div className="set-group">
            {accounts.map((a) => (
              <button
                key={a.id}
                className="set-row set-row-btn creator-choice"
                type="button"
                aria-pressed={a.id === target?.id}
                onClick={() => {
                  choose(a.id);
                  setOpen(false);
                }}
              >
                <span className="creator-initial" aria-hidden>
                  {Array.from(a.alias)[0]}
                </span>
                <span className="row-text">
                  <span className="creator-alias">
                    <strong dir="auto">{a.alias}</strong>
                    {a.identity && <small dir="auto">{a.identity}</small>}
                  </span>
                  {a.focus && <span dir="auto">{a.focus}</span>}
                </span>
                {a.id === target?.id && <Check size={17} aria-hidden />}
              </button>
            ))}
          </div>
        </Sheet>
      )}
    </>
  );
}
