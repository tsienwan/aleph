import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { ChevronRight, CloudDownload, Pause, Play, Trash2, TriangleAlert, X } from "lucide-react";
import { get, send } from "../api";
import type { DownloadsData, Task } from "../api";
import { Empty, Page, Pill, Section } from "../components/ui";
import { detailPath } from "../components/Cover";
import { filesLink, humanSize, join } from "../files";
import { breakable } from "../components/SaveSheet";
import { Sheet, ask, toast } from "../components/Sheet";
import { k, t } from "../i18n";
import { useNetRev } from "../net";
import { offlineSupported, remove, useSaved } from "../offline";
import { ResourceRequests } from "./downloads/ResourceRequests";
import { FollowEntry, Follows } from "./downloads/Follows";
import { announceReview } from "./downloads/reviewFeed";

const stateLabel: Record<Task["state"], string> = {
  waiting: k("排队中"),
  running: k("下载中"),
  paused: k("已暂停"),
  succeeded: k("已完成"),
  failed: k("失败"),
  canceled: k("已取消"),
};

// 取消后本地文件可能已经清空，下载工具里的任务却还在。
const cleanupWarning = (x: Task) => x.state === "canceled" && !!x.error;
const dropLabel = (x: Task) => (cleanupWarning(x) || x.kept ? t("删除并清理") : t("删除记录"));
const activeTask = (x: Task) => x.state === "waiting" || x.state === "running" || x.state === "paused";
type TaskAction = "pause" | "resume" | "cancel" | "retry" | "delete";

// detail 是一个任务的小字：下了多少、多快；没存完的写存好了几个、还差几个，全没存成的写 Lumibox 给的原因。
function detail(x: Task): string {
  if (cleanupWarning(x)) return x.error;
  if (x.state === "failed") return x.done_items > 0 && x.total_items > x.done_items ? t("存好了 {n} 个，还有 {m} 个没存进去。", { n: x.done_items, m: x.total_items - x.done_items }) : x.error;
  if (activeTask(x) && x.total_bytes > 0) return `${humanSize(x.done_bytes)} / ${humanSize(x.total_bytes)}${x.state === "running" && x.speed > 0 ? ` · ${humanSize(x.speed)}/s` : ""}`;
  return x.done_bytes > 0 ? humanSize(x.done_bytes) : "";
}

const placeOf = (x: Task) => (x.saved ? (x.saved.folder ? join(x.saved.dst, x.saved.folder) : x.saved.dst) : "");

// 失败、还有文件或还没清理干净的，点开能重试或删除。
const stuck = (x: Task) => x.state === "failed" || (x.state === "canceled" && !!x.kept) || cleanupWarning(x);

// TaskRow 是一个下载任务。下完的整行能点：媒体库里打得开的到它的详情页，别的到文件页那个目录。
function TaskRow({ x, busy, onAct, onOpen }: { x: Task; busy: boolean; onAct: (action: TaskAction) => void; onOpen: () => void }) {
  const live = activeTask(x);
  const moving = live && x.total_bytes > 0;
  const place = placeOf(x);
  const info = detail(x);
  const text = (
    <span className="file-text task-text">
      <strong>{breakable(x.title)}</strong>
      <span className="task-sub">
        {x.agent && <span className="task-by">{t("Agent 加的")}</span>}
        <span className={x.state === "failed" || cleanupWarning(x) ? "task-info upload-error" : "task-info"}>{info}</span>
      </span>
      {place && <span>{x.state === "succeeded" ? t("存在 {path}", { path: breakable(place) }) : t("存到 {path}", { path: breakable(place) })}</span>}
      {!live && !!x.kept && <span>{t("没存进去的还占着 Lumibox {size}", { size: humanSize(x.kept) })}</span>}
      {moving && <progress value={x.done_bytes / x.total_bytes} max={1} aria-label={t("下载进度")} />}
    </span>
  );
  const pill = <Pill ok={x.state === "succeeded"}>{t(stateLabel[x.state])}</Pill>;
  const work = x.saved?.work;
  const control = (action: TaskAction, label: string, Icon: typeof Pause) => {
    const playback = action === "pause" || action === "resume";
    return (
      <button type="button" className="task-control" data-action={action} disabled={busy} title={label} aria-label={label} onClick={() => onAct(action)}>
        {playback ? (
          <span className="task-glyph"><Icon size={18} fill="currentColor" strokeWidth={0} aria-hidden /></span>
        ) : (
          <Icon size={18} strokeWidth={1.8} aria-hidden />
        )}
      </button>
    );
  };
  return (
    <div className={moving && x.state === "running" ? "upload-row task-moving" : "upload-row"}>
      {x.state === "succeeded" && x.saved ? (
        <Link className="task-tap" to={work ? detailPath({ kind: work.kind, id: work.name, dir: work.dir }) : filesLink(place)}>
          {text}
          <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />
        </Link>
      ) : stuck(x) ? (
        <button type="button" className="task-tap" aria-haspopup="dialog" onClick={onOpen}>
          {text}
          {cleanupWarning(x) && <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />}
        </button>
      ) : (
        text
      )}
      {x.state === "failed" ? (
        <button type="button" className="btn btn-soft" disabled={busy} onClick={() => onAct("retry")}>
          {t("重试")}
        </button>
      ) : (
        pill
      )}
      <span className="task-controls">
        {x.state === "paused" ? control("resume", t("继续下载"), Play) : live && x.can_pause && control("pause", t("暂停下载"), Pause)}
        {live ? control("cancel", t("取消下载"), X) : control("delete", dropLabel(x), Trash2)}
      </span>
    </div>
  );
}

// TaskSheet 是没存成的任务点开以后：为什么、下好的还在不在，重试还是不要了。
function TaskSheet({ x, busy, onRetry, onDrop, onClose }: { x: Task; busy: boolean; onRetry: () => void; onDrop: () => void; onClose: () => void }) {
  const some = x.state === "failed" && x.done_items > 0 && x.total_items > x.done_items;
  return (
    <Sheet title={x.title} narrow onClose={onClose}>
      <div className="task-why">
        {some && <p>{detail(x)}</p>}
        {x.error && <p className={some ? undefined : "task-bad"}>{x.error}</p>}
        {!!x.kept && (
          <>
            <p>{t("下好的还留在 Lumibox 那边，修好以后点“重试”就接着存，不用重新下。")}</p>
            <p className="form-hint">{t("没存进去的还占着 Lumibox {size}", { size: humanSize(x.kept) })}</p>
          </>
        )}
      </div>
      <div className="sheet-actions task-acts">
        <button type="button" className="btn btn-soft" disabled={busy} onClick={onDrop}>
          {dropLabel(x)}
        </button>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={onRetry}>
          {t("重试")}
        </button>
      </div>
    </Sheet>
  );
}

// SavedList 是存在这台设备上的作品：没网时也能点开看。
function SavedList() {
  const saved = useSaved();
  const [usage, setUsage] = useState<{ used: number; quota: number } | null>(null);
  useEffect(() => {
    navigator.storage
      ?.estimate?.()
      .then((e) => setUsage({ used: e.usage ?? 0, quota: e.quota ?? 0 }))
      .catch(() => null);
  }, [saved]);
  if (!offlineSupported() || saved.length === 0) return null;
  return (
    <Section title={t("存在这台设备上")} aside={usage && usage.quota > 0 ? t("已用 {used}，还能存约 {free}", { used: humanSize(usage.used), free: humanSize(Math.max(0, usage.quota - usage.used)) }) : undefined}>
      <div className="card list">
        {saved.map((s) => {
          const frac = s.total > 0 ? s.done / s.total : 0;
          return (
            <div key={s.key} className="upload-row">
              <Link className="file-text" to={detailPath({ kind: s.kind, id: s.name, dir: s.dir })}>
                <strong className="ellipsis">{s.title}</strong>
                <span className={s.state === "failed" ? "upload-error ellipsis" : "ellipsis"}>
                  {s.state === "saving" && s.kind === "comic" && s.total > 0 && t("{done} / {total} 页", { done: s.done, total: s.total }) + " · "}
                  {s.state === "failed" ? t("没存完：{error}", { error: s.error ?? "" }) : humanSize(s.bytes)}
                </span>
                {s.state === "saving" && <progress value={s.total > 0 && (s.kind === "comic" || s.parts > 1) ? frac : undefined} max={1} aria-label={t("保存进度")} />}
              </Link>
              <Pill ok={s.state === "done"}>{s.state === "done" ? t("已存好") : s.state === "saving" ? t("正在存") : t("失败")}</Pill>
              <button type="button" className="lib-remove" aria-label={t("从本机删掉")} title={t("从本机删掉")} onClick={() => remove(s.key)}>
                <X size={16} strokeWidth={2} aria-hidden />
              </button>
            </div>
          );
        })}
      </div>
      <p className="form-hint">{t("存到本机的内容只在这台设备的浏览器里，没网时也能看；退出登录时一起删掉。")}</p>
    </Section>
  );
}

// 自动保存、其他设备快速审批都可能没有可观察的待确认阶段。空闲时也要定期核对任务。
// 上次读取结束后再计时，避免慢连接被反复打断。操作后立即重读，丢弃操作之前的回包。
function useDownloadTasks() {
  const net = useNetRev();
  const [rev, setRev] = useState(0);
  const [data, setData] = useState<DownloadsData | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const ctl = new AbortController();
    let timer = 0;
    let reading = false;
    const visible = () => document.visibilityState === "visible";
    const load = async () => {
      window.clearTimeout(timer);
      if (reading || !visible()) return;
      reading = true;
      let ms = 10000;
      try {
        const next = await get<DownloadsData>("/offline", ctl.signal);
        if (ctl.signal.aborted) return;
        setData(next);
        setError("");
        if (next.tasks.some(activeTask)) ms = 3000;
      } catch (e) {
        if (!ctl.signal.aborted) setError((e as Error).message);
      } finally {
        reading = false;
        if (!ctl.signal.aborted && visible()) timer = window.setTimeout(load, ms);
      }
    };
    void load();
    window.addEventListener("focus", load);
    document.addEventListener("visibilitychange", load);
    return () => {
      ctl.abort();
      window.clearTimeout(timer);
      window.removeEventListener("focus", load);
      document.removeEventListener("visibilitychange", load);
    };
  }, [net, rev]);
  return { data, error, refresh: () => setRev((n) => n + 1) };
}

export default function Downloads() {
  const [query] = useSearchParams();
  return query.get("follows") === "1" ? <Follows /> : <Tasks reviewing={query.get("review") === "1"} />;
}

// 订阅和任务列表分开，查看订阅时不把下载完成的提醒标记为已读。
function Tasks({ reviewing }: { reviewing: boolean }) {
  const { data, error, refresh } = useDownloadTasks();
  const saved = useSaved();

  // 看过这一页，铃铛里“下载完成”的那几条就不用再提了
  useEffect(() => {
    send("POST", "/inbox/read", { what: "downloads" }).catch(() => null);
  }, []);

  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const picked = open === null ? undefined : data?.tasks.find((x) => x.ref === open && stuck(x));

  // act 做一件事再刷新；做成了但有要留神的（比如下载工具里的没删掉）也说一声
  const act = async (x: Task, action: TaskAction) => {
    if (busy) return;
    if (action === "delete") {
      const message = cleanupWarning(x)
        ? t("会从列表里删除这条任务，再尝试清理下载工具里的任务和临时文件。已经存好的不动。")
        : x.kept ? t("会删掉还没存进去的那些，已经存好的不动。") : t("从列表里去掉这一条，已经存好的不动。");
      if (!await ask(message, dropLabel(x), { danger: true })) return;
    }
    if (action === "cancel" && !await ask(t("取消后会清理下载进度，已经保存的文件不受影响。"), t("取消下载"), { danger: true })) return;
    setBusy(true);
    try {
      const path = `/offline/${x.id}${action === "delete" ? "" : "/" + action}?ref=${encodeURIComponent(x.ref)}`;
      const r = await send<{ warning?: string }>(action === "delete" ? "DELETE" : "POST", path);
      if (r?.warning) toast.error(r.warning);
      setOpen(null);
    } catch (err) {
      toast.error((err as Error).message);
    }
    setBusy(false);
    announceReview();
  };

  const tasks = (
    <>
      {error && (
        <div className="card card-note card-note-icon alert" role="alert">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>{error}</span>
        </div>
      )}
      {data?.state === "disconnected" && <Empty icon={CloudDownload} title={t("还没有连接 Lumibox")} hint={t("在设置里填上 Lumibox 的地址和一个 API 令牌，就能让它离线下载。")} />}
      {data && data.state !== "disconnected" && data.tasks.length === 0 && (
        <Empty icon={CloudDownload} title={t("还没有下载任务")} hint={t("在搜索框里粘贴网址或磁力链，就能让 Lumibox 离线下载。")} to="/search" action={t("去粘贴链接")} />
      )}
      {data && data.tasks.length > 0 && (
        <div className="card list">
          {data.tasks.map((x) => (
            <TaskRow key={x.id} x={x} busy={busy} onAct={(action) => act(x, action)} onOpen={() => setOpen(x.ref)} />
          ))}
        </div>
      )}
    </>
  );

  return (
    <Page title={t("下载任务")}>
      <div className={reviewing ? undefined : "download-entries"}>
        <ResourceRequests onChange={refresh} />
        {!reviewing && <FollowEntry />}
      </div>
      <SavedList />
      {saved.length > 0 && offlineSupported() ? <Section title={t("Lumibox 离线下载")}>{tasks}</Section> : tasks}
      {picked && <TaskSheet x={picked} busy={busy} onRetry={() => act(picked, "retry")} onDrop={() => act(picked, "delete")} onClose={() => setOpen(null)} />}
    </Page>
  );
}
