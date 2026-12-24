import { useState } from "react";
import { Check, Download, LoaderCircle } from "lucide-react";
import type { MediaKind, Part } from "../api";
import { findSaved, offlineSupported, remove, save, useSaved } from "../offline";
import { mains } from "../episodes";
import { humanSize } from "../files";
import { haptic } from "../haptics";
import { t } from "../i18n";

// SaveButton 是详情页上的“存到本机”：存的时候显示进度，存好了再点一次可以删掉。
export function SaveButton({ kind, dir, name, title, cover, parts }: { kind: MediaKind; dir: string; name: string; title: string; cover: string; parts: Part[] }) {
  useSaved(); // 进度变化时重新渲染
  const [confirm, setConfirm] = useState(false);
  if (!offlineSupported()) return null;
  const s = findSaved(kind, dir, name);
  if (s?.state === "saving") {
    const frac = s.total > 0 ? Math.round((s.done / s.total) * 100) : 0;
    return (
      <button type="button" className="pill-btn pill-soft" onClick={() => remove(s.key)} title={t("停止并删掉已存的部分")}>
        <LoaderCircle size={16} strokeWidth={1.9} className="spin" aria-hidden />
        {t("正在存 {pct}%", { pct: frac })} · {humanSize(s.bytes)}
      </button>
    );
  }
  if (s?.state === "done") {
    return confirm ? (
      <button type="button" className="pill-btn pill-soft pill-danger" onClick={() => (haptic("tap"), remove(s.key), setConfirm(false))} onBlur={() => setConfirm(false)}>
        {t("从本机删掉 · {size}", { size: humanSize(s.bytes) })}
      </button>
    ) : (
      <button type="button" className="pill-btn pill-soft pill-on" onClick={() => setConfirm(true)}>
        <Check size={16} strokeWidth={2.2} aria-hidden />
        {t("已存到本机")}
      </button>
    );
  }
  return (
    <button
      type="button"
      className="pill-btn pill-soft"
      title={s?.state === "failed" ? s.error : undefined}
      onClick={() => {
        haptic("tap");
        save({ kind, dir, name, title, cover, parts: mains(parts) }); // 同一集的另一个版本不重复存
      }}
    >
      <Download size={16} strokeWidth={1.9} aria-hidden />
      {s?.state === "failed" ? t("没存完，再试一次") : t("存到本机")}
    </button>
  );
}
