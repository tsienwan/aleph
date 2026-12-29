import { PencilLine } from "lucide-react";
import { useState } from "react";
import type { Attachment, Held, SkillRef } from "../../api";
import { toast } from "../../components/Sheet";
import type { Platform } from "../../draft";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { UserMsg } from "./Messages";

// 排着队的几条：它还在回答时发的，画在正在回答的那条后面，答完按顺序接着发（后端管，关掉页面也会发）。

export interface Waiting {
  id: string;
  text: string;
  files?: Attachment[];
  draft?: Platform;
  skill?: SkillRef;
  told?: boolean; // 已经告诉正在干活的它了
  write?: boolean; // 发的时候放开了改文件
}

// heldText 说清队伍为什么停着。
function heldText(why: Held): string {
  switch (why) {
    case "restart":
      return t("Aleph 重启过，先停在这里");
    case "off":
      return t("它现在没连着，先停在这里");
    case "busy":
      return t("同时在回答的太多了，有空了自己接着发");
    default:
      return t("上一条没做成，先停在这里");
  }
}

export function Queue({ items, sending, held, onBack, onTell, onGo }: {
  items: Waiting[];
  sending: Waiting[]; // 还没交到后端的，接在后面
  held?: string; // 队伍停着的原因；经 Hostower 的是一句现成的话
  onBack: (q: Waiting) => Promise<void>;
  onTell?: (q: Waiting) => Promise<void>; // 能不能“现在就说”
  onGo: () => Promise<void>;
}) {
  const [busy, setBusy] = useState(""); // 正在办的是哪一条，“接着发”是 go
  if (!items.length && !sending.length) return null;
  const act = (id: string, fn: () => Promise<void>) => async () => {
    haptic("tap");
    setBusy(id);
    try {
      await fn();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy("");
    }
  };
  return (
    <section className="queue">
      {[...items, ...sending].map((q, i) => {
        const mine = i < items.length && !q.told;
        return (
          <UserMsg key={q.id} text={q.text} files={q.files} draft={q.draft} skill={q.skill} waiting>
            <p className="wait-line" data-nofind>
              {q.write && (
                <span className="wait-write">
                  <PencilLine size={12} aria-hidden /> {t("可改文件")}
                </span>
              )}
              <span>{q.told ? t("已告诉它") : held ? t("还没发") : t("排队中")}</span>
              {mine && onTell && !held && q.text && !q.files?.length && !q.draft && !q.skill && (
                <button type="button" className="wait-act" disabled={!!busy} title={t("不等这条答完，马上告诉它")} onClick={act(q.id, () => onTell(q))}>
                  {t("现在就说")}
                </button>
              )}
              {mine && (
                <button type="button" className="wait-act" disabled={!!busy} title={t("放回输入框，不发了")} onClick={act(q.id, () => onBack(q))}>
                  {t("撤回")}
                </button>
              )}
            </p>
          </UserMsg>
        );
      })}
      {held && (
        <div className="queue-held" role="status" data-nofind>
          <span>{HELD.includes(held) ? heldText(held as Held) : held}</span>
          {held !== "busy" && (
            <button type="button" className="btn btn-soft btn-sm" disabled={!!busy} onClick={act("go", onGo)}>
              {t("接着发")}
            </button>
          )}
        </div>
      )}
    </section>
  );
}

const HELD: string[] = ["failed", "restart", "off", "busy"] satisfies Held[];
