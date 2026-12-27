import { Folder } from "lucide-react";
import { k, t } from "../i18n";
import { RadioCards } from "../pages/settings/parts";
import type { SaveAs } from "../saving";

export type FolderStyle = NonNullable<SaveAs["folder_style"]>;
const folderStyles: { key: FolderStyle; label: string }[] = [
  { key: "", label: k("自动") }, { key: "title", label: k("仅片名") }, { key: "year", label: k("片名（年份）") },
];

// 下载和订阅共用的作品目录选项。示例只展示最外层目录，季目录和文件名仍按原规则生成。
export function FolderFormat({ value, onChange, example, hint }: {
  value: FolderStyle; onChange: (x: FolderStyle) => void; example?: string; hint?: string;
}) {
  return <div className="pick-folder">
    <h4>{t("作品目录格式")}</h4>
    <RadioCards className="segments pick-kinds" item="segment" label={t("作品目录格式")}
      items={folderStyles} value={value} onPick={onChange}>
      {(_, __, name) => name}
    </RadioCards>
    {example && <div className="pick-example">
      <Folder size={16} aria-hidden /><bdi>{example}</bdi>
    </div>}
    <p className="form-hint">{hint ?? (value ? t("只调整最外层的作品目录，保留资料年份。") : t("自动匹配已有目录，或根据作品资料命名。"))}</p>
  </div>;
}
