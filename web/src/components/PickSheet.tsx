import type { FormEvent } from "react";
import { useState } from "react";
import type { MetaResult, MetaSource } from "../api";
import { k, t } from "../i18n";
import { isBook, kindLabel, mediaOf, nameOf } from "../saving";
import type { Guess, SaveAs, WorkKind } from "../saving";
import { videoTitle } from "../videoTitle";
import { RadioCards } from "../pages/settings/parts";
import { FolderFormat, type FolderStyle } from "./FolderFormat";
import { MetaPick } from "./MetaPick";
import { Sheet } from "./Sheet";
import { Segments } from "./ui";

const kinds = (Object.keys(kindLabel) as WorkKind[]).map((key) => ({ key, label: kindLabel[key] }));

const write = (from: number | null, to: number | null, point = 0) => (from === null ? "" : to !== null ? `${from}-${to}` : point ? `${from}.${point}` : String(from));

// read 读“第几季、第几卷”这种格子：3、1-12，话还能写 7.5。空着是 null，写得不对是 undefined。
function read(s: string, most: number, dot = false): { from: number; to: number | null; point: number } | null | undefined {
  if (!s.trim()) return null;
  const m = /^(\d{1,4})(?:\s*[-–—~～]\s*(\d{1,4})|\.(\d))?$/.exec(s.trim());
  if (!m || (m[3] && !dot)) return undefined;
  const from = +m[1];
  const to = m[2] ? +m[2] : null;
  if (from > most || (to !== null && (to > most || to < from))) return undefined;
  return { from, to: to === from ? null : to, point: +(m[3] ?? 0) };
}

const errors = {
  film: k("写个片名，或者选“其他”。"),
  book: k("写个书名，或者选“其他”。"),
  year: k("年份请填 1900 至 2099 年，不知道可留空。"),
  requiredYear: k("目录名带年份时，请填写 1900 至 2099 年。"),
  conflict: k("片名末尾的年份与年份栏不一致，请核对。"),
  unit: k("写数字，不知道就空着。"),
  units: k("写数字，几卷写成 1-12，不知道就空着。"),
};

// 手动修改时不查资料库。普通下载和审批共用同一套片名、年份和作品目录规则。
export function PickSheet({ save, guess, from, busy, review, manual, child, existing, onPick, onWrite, onClose }: {
  save: SaveAs; guess: Guess; from?: MetaSource; busy: string | null;
  review?: boolean; manual?: boolean; child?: string; existing?: boolean;
  onPick: (r: MetaResult, kind?: WorkKind) => void; onWrite: (save: SaveAs) => void; onClose: () => void;
}) {
  const [mode, setMode] = useState<"edit" | "lookup">(manual ? "edit" : "lookup");
  const [kind, setKind] = useState<WorkKind>(save.kind);
  const [style, setStyle] = useState<FolderStyle>(save.folder_style ?? "");
  const was = save.kind === "movie" || save.kind === "series" ? videoTitle(save.title, save.year) : save;
  const [f, setF] = useState({ title: was.title || guess.titles?.[0] || "", author: save.author, year: was.year ? String(was.year) : "", season: write(save.season, save.season_to), episode: write(save.episode, save.episode_to, save.point) });
  const [raw, setRaw] = useState(save.kind === "other" ? save.title : ""); // “其他”的名字：空着就是用原来的
  const [error, setError] = useState("");
  const [keepCover, setKeepCover] = useState(true);
  const book = isBook(kind);
  const video = kind === "movie" || kind === "series";
  const single = kind === "series" && (save.kind !== "series" || save.episode !== null || !guess.pack);
  const title = video ? videoTitle(f.title, Number(f.year)) : { title: f.title.trim(), year: 0, conflict: false };
  const sameWork = save.kind === kind && title.title === was.title && title.year === save.year && (!book || f.author.trim() === save.author);
  const sameFolder = sameWork && style === (save.folder_style ?? "");
  const useChild = !!child && sameFolder;
  const invalidYear = !!f.year && !/^(19|20)\d\d$/.test(f.year);
  const needYear = style === "year" && (invalidYear || !title.year);
  const currentFolder = sameFolder ? save.folder : "";
  const example = useChild || !style ? currentFolder : style === "title" ? title.title : needYear ? "" : nameOf(title);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (busy !== null) return;
    const base: SaveAs = {
      kind, title: "", author: "", year: 0, season: null, season_to: null, episode: null, episode_to: null,
      point: 0, loose: false, unsure: false, source: "", id: "", folder: "", lang: save.lang,
      ...(!review && save.scope && { scope: save.scope }), ...(video && style && { folder_style: style }),
    };
    if (kind === "other") return onWrite({ ...base, title: raw.trim() });
    if (!title.title) return setError(book ? errors.book : errors.film);
    if (video && needYear) return setError(errors.requiredYear);
    if (video && invalidYear) return setError(errors.year);
    if (title.conflict) return setError(errors.conflict);
    const s = kind === "movie" ? null : read(f.season, book ? 9999 : 99);
    const p = kind === "comic" || single ? read(f.episode, 9999, kind === "comic") : null;
    if (s === undefined || p === undefined) return setError(book ? errors.units : errors.unit);
    const next: SaveAs = { ...base, title: title.title, author: book ? f.author.trim() : "", year: title.year, season: s?.from ?? null, season_to: s?.to ?? null, episode: p?.from ?? null, episode_to: p?.to ?? null, point: p?.point ?? 0 };
    if (!s && !p) next.loose = save.kind === kind && save.loose;
    if (book && !s && !p) next.unsure = save.unsure;
    // 只改目录格式、季集可沿用原资料。影视改了片名或年份，需要重新选资料。
    if (save.kind === kind && save.source && (review ? keepCover && (book || sameWork) : sameWork)) Object.assign(next, { source: save.source, id: save.id });
    onWrite(next);
  };

  const field = (key: keyof typeof f, label: string, half = false, more: { placeholder?: string; inputMode?: "numeric"; maxLength?: number } = {}) => (
    <label className={half ? "field" : "field field-full"}>
      <span>{label}</span>
      <input
        autoComplete="off"
        maxLength={200}
        {...more}
        value={f[key]}
        required={key === "year" && style === "year"}
        onBlur={() => {
          // 粘贴完整目录名时，离开片名栏就把匹配的年份拆到单独一栏。
          if (key === "title" && video && !invalidYear && !title.conflict && title.title !== f.title.trim()) {
            setF({ ...f, title: title.title, year: String(title.year) });
          }
        }}
        onChange={(e) => {
          setF({ ...f, [key]: e.target.value });
          setError("");
        }}
      />
    </label>
  );
  const auto = { placeholder: t("按文件里的"), maxLength: 9 };

  return (
    <Sheet title={t("修改名称和封面")} quiet cover wide onClose={onClose}>
      <div className="pick">
        <div className="pick-mode">
          <Segments value={mode} onChange={(v) => { if (busy === null) setMode(v); }}
            options={[{ key: "edit", label: t("手动填写") }, { key: "lookup", label: t("查找资料") }]} />
        </div>
        {mode === "lookup" ? <>
          {review && <p className="form-hint">{t("选中作品后会采用它的名称和封面，已有的封面和资料不会被覆盖。")}</p>}
          <MetaPick kind={mediaOf(kind)} query={f.title.trim()} from={from} busy={busy} busyLabel={t("正在核对片名…")} steady onPick={(r) => onPick(r, kind !== guess.kind && kind !== "other" ? kind : undefined)} />
        </> : <form className="pick-own" onSubmit={submit} noValidate>
          <RadioCards
            label={t("类型")}
            className="segments pick-kinds"
            item="segment"
            items={kinds}
            value={kind}
            onPick={(x) => {
              setKind(x);
              setError("");
            }}
          >
            {(_, __, name) => name}
          </RadioCards>
          <div className={single ? "pick-fields pick-single" : "pick-fields"}>
            {kind === "other" ? (
              <label className="field field-full">
                <span>{t("名字")}</span>
                <input autoComplete="off" maxLength={200} placeholder={t("不填就用原来的名字")} value={raw} onChange={(e) => setRaw(e.target.value)} />
              </label>
            ) : (
              <>
                {field("title", book ? t("书名") : t("片名"))}
                {book && field("author", t("作者"))}
                {!book && field("year", t("年份"), kind !== "movie", { inputMode: "numeric", maxLength: 4, placeholder: style === "year" ? t("必填") : undefined })}
                {kind === "series" && field("season", t("第几季"), true, auto)}
                {single && field("episode", t("第几集"), true, auto)}
                {book && field("season", t("第几卷"), true, auto)}
                {kind === "comic" && field("episode", t("第几话"), true, auto)}
              </>
            )}
          </div>
          {video && <FolderFormat value={style} onChange={(x) => { setStyle(x); setError(""); }}
            example={title.title && !title.conflict ? example : ""}
            hint={child ? useChild ? t("当前使用自定义子目录。修改片名、年份或目录格式后会重新命名。")
              : t("将取消自定义子目录，按所选格式命名。") : undefined}
          />}
          {video && !sameWork && (existing || save.source) && <p className="form-hint">{t("作品或年份已变，将不再沿用原封面和资料。")}</p>}
          {review && save.source && kind === save.kind && (book || sameWork) && <label className="review-keep">
            <input type="checkbox" checked={keepCover} onChange={(e) => setKeepCover(e.target.checked)} />
            {t("保留当前封面和资料")}
          </label>}
          <div className="sheet-actions pick-submit">
            <p className="form-error pick-error" role="alert">{error && t(error)}</p>
            <button type="submit" className="btn btn-primary btn-block" disabled={busy !== null} aria-busy={busy === "own"}>
              {busy === "own" ? t("正在核对片名…") : t("更新预览")}
            </button>
          </div>
        </form>}
      </div>
    </Sheet>
  );
}
