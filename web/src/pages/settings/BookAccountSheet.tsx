import { ArrowUpRight, BookOpen, ChevronDown, RefreshCw } from "lucide-react";
import { useEffect, useEffectEvent, useRef, useState } from "react";
import { send } from "../../api";
import { Sheet, toast } from "../../components/Sheet";
import { k, t, tError } from "../../i18n";
import { bookSourceOrigin, settingsLink } from "../../bookAddress";
import { BookLogin, type BookSite } from "./BookSite";
import { BookSearch } from "./BookSearch";
import { Disconnect, ErrorLine, FormActions, RadioCards, ServiceHead, Status } from "./parts";

export const bookPath = "/settings/books";
export interface BookConnection { url: string; revision: string }

const stateLabel = (code?: string) => {
  switch (code) {
    case "ok": return t("书目可用");
    case "book_login": return t("需要重新登录");
    case "book_reader": return t("更新阅读器凭据");
    case "book_catalog": return t("目录未启用");
    case undefined: return t("等待检查");
    default: return t("暂时无法确认");
  }
};

interface Props {
  initial: BookConnection;
  login: BookSite;
  onClose: () => void;
}

export function BookAccountSheet({ initial, login, onClose }: Props) {
  const [mode, setMode] = useState<"site" | "service">(initial.url && !login.origin ? "service" : "site");
  const [site, setSite] = useState(login);
  const [suggested, setWebsite] = useState("");
  const [search, setSearch] = useState(false);
  const [account, setAccount] = useState(initial);
  const [editing, setEditing] = useState(!initial.url);
  const [url, setURL] = useState(initial.url);
  const [user, setUser] = useState("");
  const [password, setPassword] = useState("");
  const [status, setStatus] = useState<string>();
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);
  const returning = useRef(false);
  const link = settingsLink(editing ? url : account.url);
  const source = editing && bookSourceOrigin(url);

  async function run(action: "save" | "check" | "remove") {
    if (pending.current) return;
    if (action === "save" && !link) {
      setError(tError("book_address", "请填写图书服务的 HTTPS 地址，不含账号、参数或其他路径。"));
      return;
    }
    const ctl = new AbortController();
    pending.current = ctl;
    returning.current = false;
    setBusy(true);
    setError(null);
    try {
      const revision = account.revision;
      const next = await (action === "save"
        ? send<BookConnection>("PUT", bookPath, { url, user, password, revision }, ctl.signal)
        : action === "check"
          ? send<BookConnection>("POST", bookPath + "/check", { revision }, ctl.signal)
          : send<BookConnection>("DELETE", bookPath, { revision }, ctl.signal));
      if (ctl.signal.aborted) return;
      if (action === "remove") return onClose();
      setAccount(next);
      setStatus("ok");
      setEditing(false);
      setUser("");
      if (action === "save") toast.ok(t("已保存图书连接"));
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

  // 仅在用户主动去图书服务登录并返回时检查一次，不轮询，也不自动重发密码。
  const onReturn = useEffectEvent(() => {
    if (!document.hidden && returning.current && !editing) void run("check");
  });
  useEffect(() => {
    const back = () => onReturn();
    window.addEventListener("focus", back);
    document.addEventListener("visibilitychange", back);
    return () => {
      pending.current?.abort();
      window.removeEventListener("focus", back);
      document.removeEventListener("visibilitychange", back);
    };
  }, []);

  function edit(value: boolean) {
    returning.current = false;
    setURL(account.url);
    setUser("");
    setPassword("");
    setError(null);
    setEditing(value);
  }
  const serviceLink = <a className="book-signin" target="_blank" rel="noopener noreferrer" href={link && !busy ? link : undefined}
    aria-disabled={!link || busy} onClick={() => { returning.current = !editing && !busy; }}>
    {editing || status === "book_catalog" ? t("打开图书服务") : t("登录或更换账号")} <ArrowUpRight size={16} aria-hidden />
  </a>;

  return <Sheet title={t("图书账号")} sub="Z-Library" icon={<BookOpen aria-hidden />} quiet keep={editing} onClose={() => { if (!busy) onClose(); }}>
    <div className="set-fields" inert={busy}>
      <RadioCards label={t("图书账号")} className="segments book-mode" item="segment" value={mode}
        items={[{ key: "site", label: k("网站登录") }, { key: "service", label: k("自建服务") }]}
        onPick={next => {
          if (busy || next === mode) return;
          returning.current = false;
          setError(null);
          setUser("");
          setPassword("");
          if (source && next === "site") { setWebsite(source); setURL(account.url); }
          setMode(next);
        }}>{(_key, _on, title) => title}</RadioCards>
    </div>
    {mode === "site" ? <>
      <BookLogin initial={site} suggested={suggested} onBusy={setBusy} onChange={setSite} onSearch={() => setSearch(true)} />
      {search && <BookSearch onClose={() => setSearch(false)} />}
    </> : editing ? <form className="set-form book-config" autoComplete="off" onSubmit={e => { e.preventDefault(); void run("save"); }}>
      <label className="field">
        <span>{t("图书服务地址")}</span>
        <input type="url" required disabled={busy} autoComplete="off" inputMode="url" placeholder="https://books.example.com" spellCheck={false}
          value={url} onChange={e => { setURL(e.target.value); setUser(""); setPassword(""); setError(null); }} />
        {source ? <small role="alert">{t("这是来源站，请切换到“网站登录”。")}</small>
          : <small>{t("填自建 zlib 的 HTTPS 地址。请勿填写图书来源站的网址。")}</small>}
      </label>
      <div className="book-directions">
        {serviceLink}
        <p className="set-note">{t("在图书服务的“设置 → 账号”登录，再到“设置 → OPDS”启用目录，单独设置阅读器账号和密码。")}</p>
      </div>
      <div className="book-fields">
        <label className="field">
          <span>{t("阅读器账号")}</span>
          <input required disabled={busy || !link} autoComplete="off" autoCapitalize="none" spellCheck={false}
            value={user} onChange={e => setUser(e.target.value)} />
        </label>
        <label className="field">
          <span>{t("阅读器密码")}</span>
          <input type="password" required disabled={busy || !link} autoComplete="new-password"
            value={password} onChange={e => setPassword(e.target.value)} />
        </label>
      </div>
      <p className="set-note">{t("只填 OPDS 凭据，别填 Z-Library 密码或管理密码。验证时只读取推荐书目，不下载。")}</p>
      <ErrorLine error={error} />
      <FormActions busy={busy} disabled={!link} busyLabel={t("正在检查…")} label={t("验证并保存")}
        onCancel={account.url && !busy ? () => edit(false) : undefined} />
    </form> : <>
      <ServiceHead icon={BookOpen} title={account.url} facts={<Status ok={status === "ok" && !busy}>
        <span role="status">{busy ? t("正在检查…") : stateLabel(status)}</span>
      </Status>} />
      <ErrorLine error={error} />
      <div className="set-group book-controls">
        {serviceLink}
        <button type="button" disabled={busy} onClick={() => void run("check")}>
          {status === "book_offline" ? t("检查后再试") : t("检查连接")} <RefreshCw size={16} aria-hidden />
        </button>
        <button type="button" disabled={busy} onClick={() => edit(true)}>
          {t("更改连接")} <ChevronDown size={16} aria-hidden />
        </button>
      </div>
      <p className="set-note">{t("只检查目录，不会自动授权给智能体。")}</p>
      <details className="book-help">
        <summary>{t("密码改了怎么办？")}</summary>
        <p className="set-note">{t("在来源站改密后，前往图书服务的“设置 → 账号”。若仍显示旧账号，先断开再登录。共用此登录的客户端也会受到影响。")}</p>
        <p className="set-note">{t("只改了阅读器密码，请点“更改连接”。")}</p>
      </details>
      <Disconnect service={t("图书账号")} hint={t("仅清除 Aleph 保存的连接，不会退出图书服务或删除文件。")}
        question={t("断开图书账号的连接？")} disabled={busy} onDisconnect={() => void run("remove")} />
    </>}
  </Sheet>;
}
