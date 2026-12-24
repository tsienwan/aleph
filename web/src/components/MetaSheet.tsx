import { useState } from "react";
import { Undo2 } from "lucide-react";
import { send } from "../api";
import type { MediaKind, MetaResult, MetaSource } from "../api";
import { MetaPick } from "./MetaPick";
import { Sheet, toast } from "./Sheet";
import { t, useLang } from "../i18n";
import { haptic } from "../haptics";

// guessQuery 从文件名猜一个适合搜索的名字：去掉方括号里的字幕组、分辨率、年份这类标记。
export function guessQuery(name: string): string {
  let s = name.replace(/\.[A-Za-z0-9]{2,4}$/, "");
  s = s.replace(/[[【(（][^\]】)）]*[\]】)）]/g, " ");
  s = s.replace(/\b(19|20)\d{2}\b.*$/, " ");
  s = s.replace(/\b(2160p|1080p|720p|480p|4k|uhd|bluray|blu-ray|web-?dl|webrip|hdtv|x26[45]|h\.?26[45]|hevc|aac|flac|10bit|hdr)\b.*$/i, " ");
  s = s.replace(/[._]+/g, " ").replace(/\s+/g, " ").trim();
  return s || name;
}

// coverNote 说明这次选的封面有没有写进 Lumibox：写进去了说文件名，没写说为什么。没有封面时返回空字符串。
function coverNote(res: { saved?: string; skipped?: string }): string {
  if (res.saved) return t("封面也存进了 Lumibox：{name}，以后不用再联网下载。", { name: res.saved });
  const why: Record<string, string> = {
    exists: t("Lumibox 里这一项旁边已经有封面图，没有覆盖；Aleph 里显示的是刚选的这张。"),
    read_only: t("Lumibox 令牌不能写这个目录，封面只存在 Aleph 里。"),
    unsupported: t("这张封面的格式或名字不适合写进 Lumibox，只存在 Aleph 里。"),
    failed: t("封面没能写进 Lumibox，只存在 Aleph 里。"),
  };
  return res.skipped ? (why[res.skipped] ?? why.failed) : "";
}

// MetaSheet 是“联网查封面和简介”的弹窗：选来源、搜名字、点一条就用它。
// 选定的资料存在 Aleph 这边；封面在 Lumibox 令牌能写时也存一份到作品旁边（不覆盖已有的图）。
export function MetaSheet({
  kind,
  dir,
  name,
  query,
  current,
  onClose,
  onDone,
}: {
  kind: MediaKind;
  dir: string;
  name: string;
  query: string;
  current: MetaSource | null;
  onClose: () => void;
  onDone: (note?: string) => void;
}) {
  const lang = useLang();
  const [busy, setBusy] = useState<string | null>(null);

  const pick = async (r: MetaResult) => {
    setBusy(r.id);
    try {
      const res = await send<{ saved?: string; skipped?: string }>("POST", "/meta", { kind, dir, name, source: r.source, id: r.id, lang });
      haptic("done");
      onDone(coverNote(res));
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(null);
    }
  };
  const reset = async () => {
    setBusy("reset");
    try {
      await send("DELETE", `/meta?${new URLSearchParams({ kind, dir, name })}`);
      onDone();
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(null);
    }
  };

  return (
    <Sheet title={t("联网查封面和简介")} quiet onClose={onClose}>
      <MetaPick kind={kind} query={query} busy={busy} busyLabel={t("正在保存…")} onPick={pick} />
      {current && (
        <div className="sheet-actions meta-back">
          <button type="button" className="btn btn-soft" disabled={busy !== null} onClick={reset}>
            <Undo2 size={16} strokeWidth={2} aria-hidden />
            {t("改回 Lumibox 里的封面和简介")}
          </button>
        </div>
      )}
    </Sheet>
  );
}
