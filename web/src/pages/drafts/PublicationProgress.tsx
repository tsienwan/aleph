import { CircleCheck, LoaderCircle, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send } from "../../api";
import { ask, toast } from "../../components/Sheet";
import { creatorSites, hasCreatorPage } from "../../creatorSites";
import { type Draft } from "../../draft";
import { t } from "../../i18n";
import { controlJob, jobPath, localCreator, resultText, viewJob, type Progress } from "../../publication";
import { CreatorBrowser } from "./CreatorBrowser";

function label(phase: string) {
  switch (phase) {
    case "verify":
      return t("等待平台验证");
    case "upload":
      return t("正在向平台上传素材…");
    case "write":
      return t("等待上传完成并核对图文…");
    case "submit":
      return t("正在提交…");
    case "receipt":
      return t("等待平台回执…");
    default:
      return t("正在准备…");
  }
}

export function PublicationProgress({ draft, done, mark }: { draft: Draft; done: (v: Draft) => void; mark: () => void }) {
  const [data, setData] = useState<Progress | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const update = useRef(done);
  useEffect(() => {
    update.current = done;
  }, [done]);
  useEffect(() => {
    if (draft.status !== "submitting") return;
    let live = true,
      timer = 0;
    const poll = async () => {
      try {
        const current = await viewJob(draft.id);
        if (!live) return;
        if (current.draft.ver !== draft.ver) {
          update.current(current.draft);
          return;
        }
        setData(current);
        setError("");
        if (!current.phase) return;
      } catch (e) {
        if (live) setError((e as Error).message);
      }
      if (live) timer = window.setTimeout(() => void poll(), 1500);
    };
    void poll();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [draft.id, draft.ver, draft.status]);
  if (draft.status === "draft" && draft.delivery)
    return (
      <div className="draft-banner">
        <p>{resultText(draft.delivery.result)}</p>
      </div>
    );
  if (draft.status !== "submitting") return null;
  const change = async (action: "cancel" | "unlock") => {
    if (action === "unlock" && !(await ask(t("已在平台确认没有提交成功？解锁后才能重新投稿。"), t("确认未发布")))) return;
    setBusy(true);
    try {
      if (action === "cancel" && data?.job) await controlJob(draft.id, data.job, "cancel");
      else if (action === "unlock") {
        const result = await send<{ draft: Draft }>("POST", jobPath(draft.id) + "/control", { action, ver: draft.ver });
        done(result.draft);
      }
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const p = data?.phase;
  return (
    <section className="draft-banner creator-watch" aria-live="polite">
      <div className="publish-line">
        <strong>{draft.delivery?.account}</strong>
        {hasCreatorPage(draft.platform) && (
          <a className="link" href={creatorSites[draft.platform].home} target="_blank" rel="noopener noreferrer">
            {t("前往创作页核对")}
          </a>
        )}
      </div>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      {data &&
        (!p ? (
          <>
            <p>
              <TriangleAlert size={16} /> {t("没有收到明确回执。请先核对平台记录，Aleph 不会自动重发。")}
            </p>
            <div className="draft-done">
              <button type="button" className="btn btn-soft" disabled={busy} onClick={() => void change("unlock")}>
                {t("确认未发布")}
              </button>
              <button type="button" className="btn btn-primary" disabled={busy} onClick={mark}>
                <CircleCheck size={16} />
                {t("我已在平台发布")}
              </button>
            </div>
          </>
        ) : (
          <>
            <div className="publish-line">
              <span>
                <LoaderCircle size={15} className="spin" /> {label(p)}
              </span>
              {data.job && !data.submitted && p !== "submit" && p !== "receipt" && (
                <button type="button" className="link" disabled={busy} onClick={() => void change("cancel")}>
                  {t("取消投稿")}
                </button>
              )}
            </div>
            {p === "verify" &&
              data.job &&
              (draft.delivery?.provider === "vps" ? (
                <CreatorBrowser provider="vps" platform={draft.platform} profile={draft.delivery?.profile} verification />
              ) : (
                <button type="button" className="link" onClick={() => void localCreator("focus", draft.platform)}>
                  {t("打开创作页")}
                </button>
              ))}
          </>
        ))}
    </section>
  );
}
