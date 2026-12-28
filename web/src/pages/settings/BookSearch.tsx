import { ArrowLeft, BookOpen, Check, ChevronLeft, ChevronRight, Download, FolderOpen, LoaderCircle, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { send, useGet } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { Sheet } from "../../components/Sheet";
import { SkillLogo } from "../../components/SkillLogo";
import { k, t } from "../../i18n";
import { BookLogin, bookSitePath, type BookSite } from "./BookSite";
import { ErrorLine, RadioCards } from "./parts";

interface Edition {
  id: string; title: string; author: string; year: string; format: string; language: string; size: string; name: string;
}
interface Results {
  page: number; more: boolean; items: Edition[]; root: string; comic: string[] | null; novel: string[] | null;
}
interface Receipt { name: string; file: string; size: number }
interface Props { onClose: () => void; kind?: "comic" | "novel"; onSaved?: () => void }

export function BookSearch({ onClose, kind, onSaved }: Props) {
  const login = useGet<BookSite>(bookSitePath);
  const [connected, setConnected] = useState<BookSite>();
  const [query, setQuery] = useState("");
  const site = connected ?? login.data;
  const [busy, setBusy] = useState(false);
  return <Sheet title={t("搜索图书和漫画")} sub="Z-Library" icon={<SkillLogo id="ebook-library" />} quiet keep cover
    onClose={() => { if (!busy) onClose(); }}>
    {login.error ? <ErrorLine error={login.error} /> : !site ? <p role="status">{t("正在读取…")}</p>
      : !site.origin ? <>
        <p className="set-note">{t("请先登录图书网站")}</p>
        <BookLogin initial={site} onBusy={setBusy} onChange={setConnected} />
      </> : <BookResults key={site.revision} site={site} kind={kind} query={query} setQuery={setQuery} onSaved={onSaved} />}
  </Sheet>;
}

function details(b: Edition) {
  return [b.author, b.year, b.language, b.size].filter(Boolean).join(" · ");
}

function BookResults({ site, kind, query, setQuery, onSaved }: {
  site: BookSite; kind?: Props["kind"]; query: string; setQuery: (q: string) => void; onSaved?: () => void;
}) {
  const [results, setResults] = useState<Results>();
  const [selected, setSelected] = useState<Edition>();
  const [dir, setDir] = useState("");
  const [toDrive, setToDrive] = useState(false);
  const [pick, setPick] = useState(false);
  const [done, setDone] = useState<Receipt>();
  const [used, setUsed] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);
  async function request<T>(path: string, payload: object, accept: (value: T) => void) {
    if (pending.current) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setError("");
    try {
      const value = await send<T>("POST", path, { ...payload, revision: site.revision }, ctl.signal);
      if (!ctl.signal.aborted) accept(value);
    } catch (e) {
      if (!ctl.signal.aborted) setError((e as Error).message);
    } finally {
      pending.current = null;
      if (!ctl.signal.aborted) setBusy(false);
    }
  }
  function find(page: number) {
    if (!query.trim()) return;
    void request<Results>("/books/search", { query: query.trim(), page }, rows => { setResults(rows); setUsed([]); });
  }
  function choose(b: Edition) {
    setSelected(b);
    setError("");
    setDone(undefined);
    // AZW3 可以是漫画或文字书，优先采用用户所在的库，不能把所有 Kindle 文件都归为小说。
    const library = /^(CBZ|CBR|ZIP)$/.test(b.format) ? "comic" : /^(TXT|EPUB)$/.test(b.format) ? "novel" : kind;
    const folder = (library && results?.[library]?.[0]) || "";
    setDir(folder);
    setToDrive(!!folder);
  }
  function save(b: Edition) {
    if (!b.id || (toDrive && !dir) || used.includes(b.id)) return;
    void request<Receipt>("/books/" + encodeURIComponent(b.id) + "/download", { dir: toDrive ? dir : "" }, saved => {
      setDone(saved);
      setUsed(ids => [...ids, b.id]);
      if (!saved.file) onSaved?.();
    });
  }
  const problem = error && <div className="book-problem"><ErrorLine error={error} />
    <Link className="link" to="/settings/credentials?open=books">{t("图书账号")} <ChevronRight size={14} aria-hidden /></Link>
  </div>;
  if (selected && results) return <div className="book-select skill-form">
    <button className="link" type="button" disabled={busy} onClick={() => { setSelected(undefined); setError(""); }}>
      <ArrowLeft size={16} aria-hidden />{t("返回搜索结果")}
    </button>
    <div className="book-summary"><strong>{selected.title}</strong><small>{[selected.format, details(selected)].filter(Boolean).join(" · ")}</small></div>
    {done ? done.file ? <>
      <p className="set-note" role="status">{t("文件已就绪，请在 3 分钟内取走。")}</p>
      <a className="btn btn-primary" download={done.name} href={"/api/v1/books/" + encodeURIComponent(done.file) + "/file"}>
        <Download size={17} aria-hidden />{t("下载到本机")}
      </a>
    </> : <div role="status" className="book-saved"><Check size={18} aria-hidden />{t("已保存到 {path}", { path: dir.replace(/\/$/, "") + "/" + done.name })}</div> : <>
      {results.root && <>
        <div className="set-fields" inert={busy}>
          <RadioCards label={t("保存到")} className="segments book-mode" item="segment" value={toDrive ? "drive" : "local"}
            items={[{ key: "local", label: k("下载到本机") }, { key: "drive", label: k("保存到 Lumibox") }]}
            onPick={v => { if (!busy) { setToDrive(v === "drive"); setError(""); } }}>{(_k, _on, title) => title}</RadioCards>
        </div>
        {toDrive && <button type="button" className="book-folder" disabled={busy} onClick={() => setPick(true)}>
          <FolderOpen size={19} aria-hidden /><span>{dir || t("选择目录")}</span><ChevronRight size={16} aria-hidden />
        </button>}
      </>}
      <div className="book-summary"><small>{toDrive ? t("保存到 Lumibox") : t("下载到本机")}</small><bdi>{selected.name}</bdi></div>
      {/^(AZW3|MOBI)$/.test(selected.format) && <p className="set-note">{t("可阅读未加密的 AZW3 和 MOBI（含 HUFF/CDIC 压缩）。漫画存入漫画目录，文字书存入小说目录。解压后的正文最多 16 MiB，不含图片。")}</p>}
      {/^(FB2|DJVU|CBR)$/.test(selected.format) && <p className="set-note">{t("可以保存原文件，Aleph 暂不支持直接阅读这种格式。")}</p>}
      <p className="set-note">{t("请确认有权下载此版本。下载可能消耗网站额度，同名文件不会覆盖。")}</p>
      {problem}
      <button type="button" className="btn btn-primary" disabled={busy || (toDrive && !dir)} onClick={() => save(selected)}>
        {busy ? <><LoaderCircle size={16} className="spin" aria-hidden />{t("正在下载并检查文件…")}</>
          : <><Download size={17} aria-hidden />{t("确认下载")}</>}
      </button>
      {pick && <DirPicker title={t("选择目录")} initial={dir || results.root} onClose={() => setPick(false)}
        onPick={value => { setDir(value); setPick(false); setError(""); }} />}
    </>}
  </div>;

  return <div className="skill-form book-results">
    <form className="book-query" onSubmit={e => { e.preventDefault(); find(1); }}>
      <label className="field"><input aria-label={t("书名、作者或 ISBN")} type="search" placeholder={t("书名、作者或 ISBN")} enterKeyHint="search"
        disabled={busy} value={query} maxLength={160} onChange={e => { setQuery(e.target.value); setResults(undefined); setError(""); }} /></label>
      <button type="submit" className="btn btn-primary" disabled={busy || !query.trim()}>
        {busy ? <LoaderCircle className="spin" size={16} aria-hidden /> : <Search size={16} aria-hidden />}{t("搜索")}
      </button>
    </form>
    {problem}
    {busy && <p className="set-note" role="status">{t("正在搜索…")}</p>}
    {results ? <>
      {!results.items.length ? <p className="set-note">{t("没有找到相关图书或漫画。")}</p> :
        <div className="book-editions" key={results.page} aria-label={t("选择版本")} role="group">
          {results.items.map((b, i) => <button key={b.id || i} type="button" disabled={!b.id || busy || used.includes(b.id)} onClick={() => choose(b)}>
            <span className="book-format">{b.format || <BookOpen size={18} aria-hidden />}</span>
            <span><b>{b.title}</b><small>{details(b)}</small>{!b.id && <small>{t("暂不支持此格式")}</small>}</span>
            {b.id && (used.includes(b.id) ? <Check size={17} aria-hidden /> : <Download size={18} aria-hidden />)}
          </button>)}
        </div>}
      {(results.page > 1 || results.more) && <div className="book-pager">
        <button type="button" className="ib" aria-label={t("上一页")} disabled={busy || results.page === 1} onClick={() => find(results.page - 1)}>
          <ChevronLeft size={19} aria-hidden /></button>
        <span aria-live="polite">{t("第 {n} 页", { n: results.page })}</span>
        <button type="button" className="ib" aria-label={t("下一页")} disabled={busy || !results.more} onClick={() => find(results.page + 1)}>
          <ChevronRight size={19} aria-hidden /></button>
      </div>}
    </> : !busy && <p className="set-note">{site.origin}</p>}
  </div>;
}
