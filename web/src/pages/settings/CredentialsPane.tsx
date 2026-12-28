import { BookOpen, ChevronRight, KeyRound, Plus } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useGet } from "../../api";
import { bookSitePath, type BookSite } from "./BookSite";
import { SkillLogo } from "../../components/SkillLogo";
import { t } from "../../i18n";
import { credentialPath, customSkillPath, type CredentialList, type SkillList } from "../../skillCredentials";
import { serviceName, skillLinks } from "./SkillServices";
import type { Summary } from "../Settings";
import { BookAccountSheet, bookPath, type BookConnection } from "./BookAccountSheet";
import { CredentialEditor, credentialKind } from "./CredentialEditor";
import { ErrorLine, Label, Tile } from "./parts";
import type { SectionDef, SectionId } from "./sections";

// 只列出设置目录本身可见的服务。沿用各服务的身份校验、配置页和授权范围，不复制密钥。
function BookEntry({ refresh, open, setOpen }: { refresh: () => void; open: boolean; setOpen: (open: boolean) => void }) {
  const book = useGet<BookConnection>(bookPath);
  const login = useGet<BookSite>(bookSitePath);
  const error = book.error || login.error;
  const origin = login.data?.origin || book.data?.url;
  return <>
    <Label>{t("图书账号")}</Label>
    <div className="set-group">
      <button type="button" className="set-row set-row-btn" aria-haspopup="dialog"
        disabled={!book.data || !login.data || !!error} onClick={() => setOpen(true)}>
        <Tile icon={BookOpen} />
        <span className="row-text">
          <strong>Z-Library</strong>
          <span className="ellipsis">{origin || t("网站登录或连接自建图书服务")}</span>
        </span>
        <span className="book-link-state">{error ? t("状态未知") : !book.data || !login.data ? t("正在读取…") : origin ? t("已配置") : t("登录")}</span>
        <ChevronRight className="set-chev" size={18} aria-hidden />
      </button>
    </div>
    <ErrorLine error={error} />
    {error && <button className="link" type="button" onClick={refresh}>{t("再试一次")}</button>}
    {open && book.data && login.data && <BookAccountSheet initial={book.data} login={login.data} onClose={() => {
      setOpen(false);
      refresh();
    }} />}
  </>;
}

export function CredentialsPane({ sections, sums }: { sections: SectionDef[]; sums: Record<SectionId, Summary> }) {
  const [params, setParams] = useSearchParams();
  const requested = params.get("open");
  const [open, setOpen] = useState(requested);
  useEffect(() => setOpen(requested), [requested]);
  function close() {
    setOpen(null);
    if (requested) {
      const next = new URLSearchParams(params);
      next.delete("open");
      setParams(next, { replace: true, preventScrollReset: true });
    }
  }
  const [rev, setRev] = useState(0);
  const refresh = () => setRev(v => v + 1);
  const custom = useGet<SkillList>(customSkillPath, rev);
  const credentials = useGet<CredentialList>(credentialPath, rev);
  const records = credentials.data?.credentials ?? [];
  const selected = records.find(x => x.id === open);
  const links = skillLinks(custom.error ? [] : custom.data?.skills ?? []);
  const rows = (ids: SectionId[]) => (
    <div className="set-group">
      {sections.filter(s => ids.includes(s.id)).map(s => {
        const { sub, status, wait } = sums[s.id];
        return <Link key={s.id} className="set-row set-row-link" to={`/settings/${s.id}`}>
          <Tile icon={s.icon} />
          <span className="row-text">
            <strong>{s.label()}</strong>
            <span className="ellipsis">{sub || (wait ? t("正在读取…") : status?.ok ? t("已配置") : status?.text)}</span>
          </span>
          <ChevronRight className="set-chev" size={18} aria-hidden />
        </Link>;
      })}
    </div>
  );
  return <>
    <Label>{t("自定义凭据")}</Label>
    <div className="set-group credential-list">
      <button type="button" className="set-row set-row-btn" aria-haspopup="dialog" disabled={!credentials.data || !!credentials.error}
        onClick={() => setOpen("add")}>
        <Tile icon={Plus} />
        <span className="row-text"><strong>{t("添加凭据")}</strong></span>
      </button>
      {records.map(x => <button key={x.id} type="button" className="set-row set-row-btn" aria-haspopup="dialog"
        disabled={!!credentials.error} onClick={() => setOpen(x.id)}>
        <Tile icon={KeyRound} />
        <span className="row-text">
          <strong>{x.name}</strong>
          <span className="ellipsis">{[credentialKind(x.kind), x.origin].filter(Boolean).join(" · ")}</span>
        </span>
        <ChevronRight className="set-chev" size={18} aria-hidden />
      </button>)}
    </div>
    <p className="set-foot">{t("智能体无法读取凭据。网站 Cookie 仅在你从技能中读取网页时发送给绑定的网站。")}</p>
    <ErrorLine error={credentials.error} />
    {credentials.error && <button className="link" type="button" onClick={refresh}>{t("再试一次")}</button>}
    {open?.startsWith("cred_") && credentials.data && !credentials.error && !selected &&
      <ErrorLine error={t("凭据不存在或已移除。")} />}
    {(open === "add" || selected) && <CredentialEditor key={open} initial={selected} onSaved={refresh} onClose={close} />}
    <BookEntry key={rev} refresh={refresh} open={open === "books"} setOpen={value => value ? setOpen("books") : close()} />
    <Label>{t("媒体")}</Label>
    {rows(["lumibox", "indexer", "meta"])}
    <Label>{sections.find(s => s.id === "hermes")?.group(sections.some(s => s.id === "hostower"))}</Label>
    {rows(["hermes", "openclaw", "codex", "hostower"])}
    <Label>{t("关联技能")}</Label>
    <div className="set-group credential-links">
      {links.filter(x => x.requires.length).map(x => (
        <Link key={x.id} className="set-row set-row-link" to={"/settings/skills?skill=" + x.id}>
          <span className="set-tile"><SkillLogo id={x.id} /></span>
          <span className="row-text">
            <strong>{x.name}</strong>
            <span>{x.requires.map(id => serviceName(id, records)).join(t("、"))}</span>
          </span>
          <ChevronRight className="set-chev" size={18} aria-hidden />
        </Link>
      ))}
    </div>
    <p className="set-foot">{t("配置连接后，仍需单独授权给助手。")}</p>
    <ErrorLine error={custom.error} />
    {custom.error && <button className="link" type="button" onClick={refresh}>{t("再试一次")}</button>}
  </>;
}
