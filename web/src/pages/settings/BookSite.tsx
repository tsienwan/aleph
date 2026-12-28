import { ArrowUpRight, BookOpenCheck, LoaderCircle, RefreshCw, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send } from "../../api";
import { bookSourceOrigin, websiteOrigin } from "../../bookAddress";
import { toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { Disconnect, ErrorLine, FormActions } from "./parts";

export const bookSitePath = "/settings/books/site";
export interface BookSite { origin: string; revision: string }

interface Props {
  initial: BookSite;
  suggested?: string;
  onChange: (site: BookSite) => void;
  onSearch?: () => void;
  onBusy?: (busy: boolean) => void;
}

// 网站账号与只用于检查书目的 OPDS 连接分开。编辑、换站和切换登录方式都不回填原秘密。
export function BookLogin({ initial, suggested, onChange, onSearch, onBusy }: Props) {
  const [editing, setEditing] = useState(!initial.origin);
  const [website, setWebsite] = useState(initial.origin || suggested || "");
  const [byCookie, setByCookie] = useState(false);
  const [user, setUser] = useState("");
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  const site = websiteOrigin(website);
  const valid = site && bookSourceOrigin(site) && !new URL(site).port && !/\.(local|localhost|internal|lan|invalid|onion|arpa|test)$/.test(site);
  function reset() { setUser(""); setSecret(""); setError(""); }
  function edit(cookie: boolean) {
    reset();
    setByCookie(cookie);
    setWebsite(initial.origin);
    setEditing(true);
  }

  async function run(action: "login" | "remove" | "check") {
    if (controller.current || (action === "login" && (!valid || !secret.trim()))) return;
    const ctl = new AbortController();
    controller.current = ctl;
    setBusy(true);
    onBusy?.(true);
    setError("");
    try {
      const revision = initial.revision;
      const result = await (action === "login"
        ? send<BookSite>("PUT", bookSitePath, { origin: site, revision, user: byCookie ? "" : user.trim(),
          password: byCookie ? "" : secret, cookie: byCookie ? secret : "" }, ctl.signal)
        : send<BookSite>(action === "remove" ? "DELETE" : "POST", bookSitePath + (action === "check" ? "/check" : ""), { revision }, ctl.signal));
      if (ctl.signal.aborted) return;
      setEditing(!result.origin);
      setWebsite(result.origin);
      reset();
      onChange(result);
      if (action !== "remove") toast.ok(t("图书网站登录已验证"));
    } catch (e) {
      if (!ctl.signal.aborted) setError((e as Error).message);
    } finally {
      controller.current = null;
      if (!ctl.signal.aborted) { setSecret(""); setBusy(false); onBusy?.(false); }
    }
  }

  if (!editing) return <div className="set-form book-config">
    <div className="book-connected"><BookOpenCheck size={20} aria-hidden /><bdi>{initial.origin}</bdi></div>
    {onSearch && <button type="button" className="btn btn-primary" disabled={busy} onClick={onSearch}>
      <Search size={17} aria-hidden />{t("搜索图书和漫画")}
    </button>}
    <ErrorLine error={error} />
    <div className="set-group book-controls">
      <button type="button" disabled={busy} onClick={() => void run("check")}>{t("检查连接")}
        {busy ? <LoaderCircle size={17} className="spin" aria-hidden /> : <RefreshCw size={16} aria-hidden />}
      </button>
      <button type="button" disabled={busy} onClick={() => edit(false)}>{t("登录或更换账号")}</button>
      <button type="button" disabled={busy} onClick={() => edit(true)}>{t("更新 Cookie")}</button>
    </div>
    <Disconnect service={t("图书账号")} hint={t("只移除 Aleph 保存的网站会话，不影响自建目录或其他设备的登录。")}
      question={t("断开图书网站连接？")} disabled={busy} onDisconnect={() => void run("remove")} />
  </div>;

  return <form className="set-form book-config" autoComplete="off" onSubmit={e => { e.preventDefault(); void run("login"); }}>
    <label className="field">
      <span>{t("网站地址")}</span>
      <input type="url" required inputMode="url" autoComplete="off" spellCheck={false} placeholder="https://z-library.example"
        value={website} disabled={busy} onChange={e => { setWebsite(e.target.value); reset(); }} />
      {website && !valid && <small role="alert">{t("请填写 Z-Library 的 HTTPS 首页地址，不带路径或端口。")}</small>}
    </label>
    <div className="book-method">
      <a className="book-signin" href={valid && !busy ? site : undefined} target="_blank" rel="noopener noreferrer" aria-disabled={!valid || busy}>
        {t("打开网站")} <ArrowUpRight size={15} aria-hidden />
      </a>
      <button type="button" className="link" disabled={busy} onClick={() => { reset(); setByCookie(!byCookie); }}>
        <RefreshCw size={14} aria-hidden />{byCookie ? t("邮箱和密码") : t("网站 Cookie")}
      </button>
    </div>
    <div className={byCookie ? "" : "book-fields"}>
      {!byCookie && <label className="field"><span>{t("邮箱")}</span>
        <input type="email" autoComplete="off" autoCapitalize="none" spellCheck={false} required maxLength={254}
          disabled={busy || !valid} value={user} onChange={e => setUser(e.target.value)} />
      </label>}
      <label className="field"><span>{byCookie ? t("网站 Cookie") : t("密码")}</span>
        <input type="password" key={String(byCookie)} autoComplete="off" required maxLength={byCookie ? 4096 : 1024}
          placeholder={byCookie ? "remix_userid=…; remix_userkey=…" : undefined}
          disabled={busy || !valid} value={secret} onPaste={e => {
            const raw = e.clipboardData.getData("text");
            if (byCookie && (raw.length > 4096 || /[\r\n]/.test(raw))) {
              e.preventDefault(); setSecret(""); setError(t("请粘贴单行 Cookie，最多 4096 个字符。"));
            }
          }} onChange={e => { setSecret(e.target.value); setError(""); }} />
      </label>
    </div>
    <p className="set-note">{byCookie ? t("在网站登录后，只填登录 Cookie，不含浏览器验证令牌。会话失效后可在此更新。")
      : t("请确认这是你信任的 Z-Library 网站。密码仅用于本次登录，Aleph 只加密保存登录会话。")}</p>
    <ErrorLine error={error} />
    <FormActions busy={busy} disabled={!valid || !secret || (!byCookie && !user.trim())} busyLabel={t("正在登录…")}
      label={byCookie ? t("验证并保存") : t("登录")} onCancel={initial.origin && !busy ? () => { reset(); setEditing(false); } : undefined} />
  </form>;
}
