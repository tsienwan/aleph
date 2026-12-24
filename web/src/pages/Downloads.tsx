import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { CloudDownload, TriangleAlert, X } from "lucide-react";
import { send, useGet } from "../api";
import type { DownloadsData, Task } from "../api";
import { Empty, Page, Pill, Section } from "../components/ui";
import { detailPath } from "../components/Cover";
import { humanSize } from "../files";
import { toast } from "../components/Sheet";
import { k, t } from "../i18n";
import { offlineSupported, remove, useSaved } from "../offline";

const stateLabel: Record<Task["state"], string> = {
  waiting: k("排队中"),
  running: k("下载中"),
  succeeded: k("已完成"),
  failed: k("失败"),
  canceled: k("已取消"),
};

// detail 是一个任务的小字：为什么失败，或者下了多少、多快。
function detail(x: Task): string {
  if (x.state === "failed" && x.error) return x.error;
  if (x.state === "running" && x.total_bytes > 0) return `${humanSize(x.done_bytes)} / ${humanSize(x.total_bytes)}${x.speed > 0 ? ` · ${humanSize(x.speed)}/s` : ""}`;
  return x.done_bytes > 0 ? humanSize(x.done_bytes) : "";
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
                  {s.state === "failed" ? t("没存完：{error}", { error: s.error ?? "" }) : humanSize(s.bytes)}
                </span>
                {s.state === "saving" && <progress value={frac} max={1} aria-label={t("保存进度")} />}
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

// Downloads 是下载页：上面是存在这台设备上的作品，下面是 Lumibox 的离线下载任务；
// 还有没结束的任务时每 3 秒刷新一次，页面在后台时不刷新。
export default function Downloads() {
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<DownloadsData>("/offline", rev);
  const active = data?.tasks.some((x) => x.state === "waiting" || x.state === "running") ?? false;
  const saved = useSaved();

  // 看过这一页，铃铛里“下载完成”的那几条就不用再提了
  useEffect(() => {
    send("POST", "/inbox/read", { what: "downloads" }).catch(() => null);
  }, []);

  useEffect(() => {
    if (!active) return;
    const id = window.setInterval(() => document.visibilityState === "visible" && setRev((n) => n + 1), 3000);
    return () => window.clearInterval(id);
  }, [active]);

  const cancel = async (id: number) => {
    try {
      await send("POST", `/offline/${id}/cancel`);
      setRev((n) => n + 1);
    } catch (err) {
      toast.error((err as Error).message);
    }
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
          {data.tasks.map((x) => {
            const live = x.state === "waiting" || x.state === "running";
            const frac = x.total_bytes > 0 ? x.done_bytes / x.total_bytes : 0;
            return (
              <div key={x.id} className={x.state === "running" && x.total_bytes > 0 ? "upload-row task-moving" : "upload-row"}>
                <span className="file-text task-text">
                  <strong>{x.title}</strong>
                  <span className="task-sub">
                    {x.agent && <span className="task-by">{t("Agent 加的")}</span>}
                    <span className={x.state === "failed" ? "task-info upload-error" : "task-info"}>{detail(x)}</span>
                  </span>
                  {x.state === "running" && x.total_bytes > 0 && <progress value={frac} max={1} aria-label={t("下载进度")} />}
                </span>
                <Pill ok={x.state === "succeeded"}>{t(stateLabel[x.state])}</Pill>
                {live && (
                  <button type="button" className="lib-remove" aria-label={t("取消")} title={t("取消")} onClick={() => cancel(x.id)}>
                    <X size={16} strokeWidth={2} aria-hidden />
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}
    </>
  );

  return (
    <Page title={t("下载任务")}>
      <SavedList />
      {saved.length > 0 && offlineSupported() ? <Section title={t("Lumibox 离线下载")}>{tasks}</Section> : tasks}
    </Page>
  );
}
