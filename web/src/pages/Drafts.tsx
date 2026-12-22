import { ArrowUpRight, ChevronLeft, ChevronRight, CircleCheck, FilePenLine, LoaderCircle, Send, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { get, send } from "../api";
import { CopyButton } from "../components/Markdown";
import { SheetHead, useSheet } from "../components/Reader";
import { Empty, Segments } from "../components/ui";
import { LIMITS, PLATFORMS, platformName, plainText, splitTags, type Draft, type DraftContent, type DraftStatus, type Platform } from "../draft";
import { ago, t } from "../i18n";

// 发布草稿页：列表和编辑。草稿由 Agent 写、你来改；点“确认发布”之后，Aleph 才把这一版原样交回给写它的 Agent，
// 由它用自己的工具发布。Aleph 自己不碰任何平台的账号。

function statusName(s: DraftStatus): string {
  return s === "draft" ? t("待确认") : s === "confirmed" ? t("已交给 Agent") : t("已发布");
}

export default function Drafts() {
  const { id } = useParams();
  return id ? <Editor id={id} /> : <DraftList />;
}

function DraftList() {
  const [list, setList] = useState<Draft[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    get<{ drafts: Draft[] }>("/drafts").then(
      (d) => setList(d.drafts),
      (e: Error) => setError(e.message),
    );
  }, []);

  const groups = (["draft", "confirmed", "published"] as DraftStatus[]).map((s) => ({ s, items: (list ?? []).filter((d) => d.status === s) }));
  return (
    <div className="page drafts">
      <header className="page-head">
        <h1>{t("发布草稿")}</h1>
      </header>
      <p className="page-lead">{t("Agent 写好的待发布内容。在这里改好、确认之后，才会交回给 Agent，由它用自己的工具发布。")}</p>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      {list && list.length === 0 && (
        <Empty
          icon={FilePenLine}
          to="/agent"
          title={t("还没有草稿")}
          hint={t("在 Agent 对话的输入框下面选“草稿”和平台，Agent 写好的内容会显示成草稿卡片，点“存为草稿”就会出现在这里。")}
          action={t("去 Agent")}
        />
      )}
      {groups
        .filter((g) => g.items.length > 0)
        .map((g) => (
          <section key={g.s} className="drafts-group">
            <h2 className="set-label">
              {statusName(g.s)} <span>{g.items.length}</span>
            </h2>
            <ul className="set-group drafts-list">
              {g.items.map((d) => (
                <li key={d.id}>
                  <Link to={`/drafts/${encodeURIComponent(d.id)}`} className="draft-row">
                    <span className={`draft-plat draft-${d.platform}`}>{platformName(d.platform)}</span>
                    <span className="draft-row-text">
                      <strong className="ellipsis">{d.title || firstLine(d.body)}</strong>
                      <small className="ellipsis">{d.title ? firstLine(d.body) : ""}</small>
                    </span>
                    <span className="draft-row-time">{ago(d.updated)}</span>
                    <ChevronRight size={18} className="set-chev" aria-hidden />
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        ))}
    </div>
  );
}

function firstLine(s: string): string {
  return s.split("\n").find((l) => l.trim()) ?? "";
}

// 编辑框里的样子：标签和图片按文字编辑，保存时再拆开。
interface Form {
  platform: Platform;
  title: string;
  body: string;
  tags: string;
  images: string;
}

function toForm(d: DraftContent): Form {
  return { platform: d.platform, title: d.title, body: d.body, tags: d.tags.map((x) => `#${x}`).join(" "), images: d.images.join("\n") };
}

function fromForm(f: Form): DraftContent {
  return {
    platform: f.platform,
    title: f.title.trim(),
    body: f.body.trim(),
    tags: splitTags(f.tags),
    images: f.images
      .split(/\s+/)
      .map((x) => x.trim())
      .filter(Boolean),
  };
}

function Editor({ id }: { id: string }) {
  const navigate = useNavigate();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [busy, setBusy] = useState<"save" | "confirm" | "done" | "delete" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const [link, setLink] = useState("");

  const load = (d: Draft) => {
    setDraft(d);
    setForm(toForm(d));
    setLink(d.link ?? "");
  };
  useEffect(() => {
    get<{ draft: Draft }>(`/drafts/${encodeURIComponent(id)}`).then(
      (d) => load(d.draft),
      (e: Error) => setError(e.message),
    );
  }, [id]);

  if (!draft || !form)
    return (
      <div className="page drafts">
        <BackLink />
        {error ? (
          <p className="form-error" role="alert">
            {error}
          </p>
        ) : (
          <p className="form-hint">{t("正在读取…")}</p>
        )}
      </div>
    );

  const content = fromForm(form);
  const dirty = JSON.stringify(content) !== JSON.stringify(fromForm(toForm(draft)));
  const locked = draft.status === "published";
  const limit = LIMITS[form.platform];
  const set = (p: Partial<Form>) => setForm({ ...form, ...p });

  const save = async (): Promise<Draft | null> => {
    setBusy("save");
    setError(null);
    try {
      const r = await send<{ draft: Draft }>("PUT", `/drafts/${encodeURIComponent(id)}`, content);
      load(r.draft);
      return r.draft;
    } catch (e) {
      setError((e as Error).message);
      return null;
    } finally {
      setBusy(null);
    }
  };

  const confirm = async () => {
    const d = dirty ? await save() : draft;
    if (!d) return;
    setBusy("confirm");
    setError(null);
    try {
      const r = await send<{ draft: Draft; chat: string }>("POST", `/drafts/${encodeURIComponent(id)}/confirm`, { ver: d.ver });
      setAsking(false);
      navigate(`/agent?c=${encodeURIComponent(r.chat)}`);
    } catch (e) {
      setError((e as Error).message);
      setBusy(null);
    }
  };

  const markDone = async () => {
    setBusy("done");
    setError(null);
    try {
      const r = await send<{ draft: Draft }>("POST", `/drafts/${encodeURIComponent(id)}/published`, { link: link.trim() });
      load(r.draft);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(null);
  };

  const remove = async () => {
    if (!window.confirm(t("删掉这份草稿？"))) return;
    setBusy("delete");
    try {
      await send("DELETE", `/drafts/${encodeURIComponent(id)}`);
      navigate("/drafts", { replace: true });
    } catch (e) {
      setError((e as Error).message);
      setBusy(null);
    }
  };

  return (
    <div className="page drafts drafts-edit">
      <BackLink />
      <header className="page-head">
        <h1>{t("编辑草稿")}</h1>
        <span className={`draft-status draft-status-${draft.status}`}>{statusName(draft.status)}</span>
      </header>

      {draft.status === "confirmed" && (
        <div className="draft-banner">
          <p>
            {t("{ago}确认，已交给 Agent 发布。它发好之后会把链接发回对话里。", { ago: ago(draft.confirmed) })}{" "}
            <Link to={`/agent?c=${encodeURIComponent(draft.chat)}`} className="link">
              {t("去看对话")}
            </Link>
          </p>
          <div className="draft-done">
            <input type="url" value={link} onChange={(e) => setLink(e.target.value)} placeholder={t("发好之后的链接（可以不填）")} aria-label={t("发好之后的链接")} maxLength={2000} />
            <button type="button" className="btn btn-soft" disabled={busy !== null} onClick={markDone}>
              {busy === "done" ? <LoaderCircle size={16} className="spin" aria-hidden /> : <CircleCheck size={16} aria-hidden />} {t("标记为已发布")}
            </button>
          </div>
        </div>
      )}
      {draft.status === "published" && (
        <div className="draft-banner draft-banner-ok">
          <p>
            <CircleCheck size={16} aria-hidden /> {t("已发布")}{" "}
            {draft.link && (
              <a href={draft.link} target="_blank" rel="noopener noreferrer" className="link">
                {t("打开")} <ArrowUpRight size={13} aria-hidden />
              </a>
            )}
          </p>
        </div>
      )}

      <form
        className="draft-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (dirty && !locked) save();
        }}
      >
        <fieldset disabled={locked} className="draft-fields">
          <div className="draft-field">
            <span className="draft-label">{t("平台")}</span>
            <Segments<Platform> value={form.platform} options={PLATFORMS.map((p) => ({ key: p, label: platformName(p) }))} onChange={(p) => set({ platform: p })} />
          </div>
          <label className="draft-field">
            <span className="draft-label">
              {t("标题")}
              <Count n={[...form.title].length} max={limit.title} />
            </span>
            <input value={form.title} onChange={(e) => set({ title: e.target.value })} maxLength={200} />
          </label>
          <label className="draft-field">
            <span className="draft-label">
              {t("正文")}
              <Count n={[...form.body].length} max={limit.body} />
            </span>
            <textarea value={form.body} onChange={(e) => set({ body: e.target.value })} rows={12} maxLength={20000} />
          </label>
          <label className="draft-field">
            <span className="draft-label">{t("话题标签")}</span>
            <input value={form.tags} onChange={(e) => set({ tags: e.target.value })} placeholder={t("#露营 #秋天")} />
          </label>
          <label className="draft-field">
            <span className="draft-label">{t("配图地址")}</span>
            <textarea value={form.images} onChange={(e) => set({ images: e.target.value })} rows={3} placeholder="https://" spellCheck={false} />
            <small className="form-hint">{t("一行一个，发布时由 Agent 下载后上传。")}</small>
          </label>
        </fieldset>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <div className="draft-bar">
          {!locked && (
            <button type="submit" className="btn btn-soft" disabled={!dirty || busy !== null}>
              {busy === "save" && <LoaderCircle size={16} className="spin" aria-hidden />} {dirty ? t("保存") : t("已保存")}
            </button>
          )}
          {draft.status !== "published" && (
            <button type="button" className="btn btn-primary" disabled={busy !== null || draft.status === "confirmed" && !dirty} onClick={() => setAsking(true)}>
              <Send size={16} aria-hidden /> {draft.status === "confirmed" ? t("改完重新确认") : t("确认发布")}
            </button>
          )}
          <CopyButton text={plainText(content)} label={t("复制文案")} className="btn btn-soft" />
          <span className="draft-bar-gap" />
          <button type="button" className="icon-btn" disabled={busy !== null} onClick={remove} aria-label={t("删掉这份草稿")} title={t("删掉这份草稿")}>
            <Trash2 size={18} aria-hidden />
          </button>
        </div>
        {draft.status === "confirmed" && dirty && <p className="form-hint">{t("已经交给 Agent 的那一版不会跟着变；改完要重新确认，Agent 才会收到新的一版。")}</p>}
      </form>

      {asking && <ConfirmSheet platform={form.platform} dirty={dirty} busy={busy === "confirm" || busy === "save"} error={error} onConfirm={confirm} onClose={() => setAsking(false)} />}
    </div>
  );
}

function BackLink() {
  return (
    <Link to="/drafts" className="drafts-back">
      <ChevronLeft size={18} aria-hidden /> {t("全部草稿")}
    </Link>
  );
}

function Count({ n, max }: { n: number; max?: number }) {
  return <small className={max && n > max ? "draft-count draft-over" : "draft-count"}>{max ? `${n} / ${max}` : n}</small>;
}

function ConfirmSheet({ platform, dirty, busy, error, onConfirm, onClose }: { platform: Platform; dirty: boolean; busy: boolean; error: string | null; onConfirm: () => void; onClose: () => void }) {
  const ref = useSheet();
  return (
    <dialog ref={ref} className="sheet confirm-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
      <div className="sheet-body">
        <SheetHead title={t("确认发布到{p}？", { p: platformName(platform) })} onClose={onClose} />
        <p className="confirm-text">{t("确认之后，Aleph 会把这一版原样发给写它的 Agent，由它用自己的工具发布。发出去之后要撤回，得你自己到平台上删。")}</p>
        {dirty && <p className="form-hint">{t("还有没保存的修改，会先保存再发。")}</p>}
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <div className="sheet-actions">
          <button type="button" className="btn btn-soft" onClick={onClose} disabled={busy}>
            {t("再看看")}
          </button>
          <button type="button" className="btn btn-primary" onClick={onConfirm} disabled={busy}>
            {busy ? <LoaderCircle size={16} className="spin" aria-hidden /> : <Send size={16} aria-hidden />} {t("确认发布")}
          </button>
        </div>
      </div>
    </dialog>
  );
}
