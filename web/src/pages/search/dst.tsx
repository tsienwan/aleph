import { useState } from "react";
import { useGet } from "../../api";
import type { SettingsData } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { t } from "../../i18n";

const dstKey = "aleph.offline.dst";

// useDst 是离线下载存到哪个目录：记住上次用的，粘贴链接和找资源共用；还没用过时先放视频库的第一个目录。
// 还不知道视频库在哪时是空的。最后一项是能不能下载了：默认的目录要等这次读到，不然会真的存到根目录，还记成以后的默认。
export function useDst() {
  const [chosen, setDst] = useState(() => localStorage.getItem(dstKey));
  const settings = useGet<SettingsData>("/settings", 0, true);
  const dst = chosen || settings.data?.lumibox.libraries.video?.[0] || (settings.data || settings.error ? "/" : "");
  const ready = !!chosen || settings.read || !!settings.error;
  return [dst, setDst, () => dst && localStorage.setItem(dstKey, dst), ready] as const;
}

// DstRow 是“保存到”那一行，点“换目录”打开目录对话框。
export function DstRow({ dst, onChange }: { dst: string; onChange: (path: string) => void }) {
  const [picking, setPicking] = useState(false);
  return (
    <>
      <div className="row">
        <div className="row-text">
          <strong>{t("保存到")}</strong>
          <span className={dst ? "ellipsis mono" : "ellipsis"}>{dst || t("正在读取…")}</span>
        </div>
        <button type="button" className="btn btn-soft btn-sm" disabled={!dst} onClick={() => setPicking(true)}>
          {t("换目录")}
        </button>
      </div>
      {picking && (
        <DirPicker
          title={t("下载到哪个目录")}
          initial={dst}
          onClose={() => setPicking(false)}
          onPick={(p) => {
            onChange(p);
            setPicking(false);
          }}
        />
      )}
    </>
  );
}
