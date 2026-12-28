import { ArrowUpRight, BookOpen, ChevronDown, RefreshCw, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send, useGet } from "../../api";
import { Sheet, toast } from "../../components/Sheet";
import { t, tError } from "../../i18n";
import { settingsLink } from "../../bookAddress";
import { BookSearch, type BookBrowserProps } from "./BookSearch";
import { Disconnect, ErrorLine, FormActions, ServiceHead, Status } from "./parts";

export const bookPath = "/settings/books";
export interface BookConnection { url: string; revision: string }

const stateLabel = (code?: string) => {
  switch (code) {
    case "ok": return t("书目可用");
    case "book_reader": return t("更新阅读器凭据");
    case "book_catalog": return t("目录未启用");
    case undefined: return t("等待检查");
    default: return t("暂时无法确认");
  }
};

export function BookBrowser(props: BookBrowserProps) {
  const { data, error } = useGet<BookConnection>(bookPath);
  if (!data || error) return <Sheet title={t("OPDS 目录")} quiet cover onClose={props.onClose}>
    {error ? <ErrorLine error={error} /> : <p role="status">{t("正在读取…")}</p>}
  </Sheet>;
  return <BookAccountSheet key={data.revision} initial={data} browse {...props} />;
}

interface Props extends BookBrowserProps {
  initial: BookConnection;
  browse?: boolean;
}

export function BookAccountSheet({ initial, browse, kind, onSaved, onClose }: Props) {
  const [account, setAccount] = useState(initial);
  const [search, setSearch] = useState(!!browse && !!settingsLink(initial.url));
  const [editing, setEditing] = useState(!initial.url);
  const [url, setURL] = useState(initial.url);
  const [user, setUser] = useState("");
  const [password, setPassword] = useState("");
  const [status, setStatus] = useState<string>();
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);
  const link = settingsLink(editing ? url : account.url);
  const invalidAddress = tError("book_address", "请填写 HTTPS 目录地址，不含账号、参数或片段。");
  const incomplete = !!user.trim() !== !!password || (!!password && !password.trim()) || user.includes(":");

  async function run(action: "save" | "check" | "remove") {
    if (pending.current || (action === "save" && incomplete)) return;
    if (action !== "remove" && !link) {
      setError(invalidAddress);
      return;
    }
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setError(null);
    try {
      const revision = account.revision;
      const next = await (action === "save"
        ? send<BookConnection>("PUT", bookPath, { url: url.trim(), user: user.trim(), password, revision }, ctl.signal)
        : action === "check"
          ? send<BookConnection>("POST", bookPath + "/check", { revision }, ctl.signal)
          : send<BookConnection>("DELETE", bookPath, { revision }, ctl.signal));
      if (ctl.signal.aborted) return;
      if (action === "remove") return onClose();
      setAccount(next);
      setStatus("ok");
      setEditing(false);
      setUser("");
      if (action === "save") {
        toast.ok(t("已保存图书连接"));
        if (browse) setSearch(true);
      }
    } catch (err) {
      if (ctl.signal.aborted) return;
      const e = err as Error & { code?: string };
      if (e.code === "book_changed") {
        toast.error(e.message);
        return onClose();
      }
      if (!editing) setStatus(e.code || "unknown");
      setError(e.message);
    } finally {
      pending.current = null;
      setPassword("");
      setBusy(false);
    }
  }

  useEffect(() => () => pending.current?.abort(), []);

  if (search) return <BookSearch key={account.revision} revision={account.revision} kind={kind} onSaved={onSaved}
    onClose={browse ? onClose : () => setSearch(false)} onSettings={() => setSearch(false)} onChanged={onClose} />;

  function edit(value: boolean) {
    setURL(account.url);
    setUser("");
    setPassword("");
    setError(null);
    setEditing(value);
  }
  const serviceLink = <a className="book-service" target="_blank" rel="noopener noreferrer" href={link && !busy ? link : undefined}
    aria-disabled={!link || busy}>
    {t("打开图书服务")} <ArrowUpRight size={16} aria-hidden />
  </a>;

  return <Sheet title={t("图书账号")} sub={t("OPDS 目录")} icon={<BookOpen aria-hidden />} quiet cover={browse} keep={editing} onClose={() => { if (!busy) onClose(); }}>
    {editing ? <form className="set-form book-config" autoComplete="off" onSubmit={e => { e.preventDefault(); void run("save"); }}>
      <label className="field">
        <span>{t("图书服务地址")}</span>
        <input type="url" required disabled={busy} autoComplete="off" inputMode="url" placeholder="https://books.example.com/opds/" spellCheck={false}
          onBlur={() => { if (url.trim() && !link) setError(invalidAddress); }}
          value={url} onChange={e => { setURL(e.target.value); setUser(""); setPassword(""); setError(null); }} />
        <small>{t("填写 HTTPS 目录地址。只填服务首页时，默认使用 /opds/。请勿填写图书来源站的网址。")}</small>
      </label>
      {serviceLink}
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
      <p className="set-note">{t("公开目录可留空。需要登录时，请同时填写阅读器账号和密码。验证只读取目录。")}</p>
      <ErrorLine error={error} />
      <FormActions busy={busy} disabled={!link || incomplete} busyLabel={t("正在检查…")} label={t("验证并保存")}
        onCancel={account.url && !busy ? () => edit(false) : undefined} />
    </form> : <>
      <ServiceHead icon={BookOpen} title={account.url} facts={<Status ok={status === "ok" && !busy}>
        <span role="status">{busy ? t("正在检查…") : stateLabel(status)}</span>
      </Status>} />
      <ErrorLine error={error || (!link ? invalidAddress : null)} />
      <div className="set-group book-controls">
        <button type="button" disabled={busy || !link} onClick={() => setSearch(true)}>
          {t("搜索图书和漫画")} <Search size={16} aria-hidden />
        </button>
        {serviceLink}
        <button type="button" disabled={busy || !link} onClick={() => void run("check")}>
          {status === "book_offline" ? t("检查后再试") : t("检查连接")} <RefreshCw size={16} aria-hidden />
        </button>
        <button type="button" disabled={busy} onClick={() => edit(true)}>
          {t("更改连接")} <ChevronDown size={16} aria-hidden />
        </button>
      </div>
      <p className="set-note">{t("只会在你使用图书目录时连接服务，不会将凭据交给智能体。")}</p>
      <Disconnect service={t("图书账号")} hint={t("仅清除 Aleph 保存的连接，不会退出图书服务或删除文件。")}
        question={t("断开图书账号的连接？")} disabled={busy} onDisconnect={() => void run("remove")} />
    </>}
  </Sheet>;
}
