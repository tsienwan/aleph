import { useEffect, useRef, useState } from "react";
import { ChevronRight, CornerLeftUp, Folder } from "lucide-react";
import { useGet } from "../api";
import type { DirsData } from "../api";
import { t } from "../i18n";
import { openDialog } from "./dialog";

// DirPicker 是选 Lumibox 目录的对话框：一层一层点进去，停在哪一层就选哪一层。
export function DirPicker({ title, initial, onPick, onClose }: { title: string; initial: string; onPick: (path: string) => void; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [path, setPath] = useState(initial || "/");
  const { data, error } = useGet<DirsData>(`/lumibox/dirs?path=${encodeURIComponent(path)}`);

  useEffect(() => {
    const el = ref.current;
    openDialog(el);
    return () => el?.close();
  }, []);

  const parent = path === "/" ? null : path.slice(0, path.lastIndexOf("/")) || "/";
  return (
    <dialog ref={ref} className="sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className="sheet-body">
        <h2>{title}</h2>
        <p className="sheet-path mono">{path}</p>
        <div className="picker-list">
          {parent !== null && (
            <button type="button" className="picker-row" onClick={() => setPath(parent)}>
              <CornerLeftUp size={18} strokeWidth={1.8} aria-hidden />
              <span>{t("上一级")}</span>
            </button>
          )}
          {data?.dirs.map((name) => (
            <button type="button" key={name} className="picker-row" onClick={() => setPath(path === "/" ? `/${name}` : `${path}/${name}`)}>
              <Folder size={18} strokeWidth={1.8} aria-hidden />
              <span>{name}</span>
              <ChevronRight size={16} strokeWidth={1.8} aria-hidden />
            </button>
          ))}
          {data && data.dirs.length === 0 && <p className="picker-note">{t("这里没有子目录了。")}</p>}
          {!data && !error && <p className="picker-note">{t("正在读取…")}</p>}
          {error && (
            <p className="picker-note alert-text" role="alert">
              {error}
            </p>
          )}
        </div>
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={onClose}>
            {t("取消")}
          </button>
          <button type="button" className="btn btn-primary" disabled={!!error} onClick={() => onPick(path)}>
            {t("用这个目录")}
          </button>
        </div>
      </div>
    </dialog>
  );
}
