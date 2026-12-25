import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { send } from "../../api";
import { Sheet, toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { Switch } from "../settings/parts";
import { hermesDeleteOption } from "./hochat";

// ChatSheet 是给一个话题改名，或者删掉它（要再点一次确认）。
interface Props {
  chat: { id: string; title: string; agent?: string; hermes_target?: string };
  far?: boolean; // 存在 Hostower 的：只在这里改名，删除到那边
  what: "rename" | "remove";
  onRenamed: (title: string) => void;
  onRemoved?: () => void;
  onClose: () => void;
}

export function ChatSheet({ chat, far, what, onRenamed, onRemoved, onClose }: Props) {
  const [title, setTitle] = useState(chat.title);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [target] = useState(() => hermesDeleteOption(chat, far));
  const [sync, setSync] = useState(target !== null);
  const name = chat.title || t("新对话");
  const path = `${far ? "/hostower" : ""}/chats/${encodeURIComponent(chat.id)}`;

  const here = useRef(true); // 等的时候可能已经去看别的话题了，这张跟着收起来
  useEffect(() => {
    here.current = true;
    return () => {
      here.current = false;
    };
  }, []);
  const run = async (act: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await act();
      if (!here.current) return;
      haptic("done");
      onClose();
    } catch (e) {
      const why = (e as Error).message;
      if (!here.current) return toast.error(what === "rename" ? t("“{name}”没有改名。{why}", { name, why }) : t("“{name}”没有删掉。{why}", { name, why }));
      setError(why);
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
      await send("DELETE", sync && target ? path + target : path);
      onRemoved?.();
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
    <Sheet narrow title={what === "rename" ? t("重命名话题") : t("删除话题")} onClose={() => !busy && onClose()}>
      {what === "rename" && (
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
      {what === "remove" && (
        <>
          <p className="item-ask">{t("删除“{name}”？", { name })}</p>
          {target !== null ? (
            <label className="chat-delete-sync">
              <span>
                <strong>{t("同时删除 Hermes 会话")}</strong>
                <span className="form-hint">{sync ? t("当前 Hermes 中的对应会话和分支也会被删除，无法恢复。") : t("只删 Aleph 里的记录，Agent 那边的会话不动。")}</span>
              </span>
              <Switch label={t("同时删除 Hermes 会话")} on={sync} disabled={busy} onChange={(v) => { setSync(v); setError(null); }} />
            </label>
          ) : <p className="form-hint">{t("只删 Aleph 里的记录，Agent 那边的会话不动。")}</p>}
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
