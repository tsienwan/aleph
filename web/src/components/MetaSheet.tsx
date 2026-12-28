import { useState } from "react";
import { Undo2 } from "lucide-react";
import { send } from "../api";
import type { MediaKind, MetaResult, MetaSource } from "../api";
import { MetaPick } from "./MetaPick";
import { Sheet, toast } from "./Sheet";
import { k, t, useLang } from "../i18n";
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

interface FileState {
  kind: "cover" | "info" | "fanart";
  state: string;
}

const notes: [string, string][] = [
  ["read_only", k("Lumibox 令牌不能写这个目录，只存在 Aleph 里。")],
  ["denied", k("Lumibox 里那份旧的没换成，令牌不能删改。")],
  ["failed", k("资料已存入 Aleph，但有文件没能写入 Lumibox。")],
  ["unsupported", k("图片格式或文件名不受支持，未将这张图写入 Lumibox。")],
  ["edited", k("Lumibox 里那份你改过，没有动它。")],
  ["exists", k("已跳过 Lumibox 中已有的文件。")],
  ["saved", k("作品资料也已存入 Lumibox，换设备后仍可使用。")],
];

// 海报、横版剧照和资料文件各自写入，优先提示写入失败，再说明跳过的文件。
const filesNote = (files: FileState[]) => t(notes.find(([state]) => files.some((f) => f.state === state))?.[1] ?? "");

// MetaSheet 是“联网查封面和简介”的弹窗：选来源、搜名字、点一条就用它。
// 选定的资料存在 Aleph 这边；Lumibox 令牌能写时，封面和资料也存一份到作品的文件夹里（不覆盖别人放的）。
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
      const res = await send<{ files: FileState[] }>("POST", "/meta", { kind, dir, name, source: r.source, id: r.id, lang });
      haptic("done");
      onDone(filesNote(res.files));
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(null);
    }
  };
  const reset = async () => {
    setBusy("reset");
    try {
      const res = await send<{ left?: boolean }>("DELETE", `/meta?${new URLSearchParams({ kind, dir, name })}`);
      onDone(res?.left ? t("之前存入 Lumibox 的文件仍在原处。如需删除，请手动操作。") : undefined);
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(null);
    }
  };

  return (
    <Sheet title={t("联网查封面和简介")} quiet onClose={onClose}>
      <MetaPick kind={kind} query={query} from={current ?? undefined} busy={busy} busyLabel={t("正在保存…")} onPick={pick} />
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
