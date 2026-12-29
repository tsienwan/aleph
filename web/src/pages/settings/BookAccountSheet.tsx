import { ArrowUpRight, BookOpen, ChevronRight, Globe, Inbox, Library, Plus, RefreshCw, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send, useGet } from "../../api";
import { Sheet, toast } from "../../components/Sheet";
import { SkillLogo } from "../../components/SkillLogo";
import { k, t, tError } from "../../i18n";
import { bookSourceOrigin, bookWebsiteLink, canImportBookInstead, settingsLink } from "../../bookAddress";
import { selectSource, useBookScope } from "./bookScope";
import { BookImport } from "./BookImport";
import { BookSearch, type BookBrowserProps } from "./BookSearch";
import { Disconnect, ErrorLine, FormActions, RadioCards, Switch } from "./parts";

export const bookPath = "/settings/books";
export type Provider = "opds" | "website" | "webform" | "openlibrary" | "googlebooks";
export interface BookSource {
  id: string; kind: Provider; name: string; url: string; revision: string;
  enabled: boolean; authenticated: boolean; cookie?: boolean; search: boolean; browse: boolean;
}
export interface BookConnection { revision: string; saved_revision?: string; sources: BookSource[] | null }

const providers = {
  opds: { name: k("OPDS 目录"), icon: BookOpen, note: k("浏览、搜索和下载 OPDS 目录中的图书和漫画。") },
  website: { name: k("网页来源"), icon: ArrowUpRight, note: k("在原站登录，获取文件后回到这里导入。") },
  webform: { name: k("网页表单检索"), icon: Search, note: k("使用网站提供的搜索表单，按需登录。") },
  openlibrary: { name: "Open Library", icon: Globe, note: k("仅查书目和版次") },
  googlebooks: { name: "Google Books", icon: Library, note: k("书目和试读 · 需 API 密钥") },
};

function sourceLabel(source: BookSource) {
  if (!source.enabled) return t("已停用");
  if (source.kind === "openlibrary" || source.kind === "googlebooks") return t(providers[source.kind].note);
  return t(providers[source.kind].name);
}

export function BookBrowser(props: BookBrowserProps) {
  const { data, error } = useGet<BookConnection>(props.shelfOnly ? null : bookPath);
  if (props.shelfOnly) return <BookAccountSheet initial={{ revision: "", sources: [] }} browse {...props} />;
  if (props.inline && !data) return error ? <><ErrorLine error={error} />
    <button className="link" onClick={props.onClose}>{t("返回")}</button></> : <p role="status">{t("正在读取…")}</p>;
  if (!data || (error && !props.inline)) return <Sheet title={t("图书和漫画")} quiet cover onClose={props.onClose}>
    {error ? <ErrorLine error={error} /> : <p role="status">{t("正在读取…")}</p>}
  </Sheet>;
  return <BookAccountSheet initial={data} browse {...props} />;
}

interface Props extends BookBrowserProps { initial: BookConnection; browse?: boolean }
type ImportChoice = { id?: string; inbox?: boolean };

export function BookAccountSheet({ initial, browse, onSaved, ...props }: Props) {
  const [account, setAccount] = useState(initial);
  const [tab, setTab] = useState<"search" | "import" | "manage">(browse ? "search" : "manage");
  const [importOpened, setImportOpened] = useState(false);
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState<{ source?: BookSource; provider?: Provider; renew?: boolean }>();
  const [updated, setUpdated] = useState("");
  const [upload, setUpload] = useState<ImportChoice>();
  const [rev, setRev] = useState(0);
  const sources = account.sources ?? [];
  function saved() {
    setRev(n => n + 1);
    onSaved?.();
  }
  const search = <BookSearch {...props} onSaved={saved} shelfRev={rev} sources={sources} onImport={id => setUpload({ id })}
    onSettings={() => setTab("manage")} updated={updated}
    renew={source => setEditing({ provider: source.kind, source, renew: true })} />;
  const manager = <div className="bs-manager">
    <div className="bs-toolbar">
      <strong>{t("图书来源")}</strong>
      <button className="link" aria-haspopup="dialog" onClick={() => setEditing({})}><Plus size={16} aria-hidden />{t("添加来源")}</button>
    </div>
    {sources.length > 0 && <div className="bs-list">{sources.map(s => {
      const Icon = providers[s.kind].icon;
      return <button key={s.id} className="bs-row" aria-haspopup="dialog" onClick={() => setEditing({ source: s, provider: s.kind })}>
        <span className="bs-icon"><Icon size={19} aria-hidden /></span>
        <span><bdi>{s.name}</bdi><small>{[sourceLabel(s), s.url].filter(Boolean).join(" · ")}</small></span>
        <ChevronRight size={17} aria-hidden />
      </button>;
    })}</div>}
    {!sources.length && <ProviderList pick={provider => setEditing({ provider })} />}
    <div className="bs-list"><button className="bs-row" onClick={() => setUpload({ inbox: true })}>
      <span className="bs-icon"><Inbox size={19} aria-hidden /></span><span>{t("收件箱")}</span><ChevronRight size={17} aria-hidden />
    </button></div>
    <p className="set-note">{t("只会在你使用图书目录时连接服务，不会将凭据交给智能体。")}</p>
  </div>;
  const dialogs = <>
    {editing && (editing.provider ?
      <SourceSheet provider={editing.provider} source={editing.source} renew={editing.renew}
        onChange={next => { setAccount(next); setUpdated(editing.renew ? editing.source!.id : ""); }}
        onInbox={id => setUpload({ id, inbox: true })} onClose={() => setEditing(undefined)} onStale={props.onClose} /> :
      <Sheet title={t("添加来源")} quiet cover onClose={() => setEditing(undefined)}>
        <ProviderList pick={provider => setEditing({ provider })} />
      </Sheet>)}
    {upload && <BookImport onLeave={props.onClose} source={upload.id} kind={props.kind} inbox={upload.inbox} onClose={() => setUpload(undefined)} onSaved={saved} />}
  </>;
  if (props.inline) return <>
    {search}
    {tab === "manage" && <Sheet title={t("管理来源")} quiet cover onClose={() => setTab("search")}>{manager}</Sheet>}
    {dialogs}
  </>;
  return <Sheet title={t("图书和漫画")} icon={<SkillLogo id="ebook-library" />} quiet keep wide cover onClose={() => { if (!saving) props.onClose(); }}>
    <div className="bs-workspace">
      <div className="segments bs-tabs">
        <button className="segment" aria-pressed={tab === "search"} onClick={() => setTab("search")}>{t("搜索图书")}</button>
        <button className="segment" aria-pressed={tab === "import"} onClick={() => { setImportOpened(true); setTab("import"); }}>{t("导入文件")}</button>
        <button className="segment" aria-pressed={tab === "manage"} onClick={() => setTab("manage")}>{t("管理来源")}</button>
      </div>
      <div hidden={tab !== "search"} className="bs-stage">{search}</div>
      {/* 首次切到导入才读取网盘配置，换到其他页签时保留已选文件和核对进度。 */}
      {importOpened && <div hidden={tab !== "import"} className="bs-stage bs-import">
        <BookImport panel={{ active: tab === "import", onSaving: setSaving }} kind={props.kind}
          onClose={props.onClose} onSaved={saved} />
      </div>}
      {tab === "manage" && manager}
    </div>
    {dialogs}
  </Sheet>;
}

function ProviderList({ pick }: { pick: (provider: Provider) => void }) {
  return <div className="bs-list">{(Object.keys(providers) as Provider[]).map(key => {
    const { name, icon: Icon, note } = providers[key];
    return <button className="bs-row" key={key} onClick={() => pick(key)}>
      <span className="bs-icon"><Icon size={19} aria-hidden /></span>
      <span>{t(name)}<small>{t(note)}</small></span>
      <ChevronRight size={17} aria-hidden />
    </button>;
  })}</div>;
}

function SourceSheet({ source, provider: initial, renew, onChange, onInbox, onClose, onStale }: {
  source?: BookSource; provider: Provider; onChange: (value: BookConnection) => void;
  renew?: boolean;
  onInbox: (id: string) => void; onClose: () => void; onStale: () => void;
}) {
  const [provider, setProvider] = useState(initial);
  const [alternative, setAlternative] = useState(false);
  const info = providers[provider];
  const inScope = useBookScope();
  const [include, setInclude] = useState(() => source ? !!renew && inScope(source) : provider === "opds");
  const web = provider === "website";
  const form = provider === "webform";
  const opds = provider === "opds";
  const key = provider === "googlebooks";
  const [editing, setEditing] = useState(!source || !!renew);
  const [mode, setMode] = useState<"public" | "password" | "cookie">(renew || source?.cookie ? "cookie" : source?.authenticated ? "password" : "public");
  const [name, setName] = useState(source?.name ?? (web || opds || form ? "" : info.name));
  const [url, setURL] = useState(source?.url ?? "");
  const [user, setUser] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const config = useRef<HTMLFormElement>(null);
  const pending = useRef<AbortController | null>(null);
  const link = web || form ? bookWebsiteLink(url) : opds ? settingsLink(url) : "";
  const invalid = (web || opds || form) && !link;
  const invalidAddress = opds && bookSourceOrigin(url) ? t("请改用网页来源，在原站登录。")
    : tError("book_address", "请填写 HTTPS 地址，不含账号、参数或片段。");
  const incomplete = !name.trim() || invalid || (key && !password.trim()) ||
    (form && mode !== "public" && (!password.trim() || (mode === "password" && !user.trim()))) || (opds &&
    (!!user.trim() !== !!password || (!!password && !password.trim()) || user.includes(":") || (!!source?.authenticated && !password)));

  async function run(action: "save" | "check" | "remove" | "toggle") {
    if (pending.current || (action === "save" && incomplete)) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setAlternative(false);
    setError(null);
    try {
      const body = { source_id: source?.id, revision: source?.revision ?? "" };
      const next = await send<BookConnection>(action === "remove" ? "DELETE" : action === "check" ? "POST" : "PUT",
        bookPath + (action === "check" ? "/check" : ""),
        action === "save" ? { ...body, name: name.trim(), kind: provider, url: url.trim(), user: user.trim(), password, enabled: source?.enabled ?? true }
          : action === "toggle" ? { ...body, enabled: !source?.enabled } : body, ctl.signal);
      if (ctl.signal.aborted) return;
      if (action === "save" && !web) {
        const saved = next.sources?.find(s => s.revision === next.saved_revision && (!source || s.id === source.id));
        if (saved?.search) selectSource(saved, include);
      }
      onChange(next);
      if (action === "check") {
        toast.ok(t("书目可用"));
        return;
      }
      if (action === "save") toast.ok(t("已保存图书连接"));
      onClose();
    } catch (err) {
      if (ctl.signal.aborted) return;
      const e = err as Error & { code?: string };
      if (e.code === "book_changed") {
        toast.error(e.message);
        return onStale();
      }
      setError(e.message);
      setAlternative(form && !source && canImportBookInstead(e.code));
    } finally {
      pending.current = null;
      setPassword("");
      setBusy(false);
    }
  }
  useEffect(() => () => pending.current?.abort(), []);
  // 验证失败会增加表单高度，短屏下让出底部固定的操作栏。
  useEffect(() => {
    if (error) config.current?.querySelector('[role="alert"]')?.scrollIntoView({ block: "nearest" });
  }, [error]);
  return <Sheet title={source?.name ?? t("添加来源")} sub={t(info.name)} icon={<info.icon aria-hidden />} quiet keep={editing}
    cover onClose={() => { if (!busy) onClose(); }}>
    {editing || !source ? <form ref={config} className="set-form book-config" autoComplete="off" onSubmit={e => { e.preventDefault(); void run("save"); }}>
      {!renew && <>
        <label className="field"><span>{t("名称")}</span>
          <input required maxLength={60} value={name} disabled={busy} placeholder={t(info.name)} onChange={e => setName(e.target.value)} />
        </label>
        {(web || opds || form) && <label className="field">
          <span>{web || form ? t("网址") : t("图书服务地址")}</span>
          <input type="url" required disabled={busy} autoComplete="off" autoCapitalize="none" inputMode="url"
            placeholder={web || form ? "https://books.example.com/" : "https://books.example.com/opds/"} spellCheck={false}
            onBlur={() => { if (url.trim() && invalid) setError(invalidAddress); }}
            value={url} onChange={e => { setURL(e.target.value); setUser(""); setPassword(""); setError(null); if (source) setInclude(false); }} />
          <small>{web ? t("登录信息只留在浏览器里，Aleph 不读取密码或 Cookie。") : form ?
            t("请填写带搜索框的网站首页。遇到验证或无法搜索时，可改用网页来源。") :
            t("填写 HTTPS 目录地址。只填服务首页时，默认使用 /opds/。请勿填写图书来源站的网址。")}</small>
        </label>}
      </>}
      {form && <>
        {link && <a className="book-service" href={link} target="_blank" rel="noopener noreferrer">
          {t("前往原站登录")}{renew && <bdi>{new URL(link).host}</bdi>}<ArrowUpRight size={15} aria-hidden />
        </a>}
        {!renew && <div className="set-fields" inert={busy}>
          <RadioCards label={t("登录方式")} className="segments book-mode" item="segment" value={mode}
            items={[{ key: "public", label: k("免登录") }, { key: "password", label: k("账号和密码") }, { key: "cookie", label: "Cookie" }]}
            onPick={value => { setMode(value); setUser(""); setPassword(""); setError(null); }}>{(_k, _on, title) => title}</RadioCards>
        </div>}
        {mode !== "public" && <div className="credential-fields">
          {mode === "password" && <label className="field"><span>{t("账号")}</span>
            <input required maxLength={256} disabled={busy || !link} value={user} autoComplete="off" autoCapitalize="none" spellCheck={false}
              onChange={e => { setUser(e.target.value); setError(null); }} />
          </label>}
          <label className="field"><span>{mode === "cookie" ? t("网站 Cookie") : t("密码")}</span>
            <input type="password" required maxLength={4096} disabled={busy || !link} autoComplete="new-password"
              value={password} onChange={e => { setPassword(e.target.value); setError(null); }}
              placeholder={mode === "cookie" ? "name=value; name2=value2" : undefined}
              onPaste={mode === "cookie" ? e => {
                const raw = e.clipboardData.getData("text");
                if (raw.length > 4096 || /[\r\n\t]/.test(raw)) {
                  e.preventDefault();
                  setPassword("");
                  setError(t("请粘贴单行 Cookie，最多 4096 个字符。"));
                }
              } : undefined} />
            {mode === "cookie" && <small>{t("只填登录所需的 Cookie，多项用英文分号分隔。验证后输入框会清空。")}</small>}
          </label>
        </div>}
        {mode !== "public" && <p className="set-note">{t("验证和检索时，Aleph 会把这些凭据发送到上方网站。请确认网址可信，勿填写验证码。")}</p>}
      </>}
      {opds && <>
        <div className="book-fields">
          <label className="field">
            <span>{t("阅读器账号")}</span>
            <input required={!!password} disabled={busy || !link} autoComplete="off" autoCapitalize="none" spellCheck={false}
              value={user} onChange={e => setUser(e.target.value)} />
          </label>
          <label className="field">
            <span>{t("阅读器密码")}</span>
            <input type="password" required={!!user.trim()} disabled={busy || !link} autoComplete="new-password"
              value={password} onChange={e => setPassword(e.target.value)} />
          </label>
        </div>
        <p className="set-note">{source?.authenticated ? t("更新阅读器凭据") : t("公开目录可留空。需要登录时，请同时填写阅读器账号和密码。验证只读取目录。")}</p>
      </>}
      {key && <label className="field"><span>{t("API 密钥")}</span>
        <input type="password" required disabled={busy} autoComplete="new-password" value={password} onChange={e => setPassword(e.target.value)} />
      </label>}
      {!web && !renew && <div className="set-group"><div className="set-row">
        <span className="row-text"><strong>{t("加入搜索范围")}</strong>
          <span>{t("在此浏览器中，单聊找书时会自动搜索已选来源。下载前仍需确认。")}</span></span>
        <Switch label={t("加入搜索范围")} on={include} disabled={busy} onChange={setInclude} />
      </div></div>}
      <ErrorLine error={error} />
      {alternative && error && link && <button type="button" className="link" disabled={busy} onClick={() => {
        setUser("");
        setPassword("");
        setMode("public");
        setInclude(false);
        setError(null);
        setAlternative(false);
        setProvider("website");
      }}>{t("改用网页来源")}</button>}
      <FormActions busy={busy} disabled={incomplete} busyLabel={web ? t("正在保存…") : t("正在检查…")} label={web ? t("保存") : t("验证并保存")}
        onCancel={!busy ? onClose : undefined} />
    </form> : <>
      <div className="set-group"><div className="set-row"><span className="row-text">
        <strong>{t("启用来源")}</strong><span>{source.url || t(info.note)}</span></span>
        <Switch label={t("启用来源")} on={source.enabled} disabled={busy} onChange={() => void run("toggle")} />
      </div></div>
      <ErrorLine error={error} />
      <div className="set-group book-controls">
        {link && source.enabled && <a className="book-service" target="_blank" rel="noopener noreferrer" href={link}>
          {web || form ? t("前往原站") : t("打开图书服务")} <ArrowUpRight size={16} aria-hidden />
        </a>}
        {!web && source.enabled && <button type="button" disabled={busy} onClick={() => void run("check")}>
          {busy ? t("正在检查…") : t("检查连接")} <RefreshCw size={16} aria-hidden />
        </button>}
        <button type="button" disabled={busy} onClick={() => { setError(null); setEditing(true); }}>{t("更改连接")} <ChevronRight size={16} aria-hidden /></button>
        {source.enabled && <button type="button" disabled={busy} onClick={() => onInbox(source.id)}>{t("收件箱")} <Inbox size={16} aria-hidden /></button>}
      </div>
      <Disconnect service={t("图书来源")} hint={t("仅清除 Aleph 保存的连接，不会退出图书服务或删除文件。")}
        question={t("移除来源“{name}”？", { name: source.name })} disabled={busy} onDisconnect={() => void run("remove")} />
    </>}
  </Sheet>;
}
