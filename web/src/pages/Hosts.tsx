import { ChevronDown, ClipboardList, ExternalLink, Plus, RefreshCw, Send, Server, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { get, send, useBoot } from "../api";
import type { Classified, Host, HostTask, HostsData } from "../api";
import { HostCard, Summary, sortHosts } from "../components/HostRow";
import { Empty, Page, Section } from "../components/ui";
import { haptic } from "../haptics";
import { ask, toast } from "../components/Sheet";
import { ago, k, t } from "../i18n";

// 主机页：上半部分是只读的主机状态（Hostower 的指标令牌），下半部分是派到 Hostower 的任务（MCP 令牌）。
// Aleph 在 Hostower 眼里是 AI 助手，不能批准任何请求：要批准就打开 Hostower 的网页，回来时这里再查一次结果。

const REFRESH = 15_000;

const stateLabel: Record<string, string> = {
  pending: k("等待批准"),
  running: k("执行中"),
  done: k("完成"),
  failed: k("有主机失败"),
  denied: k("被拒绝"),
  rejected: k("被拒绝"),
  expired: k("没人批准，已过期"),
  cancelled: k("已取消"),
  interrupted: k("被中断"),
};

const levelHint: Record<string, string> = {
  L0: k("只读，提交后立即执行"),
  L1: k("要人在 Hostower 上批准"),
  L2: k("高危：要人在 Hostower 上当场验证后批准"),
  L3: k("最危险：只有所有者能在 Hostower 上当场验证后批准"),
};

const AWAY = "aleph.hosts.away";

function readAway(): string[] {
  try {
    const v: unknown = JSON.parse(sessionStorage.getItem(AWAY) ?? "[]");
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string").slice(0, 20) : [];
  } catch {
    return [];
  }
}

function saveAway(ids: Set<string>) {
  try {
    if (ids.size) sessionStorage.setItem(AWAY, JSON.stringify([...ids]));
    else sessionStorage.removeItem(AWAY);
  } catch {
    /* 存不了就只在内存里记 */
  }
}

function StatePill({ state }: { state: string }) {
  const cls = state === "done" ? "pill-ok" : state === "pending" || state === "running" ? "pill-wait" : "pill-bad";
  return <span className={`pill ${cls}`}>{t(stateLabel[state] ?? state)}</span>;
}

// TaskRow 是一个派出去的任务；点开看每台主机上的命令和输出（输出来自远端，只当纯文本显示）。
// 一行排成网格：等级、标题、操作按钮、状态、箭头都对齐标题那一行，主机和时间在标题下面。
// 整行可以点（铺满一层透明按钮），操作按钮浮在它上面，不嵌在按钮里。
function TaskRow({ task, open, onToggle, onCancel, onApprove }: { task: HostTask; open: boolean; onToggle: () => void; onCancel: () => void; onApprove: () => void }) {
  const hosts = task.targets.map((x) => x.host).join(t("、"));
  const when = ago(Math.floor(Date.parse(task.createdAt) / 1000));
  const title = task.intent || task.targets[0]?.command;
  return (
    <div className={`task ${open ? "task-open" : ""}`}>
      <div className="task-row">
        <button type="button" className="task-hit" onClick={onToggle} aria-expanded={open} aria-label={title} />
        <span className={`lv lv-${task.level} task-lv`}>{task.level}</span>
        <strong className="task-title ellipsis">{title}</strong>
        <span className="task-meta ellipsis">
          {hosts}
          {when && ` · ${when}`}
        </span>
        {task.state === "pending" && (
          <span className="task-acts">
            {task.approve_url && (
              <a className="task-btn task-btn-main" href={task.approve_url} target="_blank" rel="noopener noreferrer" onClick={onApprove}>
                <ExternalLink size={14} aria-hidden />
                {t("去 Hostower 批准")}
              </a>
            )}
            <button type="button" className="task-btn" onClick={onCancel}>
              {t("取消")}
            </button>
          </span>
        )}
        <span className="task-state">
          <StatePill state={task.state} />
        </span>
        <ChevronDown size={18} className="task-chev" aria-hidden />
      </div>
      {open && (
        <div className="task-body">
          {task.deniedBy && <p className="task-note">{task.denyReason ? t("{who} 拒绝了：{why}", { who: task.deniedBy, why: task.denyReason }) : t("{who} 拒绝了", { who: task.deniedBy })}</p>}
          {task.approvedBy && <p className="task-note">{t("批准人：{who}", { who: task.approvedBy })}</p>}
          {task.targets.map((x, i) => (
            <div key={`${x.host}#${i}`} className="target">
              <div className="target-head">
                <strong>{x.host}</strong>
                <span className="dim">
                  {t(stateLabel[x.state] ?? x.state)}
                  {x.exitCode !== undefined && ` · ${t("退出码 {n}", { n: x.exitCode })}`}
                </span>
              </div>
              <code className="target-cmd">{x.command}</code>
              {x.reasons && x.reasons.length > 0 && <p className="form-hint">{x.reasons.join(t("；"))}</p>}
              {x.error && <p className="form-error">{x.error}</p>}
              {!!x.output && <pre className="target-out">{x.output}</pre>}
              {x.truncated && <p className="form-hint">{t("输出太长，只保留了末尾。")}</p>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

// Dispatch 是派任务的表单：先检查等级，看清楚再提交。
function Dispatch({ hosts, onDone, onClose }: { hosts: Host[]; onDone: (task: HostTask) => void; onClose: () => void }) {
  const [picked, setPicked] = useState<string[]>(() => (hosts.length === 1 ? [hosts[0].name] : []));
  const [command, setCommand] = useState("");
  const [intent, setIntent] = useState("");
  const [checked, setChecked] = useState<Classified | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toggle = (name: string) => {
    haptic("tap");
    setChecked(null);
    setPicked((p) => (p.includes(name) ? p.filter((x) => x !== name) : [...p, name]));
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if (!checked) {
        setChecked(await send<Classified>("POST", "/hosts/classify", { hosts: picked, command }));
      } else {
        const { task } = await send<{ task: HostTask }>("POST", "/hosts/tasks", { hosts: picked, command, intent });
        haptic("done");
        onDone(task);
      }
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  return (
    <dialog ref={ref} className="sheet dispatch-sheet" onCancel={onClose} onClick={(e) => e.target === ref.current && onClose()}>
    <form className="dispatch" onSubmit={submit}>
      <div className="dispatch-head">
        <h3>{t("派任务")}</h3>
        <button type="button" className="icon-btn" onClick={onClose} aria-label={t("关闭")} title={t("关闭")}>
          <X size={20} aria-hidden />
        </button>
      </div>
      <div className="field">
        <span>{t("在哪些主机上")}</span>
        <div className="host-picks">
          {hosts.map((h) => (
            <button key={h.name} type="button" className={`pick ${picked.includes(h.name) ? "pick-on" : ""}`} aria-pressed={picked.includes(h.name)} onClick={() => toggle(h.name)}>
              <span className={`hdot ${h.up ? "hdot-ok" : "hdot-off"}`} aria-hidden />
              {h.name}
            </button>
          ))}
        </div>
      </div>
      <label className="field">
        <span>{t("命令")}</span>
        <textarea
          className="mono"
          rows={3}
          required
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          placeholder="df -h"
          value={command}
          onChange={(e) => {
            setCommand(e.target.value);
            setChecked(null);
          }}
        />
      </label>
      <label className="field">
        <span>{t("为什么要执行")}</span>
        <input maxLength={500} required placeholder={t("批准的人会看到这句话")} value={intent} onChange={(e) => setIntent(e.target.value)} />
      </label>
      {/* 等级显示在原来那句说明的位置上，检查完按钮不会被顶下去 */}
      <div className="dispatch-say" role="status">
      {checked ? (
        <div className="check">
          <span className={`lv lv-${checked.level}`}>{checked.level}</span>
          <span>{t(levelHint[checked.level] ?? checked.meaning)}</span>
        </div>
      ) : (
      <p className="form-hint">{t("Hostower 会给每条命令判级：只读的直接执行，其余的要在 Hostower 的网页上批准。Aleph 不能批准任何请求。")}</p>
      )}
      </div>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={busy || picked.length === 0 || !command.trim()}>
          {busy ? t("请稍候…") : checked ? (
            <>
              <Send size={16} aria-hidden /> {t("提交到 Hostower")}
            </>
          ) : (
            t("检查等级")
          )}
        </button>
      </div>
    </form>
    </dialog>
  );
}

export default function Hosts() {
  const { boot } = useBoot();
  const connected = !!boot?.services?.hostower;
  const [data, setData] = useState<HostsData | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tasks, setTasks] = useState<HostTask[] | null>(null);
  const [taskError, setTaskError] = useState<string | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const [dispatching, setDispatching] = useState(false);
  // 打开过 Hostower 批准页的任务：回到 Aleph 时查一次结果。存在 sessionStorage 里，
  // 这样批准页在同一个标签页里打开、回来时页面重新加载了也还记得。
  const away = useRef(new Set<string>(readAway()));

  const loadHosts = useCallback(async () => {
    try {
      setData(await get<HostsData>("/hosts"));
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, []);

  const loadTasks = useCallback(async () => {
    try {
      setTasks((await get<{ tasks: HostTask[] }>("/hosts/tasks")).tasks);
      setTaskError(null);
    } catch (err) {
      setTaskError((err as Error).message);
    }
  }, []);

  const replace = (task: HostTask) => setTasks((list) => (list ?? []).map((x) => (x.id === task.id ? task : x)));

  // 执行中的任务等它结束（Hostower 那边最多等 20 秒就回），拿到输出。
  const follow = useCallback(async (id: string) => {
    for (let i = 0; i < 6; i++) {
      try {
        const { task } = await get<{ task: HostTask }>(`/hosts/tasks/${encodeURIComponent(id)}?wait=1`);
        replace(task);
        if (task.state !== "running") return;
      } catch {
        return;
      }
    }
  }, []);

  useEffect(() => {
    if (!connected) return;
    loadHosts();
    const timer = window.setInterval(() => document.visibilityState === "visible" && loadHosts(), REFRESH);
    return () => window.clearInterval(timer);
  }, [connected, loadHosts]);

  useEffect(() => {
    if (data?.can_dispatch && tasks === null) loadTasks();
  }, [data?.can_dispatch, tasks, loadTasks]);

  // 从 Hostower 回来：查一下刚才去批准的那些任务。
  const checking = useRef(false);
  const back = useCallback(async () => {
    if (document.visibilityState !== "visible" || away.current.size === 0 || checking.current) return;
    checking.current = true;
    const ids = [...away.current];
    away.current.clear();
    toast.ok(t("回到了 Aleph，正在查结果…"));
    for (const id of ids) {
      try {
        const { task } = await get<{ task: HostTask }>(`/hosts/tasks/${encodeURIComponent(id)}`);
        setTasks((list) => [task, ...(list ?? []).filter((x) => x.id !== task.id)]);
        setOpen(id);
        if (task.state === "running") await follow(id);
        else if (task.state === "pending") away.current.add(id);
      } catch {
        /* 查不到就算了，刷新按钮还能再查 */
      }
    }
    saveAway(away.current);
    checking.current = false;
  }, [follow]);

  useEffect(() => {
    document.addEventListener("visibilitychange", back);
    window.addEventListener("focus", back);
    return () => {
      document.removeEventListener("visibilitychange", back);
      window.removeEventListener("focus", back);
    };
  }, [back]);

  // 页面重新加载过（批准页在同一个标签页里打开再退回来）：列表读到之后查一次。
  const listed = tasks !== null;
  useEffect(() => {
    if (listed) back();
  }, [listed, back]);

  if (boot && !connected) {
    return (
      <Page title={t("主机")}>
        <Empty icon={Server} to="/settings/hostower" title={t("还没有连接 Hostower")} hint={t("在设置里填 Hostower 的地址和令牌：指标令牌用来看主机状态，MCP 令牌用来派任务。")} action={t("去设置")} />
      </Page>
    );
  }

  const hosts = sortHosts(data?.hosts ?? []);
  return (
    <Page
      title={t("主机")}
      action={
        data?.can_dispatch && !dispatching ? (
          <button
            type="button"
            className="pill-btn pill-main"
            onClick={() => {
              haptic("tap");
              setDispatching(true);
            }}
          >
            <Plus size={18} aria-hidden />
            {t("派任务")}
          </button>
        ) : undefined
      }
    >
      {data?.demo && <p className="form-hint">{t("这是演示数据。在设置里连接 Hostower 后显示真实的主机。")}</p>}
      {dispatching && (
        <Dispatch
          hosts={hosts}
          onClose={() => setDispatching(false)}
          onDone={(task) => {
            setDispatching(false);
            setTasks((list) => [task, ...(list ?? []).filter((x) => x.id !== task.id)]);
            setOpen(task.id);
            if (task.state === "running") follow(task.id);
          }}
        />
      )}

      {data?.no_metrics ? (
        <p className="form-hint">{t("没有填指标令牌，看不到主机状态。可以在设置里补上。")}</p>
      ) : !data ? (
        error ? null : <p className="dim">{t("正在读取…")}</p>
      ) : hosts.length === 0 ? (
        <p className="dim">{t("Hostower 里还没有主机。")}</p>
      ) : (
        <>
          <Summary hosts={hosts} when={ago(data.at) || t("刚刚")} />
          <div className={`hgrid ${hosts.length < 3 || hosts.length === 4 ? `hgrid-${hosts.length}` : ""}`}>
            {hosts.map((h) => (
              <HostCard key={h.name} host={h} />
            ))}
          </div>
        </>
      )}
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}

      {data?.can_dispatch && (
        <Section
          title={t("派出的任务")}
          aside={
            <button type="button" className="icon-btn tasks-refresh" onClick={() => loadTasks()} aria-label={t("刷新")} title={t("刷新")}>
              <RefreshCw size={18} aria-hidden />
            </button>
          }
        >
          {taskError && <p className="form-error">{taskError}</p>}
          {tasks && tasks.length === 0 && (
            <div className="card tasks-none">
              <ClipboardList size={24} strokeWidth={1.6} aria-hidden />
              <strong>{t("还没有派过任务")}</strong>
              <span>{t("派出去的命令和结果会显示在这里")}</span>
            </div>
          )}
          {tasks && tasks.length > 0 && (
            <div className="card tasks">
              {tasks.map((task) => (
                <TaskRow
                  key={task.id}
                  task={task}
                  open={open === task.id}
                  onToggle={() => setOpen(open === task.id ? null : task.id)}
                  onApprove={() => {
                    away.current.add(task.id);
                    saveAway(away.current);
                  }}
                  onCancel={async () => {
                    if (!(await ask(t("取消这个还在等批准的任务？"), t("取消任务"), { danger: true, no: t("再看看") }))) return;
                    try {
                      replace((await send<{ task: HostTask }>("POST", `/hosts/tasks/${encodeURIComponent(task.id)}/cancel`)).task);
                    } catch (err) {
                      toast.error((err as Error).message);
                    }
                  }}
                />
              ))}
            </div>
          )}
        </Section>
      )}
    </Page>
  );
}
