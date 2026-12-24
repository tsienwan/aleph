import { useNavigate } from "react-router-dom";
import { CircleCheck, EyeOff, Info, MoreHorizontal } from "lucide-react";
import { send } from "../api";
import type { Item } from "../api";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { detailPath } from "./Cover";
import { Drop } from "./Drop";
import { toast } from "./Sheet";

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
