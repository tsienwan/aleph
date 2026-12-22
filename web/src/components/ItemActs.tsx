import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { CircleCheck, EyeOff, Info, MoreHorizontal } from "lucide-react";
import { send } from "../api";
import type { Item } from "../api";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { Act, Acts } from "./Acts";
import { detailPath } from "./Cover";
import { Sheet, toast } from "./Sheet";

// ItemActs 是“继续看”里每一项的“…”：看详情、标成看完、从继续看里拿掉。
export function ItemActs({ item, className, focusable = true, onDone }: { item: Item; className: string; focusable?: boolean; onDone: () => void }) {
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const mark = async (state: "done" | "hidden", note: string) => {
    haptic("tap");
    setOpen(false);
    try {
      await send("PUT", "/progress/mark", { kind: item.kind, dir: item.dir, name: item.id, state });
      toast.ok(note);
      onDone();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  return (
    <>
      <button type="button" className={className} tabIndex={focusable ? 0 : -1} onClick={() => setOpen(true)} aria-haspopup="dialog" aria-label={t("更多：{title}", { title: item.title })} title={t("更多")}>
        <MoreHorizontal size={19} strokeWidth={2} aria-hidden />
      </button>
      {open && (
        <Sheet title={item.title} narrow onClose={() => setOpen(false)}>
          <Acts>
            <Act icon={Info} label={t("详情")} onClick={() => navigate(detailPath(item))} />
            <Act icon={CircleCheck} label={t("标成看完")} onClick={() => mark("done", t("已标成看完"))} />
            <Act icon={EyeOff} label={t("从继续看里拿掉")} onClick={() => mark("hidden", t("已从继续看里拿掉。看到哪还记着，再打开会接着看。"))} />
          </Acts>
        </Sheet>
      )}
    </>
  );
}
