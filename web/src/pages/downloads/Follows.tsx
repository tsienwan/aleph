import { Bell, BellPlus, ChevronDown, ChevronLeft, ChevronRight, CircleAlert, CloudDownload, Inbox, LoaderCircle, Pause, Pencil, Play, RefreshCw, ShieldCheck, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { send, useGet } from "../../api";
import { Loading } from "../../components/Loading";
import { SaveSheet, breakable, type SaveItem } from "../../components/SaveSheet";
import { ask, toast } from "../../components/Sheet";
import { Page } from "../../components/ui";
import { humanSize } from "../../files";
import { ago, k, t } from "../../i18n";
import { reviewPath } from "../../resourceAccess";
import { Switch } from "../settings/parts";
import { FollowEditor, FollowSetup } from "./FollowButton";
import { bindingWarning, followApi, followFilters, followsApi, followsPath, grantLabel, localLabel, namingSummary, type Follow, type FollowGrant, type FollowResult, type FollowsData } from "./followData";
import { announceReview, useReviewFeed } from "./reviewFeed";

export function FollowEntry() {
  const { items, error } = useReviewFeed<Follow>(followsApi, false, () => 20000);
  const count = items?.filter((x) => x.unread).length;
  return <Link className="card review-entry" to={followsPath}>
    <Bell size={20} aria-hidden />
    <span aria-live="polite">{count ? t("资源订阅 · {n} 项有更新", { n: count }) : t("资源订阅")}</span>
    {error && <CircleAlert size={18} aria-label={error} />}
    <ChevronRight size={18} aria-hidden />
  </Link>;
}

const states = {
  new: k("等待检查"), ok: k("已检查"), empty: k("暂无新资源"), failed: k("检查失败"),
  sent: k("已交给 Lumibox"), review: k("待确认"), unavailable: k("服务不可用"), limited: k("已达限额，稍后再试"), uncertain: k("待核对"),
};

function followStatus(x: Follow) {
  if (x.stale) return t("已失效");
  if (x.paused) return t("已暂停");
  if (x.busy) return t("正在检查…");
  return x.unread && x.status === "ok" ? t("有新资源") : t(states[x.status]);
}

function facts(r: FollowResult) {
  return [r.size > 0 && humanSize(r.size), t("{n} 人做种", { n: r.seeders }), r.source].filter(Boolean).join(" · ");
}

type Action = "check" | "pause" | "resume" | "delete" | "pick" | "dismiss";
type Pick = { request: true } | { item: FollowResult & { recommended?: string }; tidy: SaveItem["tidy"] };
type Preview = { item: SaveItem; saved: () => void };

function FollowCard({ item: x, data, refresh, edit, preview }: {
  item: Follow; data: FollowsData; refresh: () => void; edit: () => void; preview: (value: Preview) => void;
}) {
  const navigate = useNavigate();
  const [working, setWorking] = useState<Action | null>(null);
  const lock = useRef(false);
  const [opened, setOpened] = useState<number | null>(null);
  const grant = data.grants?.find((g) => g.id === x.grant);
  const who = !x.grant ? localLabel() : grant ? grantLabel(grant) : t("已失效");
  const warning = x.stale || ["failed", "unavailable", "limited", "uncertain"].includes(x.status);
  const results = !x.paused && !x.stale ? x.results ?? [] : [];
  const open = opened === x.checked;
  const busy = x.busy || !!working;
  const checking = x.busy || working === "check";
  const next = !x.paused && !x.stale && !checking && x.next > 0;
  const expand = () => {
    setOpened(open ? null : x.checked);
    if (!open && x.unread) {
      send("POST", followApi(x) + "/read", { rev: x.rev, checked: x.checked }).then(() => {
        announceReview();
        refresh();
      }, (err: Error) => toast.error(err.message));
    }
  };
  const act = async (action: Action, result?: string) => {
    if (lock.current) return;
    if (action === "delete" && !await ask(t("删除“{name}”的订阅？已提交的下载不会取消。", { name: x.title }), t("删除"), { danger: true })) return;
    lock.current = true;
    setWorking(action);
    try {
      const reply = await send<Pick>("POST", followApi(x) + "/" + action, { rev: x.rev, result });
      if (action === "pick") {
        if ("request" in reply) {
          announceReview();
          navigate(reviewPath);
        } else {
          // 本人确认可以在预览里改目录或取消。只有真的提交下载后才忽略这条候选。
          const { id, title, guess, recommended } = reply.item;
          preview({
            item: { id, title, guess, recommended: recommended || x.folder, tidy: reply.tidy, facts: facts(reply.item), fromFollow: true },
            saved: () => void act("dismiss", result),
          });
        }
      } else if (action !== "check") announceReview();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      lock.current = false;
      setWorking(null);
      refresh();
    }
  };
  return <article className="card follow-card">
    <header>
      <h2><bdi>{breakable(x.title)}</bdi></h2>
      <span className={warning ? "follow-status alert-text" : "follow-status"} role="status">
        {checking ? <LoaderCircle className="spin" size={15} aria-hidden /> : warning ? <CircleAlert size={15} aria-hidden /> : x.unread && <Bell size={15} aria-hidden />}
        {checking ? t("正在检查…") : followStatus(x)}
      </span>
    </header>
    <div className="follow-meta">
      <p><bdi>{followFilters(x)}</bdi> · {t("每 {n} 小时", { n: x.interval })}</p>
      <p><bdi>{who}</bdi> · {x.auto ? t("自动保存") : t("提醒我确认")} · <bdi>{breakable(x.folder)}</bdi></p>
      {x.save_title && <p>{t("保存命名")} · <bdi>{namingSummary(x)}</bdi></p>}
      <p className="follow-times">
        {x.checked > 0 && <span>{t("上次检查 {time}", { time: ago(x.checked) })}</span>}
        {next && <span>{t("下次检查（本机时间）{time}", {
          time: new Intl.DateTimeFormat(document.documentElement.lang, { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }).format(x.next * 1000),
        })}</span>}
      </p>
      {x.stale && <p className="alert-text">{bindingWarning()}</p>}
      {x.status === "uncertain" && <p className="alert-text">{t("Lumibox 可能已经收到请求。请先核对下载任务，避免重复下载。")}</p>}
      {(x.status === "uncertain" || x.status === "sent") && <Link className="link" to="/downloads">{t("看下载任务")}<ChevronRight size={16} aria-hidden /></Link>}
      {x.status === "review" && !x.stale && <Link className="link" to={reviewPath}>{t("保存请求")}<ChevronRight size={16} aria-hidden /></Link>}
    </div>
    <div className="follow-tools">
      {!x.stale && !x.paused && <button type="button" disabled={busy || !data.ready} onClick={() => act("check")}>
        <RefreshCw size={16} aria-hidden />{t("立即检查")}
      </button>}
      {!x.stale && <button type="button" disabled={!!working || (x.paused && busy)} onClick={() => act(x.paused ? "resume" : "pause")}>
        {x.paused ? <Play size={16} aria-hidden /> : <Pause size={16} aria-hidden />}{x.paused ? t("继续追更") : t("暂停")}
      </button>}
      <button type="button" disabled={busy} aria-haspopup="dialog" onClick={edit}><Pencil size={16} aria-hidden />{t("编辑")}</button>
      <button type="button" disabled={!!working} className="follow-remove" title={t("删除")} aria-label={t("删除")} onClick={() => act("delete")}><Trash2 size={17} aria-hidden /></button>
    </div>
    {results.length > 0 && <>
      <button type="button" className="follow-toggle" aria-expanded={open} onClick={expand}>
        {t("查看资源 · {n}", { n: results.length })}<ChevronDown size={17} aria-hidden />
      </button>
      {open && results.map((r) => <div className="follow-result" key={r.id}>
        <button type="button" className="follow-pick" disabled={busy || !data.ready} onClick={() => act("pick", r.id)} aria-haspopup={x.grant ? undefined : "dialog"}>
          <span className="resource-pick-summary">
            <strong><bdi>{breakable(r.title)}</bdi></strong>
            <span>{facts(r)}</span>
          </span>
          <span>{x.grant ? <><Inbox size={17} aria-hidden />{t("请求保存")}</> : <><CloudDownload size={17} aria-hidden />{t("下载")}</>}</span>
        </button>
        <button type="button" disabled={busy} onClick={() => act("dismiss", r.id)}>{t("忽略")}</button>
      </div>)}
    </>}
  </article>;
}

// 免确认创建订阅和自动保存是两项授权。这里仅列出已经允许自动保存的助手。
function ChatPermissions({ data, disabled, refresh }: { data: FollowsData; disabled: boolean; refresh: () => void }) {
  const grants = data.grants?.filter((g) => g.mode === "auto") ?? [];
  const [busy, setBusy] = useState("");
  const [submitted, setSubmitted] = useState<FollowsData | null>(null);
  const update = async (g: FollowGrant, enabled: boolean) => {
    if (busy || disabled || submitted === data) return;
    setBusy(g.id);
    try {
      await send("POST", followsApi + "/permission", { grant: g.id, scope: g.scope, enabled });
      setSubmitted(data);
      toast.ok(t("已保存"));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy("");
      refresh();
    }
  };
  if (!grants.length) return null;
  return <details className="card follow-permissions">
    <summary><ShieldCheck size={18} aria-hidden />{t("对话追更授权")}<ChevronDown size={16} aria-hidden /></summary>
    <p className="form-hint">{t("只有你直接要求该助手自动追更，且能确定唯一目录和起始集时，才会免确认创建订阅。委派给其他助手时仍需确认。")}</p>
    {grants.map((g) => <div key={g.id} className="follow-mode" aria-busy={busy === g.id}>
      <div><strong><bdi>{grantLabel(g)}</bdi></strong><p className="form-hint">{t("允许免确认创建订阅")}</p></div>
      <Switch label={grantLabel(g)} on={!!g.chat_auto} disabled={disabled || !!busy || submitted === data} onChange={(v) => update(g, v)} />
    </div>)}
    <p className="form-hint">{t("关闭后，已有订阅仍会继续。")}</p>
  </details>;
}

// 打开编辑器后保留当时的授权和订阅版本。检查完成前短轮询，切到后台就停。
export function Follows() {
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<FollowsData>(followsApi, rev);
  const [editing, setEditing] = useState<{ data: FollowsData; item?: Follow } | null>(null);
  const [preview, setPreview] = useState<Preview | null>(null);
  const refresh = () => setRev((n) => n + 1);
  const items = data?.items ?? [];
  useEffect(() => {
    const visible = () => { if (document.visibilityState === "visible") refresh(); };
    document.addEventListener("visibilitychange", visible);
    const now = Date.now() / 1000;
    const checking = data?.items?.some((x) => x.busy || (!x.paused && !x.stale && (x.status === "new" || x.next <= now && x.next > now - 60)));
    const timer = window.setTimeout(visible, checking ? 1600 : 15000);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [data, error]);
  return <Page title={t("资源订阅")}>
    <div className="follow-nav">
      <Link className="link" to="/downloads"><ChevronLeft size={17} aria-hidden />{t("下载任务")}</Link>
      {data?.ready && <button type="button" className="btn btn-primary" aria-haspopup="dialog" onClick={() => setEditing({ data })}>
        <BellPlus size={17} aria-hidden />{t("新建订阅")}
      </button>}
    </div>
    {error && <p role="alert" className="form-error">{error} <button type="button" className="link" onClick={refresh}>{t("重试")}</button></p>}
    {!data && !error && <Loading />}
    {data && !data.ready && <div className="card card-note"><FollowSetup /></div>}
    {data?.ready && <ChatPermissions data={data} disabled={!!error} refresh={refresh} />}
    {data?.ready && !items.length && <div className="empty">
      <Bell size={34} strokeWidth={1.5} aria-hidden />
      <strong>{t("还没有订阅")}</strong>
      <p>{t("订阅作品后，Aleph 会定期搜索新资源，找到后等你确认。")}</p>
      <Link className="btn btn-soft" to="/search?in=web">{t("搜索")}</Link>
    </div>}
    {data && items.map((item) => <FollowCard key={item.id} item={item} data={data} refresh={refresh}
      edit={() => setEditing({ data, item })} preview={setPreview} />)}
    {editing && <FollowEditor item={editing.item} snapshot={editing.data} onClose={() => setEditing(null)} onSaved={() => {
      toast.ok(editing.item ? t("已保存") : t("已订阅"));
      announceReview();
      setEditing(null);
      refresh();
    }} />}
    {preview && <SaveSheet item={preview.item} onClose={() => setPreview(null)} onSaved={() => {
      setPreview(null);
      preview.saved();
    }} />}
  </Page>;
}
