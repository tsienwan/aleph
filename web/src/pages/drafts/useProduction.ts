import { useEffect, useEffectEvent, useRef, useState } from "react";
import { authChanged, get, send, useGet, type ChatView } from "../../api";
import { t } from "../../i18n";
import { parseDraft } from "../../draft";
import {
  activePlatform, finalBlock, freshProject, fromRequest, inputProblem, nextPlatform, proposedTeam,
  recordResult, resultsOf, retryStep, stageReply, stages, teamFor, turnBody, type ProductionRequest, type Dispatch, type Maker, type Project,
} from "./stages";

// 未提交的修改仅在本页签内存里保留。返回页面后只在用户点继续时才恢复，额外对话不会被转交。
let suspended: Project | undefined;
// 对话卡各自保存任务编号。重新挂载同一张卡不能再发第一条，也不改动独立制作页的进度。
let runs = new WeakMap<ProductionRequest, Project>();
const attempted = new WeakSet<ProductionRequest>();
window.addEventListener(authChanged, () => { suspended = undefined; runs = new WeakMap(); });

function delay(signal: AbortSignal) {
  return new Promise<void>(resolve => {
    const tick = window.setTimeout(() => { signal.removeEventListener("abort", cancel); resolve(); }, 1800);
    const cancel = () => { clearTimeout(tick); resolve(); };
    signal.addEventListener("abort", cancel, { once: true });
  });
}

export function useProduction(request?: ProductionRequest, resume?: Project) {
  const [project, render] = useState(() => request ? runs.get(request) ?? fromRequest(request) : resume ?? suspended ?? freshProject());
  const [rev, setRev] = useState(0);
  const { data, error: loadError } = useGet<{ agents: Maker[] }>("/production/agents", rev);
  const agents = data?.agents ?? [];
  const [busy, setBusy] = useState(false);
  const [auto, setAuto] = useState(!!request && !attempted.has(request));
  const [error, setError] = useState("");
  const [failedChat, setFailedChat] = useState("");
  const [conflict, setConflict] = useState("");
  const active = useRef<AbortController | null>(null);
  const advance = useRef(false);
  const change = (next: Project) => {
    if (request) {
      attempted.add(request);
      runs.set(request, next);
    } else if (!resume) suspended = next;
    render(next);
    setError("");
    setFailedChat("");
    setConflict("");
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
      setConflict("");
      render(freshProject());
      setRev(r => r + 1);
    };
    window.addEventListener(authChanged, reset);
    return () => { active.current?.abort(); window.removeEventListener(authChanged, reset); };
  }, []);

  const pause = () => { advance.current = false; setAuto(false); };
  useEffect(() => {
    const hide = () => {
      if (!document.hidden) return;
      advance.current = false;
      setAuto(false);
      if (request) attempted.add(request);
    };
    document.addEventListener("visibilitychange", hide);
    window.addEventListener("pagehide", hide);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      window.removeEventListener("pagehide", hide);
    };
  }, [request]);
  const stop = async () => {
    pause();
    const run = project.pending?.run;
    if (!run) return;
    try { await send("POST", "/chats/runs/" + encodeURIComponent(run) + "/stop"); }
    catch (e) { setError((e as Error).message); }
  };

  // 单聊明确要求分工且只用当前助手时自动执行。网络中断保留请求编号，继续时先取回原对话；绝不靠名字重选助手。
  async function start() {
    if (active.current || !canStart) return;
    const ctl = new AbortController();
    active.current = ctl;
    const { signal } = ctl;
    advance.current = auto && available && !loadError;
    setBusy(true);
    let job: Project = {
      ...project, assigned: defaults, brief: project.brief.trim(), skipped: project.skipped.filter(k => k !== activePlatform(project)),
    };
    try {
      do {
        const i = resultsOf(job).length;
        const agent = teamFor(job)[i];
        const sent: Dispatch = job.pending ?? { id: "m_" + [...crypto.getRandomValues(new Uint8Array(12))].map(x => x.toString(16).padStart(2, "0")).join("") };
        change(job = { ...job, pending: sent });
        let pending = sent;
        if (!sent.chat) {
          const ack = await send<{ chat: string; run: string }>("POST", "/production/turns", turnBody(job, sent.id), signal);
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
            change(retryStep(job, chat));
            setFailedChat(chat);
            throw new Error(reply === "changed" ? t("连接或回复已变化，已暂停交接。请重新核对。") : t("本步未完成，请查看对话后重试。"));
          }
          change(job = recordResult(job, { chat, text: reply.text, agent }));
          if (i + 1 < stages.length) {
            if (inputProblem(reply.text)) return;
          } else {
            // 串行交接。当前成稿不合要求或已暂停时留在该版，用户可以重做或另选下一版。
            const next = nextPlatform(job);
            const block = finalBlock(reply.text);
            if (!next || !advance.current || document.hidden || !block || parseDraft(block)?.platform !== activePlatform(job)) return;
            change(job = { ...job, selected: next });
            if (resultsOf(job).some(x => inputProblem(x.text))) return;
          }
          break;
        }
      } while (advance.current && !document.hidden && !signal.aborted);
    } catch (e) {
      if (signal.aborted) return;
      // 服务明确拒绝后允许改选接收人。未收到响应时保留原编号，取回已有会话。
      const code = (e as { code?: string }).code;
      if (job.pending && (code === "chat_not_found" || (code && code !== "network" && !job.pending.chat))) {
        change({ ...job, pending: undefined });
        setRev(r => r + 1);
      }
      if (code === "production_material") setConflict(job.shared[0]?.chat ?? "");
      setError((e as Error).message);
    } finally {
      if (active.current === ctl) active.current = null;
      if (!signal.aborted) { setBusy(false); pause(); }
    }
  }

  const team = proposedTeam(agents, request?.lead);
  const defaults = stages.map((_, i) => project.assigned[i] || (request ? team.ids[i] : agents[0]?.id) || "");
  const staffed = { ...project, assigned: defaults };
  const assigned = teamFor(staffed);
  const results = resultsOf(project);
  const key = activePlatform(project);
  const ready = (channel = key) => teamFor(staffed, channel).slice(resultsOf(project, channel).length).every(id => agents.some(a => a.id === id));
  const unavailable = project.platforms.find(k => (k === key || !project.skipped.includes(k)) && !ready(k));
  const available = !unavailable;
  const canStart = project.platforms.length > 0 && !!project.brief.trim() && [...project.brief].length <= 2000 && !busy &&
    (!!project.pending || !loadError && (auto ? available : ready())) && results.length < stages.length &&
    results.every(x => !inputProblem(x.text));
  const autoBegin = useEffectEvent(() => {
    if (!request || attempted.has(request)) return;
    attempted.add(request);
    if (!document.hidden && auto && canStart && team.same && !loadError && project.platforms.length === 1 &&
      !project.images.length && !/上文|上述|前面|刚才|之前|上面|这些|那份|这份|以上|previous|above/iu.test(request.brief)) void start();
  });
  useEffect(() => {
    if (!request || !data && !loadError) return;
    // 等首次挂载稳定。禁止重放历史、刷新名单或重挂载时静默启动。
    const timer = window.setTimeout(autoBegin, 0);
    return () => window.clearTimeout(timer);
  }, [request, data, loadError]);
  return {
    project, assigned, defaults, unavailable, agents, auto, setAuto, pause, busy, stop, start, change, canStart, failedChat, loadError, error,
    conflict, loading: !data && !loadError, refresh: () => setRev(r => r + 1),
  };
}
