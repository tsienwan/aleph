import { ArrowUpRight, BookOpen, Check, ChevronDown, ChevronLeft, ChevronRight, Download, FolderOpen, Globe, Library, LoaderCircle, Plus, Search, SlidersHorizontal } from "lucide-react";
import { useEffect, useEffectEvent, useId, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { bookWebsiteLink, canImportBookInstead, canRenewBookCookie } from "../../bookAddress";
import { bookSources } from "../../bookIntent";
import { Cover, detailPath, playPath, tone } from "../../components/Cover";
import { Sheet, toast } from "../../components/Sheet";
import { t, tError } from "../../i18n";
import { selectSource, useBookScope } from "./bookScope";
import type { BookSource } from "./BookAccountSheet";
import { BookDownload, type BookReceipt } from "./BookDownload";
import { BookJobs } from "./BookJobs";
import { externalPage, groupEditions, missing, volumes, volumeText, type Found, type Work } from "./bookEditions";
import { shelfId, useBookResults } from "./useBookResults";
import { ErrorLine } from "./parts";

export interface BookBrowserProps {
  onClose: () => void; kind?: "comic" | "novel"; onSaved?: () => void;
  inline?: boolean; shelfOnly?: boolean; sourceName?: string; query?: string; language?: string; volume?: string; format?: string;
}
interface Props extends BookBrowserProps {
  sources: BookSource[]; shelfRev: number; onSettings: () => void; onImport: (id: string) => void;
  updated: string; renew: (source: BookSource) => void;
}

function Website({ source, text, onClose, onImport }: {
  source: BookSource; text: string; onClose: () => void; onImport: () => void;
}) {
  const href = bookWebsiteLink(source.url);
  return <Sheet title={source.name} sub={source.url} icon={<Globe aria-hidden />} quiet cover onClose={onClose}>
    <p className="set-note">{t("在原站登录，获取文件后回到这里导入。")}</p>
    {text && <div className="bs-row bs-copy"><bdi>{text}</bdi>
      <button className="btn btn-soft btn-sm" onClick={async () => {
        try { await navigator.clipboard.writeText(text); toast.ok(t("已复制")); }
        catch { toast.error(t("复制失败，请允许访问剪贴板后重试。")); }
      }}>{t("复制")}</button>
    </div>}
    {source.kind === "website" && <p className="set-note">{t("登录信息只留在浏览器里，Aleph 不读取密码或 Cookie。")}</p>}
    <div className="sheet-actions">
      <button className="btn btn-soft" onClick={onImport}>{t("导入文件")}</button>
      {href && <a className="btn btn-primary" target="_blank" rel="noopener noreferrer" href={href}>
        {t("前往原站")}<ArrowUpRight size={16} aria-hidden />
      </a>}
    </div>
  </Sheet>;
}

function BookTitle({ title }: { title: string }) {
  const id = useId();
  const line = useRef<HTMLHeadingElement>(null);
  const [open, setOpen] = useState(false);
  const [more, setMore] = useState(false);
  useEffect(() => {
    const el = line.current;
    if (!el || open) return;
    const resize = new ResizeObserver(() => setMore(el.scrollHeight > el.clientHeight + 1));
    resize.observe(el);
    return () => resize.disconnect();
  }, [title, open]);
  return <div className="bs-heading">
    <h3 ref={line} id={id} className={open ? "" : "bs-clamp"}><bdi>{title}</bdi></h3>
    {more && <button className="ib" aria-expanded={open} aria-controls={id}
      aria-label={open ? t("收起") : t("展开")} onClick={() => setOpen(!open)}><ChevronDown size={17} aria-hidden /></button>}
  </div>;
}

function EditionRow({ row, title, onPick, onClose, ready }: {
  row: Found; title: string; onPick: () => void; onClose: () => void; ready: boolean;
}) {
  const { book: b, source } = row;
  const page = externalPage(b.info_url);
  const preview = externalPage(b.preview_url);
  const hasFile = !!b.id && (!b.access || b.access === "download") && (source.kind === "opds" || source.kind === "webform");
  const action = b.access === "read" ? t("阅读") : b.access === "buy" || b.access === "borrow" ? t("前往原站") : t("查看版次");
  // 卡头已列出书名，省略相同的前缀，保留版本、卷次和别名。兼容全角标点。
  const full = b.title.normalize("NFKC");
  const prefix = title.normalize("NFKC");
  const edition = full.startsWith(prefix) ? full.slice(prefix.length).replace(/^[\s·:-]+/, "") : b.title;
  const subtitle = b.shelf?.subtitle || b.translator;
  const details = [edition && source.name, subtitle !== b.title && subtitle !== title && subtitle, b.year, b.language, b.format,
    b.size?.replace(/\s+/g, "\u00a0")].filter(Boolean);
  return <div className="bs-row bs-edition" role="group" aria-label={b.title}>
    <span><bdi title={b.title}>{edition || source.name}</bdi>
      {!!details.length && <small>{details.join(" · ")}</small>}
      {b.identifier && <small><bdi>{b.identifier}</bdi></small>}
      {!b.shelf && !hasFile && !page && !preview && <small>{b.format ? t("暂不支持此格式") : t("仅查书目和版次")}</small>}
    </span>
    <span className="bs-actions">
      {b.shelf && <Link className="btn btn-soft btn-sm" onClick={onClose} to={b.shelf.progress ? playPath(b.shelf) : detailPath(b.shelf)}>
        {b.shelf.progress ? t("继续读") : t("详情")}
      </Link>}
      {preview && <a href={preview} target="_blank" rel="noopener noreferrer" className="btn btn-soft btn-sm">{t("试读")}</a>}
      {page && page !== preview && <a href={page} target="_blank" rel="noopener noreferrer" className="btn btn-soft btn-sm">{action}</a>}
      {hasFile && <button className="btn btn-primary btn-sm" onClick={onPick}><Download size={15} aria-hidden />{ready ? t("下载到本机") : t("保存")}</button>}
    </span>
  </div>;
}

export function BookSearch({ sources, shelfRev, onSettings, onImport, onClose, onSaved, kind, updated, renew, inline, ...seed }: Props) {
  const [query, setQuery] = useState(seed.query ?? "");
  const [language, setLanguage] = useState(seed.language ?? "");
  const [format, setFormat] = useState(seed.format ?? "");
  const [volume, setVolume] = useState(seed.volume ?? "");
  const [scope, setScope] = useState(false);
  const [website, setWebsite] = useState<BookSource>();
  const [selected, setSelected] = useState<{ row: Found; work: Work }>();
  const [submitted, setSubmitted] = useState("");
  const [job, setJob] = useState("");
  // 下载引用只对这一行有效，关闭核对框后仍可取走文件，避免重复消耗网站额度。
  const [prepared, setPrepared] = useState(new Map<string, BookReceipt & { expires: number }>());
  // 本机文件只能取一次，未取的也会在三分钟后失效。
  useEffect(() => {
    if (!prepared.size) return;
    const expires = Math.min(...Array.from(prepared.values(), r => r.expires));
    const timer = window.setTimeout(() => {
      setPrepared(prev => new Map([...prev].filter(([, r]) => r.expires > Date.now())));
    }, Math.max(0, expires - Date.now()));
    return () => window.clearTimeout(timer);
  }, [prepared]);
  const list = useRef<HTMLDivElement>(null);

  const shelf: BookSource = { id: shelfId, name: t("我的书架"), enabled: true, kind: "opds", revision: "", search: true, browse: false, authenticated: false, url: "" };
  const named = seed.sourceName;
  const { enabled, options, chosen } = bookSources(shelf, sources, useBookScope(), seed);
  const sites = enabled.filter(s => s.kind === "website");
  const catalogs = enabled.filter(s => s.browse);
  const { current, request, search, back, drop } = useBookResults(inline ? chosen : enabled, shelfRev);
  const busy = current.some(b => b.busy);
  const restored = chosen.find(s => s.id === updated && submitted && !current.some(b => b.source.id === s.id));
  const wanted = volumes(volume);
  const works = groupEditions(current.flatMap(({ source, pages }) => {
    const results = pages.at(-1)?.rows;
    return results?.items?.map(book => ({ source, book, results })) ?? [];
  }), language, wanted, format);
  const rangeLabel = wanted ? volumeText([wanted]) : volume;
  function withSource(id: string, revision: string, open: (source: BookSource) => void) {
    const source = enabled.find(s => s.id === id && s.revision === revision && s.kind === "webform");
    if (source) open(source);
    else toast.error(tError("book_changed", "图书连接已更改，请重新打开设置。"));
  }
  const jump = () => list.current?.scrollTo({ top: 0 });
  function submit() {
    const text = query.trim();
    if (!text || !chosen.length) return;
    setSubmitted(text);
    setPrepared(new Map());
    search(text, chosen);
    jump();
  }
  // 仅刚发出的明确找书命令或用户主动点开的历史卡片会挂载内嵌搜索。
  // 普通图书页、分享链接只预填；来源刷新、翻页和编辑检索词不重发。
  const start = useEffectEvent(submit);
  useEffect(() => {
    if (!inline) return;
    const id = window.setTimeout(start, 0);
    return () => window.clearTimeout(id);
  }, [inline]);
  const field = <label className="field"><Search size={17} aria-hidden /><input aria-label={t("书名、作者或 ISBN")}
    type="search" placeholder={t("书名、作者或 ISBN")} enterKeyHint="search" value={query} maxLength={160}
    onChange={e => setQuery(e.target.value)} /></label>;
  const scopePicker = <>
    {seed.shelfOnly ? <p className="set-note">{t("我的书架")}</p> : <>
      <p className="set-note">{t("在此浏览器中，单聊找书时会自动搜索已选来源。下载前仍需确认。")}</p>
      <div className="bs-list">{options.map(s => {
        const checked = chosen.includes(s);
        const Icon = s.id === shelfId ? Library : s.kind === "opds" ? BookOpen : Globe;
        return <button key={s.id} className="bs-row" role="checkbox" aria-checked={checked} onClick={() => {
          selectSource(s, !checked);
          if (checked) drop(s.id);
        }}>
          <Icon size={18} aria-hidden />
          <span><bdi>{s.name}</bdi><small>{s.id === shelfId ? t("漫画和小说") : s.kind === "opds" ? t("OPDS 目录") :
            s.kind === "webform" ? t("网页表单检索") : t("仅查书目和版次")}</small></span>
          <span className="bs-check">{checked && <Check size={14} strokeWidth={3} aria-hidden />}</span>
        </button>;
      })}</div>
    </>}
    <div className="bs-filters">
      <label className="field"><span>{t("卷次")}</span>
        <input value={volume} maxLength={32} placeholder="41–48" onChange={e => setVolume(e.target.value)} />
      </label>
      <label className="field"><span>{t("语言")}</span>
        <input value={language} maxLength={32} placeholder="zh" onChange={e => setLanguage(e.target.value)} />
      </label>
    </div>
    {volume.trim() && !wanted && <p className="form-error">{t("请输入卷号或范围，例如 41–48。")}</p>}
    {sites.length > 0 && <div className="bs-list">{sites.map(s =>
      <button key={s.id} className="bs-row" aria-haspopup="dialog" onClick={() => { setScope(false); setWebsite(s); }}>
        <Globe size={18} aria-hidden /><span><bdi>{s.name}</bdi><small>{t("网页来源")}</small></span><ArrowUpRight size={17} aria-hidden />
      </button>)}</div>}
    {!seed.shelfOnly && <button className="link bs-add" onClick={() => { setScope(false); onSettings(); }}><Plus size={16} aria-hidden />
      {inline ? t("管理来源") : t("添加来源")}
    </button>}
  </>;
  return <div className="bs-layout">
    {!inline && <aside className="bs-scope"><h3>{t("搜索范围")}</h3>{scopePicker}</aside>}
    <div className="bs-main">
      {inline ? <div className="bs-chat-head">
        <BookOpen size={20} aria-hidden />
        <div><strong><bdi>{submitted || seed.query}</bdi></strong>
          <small title={current.map(b => b.source.name).join(t("、"))}>
            {[language, format, rangeLabel, seed.shelfOnly ? shelf.name : named || (current.length > 0 && t("{n} 个来源", { n: current.length }))].filter(Boolean).join(" · ")}
          </small>
        </div>
        <button className="btn btn-soft btn-sm" aria-haspopup="dialog" onClick={() => setScope(true)}>
          <SlidersHorizontal size={15} aria-hidden />{t("调整搜索")}
        </button>
      </div> : <>
        <form className="book-query" onSubmit={e => { e.preventDefault(); submit(); }}>
          {field}
          <button type="submit" className="btn btn-primary" disabled={!query.trim() || !chosen.length}>
            {t("搜索")}
          </button>
        </form>
        <div className="bs-toolbar bs-scope-toggle">
          <button className="link" onClick={() => setScope(true)} aria-haspopup="dialog"><SlidersHorizontal size={15} aria-hidden />
            {t("搜索范围")} <span>{chosen.length}</span>
          </button>
          {sites.length > 0 && <button className="link" aria-haspopup="dialog" onClick={() => sites.length > 1 ? setScope(true) : setWebsite(sites[0])}>
            <span className="ellipsis">{sites.length > 1 ? t("网页来源") : sites[0].name}</span><ArrowUpRight size={15} aria-hidden />
          </button>}
        </div>
      </>}
      <div className="bs-results" ref={list}>
        {(!inline || job) && <BookJobs refresh={job} onSaved={onSaved}
          onRenew={(id, revision) => withSource(id, revision, renew)}
          onWebsite={(id, revision) => withSource(id, revision, setWebsite)} />}
        {!inline && (language.trim() || format || volume.trim()) && <button className="link bs-active" onClick={() => { setLanguage(""); setFormat(""); setVolume(""); }}>
          {[language, format, rangeLabel].filter(Boolean).join(" · ")} · {t("清除")}
        </button>}
        <div className="bs-hints" aria-live="polite">
          {restored && <div><strong>{restored.name}</strong>
            <button className="link" onClick={() => request(restored, { query: submitted })}>{t("重试")} · {submitted}</button>
          </div>}
          {current.map(({ source, busy, error, retry }) => (busy || error) && <div key={source.id}>
            <strong>{source.name}</strong>
            {busy ? <span><LoaderCircle className="spin" size={15} aria-hidden />{t("正在读取…")}</span> : <>
              <ErrorLine error={error?.message || null} />
              {retry && <button className="link" onClick={() => request(source, retry)}>{t("重试")}</button>}
              {source.kind === "webform" && canImportBookInstead(error?.code) && bookWebsiteLink(source.url) &&
                <button className="link" aria-haspopup="dialog" onClick={() => setWebsite(source)}>{t("在原站获取")}</button>}
              {source.kind === "webform" && canRenewBookCookie(error?.code) && bookWebsiteLink(source.url) ? <>
                <a className="link" href={bookWebsiteLink(source.url)} target="_blank" rel="noopener noreferrer">{t("前往原站登录")}</a>
                <button className="link" onClick={() => renew(source)}>{t("更新 Cookie")}</button>
              </> : source.id !== shelfId && <button className="link" onClick={onSettings}>{t("管理来源")}</button>}
            </>}
          </div>)}
        </div>
        {current.map(({ pages, source, busy }) => {
          const page = pages.at(-1);
          if (!page || (!page.rows.folders?.length && !page.rows.next && pages.length <= 1)) return null;
          const prev = page.number > 1 ? t("上一页") : t("上一级");
          const location = [source.name, page.title && page.title !== submitted && page.title].filter(Boolean).join(" · ");
          return <section key={source.id}>
            <div className="book-pager">
              <BookOpen size={16} aria-hidden />
              <bdi className="bs-clamp" title={location}>{location}</bdi>
              {(pages.length > 1 || page.rows.next) && <div className="bs-turn" role="group" aria-label={source.name}>
                <button type="button" className="ib" disabled={busy || pages.length < 2} aria-label={prev} title={prev}
                  onClick={() => { back(source.id); jump(); }}><ChevronLeft size={17} aria-hidden /></button>
                <span>{t("第 {n} 页", { n: page.number })}</span>
                <button type="button" className="ib" disabled={busy || !page.rows.next} aria-label={t("下一页")} title={t("下一页")}
                  onClick={() => { request(source, { query: "", cursor: page.rows.next }); jump(); }}><ChevronRight size={17} aria-hidden /></button>
              </div>}
            </div>
            {!!page.rows.folders?.length && <div className="bs-list">{page.rows.folders.map(folder =>
              <button key={folder.id} className="bs-row" disabled={!folder.id || busy}
                onClick={() => { request(source, { query: "", cursor: folder.id, folder: folder.title }); jump(); }}>
                <FolderOpen size={18} aria-hidden /><bdi>{folder.title}</bdi><ChevronRight size={17} aria-hidden />
              </button>)}</div>}
          </section>;
        })}
        {works.map(work => {
          const local = work.rows.find(row => row.book.shelf)?.book.shelf;
          const gaps = wanted && missing(wanted, work.owned);
          return <section key={work.key} className="bs-work">
            <div className="bs-title">
              {local ? <Cover item={local} /> : <div className={"cover tone-" + tone(work.title)}>
                <div className="cover-fallback" aria-hidden><BookOpen size={18} /></div>
              </div>}
              <div>
                <BookTitle title={work.title} />
                {work.author && <p className="set-note">{work.author}</p>}
                {!!work.owned.length && (work.owned.length > 1 || !!wanted || !!local?.book_volumes?.length) &&
                  <small><Check size={14} aria-hidden />{t("书架卷次 · {n}", { n: volumeText(work.owned) })}</small>}
                {!!gaps?.length && work.owned.length > 0 && <small>{t("可能缺卷 · {n}", { n: volumeText(gaps) })}</small>}
              </div>
            </div>
            <div className="bs-list">{work.rows.map((row, i) =>
              <EditionRow key={i} row={row} title={work.title} ready={prepared.has(row.book.id)} onPick={() => setSelected({ row, work })} onClose={onClose} />)}</div>
          </section>;
        })}
        {!busy && !works.length && current.length > 0 && !current.some(s => s.error || s.pages.at(-1)?.rows.folders?.length)
          && <p className="set-note">{t("没有找到相关图书或漫画。")}</p>}
        {!inline && !!catalogs.length && <section className="bs-catalogs"><h3>{t("浏览目录")}</h3>
          <div className="bs-list">{catalogs.map(s => <button key={s.id} className="bs-row" onClick={() => {
            request(s, { query: "" }); jump();
          }}><FolderOpen size={18} aria-hidden /><bdi>{s.name}</bdi><ChevronRight size={17} aria-hidden /></button>)}</div>
        </section>}
        {inline && !chosen.length && <div className="set-note" role="status">
          <p>{!named ? t("请先在搜索范围中勾选来源。") : options.length
            ? t("尚未勾选“{name}”，请在搜索范围中勾选后再搜索。", { name: named })
            : t("未找到可搜索的来源“{name}”。请在管理来源中检查连接。", { name: named })}</p>
          {named && !options.length && <button className="link" onClick={onSettings}>{t("管理来源")}</button>}
        </div>}
        {!inline && !current.length && !catalogs.length && <div className="bs-start">
          <Library size={32} strokeWidth={1.5} aria-hidden />
          <strong>{t("我的书架")}</strong>
          <p className="set-note">{t("搜索已收藏的漫画和小说，或添加图书来源。")}</p>
          <button className="btn btn-soft btn-sm" onClick={onSettings}>{t("管理来源")}</button>
        </div>}
      </div>
    </div>
    {scope && <Sheet title={t("搜索范围")} quiet cover onClose={() => setScope(false)}>
      <div className="bs-scope-panel">
        {inline && <form className="bs-chat-query" onSubmit={e => {
          e.preventDefault();
          if (query.trim() && chosen.length) { setScope(false); submit(); }
        }}>{field}</form>}
        {scopePicker}
      </div>
      <div className="sheet-actions"><button className="btn btn-primary" disabled={inline && (!query.trim() || !chosen.length)} onClick={() => {
        setScope(false);
        if (inline) submit();
      }}>{inline ? t("搜索") : t("完成")}</button></div>
    </Sheet>}
    {website && <Website source={website} text={[query.trim(), rangeLabel, language, format].filter(Boolean).join(" ")} onClose={() => setWebsite(undefined)}
      onImport={() => { onImport(website.id); setWebsite(undefined); }} />}
    {selected && <BookDownload kind={kind} selected={selected.row} owned={selected.work.owned}
      done={prepared.get(selected.row.book.id)}
      onWebsite={() => { setWebsite(selected.row.source); setSelected(undefined); }}
      onReady={receipt => {
        const expires = Date.now() + 180_000;
        setPrepared(prev => new Map(prev).set(selected.row.book.id, { ...receipt, expires }));
      }}
      onTaken={() => {
        setPrepared(prev => {
          const next = new Map(prev);
          next.delete(selected.row.book.id);
          return next;
        });
        setSelected(undefined);
      }}
      onRenew={() => { setSelected(undefined); renew(selected.row.source); }}
      onClose={() => setSelected(undefined)} onQueued={id => { setJob(id); setSelected(undefined); jump(); }} />}
  </div>;
}
