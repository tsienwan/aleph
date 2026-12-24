import type { FormEvent } from "react";
import { useState } from "react";
import type { MetaResult, MetaSource } from "../api";
import { k, t } from "../i18n";
import { isBook, kindLabel, mediaOf } from "../saving";
import type { Guess, SaveAs, WorkKind } from "../saving";
import { RadioCards } from "../pages/settings/parts";
import { MetaPick } from "./MetaPick";
import { Sheet } from "./Sheet";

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
  year: k("年份写四位数，不知道就空着。"),
  unit: k("写数字，不知道就空着。"),
  units: k("写数字，几卷写成 1-12，不知道就空着。"),
};

// PickSheet 是下载弹窗里点“换一部、选一部、改一改”打开的那个：上面搜、点中一条就回去，下面自己写类型和名字。
export function PickSheet({ save, guess, from, busy, onPick, onWrite, onClose }: { save: SaveAs; guess: Guess; from?: MetaSource; busy: string | null; onPick: (r: MetaResult, kind?: WorkKind) => void; onWrite: (save: SaveAs) => void; onClose: () => void }) {
  const [kind, setKind] = useState<WorkKind>(save.kind);
  const was = save.title || guess.titles?.[0] || "";
  const [f, setF] = useState({ title: was, author: save.author, year: save.year ? String(save.year) : "", season: write(save.season, save.season_to), episode: write(save.episode, save.episode_to, save.point) });
  const [raw, setRaw] = useState(save.kind === "other" ? save.title : ""); // “其他”的名字：空着就是用原来的
  const [error, setError] = useState("");
  const book = isBook(kind);
  const single = kind === "series" && (save.kind !== "series" || save.episode !== null || !guess.pack);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const base: SaveAs = { ...save, kind, author: "", year: 0, season: null, season_to: null, episode: null, episode_to: null, point: 0, loose: false, unsure: false, source: "", id: "", folder: "" };
    if (kind === "other") return onWrite({ ...base, title: raw.trim() });
    const title = f.title.trim();
    if (!title) return setError(book ? errors.book : errors.film);
    if (!book && f.year.trim() && !/^(19|20)\d\d$/.test(f.year.trim())) return setError(errors.year);
    const s = kind === "movie" ? null : read(f.season, book ? 9999 : 99);
    const p = kind === "comic" || single ? read(f.episode, 9999, kind === "comic") : null;
    if (s === undefined || p === undefined) return setError(book ? errors.units : errors.unit);
    const next: SaveAs = { ...base, title, author: book ? f.author.trim() : "", year: book ? 0 : +f.year, season: s?.from ?? null, season_to: s?.to ?? null, episode: p?.from ?? null, episode_to: p?.to ?? null, point: p?.point ?? 0 };
    if (!s && !p) next.loose = save.kind === kind && save.loose;
    if (book && !s && !p) next.unsure = save.unsure;
    // 只改了第几季第几集的，还是对上的那一部
    if (save.kind === kind && save.source && next.title === save.title && next.year === save.year && next.author === save.author) Object.assign(next, { source: save.source, id: save.id });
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
        onChange={(e) => {
          setF({ ...f, [key]: e.target.value });
          setError("");
        }}
      />
    </label>
  );
  const auto = { placeholder: t("按文件里的"), maxLength: 9 };

  return (
    <Sheet title={t("是哪部")} quiet cover wide onClose={onClose}>
      <div className="pick">
        <MetaPick kind={mediaOf(kind)} query={was} from={from} busy={busy} busyLabel={t("正在核对片名…")} steady onPick={(r) => onPick(r, kind !== guess.kind && kind !== "other" ? kind : undefined)} />
        <form className="pick-own" onSubmit={submit} noValidate>
          <h4>{t("自己写")}</h4>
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
          <div className="pick-fields">
            {kind === "other" ? (
              <label className="field field-full">
                <span>{t("名字")}</span>
                <input autoComplete="off" maxLength={200} placeholder={t("不填就用原来的名字")} value={raw} onChange={(e) => setRaw(e.target.value)} />
              </label>
            ) : (
              <>
                {field("title", book ? t("书名") : t("片名"))}
                {book && field("author", t("作者"))}
                {!book && field("year", t("年份"), true, { inputMode: "numeric", maxLength: 4 })}
                {kind === "series" && field("season", t("第几季"), true, auto)}
                {single && field("episode", t("第几集"), true, auto)}
                {book && field("season", t("第几卷"), true, auto)}
                {kind === "comic" && field("episode", t("第几话"), true, auto)}
              </>
            )}
          </div>
          <p className="form-error pick-error" role="alert">
            {error && t(error)}
          </p>
          <button type="submit" className="btn btn-primary btn-block" disabled={busy !== null} aria-busy={busy === "own"}>
            {busy === "own" ? t("正在核对片名…") : t("用这个")}
          </button>
        </form>
      </div>
    </Sheet>
  );
}
