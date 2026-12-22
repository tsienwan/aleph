import { ArrowUpRight, FilePenLine, ImageIcon, LoaderCircle } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { send } from "../api";
import { platformName, plainText, type Draft, type DraftContent } from "../draft";
import { t } from "../i18n";
import { CopyButton } from "./Markdown";

// DraftCard 是回答里的一张草稿卡片：Agent 写好的待发布内容。点“存为草稿”存进草稿页，在那里改好、确认之后才交回给 Agent 发布。
export function DraftCard({ draft, chat, live }: { draft: DraftContent; chat: string | null; live: boolean }) {
  const [saved, setSaved] = useState<Draft | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const long = draft.body.length > 240 || draft.body.split("\n").length > 8;

  const save = async () => {
    if (!chat) return;
    setBusy(true);
    setError(null);
    try {
      const r = await send<{ draft: Draft }>("POST", "/drafts", { chat, ...draft });
      setSaved(r.draft);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  };

  return (
    <section className={`draft-card draft-${draft.platform}`} aria-label={t("发布草稿")}>
      <header className="draft-head">
        <span className="draft-plat">{platformName(draft.platform)}</span>
        <span className="draft-kind">{t("草稿 · 还没发布")}</span>
      </header>
      {draft.title && <h4 className="draft-title">{draft.title}</h4>}
      {draft.body && <p className={open || !long ? "draft-body" : "draft-body draft-clamp"}>{draft.body}</p>}
      {long && (
        <button type="button" className="desc-more" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? t("收起") : t("展开")}
        </button>
      )}
      {draft.tags.length > 0 && (
        <ul className="draft-tags" aria-label={t("话题标签")}>
          {draft.tags.map((x) => (
            <li key={x}>#{x}</li>
          ))}
        </ul>
      )}
      {draft.images.length > 0 && (
        <ul className="draft-imgs" aria-label={t("配图")}>
          {draft.images.map((u, i) => (
            <li key={u + i}>
              <a href={u} target="_blank" rel="noopener noreferrer" title={u}>
                <ImageIcon size={14} aria-hidden />
                <span>{t("图 {n}", { n: i + 1 })}</span>
                <small className="ellipsis">{hostOf(u)}</small>
              </a>
            </li>
          ))}
        </ul>
      )}
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <footer className="draft-acts">
        {saved ? (
          <Link to={`/drafts/${encodeURIComponent(saved.id)}`} className="pill-btn pill-main">
            <FilePenLine size={16} aria-hidden /> {t("打开草稿")}
          </Link>
        ) : (
          <button type="button" className="pill-btn pill-main" disabled={live || busy || !chat} onClick={save} title={live ? t("等 Agent 写完再存") : undefined}>
            {busy ? <LoaderCircle size={16} className="spin" aria-hidden /> : <FilePenLine size={16} aria-hidden />} {t("存为草稿")}
          </button>
        )}
        <CopyButton text={plainText(draft)} label={t("复制文案")} className="pill-btn pill-soft" />
        {saved && (
          <Link to="/drafts" className="draft-all">
            {t("全部草稿")} <ArrowUpRight size={14} aria-hidden />
          </Link>
        )}
      </footer>
    </section>
  );
}

function hostOf(u: string): string {
  try {
    return new URL(u).host;
  } catch {
    return "";
  }
}
