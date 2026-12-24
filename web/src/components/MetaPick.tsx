import type { FormEvent } from "react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ImageOff, LoaderCircle, Search } from "lucide-react";
import { get, useGet } from "../api";
import type { MediaKind, MetaResult, MetaSource } from "../api";
import { Segments } from "./ui";
import { k, t, useLang } from "../i18n";

export const sourceName: Record<MetaSource, string> = { tmdb: "TMDB", bangumi: "Bangumi", openlibrary: "Open Library" };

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

// MetaPick 是在资料库里搜一部作品、点中一条：选来源、搜名字、结果列表。联网查资料和下载前定名字都用它。
// 打开时先用 query 在 from 里搜一次（没说就用这一类的第一个来源）；换来源、换类型时重新搜。busy 是正在处理的那一条的编号，处理时别的都点不了。
export function MetaPick({ kind, query, busy, busyLabel, steady, from, onPick }: { kind: MediaKind; query: string; from?: MetaSource; busy: string | null; busyLabel: string; steady?: boolean; onPick: (r: MetaResult) => void }) {
  const lang = useLang();
  const { data: conf, error: lost } = useGet<{ tmdb: boolean }>("/settings/meta", 0, true);
  // 视频先列哪个来源要看填没填 TMDB 密钥：知道以前来源和说明只占着位置（按字多的那句留），也先不能搜。读不出来就当没填
  const known = kind !== "video" || !!conf || !!lost;
  const sources = sourcesOf(kind, conf ? conf.tmdb : !lost);
  const [source, setSource] = useState<MetaSource | null>(from ?? null);
  const src = source && sources.includes(source) ? source : sources[0];
  const [q, setQ] = useState(query);
  const [results, setResults] = useState<MetaResult[] | null>(null);
  const [searching, setSearching] = useState(false);
  const [error, setError] = useState<{ code: string; msg: string } | null>(null);
  const seq = useRef(0); // 换得快时，先问的后回来就不要了

  const search = async (e?: FormEvent, from: MetaSource = src) => {
    e?.preventDefault();
    if (!known || !q.trim()) return;
    const n = ++seq.current;
    setSearching(true);
    setError(null);
    setResults(null);
    try {
      const r = await get<{ results: MetaResult[] }>(`/meta/search?${new URLSearchParams({ kind, source: from, q: q.trim(), lang })}`);
      if (seq.current === n) setResults(r.results);
    } catch (err) {
      if (seq.current === n) setError({ code: (err as Error & { code?: string }).code ?? "", msg: (err as Error).message });
    } finally {
      if (seq.current === n) setSearching(false);
    }
  };
  useEffect(() => {
    if (known) search();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [known, kind]);

  return (
    <div className={known ? "meta-body" : "meta-body meta-wait"}>
      {(steady || sources.length > 1) && (
        <Segments<MetaSource>
          value={src}
          options={sources.map((s) => ({ key: s, label: sourceName[s] }))}
          onChange={(s) => {
            setSource(s);
            search(undefined, s);
          }}
        />
      )}
      <form className="meta-search" onSubmit={search}>
        <input value={q} onChange={(e) => setQ(e.target.value)} enterKeyHint="search" aria-label={t("搜索的名字")} maxLength={200} />
        <button type="submit" className="btn btn-primary" disabled={busy !== null || searching || !known || !q.trim()} aria-busy={searching}>
          {searching ? <LoaderCircle size={16} className="spin" aria-hidden /> : <Search size={16} aria-hidden />} {t("搜索")}
        </button>
      </form>
      <p className="form-hint">{t(sourceHint[src])}</p>
      <div className="meta-list">
        {/* 搜索时先画三行和结果一样大小的骨架，结果出来直接替换，页面不跳 */}
        {searching && (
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
        {results?.length === 0 && <p className="form-hint">{t("没有找到。换个名字试试，比如只写片名、去掉季数。")}</p>}
        {results?.map((r) => (
          <button key={r.source + r.id} type="button" className="meta-row" disabled={busy !== null} onClick={() => onPick(r)}>
            <span className="meta-poster">
              {r.poster ? <img src={r.poster} alt="" loading="lazy" decoding="async" /> : <ImageOff size={20} strokeWidth={1.6} aria-hidden />}
            </span>
            <span className="meta-text">
              <strong>{r.title}</strong>
              {busy === r.id ? <em>{busyLabel}</em> : <small>{[r.original && r.original !== r.title ? r.original : "", r.author, r.year].filter(Boolean).join(" · ")}</small>}
              {r.overview && <span className="meta-over">{r.overview}</span>}
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}
