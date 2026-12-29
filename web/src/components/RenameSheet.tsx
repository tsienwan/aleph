import type { FormEvent } from "react";
import { useEffect, useState } from "react";
import { send } from "../api";
import type { ItemData, MediaKind } from "../api";
import { haptic } from "../haptics";
import { t, tError } from "../i18n";
import { findSaved } from "../offline";
import { comicRenameFields } from "../pages/settings/bookEditions";
import { usePlayer } from "../player";
import { guessQuery } from "./MetaSheet";
import { breakable } from "./SaveSheet";
import { Sheet, toast } from "./Sheet";

// Renamed 是一次改名现在的样子；改得慢的先是 running，用 id 接着问。
export interface Renamed {
  id: string;
  state: "running" | "done" | "partial" | "failed";
  name: string; // 这部作品现在叫什么
  kept: { name: string }[]; // 没改成的文件
  error?: { code: string; message: string };
}

interface Preview {
  to: string;
  state: "ok" | "exists" | "same";
}

// tell 说一声改得怎么样。
export function tell(r: Renamed) {
  if (r.state === "failed") toast.error(tError(r.error?.code ?? "", r.error?.message ?? ""));
  else if (r.kept.length) toast.error(t("文件夹改好了，有 {n} 个文件没改成，还是原来的名字，照样能看。", { n: r.kept.length }));
  else toast.ok(t("改好了。"));
}

// first 猜一个填在框里的名字：查过资料的用资料里的，没查过的从文件名里拆。
function first(data: ItemData) {
  const book = data.kind !== "video";
  const file = data.file_title;
  const tail = /\s\(([^()]+)\)$/.exec(file)?.[1] ?? "";
  const dated = /^(19|20)\d\d$/.test(tail);
  if (data.kind === "comic") return { ...comicRenameFields(data.title, tail, data.info?.author || ""), year: "" };
  return {
    title: data.info?.title || guessQuery(file),
    year: data.info?.year || (dated ? tail : (/[\s._(（[](?:19|20)\d\d(?=[\s._)）\]]|$)/.exec(file)?.[0].slice(1) ?? "")),
    author: book ? (tail && !dated ? tail : data.info?.author || "") : "",
  };
}

// RenameSheet 是详情页的改名：影视写片名和年份，漫画、小说写书名和作者。会改成什么由后端算，这里不自己拼。
export function RenameSheet({ data, onDone, onClose }: { data: ItemData; onDone: (r: Renamed) => void; onClose: () => void }) {
  const player = usePlayer();
  const book = data.kind !== "video";
  const [f, setF] = useState(() => first(data));
  const [preview, setPreview] = useState<(Preview & { input: string }) | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { kind, dir, name } = data;
  const title = f.title.trim();
  const year = book ? "" : f.year.trim();
  const author = book ? f.author.trim() : "";
  const input = JSON.stringify([title, year, author]);
  const saved = !!findSaved(kind as MediaKind, dir, name);

  // 停下来不打字了再去问会改成什么；问回来之前先留着上一次的
  useEffect(() => {
    if (!title) return;
    const stop = new AbortController();
    const timer = window.setTimeout(
      async () => {
        try {
          const next = await send<Preview>("POST", "/title/rename/preview", { kind, dir, name, title, year, author }, stop.signal);
          if (stop.signal.aborted) return;
          setPreview({ ...next, input });
          setError("");
        } catch (err) {
          if (!stop.signal.aborted) setError((err as Error).message);
        }
      },
      preview ? 400 : 0,
    );
    return () => {
      window.clearTimeout(timer);
      stop.abort();
    };
  }, [title, year, author]); // eslint-disable-line react-hooks/exhaustive-deps

  // 刚打完字就按回车，也要先看到这次的预览，不能照着上一个名字提交。
  const current = preview?.input === input;
  const taken = current && preview.state === "exists";
  const same = current && preview.state === "same" && (title === data.title ||
    (kind === "comic" && title + " (" + author + ")" === data.title));
  const disabled = busy || !title || !current || taken || same;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (disabled) return;
    setBusy(true);
    // 正在放的就是这一部：名字一换，原来的地址就读不到了，先停下
    if (player.now?.dir === dir && player.now.name === name) player.close();
    try {
      const r = await send<Renamed>("POST", "/title/rename", { kind, dir, name, title, year, author });
      if (r.state !== "failed") haptic("done");
      onDone(r);
    } catch (err) {
      const code = (err as { code?: string }).code;
      if (code === "rename_downloading") toast.error(t("还有下载正往这里存。等它下完，或者先取消那个下载。"), { label: t("看下载任务"), to: "/downloads" });
      else setError(code === "lumibox_forbidden" ? t("Lumibox 的令牌不能改名。") : (err as Error).message);
      setBusy(false);
    }
  };

  const field = (key: keyof typeof f, label: string, half: boolean, more: { inputMode?: "numeric"; maxLength?: number } = {}) => (
    <label className={half ? "field" : "field field-full"}>
      <span>{label}</span>
      <input autoComplete="off" maxLength={90} disabled={busy} {...more} value={f[key]} onChange={(e) => setF({ ...f, [key]: e.target.value })} />
    </label>
  );
  const hint = !data.is_dir
    ? t("同名的别的文件一起改，看到哪里、收藏和封面都跟着走。")
    : book
      ? t("里面用这个名字的文件一起改，看到哪里、收藏和封面都跟着走。")
      : t("里面用这个名字的视频和字幕一起改，看到哪里、收藏和封面都跟着走。");
  const note = error || (taken ? t("这里已经有“{name}”了，换个名字。", { name: preview.to }) : same ? t("现在就叫这个名字。") : "");

  return (
    <Sheet title={t("改名")} quiet narrow keep={busy} onClose={onClose}>
      <form className="rename" onSubmit={submit} noValidate>
        <div className="rename-fields">
          {field("title", book ? t("书名") : t("片名"), false)}
          {book ? field("author", t("作者"), false) : field("year", t("年份"), true, { inputMode: "numeric", maxLength: 4 })}
        </div>
        <p className="rename-to" aria-live="polite">
          <span>{t("会改成")}</span>
          {preview ? <strong className={!current || error ? "rename-old" : undefined}>{breakable(preview.to)}</strong> : <strong className="skel skel-text">{breakable(name)}</strong>}
        </p>
        {/* 平时的说明一直占着地方，换成别的话时下面的按钮不挪 */}
        <div className="rename-note">
          <p aria-hidden={!!note}>{hint}</p>
          {note && (
            <p className={error || taken ? "rename-bad" : undefined} role={error || taken ? "alert" : undefined}>
              {note}
            </p>
          )}
        </div>
        {saved && <p className="rename-note">{t("存在这台设备上的那份还是旧名字，照样能看；想跟着换，删掉再存一次。")}</p>}
        <button type="submit" className="btn btn-primary btn-block" disabled={disabled} aria-busy={busy}>
          {busy ? t("正在改…") : t("改名")}
        </button>
      </form>
    </Sheet>
  );
}
