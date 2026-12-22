import { FileDown, PencilLine, Trash2 } from "lucide-react";
import { useState } from "react";
import type { FormEvent } from "react";
import { send } from "../../api";
import { Act, Acts } from "../../components/Acts";
import { Sheet } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { exportChat } from "./export";

// ChatSheet 是一条会话的“更多”：改名、存成 Markdown、删除，会话列表和对话顶上都用它。删除要再点一次确认；start 可以直接打开改名。
interface Props {
  chat: { id: string; title: string };
  start?: "menu" | "rename";
  onRenamed: (title: string) => void;
  onRemoved: () => void;
  onClose: () => void;
}

export function ChatSheet({ chat, start = "menu", onRenamed, onRemoved, onClose }: Props) {
  const [step, setStep] = useState<"menu" | "rename" | "remove">(start);
  const [title, setTitle] = useState(chat.title);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const name = chat.title || t("新对话");
  const path = `/chats/${encodeURIComponent(chat.id)}`;

  const run = async (what: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await what();
      haptic("done");
      onClose();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  };
  const rename = (e: FormEvent) => {
    e.preventDefault();
    const next = title.trim().replace(/\s+/g, " ");
    if (!next || next === chat.title) return onClose();
    run(async () => onRenamed((await send<{ title: string }>("PUT", `${path}/title`, { title: next })).title));
  };
  const remove = () =>
    run(async () => {
      await send("DELETE", path);
      onRemoved();
    });
  // 打开改名时全选，直接打字就能换掉
  const select = (el: HTMLInputElement | null) => {
    if (!el || el.dataset.ready) return;
    el.dataset.ready = "1";
    el.focus();
    el.select();
  };
  const bad = error && (
    <p className="form-error" role="alert">
      {error}
    </p>
  );
  const cancel = (
    <button type="button" className="btn btn-soft" onClick={onClose} disabled={busy}>
      {t("取消")}
    </button>
  );

  return (
    <Sheet narrow title={step === "rename" ? t("改名") : step === "remove" ? t("删除") : name} onClose={() => !busy && onClose()}>
      {step === "menu" && (
        <Acts>
          <Act icon={PencilLine} label={t("改名")} onClick={() => setStep("rename")} />
          <Act icon={FileDown} label={t("存成 Markdown")} onClick={() => run(async () => void (await exportChat(chat.id)))} />
          <Act icon={Trash2} label={t("删除")} danger onClick={() => setStep("remove")} />
        </Acts>
      )}
      {step === "menu" && bad}
      {step === "rename" && (
        <form className="form" onSubmit={rename}>
          <label className="field">
            <span>{t("对话标题")}</span>
            <input ref={select} value={title} maxLength={80} enterKeyHint="done" autoComplete="off" onChange={(e) => setTitle(e.target.value)} />
          </label>
          {bad}
          <div className="sheet-actions">
            {cancel}
            <button type="submit" className="btn btn-primary" disabled={busy || !title.trim()}>
              {t("保存")}
            </button>
          </div>
        </form>
      )}
      {step === "remove" && (
        <>
          <p className="item-ask">{t("删除“{name}”？", { name })}</p>
          <p className="form-hint">{t("只删 Aleph 里的记录，Agent 那边的会话不动。")}</p>
          {bad}
          <div className="sheet-actions">
            {cancel}
            <button type="button" className="btn btn-danger" onClick={remove} disabled={busy}>
              {t("删除")}
            </button>
          </div>
        </>
      )}
    </Sheet>
  );
}
