import { ArrowLeft, BookOpen, Check, ChevronLeft, ChevronRight, Download, FolderOpen, LoaderCircle, Search } from "lucide-react";
import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";
import { send } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { Sheet, toast } from "../../components/Sheet";
import { SkillLogo } from "../../components/SkillLogo";
import { k, t } from "../../i18n";
import { ErrorLine, RadioCards } from "./parts";

interface Edition {
  id: string; title: string; author: string; year: string; format: string; language: string; size: string; name: string;
}
interface Folder { id: string; title: string }
interface Results {
  folders: Folder[] | null; next: string; items: Edition[] | null; root: string; comic: string[] | null; novel: string[] | null;
}
interface Page { title: string; number: number; rows: Results; scroll: number }
interface Receipt { name: string; file: string; size: number }
export interface BookBrowserProps { onClose: () => void; kind?: "comic" | "novel"; onSaved?: () => void }
interface Props extends BookBrowserProps { revision: string; onSettings: () => void; onChanged: () => void }

function details(b: Edition) {
  return [b.author, b.year, b.language, b.size].filter(Boolean).join(" · ");
}

export function BookSearch({ revision, kind, onSaved, onClose, onSettings, onChanged }: Props) {
  const [query, setQuery] = useState("");
  const [submitted, setSubmitted] = useState("");
  const [pages, setPages] = useState<Page[]>([]);
  const page = pages.at(-1);
  const results = page?.rows;
  const list = useRef<HTMLDivElement>(null);
  const [selected, setSelected] = useState<Edition>();
  const [dir, setDir] = useState("");
  const [toDrive, setToDrive] = useState(false);
  const [pick, setPick] = useState(false);
  const [saved, setSaved] = useState(new Map<string, Receipt & { dir: string }>());
  const done = selected && saved.get(selected.id);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);

  async function request<T>(path: string, payload: object, accept: (value: T) => void) {
    if (pending.current) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setError("");
    try {
      const value = await send<T>("POST", path, { ...payload, revision }, ctl.signal);
      if (!ctl.signal.aborted) accept(value);
    } catch (e) {
      if (ctl.signal.aborted) return;
      const err = e as Error & { code?: string };
      if (err.code === "book_changed") {
        toast.error(err.message);
        onChanged();
      } else setError(err.message);
    } finally {
      if (pending.current === ctl) {
        pending.current = null;
        setBusy(false);
      }
    }
  }

  // 浏览只传服务端发回的游标。返回上层或上一页时恢复原列表和滚动位置，不再次请求。
  function find(text: string, cursor = "", folder?: string) {
    if (pending.current) {
      if (cursor || text === submitted) return;
      pending.current.abort();
      pending.current = null;
    }
    const title = cursor ? folder ?? page?.title ?? "" : text;
    const number = !cursor || folder !== undefined ? 1 : (page?.number ?? 0) + 1;
    if (!cursor) {
      setSubmitted(text);
      setPages([]);
      setSaved(new Map());
    }
    void request<Results>("/books/search", { query: text, cursor }, rows => {
      const next = { title, number, rows, scroll: 0 };
      if (!cursor || !page) return setPages([next]);
      const from = { ...page, scroll: list.current?.scrollTop ?? 0 };
      setPages([...pages.slice(0, -1), from, next]);
    });
  }
  const openRoot = useEffectEvent(() => find(""));
  useEffect(() => {
    openRoot();
    return () => {
      pending.current?.abort();
      pending.current = null;
    };
  }, []);

  useLayoutEffect(() => {
    if (list.current && page) list.current.scrollTop = page.scroll;
  }, [page, selected]);

  function choose(b: Edition) {
    if (page) setPages([...pages.slice(0, -1), { ...page, scroll: list.current?.scrollTop ?? 0 }]);
    setSelected(b);
    setError("");
    // AZW3 可以是漫画或文字书，优先采用用户所在的库，不能把所有 Kindle 文件都归为小说。
    const library = /^(CBZ|CBR|ZIP)$/.test(b.format) ? "comic" : /^(TXT|EPUB)$/.test(b.format) ? "novel" : kind;
    const folder = (library && results?.[library]?.[0]) || "";
    setDir(folder);
    setToDrive(!!results?.root && !!folder);
  }
  function save(b: Edition) {
    if (!b.id || (toDrive && !dir) || saved.has(b.id)) return;
    void request<Receipt>("/books/" + encodeURIComponent(b.id) + "/download", { dir: toDrive ? dir : "" }, receipt => {
      setSaved(old => new Map(old).set(b.id, { ...receipt, dir }));
      if (!receipt.file) onSaved?.();
    });
  }
  const problem = error && <div className="book-problem"><ErrorLine error={error} />
    <button type="button" className="link" onClick={onSettings}>{t("图书账号")} <ChevronRight size={14} aria-hidden /></button>
  </div>;
  const folders = results?.folders ?? [];
  const items = results?.items ?? [];
  const back = page && page.number > 1 ? t("上一页") : t("上一级");
  return <Sheet title={t("搜索图书和漫画")} sub={t("OPDS 目录")} icon={<SkillLogo id="ebook-library" />} quiet keep cover
    onClose={() => { if (!busy || !selected) onClose(); }}>
    {selected && results ? <div className="book-select skill-form">
      <button className="link" type="button" disabled={busy} onClick={() => { setSelected(undefined); setError(""); }}>
        <ArrowLeft size={16} aria-hidden />{t("返回搜索结果")}
      </button>
      <div className="book-summary"><strong>{selected.title}</strong><small>{[selected.format, details(selected)].filter(Boolean).join(" · ")}</small></div>
      {done ? done.file ? <>
        <p className="set-note" role="status">{t("文件已就绪，请在 3 分钟内取走。")}</p>
        <a className="btn btn-primary" download={done.name} href={"/api/v1/books/" + encodeURIComponent(done.file) + "/file"}>
          <Download size={17} aria-hidden />{t("下载到本机")}
        </a>
      </> : <div role="status" className="book-saved"><Check size={18} aria-hidden />{t("已保存到 {path}", { path: done.dir.replace(/\/$/, "") + "/" + done.name })}</div> : <>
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
    </div> : <div className="skill-form book-results">
      <form className="book-query" onSubmit={e => { e.preventDefault(); find(query.trim()); }}>
        <label className="field"><input aria-label={t("书名、作者或 ISBN")} type="search" placeholder={t("书名、作者或 ISBN")} enterKeyHint="search"
          value={query} maxLength={160} onChange={e => setQuery(e.target.value)} /></label>
        <button type="submit" className="btn btn-primary" disabled={busy && query.trim() === submitted}>
          {busy ? <LoaderCircle className="spin" size={16} aria-hidden /> : <Search size={16} aria-hidden />}{t("搜索")}
        </button>
      </form>
      {problem}
      {busy && !page && <p className="set-note" role="status">{t("正在读取…")}</p>}
      {(page?.title || submitted) && <div className="book-location">
        <button type="button" className="link" disabled={busy} onClick={() => { setQuery(""); find(""); }}>{t("OPDS 目录")}</button>
        <ChevronRight size={15} aria-hidden /><bdi className="ellipsis" title={page?.title || submitted}>{page?.title || submitted}</bdi>
      </div>}
      {page && <>
        {!items.length && !folders.length ? <p className="set-note">{t("没有找到相关图书或漫画。")}</p> :
          <div ref={list} className="book-editions" aria-label={t("选择版本")} role="group" aria-busy={busy}>
            {folders.map(folder => <button key={folder.id} type="button" disabled={!folder.id || busy} onClick={() => find("", folder.id, folder.title)}>
              <span className="book-catalog"><FolderOpen size={21} aria-hidden /></span>
              <bdi title={folder.title}>{folder.title}</bdi>
              <ChevronRight size={17} aria-hidden />
            </button>)}
            {items.map((b, i) => <button key={b.id || i} type="button" disabled={!b.id || busy} onClick={() => choose(b)}>
              <span className="book-format">{b.format || <BookOpen size={18} aria-hidden />}</span>
              <span><b title={b.title}>{b.title}</b><small>{details(b)}</small>{!b.id && <small>{t("暂不支持此格式")}</small>}</span>
              {b.id && (saved.has(b.id) ? <Check size={17} aria-hidden /> : <Download size={18} aria-hidden />)}
            </button>)}
          </div>}
        {(pages.length > 1 || page.rows.next) && <div className="book-pager">
          <button type="button" className="ib" aria-label={back} title={back} disabled={busy || pages.length < 2}
            onClick={() => { setPages(pages.slice(0, -1)); setError(""); }}>
            <ChevronLeft size={19} aria-hidden /></button>
          <span aria-live="polite">{t("第 {n} 页", { n: page.number })}</span>
          <button type="button" className="ib" aria-label={t("下一页")} title={t("下一页")} disabled={busy || !page.rows.next} onClick={() => find("", page.rows.next)}>
            <ChevronRight size={19} aria-hidden /></button>
        </div>}
      </>}
    </div>}
  </Sheet>;
}
