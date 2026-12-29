import { useState } from "react";
import type { FormEvent } from "react";
import { send } from "../../api";
import { Sheet } from "../../components/Sheet";
import { join } from "../../files";
import { haptic } from "../../haptics";
import { t } from "../../i18n";

// ItemSheet 是给一个文件或文件夹改名，或者确认要不要删。
export function ItemSheet({ dir, entry, what, onDone, onClose }: { dir: string; entry: { name: string; is_dir: boolean }; what: "rename" | "remove"; onDone: () => void; onClose: () => void }) {
  const [name, setName] = useState(entry.name);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const full = join(dir, entry.name);

  const run = async (path: string, body: unknown) => {
    setBusy(true);
    setError(null);
    try {
      await send("POST", path, body);
      haptic("done");
      onDone();
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  };
  const rename = (e: FormEvent) => {
    e.preventDefault();
    const v = name.trim();
    if (!v || v === entry.name) return onClose();
    run("/files/rename", { path: full, name: v });
  };
  // 打开改名时只选中扩展名前面的部分：多半只改名字，不改格式
  const select = (el: HTMLInputElement | null) => {
    if (!el || el.dataset.ready) return;
    el.dataset.ready = "1";
    const dot = entry.is_dir ? -1 : entry.name.lastIndexOf(".");
    el.focus();
    el.setSelectionRange(0, dot > 0 ? dot : entry.name.length);
  };

  return (
    <Sheet narrow title={what === "rename" ? t("改名") : t("删除")} onClose={() => !busy && onClose()}>
      {what === "rename" && (
        <form className="form" onSubmit={rename}>
          <label className="field">
            <span>{t("新名字")}</span>
            <input ref={select} value={name} maxLength={255} enterKeyHint="done" autoComplete="off" onChange={(e) => setName(e.target.value)} />
          </label>
          <p className="form-hint">{t("它要是媒体库里的一项，看到哪里、收藏、书签和封面会跟着换到新名字上。")}</p>
          {error && (
            <p className="form-error" role="alert">
              {error}
            </p>
          )}
          <div className="sheet-actions">
            <button type="button" className="btn btn-soft" onClick={onClose} disabled={busy}>
              {t("取消")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={busy || !name.trim()}>
              {busy ? t("正在改…") : t("改名")}
            </button>
          </div>
        </form>
      )}
      {what === "remove" && (
        <>
          <p className="item-ask">{entry.is_dir ? t("删除文件夹“{name}”和它里面的全部内容？", { name: entry.name }) : t("删除“{name}”？", { name: entry.name })}</p>
          <p className="form-hint">{t("会从 Lumibox 接的那个网盘里删掉。能不能从回收站找回来，要看是哪家网盘；本地磁盘上的找不回来。")}</p>
          <p className="form-hint">{t("同时清除对应的播放或阅读进度、收藏、书签和资料。")}</p>
          {error && (
            <p className="form-error" role="alert">
              {error}
            </p>
          )}
          <div className="sheet-actions">
            <button type="button" className="btn btn-soft" onClick={onClose} disabled={busy}>
              {t("取消")}
            </button>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => run("/files/remove", { path: full })}>
              {busy ? t("正在删…") : t("删除")}
            </button>
          </div>
        </>
      )}
    </Sheet>
  );
}
