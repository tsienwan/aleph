import { Check, Cloud, Folder } from "lucide-react";
import { useState } from "react";
import { useGet } from "../../api";
import { DirList } from "../../components/DirPicker";
import { FileArt } from "../../components/FileArt";
import { Sheet } from "../../components/Sheet";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import type { CreatorDrive, PublishAsset } from "../../publication";
import { fromDrive, listPath, valid, type DriveListing } from "./creatorMedia";

type Pick =
  | { kind: "folder"; initial?: string; choose: (path: string) => void }
  | { kind: "publish" | "resource"; exclude?: PublishAsset[]; existing: PublishAsset[]; choose: (files: PublishAsset[]) => void };

export function CreatorPicker({ drive, onClose, pick }: { drive: CreatorDrive; onClose: () => void; pick: Pick }) {
  const [path, setPath] = useState((pick.kind === "folder" && pick.initial) || drive.root);
  const [again, retry] = useState(0);
  const [chosen, select] = useState<PublishAsset[]>([]);
  const { data, error } = useGet<DriveListing>(listPath(drive, path), again);
  const ready = data?.state === "ok" && data.path === path;
  const problem = error || (data && !ready ? t("网盘、目录或素材有变化，请重新选择。") : null);
  const dirs = ready ? data.items.filter((e) => e.is_dir).map((e) => e.name) : undefined;
  const files =
    ready && pick.kind !== "folder"
      ? data.items
          .filter((e) => !e.is_dir)
          .map((e) => fromDrive(drive, path, e))
          .filter((f) => (pick.kind === "publish" ? valid([f]) : f.size > 0 && f.size <= 512 * 2 ** 20))
      : [];
  const folder = pick.kind === "folder";
  return (
    <Sheet title={folder ? t("选择归档目录") : t("从 Lumibox 选择")} icon={folder ? <Folder /> : <Cloud />} keep cover onClose={onClose}>
      <DirList
        path={path}
        root={drive.root}
        setPath={setPath}
        dirs={dirs}
        error={problem}
        retry={() => retry((n) => n + 1)}
        empty={folder ? undefined : t("这里没有可选的素材。")}
      >
        {files.length > 0 &&
          !folder &&
          files.map((f) => {
            const index = chosen.findIndex((v) => v.cloud?.path === f.cloud?.path);
            const existing = pick.existing.some((v) => v.cloud?.path === f.cloud?.path) || !!pick.exclude?.some((v) => v.cloud?.path === f.cloud?.path);
            const disabled =
              existing || (index < 0 && (pick.kind === "publish" ? !valid([...pick.existing, ...chosen, f]) : chosen.length + pick.existing.length >= 50));
            return (
              <button
                type="button"
                key={f.name}
                className="dir-row creator-entry"
                aria-pressed={index >= 0 || existing}
                disabled={disabled}
                onClick={() => select(index < 0 ? [...chosen, f] : chosen.filter((_, n) => n !== index))}
              >
                <span className="dir-icon">
                  <FileArt name={f.name} isDir={false} />
                </span>
                <span className="dir-name" dir="auto">
                  {f.name}
                </span>
                <small>{humanSize(f.size)}</small>
                {existing ? <Check size={18} aria-hidden /> : <span className="creator-index">{index >= 0 ? index + 1 : ""}</span>}
              </button>
            );
          })}
      </DirList>
      {folder && ready && !data.write && <p className="set-note">{t("此目录只读，请选择可写的文件夹。")}</p>}
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" onClick={onClose}>
          {t("取消")}
        </button>
        {pick.kind === "folder" ? (
          <button type="button" className="btn btn-primary" disabled={!ready || !data.write || !!problem} onClick={() => pick.choose(path)}>
            {t("用这个目录")}
          </button>
        ) : (
          <button type="button" className="btn btn-primary" disabled={!chosen.length || !!problem} onClick={() => pick.choose(chosen)}>
            {t("添加素材")} {chosen.length > 0 && " · " + chosen.length}
          </button>
        )}
      </div>
    </Sheet>
  );
}
