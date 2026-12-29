import { useNavigate } from "react-router-dom";
import { CircleCheck, EyeOff, Info, MoreHorizontal } from "lucide-react";
import { send } from "../api";
import type { Item } from "../api";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { CoverCard, WideCard, detailPath } from "./Cover";
import { Drop } from "./Drop";
import { toast } from "./Sheet";

// 首页可能混排视频和书，仍按上次打开的顺序展示。菜单独立于续读链接。
export function ResumeRow({ items, onDone }: { items: Item[]; onDone: () => void }) {
  const hasVideos = items.some((it) => it.kind === "video");
  return (
    <div className={hasVideos ? "row-scroll row-wide" : "row-scroll row-poster"}>
      {items.map((it) => {
        const film = it.kind === "video";
        const Card = film ? WideCard : CoverCard;
        return (
          <div className={film ? "resume-item" : "resume-item resume-book"} key={JSON.stringify([it.kind, it.dir, it.id])}>
            <Card item={it} play />
            <ItemActs item={it} className="ib resume-dots" onDone={onDone} />
          </div>
        );
      })}
    </div>
  );
}

// ItemActs 是“继续看”里每一项的“…”：看详情、标成看完、从继续看里拿掉。beside 是旁边已经有“详情”按钮，菜单里不再列一遍。
export function ItemActs({ item, className, beside = false, focusable = true, onDone }: { item: Item; className: string; beside?: boolean; focusable?: boolean; onDone: () => void }) {
  const navigate = useNavigate();
  const mark = async (state: "done" | "hidden", note: string) => {
    haptic("tap");
    try {
      await send("PUT", "/progress/mark", { kind: item.kind, dir: item.dir, name: item.id, state });
      toast.ok(note);
      onDone();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  return (
    <Drop
      className={className}
      label={t("更多：{title}", { title: item.title })}
      tip={t("更多")}
      title={item.title}
      tabIndex={focusable ? 0 : -1}
      items={[
        ...(beside ? [] : [{ icon: Info, label: t("详情"), act: () => navigate(detailPath(item)) }]),
        { icon: CircleCheck, label: t("标成看完"), act: () => mark("done", t("已标成看完")) },
        { icon: EyeOff, label: t("从继续看里拿掉"), act: () => mark("hidden", t("已从继续看里拿掉。看到哪还记着，再打开会接着看。")) },
      ]}
    >
      <MoreHorizontal size={19} strokeWidth={2} aria-hidden />
    </Drop>
  );
}
