import { useEffect, useRef, useState } from "react";
import { authChanged, get, send, useGet, type ChatView } from "../../api";
import { t } from "../../i18n";
import { freshProject, inputProblem, stageReply, stages, type Dispatch, type Maker, type Project } from "./stages";

// 仅在本页签内存里保留进度。返回页面后只在用户点继续时才恢复，额外对话不会被转交。
let suspended: Project | undefined;
window.addEventListener(authChanged, () => { suspended = undefined; });

function delay(signal: AbortSignal) {
  return new Promise<void>(resolve => {
    const tick = window.setTimeout(() => { signal.removeEventListener("abort", cancel); resolve(); }, 1800);
    const cancel = () => { clearTimeout(tick); resolve(); };
    signal.addEventListener("abort", cancel, { once: true });
  });
}

export function useProduction() {
  const [project, render] = useState(() => suspended ?? freshProject());
  const [rev, setRev] = useState(0);
  const { data, error: loadError } = useGet<{ agents: Maker[] }>("/production/agents", rev);
  const agents = data?.agents ?? [];
  const [busy, setBusy] = useState(false);
  const [auto, setAuto] = useState(false);
  const [error, setError] = useState("");
  const [failedChat, setFailedChat] = useState("");
  const active = useRef<AbortController | null>(null);
  const advance = useRef(false);
  const change = (next: Project) => {
    suspended = next;
    render(next);
    setError("");
    setFailedChat("");
  };
  useEffect(() => {
    const reset = () => {
      active.current?.abort();
      active.current = null;
      advance.current = false;
      setBusy(false);
      setAuto(false);
      setError("");
      setFailedChat("");
      render(freshProject());
      setRev(r => r + 1);
    };
    window.addEventListener(authChanged, reset);
    return () => { active.current?.abort(); window.removeEventListener(authChanged, reset); };
  }, []);

  const pause = () => { advance.current = false; setAuto(false); };
  const stop = async () => {
    pause();
    const run = project.pending?.run;
    if (!run) return;
    try { await send("POST", "/chats/runs/" + encodeURIComponent(run) + "/stop"); }
    catch (e) { setError((e as Error).message); }
  };

  // 只有显式点击才开始。网络中断保留请求编号，继续时先取回原对话；绝不靠名字重选助手。
  async function start() {
    if (active.current || !canStart) return;
    const ctl = new AbortController();
    active.current = ctl;
    const { signal } = ctl;
    advance.current = auto && available && !loadError;
    setBusy(true);
    let job = { ...project, assigned, brief: project.brief.trim() };
    try {
      do {
        const i = job.results.length;
        const agent = job.assigned[i];
        const sent: Dispatch = job.pending ?? { id: "m_" + [...crypto.getRandomValues(new Uint8Array(12))].map(x => x.toString(16).padStart(2, "0")).join("") };
        change(job = { ...job, pending: sent });
        let pending = sent;
        if (!sent.chat) {
          const ack = await send<{ chat: string; run: string }>("POST", "/production/turns", {
            id: sent.id, agent, platform: job.platform, stage: stages[i], brief: job.brief,
            inputs: job.results.map(r => r.text),
          }, signal);
          if (signal.aborted) return;
          if (!ack.chat || !ack.run) throw new Error(t("连接或回复已变化，已暂停交接。请重新核对。"));
          pending = { id: sent.id, chat: ack.chat, run: ack.run };
          change(job = { ...job, pending });
        }
        const chat = pending.chat!;
        for (;;) {
          if (signal.aborted) return;
          const view = await get<ChatView>("/chats/" + encodeURIComponent(chat), signal);
          if (signal.aborted) return;
          const reply = stageReply(view, pending);
          if (reply === "waiting") { await delay(signal); continue; }
          if (typeof reply === "string") {
            change({ ...job, pending: undefined });
            setFailedChat(chat);
            throw new Error(reply === "changed" ? t("连接或回复已变化，已暂停交接。请重新核对。") : t("本步未完成，请查看对话后重试。"));
          }
          change(job = { ...job, pending: undefined, results: [...job.results, { chat, text: reply.text, agent }] });
          if (inputProblem(reply.text)) return;
          break;
        }
      } while (advance.current && job.results.length < stages.length && !signal.aborted);
    } catch (e) {
      if (signal.aborted) return;
      // 服务明确拒绝后允许改选接收人。未收到响应时保留原编号，取回已有会话。
      const code = (e as { code?: string }).code;
      if (job.pending && (code === "chat_not_found" || (code && code !== "network" && !job.pending.chat))) {
        change({ ...job, pending: undefined });
        setRev(r => r + 1);
      }
      setError((e as Error).message);
    } finally {
      if (active.current === ctl) active.current = null;
      if (!signal.aborted) { setBusy(false); pause(); }
    }
  }

  const assigned = stages.map((_, i) => project.assigned[i] ?? agents[0]?.id ?? "");
  const available = assigned.slice(project.results.length).every(id => agents.some(a => a.id === id));
  const canStart = !!project.brief.trim() && [...project.brief].length <= 2000 && !busy &&
    (!!project.pending || !loadError && available) && project.results.length < stages.length &&
    project.results.every(x => !inputProblem(x.text));
  return {
    project, assigned, agents, auto, setAuto, pause, busy, stop, start, change, canStart, failedChat, loadError, error,
    loading: !data && !loadError, refresh: () => setRev(r => r + 1),
  };
}
