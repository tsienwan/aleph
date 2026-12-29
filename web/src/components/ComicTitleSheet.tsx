import { FilePenLine, RotateCcw } from "lucide-react";
import { useState, type FormEvent } from "react";
import { send, type ItemData } from "../api";
import { comicTitle } from "../comicTitle";
import { t } from "../i18n";
import { Sheet, toast } from "./Sheet";

interface Props {
  data: ItemData;
  onClose: () => void;
  onSaved: () => void;
  onRenameFile?: () => void;
}

// 显示名属于书架。只有从详情页另行选择修改文件名，才进入带网盘预览的改名流程。
export function ComicTitleSheet({ data, onClose, onSaved, onRenameFile }: Props) {
  const auto = data.info?.title || comicTitle(data.file_title || data.name);
  const [value, setValue] = useState(data.title);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const text = value.trim();
  const reset = text === auto;
  const disabled = busy || !text || (!reset && text.length > 120) || (reset ? !data.custom_title : text === data.title);
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (disabled) return;
    setBusy(true);
    try {
      await send("PUT", "/books/title", {
        dir: data.dir, name: data.name, revision: data.title_revision, title: reset ? "" : text,
      });
      toast.ok(t("改好了。"));
      onSaved();
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }
  return <Sheet title={t("修改书名")} quiet narrow keep={busy} onClose={onClose}>
    <form className="rename comic-name-form" onSubmit={submit}>
      <label className="field">
        <span>{t("书名")}</span>
        <input value={value} maxLength={120} autoComplete="off" disabled={busy}
          onChange={e => { setValue(e.target.value); setError(""); }} />
      </label>
      <button type="button" className="comic-auto" disabled={busy || reset} onClick={() => { setValue(auto); setError(""); }}>
        <RotateCcw size={17} aria-hidden />
        <span><strong>{t("恢复自动识别")}</strong><bdi>{auto}</bdi></span>
      </button>
      <p className="rename-note">{t("只修改 Aleph 中的书名，网盘文件和阅读进度保持不变。")}</p>
      {onRenameFile && <button type="button" className="link comic-file-edit" disabled={busy} onClick={onRenameFile}>
        <FilePenLine size={16} aria-hidden />{t("修改网盘文件名")}
      </button>}
      {error && <p role="alert" className="rename-note rename-bad">{error}</p>}
      <div className="sheet-actions">
        <button className="btn btn-soft" type="button" disabled={busy} onClick={onClose}>{t("取消")}</button>
        <button className="btn btn-primary" type="submit" disabled={disabled}>{busy ? t("正在改…") : t("保存")}</button>
      </div>
    </form>
  </Sheet>;
}
