import { Check, ChevronDown, ChevronRight, Pencil, SquarePen, Plus, RefreshCw, Search, Server } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { get, send, useBoot, useGet, type BotJob } from "../../api";
import { BotFace, randomFace } from "../../components/BotFace";
import { Sheet } from "../../components/Sheet";
import { t, tError } from "../../i18n";
import type { Grant } from "../../resourceAccess";
import { assistantFaces, directPath, panelPath, sameTarget, type Assistant, type Directory, type DirectDirectory, type ResourceTarget } from "../../resourcePair";
import { AssistantFace } from "./AssistantFace";
import { AddHermesLink, DirectHermes } from "./DirectHermes";
import { DressSheet, DutyField, Making, NameField, PersonaField } from "../agent/BotParts";
import { ErrorLine, FormActions } from "./parts";

export type Choice = { name: string; target?: ResourceTarget; face?: string };
type Pick = (choice: Choice) => void;

const place = (a: Assistant) => (a.alias ? a.alias + " · " : "") + a.host + " / " + a.instance;
const targetOf = (url: string, a: Assistant): ResourceTarget => ({ url, host: a.host, instance: a.instance, profile: a.profile || "" });
const identity = (a: Assistant) => JSON.stringify([a.host, a.instance, a.profile || ""]);

// 列表、选择器和授权详情共享一次面板查询。面板慢或不可用时，直连仍能独立操作。
export function useGrantPanel(active: boolean) {
  const [rev, setRev] = useState(0);
  const { boot } = useBoot();
  const linked = !!boot?.services?.hostower_chats && !boot.no_hosts;
  const panel = useGet<Directory>(linked && active ? panelPath : null, rev);
  const directory = panel.error ? null : panel.data;
  const faceOf = useMemo(() => assistantFaces(directory), [directory]);
  return { ...panel, linked, faceOf, rev, refresh: () => setRev((n) => n + 1) };
}

export function GrantPicker({ grants, onPick, onClose, panel }: {
  grants: Grant[]; onPick: Pick; onClose: () => void; panel: ReturnType<typeof useGrantPanel>;
}) {
  const [query, setQuery] = useState("");
  const [create, setCreate] = useState<Directory | null>(null);
  const { data, error, read, linked, rev, faceOf } = panel;
  const direct = useGet<DirectDirectory>(directPath, rev);
  const [adding, setAdding] = useState(false);
  const [source, setSource] = useState<"direct" | "panel" | null>(null);
  const fromPanel = linked && (source === "panel" || (!source && direct.read && !direct.data?.groups.some((g) => g.bots.length)));
  const refresh = () => { if (adding) setSource("direct"); setAdding(false); panel.refresh(); };
  const groups = new Map<string, Assistant[]>();
  const list = read && !error && data?.targets;
  const choose: Pick = (choice) => {
    // 同名助手也能区分。主机名只显示在目标栏，避免关闭主机功能后泄露。
    const used = new Set(grants.map((g) => g.name.toLowerCase()));
    const title = Array.from(choice.name.trim()).slice(0, 40).join("");
    let name = title;
    for (let i = 2; used.has(name.toLowerCase()); i++) name = Array.from(title).slice(0, 36).join("") + " " + i;
    onPick({ ...choice, name });
  };
  if (list) for (const a of list) {
    if (![place(a), a.name, a.profile, a.profile ? "" : t("默认助手")].join(" ").toLowerCase().includes(query.trim().toLowerCase())) continue;
    const id = JSON.stringify([a.host, a.instance]);
    if (!groups.has(id)) groups.set(id, []);
    groups.get(id)!.push(a);
  }
  if (adding) return <AddHermesLink base={direct.data?.base} onClose={() => setAdding(false)} onAdded={refresh} />;
  if (create) return <CreateAssistant directory={create} onPick={(choice) => { panel.refresh(); choose(choice); }} onClose={() => { setCreate(null); refresh(); }} />;
  return <Sheet title={t("选择助手")} keep quiet onClose={onClose}>
    <div className="grant-picker">
      {linked && <div className="link-kind">
        <button type="button" aria-pressed={!fromPanel} onClick={() => setSource("direct")}>{t("直连 Hermes")}</button>
        <button type="button" aria-pressed={fromPanel} onClick={() => setSource("panel")}>Hostower</button>
      </div>}
      <div className="grant-filter">
        <label><Search size={17} /><input type="search" placeholder={t("搜索主机、实例或助手")} aria-label={t("搜索主机、实例或助手")} value={query} onChange={(e) => setQuery(e.target.value)} /></label>
        <button type="button" className="icon-btn" aria-label={t("刷新")} disabled={fromPanel ? !read && !error : !direct.read && !direct.error} onClick={refresh}><RefreshCw size={17} /></button>
      </div>
      {!fromPanel && (direct.error ? <ErrorLine error={direct.error} /> : !direct.read ? <p>{t("正在读取…")}</p> : null)}
      <div className="grant-results">
        {!fromPanel && direct.read && direct.data && <DirectHermes directory={direct.data} grants={grants} query={query} choose={choose} refresh={refresh} faceOf={faceOf} />}
        {fromPanel && Array.from(groups, ([id, rows]) => <section key={id}>
          <h3><Server size={15} />{place(rows[0])}</h3>
          {rows.map((a) => {
            const target = targetOf(data!.url, a);
            const exists = grants.some((g) => sameTarget(g.target, target));
            const name = a.name || t("默认助手");
            return <button type="button" key={identity(a)} disabled={!a.online || exists} onClick={() => choose({ name, target, face: a.face })}>
              <AssistantFace profile={a.profile} face={a.face} />
              <span className="grant-caption"><b>{name}</b>{a.profile && <small>{a.profile}</small>}</span>
              {exists ? <small><Check size={14} />{t("已授权")}</small> : a.online ? <ChevronRight size={17} /> : <small>{t("离线")}</small>}
            </button>;
          })}
        </section>)}
      </div>
      {fromPanel && (error ? <ErrorLine error={error} /> : !read ? <p>{t("正在读取…")}</p> : !list ? <p>{t("升级 Hostower 后即可选择助手，也可以手动添加。")}</p> : null)}
      {(fromPanel ? read && !!list : direct.read) && <p className="grant-empty">{t("没有匹配的 Hermes 助手")}</p>}
      <div className="grant-options">
        <button type="button" onClick={() => setAdding(true)}><Server size={18} />{t("连接 Hermes")}</button>
        {fromPanel && list && list.some((a) => !a.profile && a.online) && <button type="button" onClick={() => setCreate(data)}><Plus size={18} />{t("新建智能体")}</button>}
        <button type="button" onClick={() => onPick({ name: "" })}><SquarePen size={17} />{t("手动添加")}</button>
      </div>
    </div>
  </Sheet>;
}

// 复用会话页的编辑字段和审批。只在同一面板、同一实例重新列出 ready 卡片后才能选中。
function CreateAssistant({ directory, onPick, onClose }: { directory: Directory; onPick: Pick; onClose: () => void }) {
  const homes = directory.targets!.filter((a) => !a.profile && a.online);
  const [home, setHome] = useState(homes[0]);
  const [face, setFace] = useState(() => randomFace());
  const [dress, setDress] = useState(false);
  const [name, setName] = useState("");
  const [duty, setDuty] = useState("");
  const [persona, setPersona] = useState("");
  const [job, setJob] = useState<BotJob | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  const { url } = directory;

  useEffect(() => {
    if (!job || job.state === "failed" || job.state === "denied") return;
    const ctl = new AbortController();
    let timer = 0;
    const check = async () => {
      try {
        if (job.state === "ready") {
          const d = await get<Directory>(panelPath, ctl.signal);
          const bot = d.targets?.find((x) => x.online && x.host === home.host && x.instance === home.instance && x.profile === job.profile);
          if (!bot || d.url !== url || !job.profile) throw new Error(tError("resource_target_invalid", "这个助手不可用或连接已变更，请刷新后重新选择。"));
          if (!ctl.signal.aborted) onPick({ name: bot.name, face: bot.face, target: targetOf(url, bot) });
        } else {
          const next = await get<{ bot: BotJob }>("/hostower/bots/" + encodeURIComponent(job.host) + "/" + encodeURIComponent(job.profile) + "?url=" + encodeURIComponent(url), ctl.signal);
          if (!ctl.signal.aborted) setJob(next.bot);
        }
      } catch (e) { if (!ctl.signal.aborted) setError((e as Error).message); }
    };
    timer = window.setTimeout(check, job.state === "ready" ? 0 : 2200);
    return () => { ctl.abort(); clearTimeout(timer); };
  }, [job, retry, home, url]);

  const create = async () => {
    if (busy || !name.trim()) return;
    setBusy(true);
    setError("");
    try {
      const { bot } = await send<{ bot: BotJob }>("POST", "/hostower/bots", {
        url, host: home.host, instance: home.instance, name: name.trim(), duty: duty.trim(), persona: persona.trim(), face, retry: job?.profile ?? "",
      });
      setJob(bot);
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };
  const wait = job?.state === "pending";
  const active = job && job.state !== "failed" && job.state !== "denied";
  return <Sheet title={t("新建智能体")} keep quiet onClose={() => !busy && onClose()}>
    {active ? <>
      <Making face={face} mood="busy" title={wait ? t("等你批准") : t("正在建 {name}", { name })} at={job} running={!error && !wait} />
      <ErrorLine error={error} />
      {error && <button type="button" className="btn btn-soft" onClick={() => { setRetry(retry + 1); setError(""); }}>{t("重试")}</button>}
    </> : <form className="set-form grant-form grant-create" onSubmit={(e) => { e.preventDefault(); void create(); }}>
      <fieldset disabled={busy}>
        <div className="grant-name">
          <button type="button" aria-label={t("换个样子")} onClick={() => setDress(true)}>
            <BotFace size={60} face={face} live /><span><Pencil size={12} aria-hidden /></span>
          </button>
          <NameField value={name} onChange={setName} />
        </div>
        <label className="grant-home">
          <Server size={17} aria-hidden /><span>Hermes</span><b>{place(home)}</b><ChevronDown size={16} aria-hidden />
          <select aria-label="Hermes" value={identity(home)} disabled={!!job} onChange={(e) => setHome(homes.find((h) => identity(h) === e.target.value)!)}>
            {homes.map((h) => <option key={identity(h)} value={identity(h)}>{place(h)}</option>)}
          </select>
        </label>
        <DutyField value={duty} onChange={setDuty} />
        <PersonaField value={persona} rows={4} onChange={setPersona} />
        <ErrorLine error={error || job?.error || (job ? t("上次没建成，改好再点一次会接着做完。") : "")} />
      </fieldset>
      <FormActions busy={busy || !name.trim()} busyLabel={busy ? t("正在保存…") : t("新建智能体")} label={t("新建智能体")} onCancel={() => !busy && onClose()} />
    </form>}
    {dress && <DressSheet cover face={face} onPick={setFace} onClose={() => setDress(false)} />}
  </Sheet>;
}
