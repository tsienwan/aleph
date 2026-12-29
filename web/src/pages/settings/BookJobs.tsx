import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Check, Clock3, LoaderCircle, TriangleAlert } from "lucide-react";
import { get } from "../../api";
import { canImportBookInstead, canRenewBookCookie } from "../../bookAddress";
import { humanSize } from "../../files";
import { t, tError } from "../../i18n";
import { ErrorLine } from "./parts";

interface Job {
  id: string;
  source_id: string;
  revision: string;
  name: string;
  state: "waiting" | "running" | "done" | "failed";
  bytes: number;
  total: number;
  code?: string;
  reused?: boolean;
}

export function BookJobs({ refresh, onSaved, onRenew, onWebsite }: { onWebsite?: (id: string, revision: string) => void; onRenew?: (id:string, revision:string) => void; refresh?: string; onSaved?: () => void }) {
  const [jobs, setJobs] = useState<Job[]>([]);
  const [error, setError] = useState("");
  const [again, setAgain] = useState(0);
  const notified = useRef(new Set<string>());
  const saved = useEffectEvent(() => onSaved?.());
  useEffect(() => {
    const controller = new AbortController();
    let timer: number | undefined;
    async function update() {
      try {
        const list = await get<Job[]>("/books/jobs", controller.signal);
        if (controller.signal.aborted) return;
        setJobs(list);
        setError("");
        let changed = false;
        for (const job of list) {
          if (job.state !== "done" || notified.current.has(job.id)) continue;
          notified.current.add(job.id);
          if (job.id === refresh || again > 0 || timer !== undefined) changed = true;
        }
        if (changed) saved();
        if (list.some(j => j.state === "running" || j.state === "waiting")) timer = window.setTimeout(update, 1800);
      } catch (e) {
        if (!controller.signal.aborted) { setJobs([]); setError((e as Error).message); }
      }
    }
    void update();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [refresh, again]);
  if (error) return <div><ErrorLine error={error}/><button type="button" className="link" onClick={() => setAgain(n => n + 1)}>{t("重试")}</button></div>;
  if (!jobs.length) return null;
  const active = jobs.filter(j => j.state === "running" || j.state === "waiting");
  return <details className="book-queue" key={refresh} open={!!refresh}>
    <summary>{t("图书保存进度")} · {active.length ? t("进行中") : jobs.length}</summary>
    <div className="book-queue-list">
      {jobs.map(j => <div className="book-queue-row" key={j.id}>
        {j.state === "waiting" ? <Clock3/> : j.state === "running" ? <LoaderCircle className="spin"/> : j.state === "failed" ? <TriangleAlert/> : <Check/>}
        <div><bdi>{j.name}</bdi><small>{j.state === "failed" ? tError(j.code || "", t("保存失败")) :
          j.state === "done" ? j.reused ? t("已复用相同文件") : t("已保存") :
            j.state === "waiting" ? t("排队中") : j.total > 0 && j.bytes >= j.total ? t("正在校验并保存…") :
              [humanSize(j.bytes), j.total > 0 && humanSize(j.total)].filter(Boolean).join(" / ")}</small>
          {onWebsite && canImportBookInstead(j.code) &&
            <button className="link" type="button" onClick={() => onWebsite(j.source_id, j.revision)}>{t("在原站获取")}</button>}
          {onRenew && canRenewBookCookie(j.code) &&
            <button className="link" type="button" onClick={() => onRenew(j.source_id, j.revision)}>{t("更新 Cookie")}</button>}
        </div>
      </div>)}
    </div>
  </details>;
}
