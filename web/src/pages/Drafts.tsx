import { ArrowUpRight, ChevronRight, CircleCheck, FilePenLine, LoaderCircle, Send, Trash2, TriangleAlert } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { get, send } from "../api";
import { CopyButton } from "../components/Markdown";
import { Empty } from "../components/ui";
import { platformClass, platformLimits, platformName, plainText, splitTags, type Draft, type DraftContent, type DraftStatus, type Platform } from "../draft";
import { PublicationProgress } from "./drafts/PublicationProgress";
import { PublishSheet } from "./drafts/PublishSheet";
import { PlatformPicker } from "./drafts/PlatformPicker";
import { PageBack } from "../components/Back";
import { Sheet, ask, toast } from "../components/Sheet";
import { ago, t } from "../i18n";
import { ProjectList, ResumeProduction, type ProjectHead } from "./drafts/ResumeProduction";
import Production from "./drafts/Production";

// 发布面板默认让用户在官方页面操作。只有另外选择交给 Agent 并二次确认才向原对话发消息。

function statusName(s: DraftStatus): string {
  if(s==="submitting")return t("投稿待核对");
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
  const groups = (["draft", "submitting", "confirmed", "published"] as DraftStatus[]).map(s => ({
    s, items: (list ?? []).filter(d => !d.group && d.status === s),
  }));
  return (
    <div className="page drafts">
      <PageBack />
      <header className="page-head">
        <h1>{t("创作中心")}</h1>
        <Link className="btn btn-primary btn-sm" to="/drafts/make"><FilePenLine size={16} aria-hidden />{t("分工制作")}</Link>
      </header>
      <p className="page-lead">{t("核对成稿后，前往官方创作页发布，或交给有发布权限的 Agent。")}</p>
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
  const [busy, setBusy] = useState<"save" | "prepare" | "confirm" | "done" | "delete" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const [publishing, setPublishing] = useState(false);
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
  const locked = draft.status === "published" || draft.status === "submitting";
  const limit = platformLimits(form.platform);
  const set = (p: Partial<Form>) => setForm({ ...form, ...p });

  const report = (e: unknown) => {
    if ((e as {code?: string}).code === "draft_changed") {
      setAsking(false);
      setPublishing(false);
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

  // 打开发布面板前先保存或核对版本。打开平台、下载素材都不会改变发布状态。
  const prepare = async () => {
    if (dirty) {
      if (await save()) setPublishing(true);
      return;
    }
    setBusy("prepare");
    try {
      const result = await get<{ draft: Draft }>(`/drafts/${encodeURIComponent(id)}`);
      if (result.draft.ver !== draft.ver) {
        setConflict(true);
        return;
      }
      setPublishing(true);
    } catch (e) {
      report(e);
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

  const markDone = async (manualLink?: string) => {
    setBusy("done");
    try {
      const r = await send<{ draft: Draft }>("POST", `/drafts/${encodeURIComponent(id)}/published`, { link: manualLink ?? link.trim(), ver: draft.ver, manual: manualLink !== undefined });
      setPublishing(false);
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
      <PublicationProgress key={draft.ver} draft={draft} done={load} mark={()=>setPublishing(true)}/>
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
            <button type="button" className="btn btn-soft" disabled={busy !== null || dirty} onClick={() => void markDone()}>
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
        <fieldset disabled={locked || busy !== null} className="draft-fields">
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
            <textarea value={form.body} onChange={(e) => set({ body: e.target.value })} rows={7} maxLength={20000} />
          </label>
          <label className="draft-field">
            <span className="draft-label">{t("话题标签")}</span>
            <input value={form.tags} onChange={(e) => set({ tags: e.target.value })} placeholder={t("#露营 #秋天")} />
          </label>
          <label className="draft-field">
            <span className="draft-label">{t("配图地址")}</span>
            <textarea value={form.images} onChange={(e) => set({ images: e.target.value })} rows={3} placeholder="https://" spellCheck={false} />
            <small className="form-hint">{t("每行一个链接。在发布面板查看配图，再到平台上传。")}</small>
          </label>
        </fieldset>
        <div className="draft-bar">
          {!locked && (
            <button type="submit" className="btn btn-soft" disabled={!dirty || busy !== null}>
              {busy === "save" && <LoaderCircle size={16} className="spin" aria-hidden />} {dirty ? t("保存") : t("已保存")}
            </button>
          )}
          {!locked && (
            <button type="button" className="btn btn-primary" disabled={busy !== null || conflict} onClick={() => void prepare()}>
              {busy === "prepare" ? <LoaderCircle size={16} className="spin" aria-hidden /> : <Send size={16} aria-hidden />} {t("准备发布")}
            </button>
          )}
          <CopyButton text={plainText(content)} label={t("复制文案")} className="btn btn-soft" />
          <span className="draft-bar-gap" />
          <button type="button" className="icon-btn" disabled={busy !== null || draft.status==="submitting"} onClick={remove} aria-label={t("删掉这份作品")} title={t("删掉这份作品")}>
            <Trash2 size={18} aria-hidden />
          </button>
        </div>
        {draft.status === "confirmed" && dirty && <p className="form-hint">{t("已经交给 Agent 的那一版不会跟着变；改完要重新确认，Agent 才会收到新的一版。")}</p>}
      </form>

      {publishing && <PublishSheet draft={draft} busy={busy !== null} onClose={() => setPublishing(false)}
        onUpdate={d=>{setPublishing(false);load(d)}} onMark={(link) => void markDone(link)} onAgent={() => { setPublishing(false); setAsking(true); }} />}
      {asking && <ConfirmSheet platform={form.platform} dirty={dirty} again={draft.status === "confirmed"} busy={busy === "confirm" || busy === "save"} onConfirm={confirm} onClose={() => { setAsking(false); setPublishing(true); }} />}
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
      <p className="ask-text">{t("确认后将把这版作品交给原对话的 Agent 发布。请先确认它已获授权并选对账号。它无法使用你浏览器里的登录状态。")}</p>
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
