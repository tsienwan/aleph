import { type FormEvent, useState } from "react";
import { FolderFormat } from "../../components/FolderFormat";
import { Sheet } from "../../components/Sheet";
import { t, tError } from "../../i18n";
import { nameOf } from "../../saving";
import { videoTitle } from "../../videoTitle";
import { followNaming, type FollowNaming } from "./followNaming";

// 这里只更新订阅草稿。真正保存订阅时再和检索条件、目录一起提交。
export function FollowNameSheet({ title, year, value, onClose, onApply }: {
  title: string; year: string; value: Required<FollowNaming>; onClose: () => void; onApply: (next: Required<FollowNaming>) => void;
}) {
  const [text, setText] = useState(value.save_title || title.trim());
  const [saveYear, setSaveYear] = useState(value.save_title ? String(value.save_year || "") : /^(19|20)\d\d$/.test(year) ? year : "");
  const [style, setStyle] = useState(value.folder_style);
  const parsed = videoTitle(text, Number(saveYear));
  const invalid = !!saveYear && !/^(19|20)\d\d$/.test(saveYear);
  const error = !parsed.title || /[/\\]/.test(parsed.title) ? tError("bad_name", "名字不能为空，也不能含有 / 或 \\。")
    : new TextEncoder().encode(parsed.title).length > 90 ? t("保存片名最长 90 字节，约 30 个汉字。")
    : style === "year" && (invalid || !parsed.year) ? t("目录名带年份时，请填写 1900 至 2099 年。")
    : invalid ? t("年份请填 1900 至 2099 年，不知道可留空。")
    : parsed.conflict ? t("片名末尾的年份与年份栏不一致，请核对。") : "";
  const apply = (e: FormEvent) => {
    e.preventDefault();
    e.stopPropagation();
    if (!error) onApply({ save_title: parsed.title, save_year: parsed.year, folder_style: style });
  };
  return <Sheet title={t("保存命名")} keep quiet cover onClose={onClose}>
    <form className="follow-name-editor pick-own" onSubmit={apply} noValidate>
      <p className="form-hint">{t("只影响这条订阅的保存命名，不改变搜索条件。")}</p>
      <label className="field">
        <span>{t("保存片名")}</span>
        <input required value={text} maxLength={100} autoComplete="off" onChange={(e) => setText(e.target.value)}
          onBlur={() => {
            if (!invalid && !parsed.conflict && parsed.title !== text.trim()) {
              setText(parsed.title);
              setSaveYear(String(parsed.year));
            }
          }} />
      </label>
      <label className="field">
        <span>{t("资料年份")}</span>
        <input required={style === "year"} value={saveYear} inputMode="numeric" maxLength={4} autoComplete="off"
          placeholder={style === "year" ? t("必填") : t("留空不写年份")} onChange={(e) => setSaveYear(e.target.value)} />
      </label>
      <FolderFormat value={style} onChange={setStyle} example={error ? "" : style === "title" ? parsed.title : nameOf(parsed)} />
      <div className="sheet-actions">
        <p className="form-error" role="alert">{error}</p>
        <button type="button" className="btn btn-soft" onClick={() => value.save_title ? onApply(followNaming()) : onClose()}>
          {value.save_title ? t("恢复自动识别") : t("取消")}
        </button>
        <button type="submit" className="btn btn-primary" disabled={!!error}>{t("使用此命名")}</button>
      </div>
    </form>
  </Sheet>;
}
