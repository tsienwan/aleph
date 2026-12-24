import type { FormEvent } from "react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ImageOff, LoaderCircle, Search } from "lucide-react";
import { get, send, useGet } from "../api";
import type { MediaKind, MetaResult, MetaSource } from "../api";
import { SheetHead } from "./Reader";
import { Segments } from "./ui";
import { k, t, useLang } from "../i18n";
import { haptic } from "../haptics";
import { openDialog } from "./dialog";

export const sourceName: Record<MetaSource, string> = { tmdb: "TMDB", bangumi: "Bangumi", openlibrary: "Open Library" };

// guessQuery 从文件名猜一个适合搜索的名字：去掉方括号里的字幕组、分辨率、年份这类标记。
export function guessQuery(name: string): string {
  let s = name.replace(/\.[A-Za-z0-9]{2,4}$/, "");
  s = s.replace(/[[【(（][^\]】)）]*[\]】)）]/g, " ");
  s = s.replace(/\b(19|20)\d{2}\b.*$/, " ");
  s = s.replace(/\b(2160p|1080p|720p|480p|4k|uhd|bluray|blu-ray|web-?dl|webrip|hdtv|x26[45]|h\.?26[45]|hevc|aac|flac|10bit|hdr)\b.*$/i, " ");
  s = s.replace(/[._]+/g, " ").replace(/\s+/g, " ").trim();
  return s || name;
}

function sourcesOf(kind: MediaKind, tmdb: boolean): MetaSource[] {
  if (kind === "video") return tmdb ? ["tmdb", "bangumi"] : ["bangumi", "tmdb"];
  if (kind === "comic") return ["bangumi"];
  return ["bangumi", "openlibrary"];
}

const sourceHint: Record<MetaSource, string> = {
  tmdb: k("电影和剧集。要在设置里填上你自己的 TMDB API 密钥。"),
  bangumi: k("动画、漫画和书，中文资料多。"),
  openlibrary: k("外文书多。"),
};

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

// MetaSheet 是“联网查封面和简介”的底部弹层：选来源、搜名字、点一条就用它。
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
  const { data: conf, error: lost } = useGet<{ tmdb: boolean }>("/settings/meta", 0, true);
  // 视频先列哪个来源要看填没填 TMDB 密钥：知道以前来源和说明只占着位置（按字多的那句留），也先不能搜。读不出来就当没填
  const known = kind !== "video" || !!conf || !!lost;
  const sources = sourcesOf(kind, conf ? conf.tmdb : !lost);
  const [source, setSource] = useState<MetaSource | null>(null);
  const src = source ?? sources[0];
  const [q, setQ] = useState(query);
  const [results, setResults] = useState<MetaResult[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<{ code: string; msg: string } | null>(null);
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    openDialog(el);
    return () => el?.close();
  }, []);

  const search = async (e?: FormEvent, from: MetaSource = src) => {
    e?.preventDefault();
    if (!known || !q.trim()) return;
    setBusy("search");
    setError(null);
    setResults(null);
    try {
      const r = await get<{ results: MetaResult[] }>(`/meta/search?${new URLSearchParams({ kind, source: from, q: q.trim(), lang })}`);
      setResults(r.results);
    } catch (err) {
      setError({ code: (err as Error & { code?: string }).code ?? "", msg: (err as Error).message });
    } finally {
      setBusy(null);
    }
  };
  // 打开时先用猜出来的名字搜一次；换来源时重新搜。
  const first = useRef(false);
  useEffect(() => {
    if (!known || first.current) return;
    first.current = true;
    search();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [known]);

  const pick = async (r: MetaResult) => {
    setBusy(r.id);
    setError(null);
    try {
      const res = await send<{ saved?: string; skipped?: string }>("POST", "/meta", { kind, dir, name, source: r.source, id: r.id, lang });
      haptic("done");
      onDone(coverNote(res));
    } catch (err) {
      setError({ code: "", msg: (err as Error).message });
      setBusy(null);
    }
  };
  const reset = async () => {
    setBusy("reset");
    try {
      await send("DELETE", `/meta?${new URLSearchParams({ kind, dir, name })}`);
      onDone();
    } catch (err) {
      setError({ code: "", msg: (err as Error).message });
      setBusy(null);
    }
  };

  return (
    <dialog ref={ref} className="sheet meta-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className={known ? "sheet-body meta-body" : "sheet-body meta-body meta-wait"}>
        <SheetHead title={t("联网查封面和简介")} onClose={onClose} />
        {sources.length > 1 && (
          <Segments<MetaSource>
            value={src}
            options={sources.map((s) => ({ key: s, label: sourceName[s] }))}
            onChange={(s) => {
              setSource(s);
              search(undefined, s);
            }}
          />
        )}
        <p className="form-hint">{t(sourceHint[src])}</p>
        <form className="meta-search" onSubmit={search}>
          <input value={q} onChange={(e) => setQ(e.target.value)} enterKeyHint="search" aria-label={t("搜索的名字")} maxLength={200} />
          <button type="submit" className="btn btn-primary" disabled={busy !== null || !known || !q.trim()} aria-busy={busy === "search"}>
            {busy === "search" ? <LoaderCircle size={16} className="spin" aria-hidden /> : <Search size={16} aria-hidden />} {t("搜索")}
          </button>
        </form>
        {error && (
          <p className="form-error" role="alert">
            {error.msg}{" "}
            {error.code === "tmdb_key_required" && (
              <Link to="/settings/meta" className="link">
                {t("去设置")}
              </Link>
            )}
          </p>
        )}
        <div className="meta-list">
          {/* 搜索时先画三行和结果一样大小的骨架，结果出来直接替换，页面不跳 */}
          {busy === "search" && (
            <div className="meta-skeleton" role="status" aria-label={t("正在搜索…")}>
              {[0, 1, 2].map((i) => (
                <div key={i} className="meta-row meta-row-skel" aria-hidden>
                  <span className="meta-poster skel" />
                  <span className="meta-text">
                    <span className="skel skel-line skel-w60" />
                    <span className="skel skel-line skel-w30" />
                    <span className="skel skel-line skel-w90" />
                    <span className="skel skel-line skel-w75" />
                  </span>
                </div>
              ))}
            </div>
          )}
          {results?.length === 0 && <p className="form-hint">{t("没有找到。换个名字试试，比如只写片名、去掉季数。")}</p>}
          {results?.map((r) => (
            <button key={r.source + r.id} type="button" className="meta-row" disabled={busy !== null} onClick={() => pick(r)}>
              <span className="meta-poster">
                {r.poster ? <img src={r.poster} alt="" loading="lazy" decoding="async" /> : <ImageOff size={20} strokeWidth={1.6} aria-hidden />}
              </span>
              <span className="meta-text">
                <strong>{r.title}</strong>
                <small>{[r.original && r.original !== r.title ? r.original : "", r.year].filter(Boolean).join(" · ")}</small>
                {r.overview && <span className="meta-over">{r.overview}</span>}
                {busy === r.id && <em>{t("正在保存…")}</em>}
              </span>
            </button>
          ))}
        </div>
        {current && (
          <div className="sheet-actions">
            <button type="button" className="btn" disabled={busy !== null} onClick={reset}>
              {t("改回 Lumibox 里的封面和简介")}
            </button>
          </div>
        )}
      </div>
    </dialog>
  );
}
