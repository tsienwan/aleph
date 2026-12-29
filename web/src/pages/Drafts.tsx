import { ArrowUpRight, ChevronRight, CircleCheck, FilePenLine, LoaderCircle, Send, Trash2, TriangleAlert } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { get, send } from "../api";
import { CopyButton } from "../components/Markdown";
import { Empty } from "../components/ui";
import { platformClass, platformLimits, platformName, plainText, splitTags, type Draft, type DraftContent, type DraftStatus, type Platform } from "../draft";
import { PlatformPicker } from "./drafts/PlatformPicker";
import { PageBack } from "../components/Back";
import { Sheet, ask, toast } from "../components/Sheet";
import { ago, t } from "../i18n";
import { ProjectList, ResumeProduction, type ProjectHead } from "./drafts/ResumeProduction";
import Production from "./drafts/Production";

// 创作中心：列表和编辑。草稿由 Agent 写、你来改；点“确认发布”之后，Aleph 才把这一版原样交回给写它的 Agent，
// 由它用自己的工具发布。Aleph 自己不碰任何平台的账号。

function statusName(s: DraftStatus): string {
  return s === "draft" ? t("待确认") : s === "confirmed" ? t("已交给 Agent") : t("已发布");
}

export default function Drafts() {
  const { id } = useParams();
  const [params] = useSearchParams();
  const project = params.get("project");
  const key = useLocation().key;
  if (id === "make") return project ? <ResumeProduction id={project} key={key} /> : <Production />;
  return id ? <Editor key={key} id={id} /> : <DraftList />;
}

function DraftList() {
  const [projects, setProjects] = useState<ProjectHead[]>([]);
  const [list, setList] = useState<Draft[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    get<{ drafts: Draft[]; projects?: ProjectHead[] }>("/drafts").then(
      (d) => { setProjects(d.projects ?? []); setList(d.drafts); },
      (e: Error) => setError(e.message),
    );
  }, []);

  // 按共用设计归组。即使一版已经发布，仍和同批待确认的版本放在一起。
  const batches = new Map<string, Draft[]>();
  for (const d of list ?? []) {
    if (!d.group) continue;
    const items = batches.get(d.group) ?? [];
    items.push(d);
    batches.set(d.group, items);
  }
  const groups = (["draft", "confirmed", "published"] as DraftStatus[]).map(s => ({
    s, items: (list ?? []).filter(d => !d.group && d.status === s),
  }));
  return (
    <div className="page drafts">
      <PageBack />
      <header className="page-head">
        <h1>{t("创作中心")}</h1>
        <Link className="btn btn-primary btn-sm" to="/drafts/make"><FilePenLine size={16} aria-hidden />{t("分工制作")}</Link>
      </header>
      <p className="page-lead">{t("Agent 写好的待发布内容。在这里改好、确认之后，才会交回给 Agent，由它用自己的工具发布。")}</p>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <ProjectList items={projects} />
      {list && list.length === 0 && !projects.length && (
        <Empty
          icon={FilePenLine}
          to="/agent"
          title={t("还没有保存的作品")}
          hint={t("告诉智能体要为哪个平台创作，保存的内容会出现在这里。")}
          action={t("去 Agent")}
        />
      )}
      {[...batches].map(([group, items]) => (
        <section key={group} className="drafts-group">
          <h2 className="set-label">{t("多平台创作")} <span>{items.length}</span></h2>
          <SavedItems items={items} grouped />
        </section>
      ))}
      {groups.filter(g => g.items.length > 0).map(g => (
        <section key={g.s} className="drafts-group">
          <h2 className="set-label">{statusName(g.s)} <span>{g.items.length}</span></h2>
          <SavedItems items={g.items} />
        </section>
      ))}
    </div>
  );
}

function SavedItems({ items, grouped }: { items: Draft[]; grouped?: boolean }) {
  return (
    <ul className="set-group drafts-list">
      {items.map((d) => (
        <li key={d.id}>
          <Link to={`/drafts/${encodeURIComponent(d.id)}`} className="draft-row">
            <span className={`draft-plat draft-${platformClass(d.platform)}`}>{platformName(d.platform)}</span>
            <span className="draft-row-text">
              <strong className="ellipsis">{d.title || firstLine(d.body)}</strong>
              <small className="ellipsis">{grouped ? statusName(d.status) : d.title ? firstLine(d.body) : ""}</small>
            </span>
            <span className="draft-row-time">{ago(d.updated)}</span>
            <ChevronRight size={18} className="set-chev" aria-hidden />
          </Link>
        </li>
      ))}
    </ul>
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
  const [conflict, setConflict] = useState(false);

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
        <PageBack />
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
  const limit = platformLimits(form.platform);
  const set = (p: Partial<Form>) => setForm({ ...form, ...p });

  const report = (e: unknown) => {
    if ((e as {code?: string}).code === "draft_changed") {
      setAsking(false);
      setConflict(true);
    }
    toast.error((e as Error).message);
  };

  const save = async (): Promise<Draft | null> => {
    setBusy("save");
    try {
      const r = await send<{ draft: Draft }>("PUT", `/drafts/${encodeURIComponent(id)}`, { ...content, ver: draft.ver });
      load(r.draft);
      return r.draft;
    } catch (e) {
      report(e);
      return null;
    } finally {
      setBusy(null);
    }
  };

  const confirm = async () => {
    const d = dirty ? await save() : draft;
    if (!d) return;
    setBusy("confirm");
    try {
      const r = await send<{ draft: Draft; chat: string }>("POST", `/drafts/${encodeURIComponent(id)}/confirm`, { ver: d.ver, again: d.status === "confirmed" });
      setAsking(false);
      navigate(`/agent?c=${encodeURIComponent(r.chat)}`);
    } catch (e) {
      report(e);
      setBusy(null);
    }
  };

  const markDone = async () => {
    setBusy("done");
    try {
      const r = await send<{ draft: Draft }>("POST", `/drafts/${encodeURIComponent(id)}/published`, { link: link.trim(), ver: draft.ver });
      load(r.draft);
    } catch (e) {
      report(e);
    }
    setBusy(null);
  };

  const remove = async () => {
    if (!(await ask(t("删掉这份作品？"), t("删除"), { danger: true }))) return;
    setBusy("delete");
    try {
      await send("DELETE", `/drafts/${encodeURIComponent(id)}?ver=${encodeURIComponent(draft.ver)}`);
      navigate("/drafts", { replace: true });
    } catch (e) {
      report(e);
      setBusy(null);
    }
  };

  return (
    <div className="page drafts drafts-edit">
      <PageBack />
      <header className="page-head">
        <h1>{t("编辑作品")}</h1>
        <span className={`draft-status draft-status-${draft.status}`}>{statusName(draft.status)}</span>
      </header>

      {conflict && <div className="draft-banner" role="alert">
        <p>{t("作品已在别处更新。打开最新版本会替换未保存的修改。")}
          <Link className="link" to={"/drafts/" + encodeURIComponent(id)}>{t("打开最新版本")}</Link>
        </p>
      </div>}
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
          {draft.group ? <div className="draft-group-target">
            <span className={"draft-plat draft-" + platformClass(form.platform)}>{platformName(form.platform)}</span>
            <span>{t("本次修改和确认仅对这个平台生效。")}</span>
          </div> : <PlatformPicker value={form.platform} onChange={platform => set({ platform })} />}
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
        <div className="draft-bar">
          {!locked && (
            <button type="submit" className="btn btn-soft" disabled={!dirty || busy !== null}>
              {busy === "save" && <LoaderCircle size={16} className="spin" aria-hidden />} {dirty ? t("保存") : t("已保存")}
            </button>
          )}
          {draft.status !== "published" && (
            <button type="button" className="btn btn-primary" disabled={busy !== null} onClick={() => setAsking(true)}>
              <Send size={16} aria-hidden /> {draft.status === "confirmed" ? t("重新确认") : t("确认发布")}
            </button>
          )}
          <CopyButton text={plainText(content)} label={t("复制文案")} className="btn btn-soft" />
          <span className="draft-bar-gap" />
          <button type="button" className="icon-btn" disabled={busy !== null} onClick={remove} aria-label={t("删掉这份作品")} title={t("删掉这份作品")}>
            <Trash2 size={18} aria-hidden />
          </button>
        </div>
        {draft.status === "confirmed" && dirty && <p className="form-hint">{t("已经交给 Agent 的那一版不会跟着变；改完要重新确认，Agent 才会收到新的一版。")}</p>}
      </form>

      {asking && <ConfirmSheet platform={form.platform} dirty={dirty} again={draft.status === "confirmed"} busy={busy === "confirm" || busy === "save"} onConfirm={confirm} onClose={() => setAsking(false)} />}
    </div>
  );
}

function Count({ n, max }: { n: number; max?: number }) {
  return <small className={max && n > max ? "draft-count draft-over" : "draft-count"}>{max ? `${n} / ${max}` : n}</small>;
}

function ConfirmSheet({ platform, dirty, again, busy, onConfirm, onClose }: { platform: Platform; dirty: boolean; again: boolean; busy: boolean; onConfirm: () => void; onClose: () => void }) {
  return (
    <Sheet title={t("确认发布到{p}？", { p: platformName(platform) })} narrow onClose={onClose}>
      {again && (
        <p className="sheet-warn">
          <TriangleAlert size={17} strokeWidth={1.9} aria-hidden />
          <span>{t("这份作品已经交给智能体一次了。请先到平台上检查，以免重复发布。")}</span>
        </p>
      )}
      <p className="ask-text">{t("确认之后，Aleph 会把这一版原样发给写它的 Agent，由它用自己的工具发布。发出去之后要撤回，得你自己到平台上删。")}</p>
      {dirty && <p className="form-hint">{t("还有没保存的修改，会先保存再发。")}</p>}
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" onClick={onClose} disabled={busy}>
          {t("再看看")}
        </button>
        <button type="button" className="btn btn-primary" onClick={onConfirm} disabled={busy}>
          {busy ? <LoaderCircle size={16} className="spin" aria-hidden /> : <Send size={16} aria-hidden />} {t("确认发布")}
        </button>
      </div>
    </Sheet>
  );
}
