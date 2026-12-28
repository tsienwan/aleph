import { Check, KeyRound, LoaderCircle, Plus, RefreshCw, Search, Server } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import resourceLogo from "../../assets/skills/aleph-resources.svg?url";
import { get, send } from "../../api";
import { CopyButton } from "../../components/Markdown";
import { ask, Sheet, toast } from "../../components/Sheet";
import { useHosts } from "../../hosts";
import { t, tError } from "../../i18n";
import { directPath, grantLabel, sameTarget, skillActions, skillRequest, type DirectBot, type DirectDirectory, type DirectGroup, type SkillAction } from "../../resourcePair";
import type { Grant } from "../../resourceAccess";
import { AgentAccess } from "./AgentAccess";
import { AssistantFace } from "./AssistantFace";
import { AddHermesLink } from "./DirectHermes";
import { useGrantPanel } from "./GrantPicker";
import type { IndexerConf } from "./IndexerPane";
import { ErrorLine } from "./parts";
import { skillUsage } from "../../skillCatalog";
import { SkillCatalog, type SkillCard } from "./SkillCatalog";
import { useLibrarySkills } from "./LibrarySkills";
import { SkillServices, type ServiceStatus } from "./SkillServices";
import { builtinRequirements } from "../../skillCredentials";

const resourceSkill = "aleph-resources";
const skillPath = "/settings/skills/" + resourceSkill;

function ResourceIcon() {
  return <img className="skill-resource-icon" src={resourceLogo} alt="" />;
}

const nameOf = (bot: DirectBot) => bot.name || bot.target.profile || "Hermes";
const profileOf = (bot: DirectBot) => bot.target.profile || t("默认助手");

function skillStatus(bot: DirectBot) {
  if (!bot.online) return t("离线");
  if (bot.skill === "conflict" && bot.skill_version) return t("版本冲突，已保留 {v}", { v: "v" + bot.skill_version });
  if (bot.skill === "conflict") return t("同名技能已存在，已保留原文件。");
  if (bot.conflict) return t("已有配置");
  if (bot.skill === "installed") return <span className="skill-installed">
    <Check size={13} aria-hidden />{t("已安装")}{bot.skill_version && " v" + bot.skill_version}
  </span>;
  if (bot.skill === "update" && bot.skill_version && bot.skill_latest) {
    return <span className="skill-upgrade">v{bot.skill_version} → v{bot.skill_latest}</span>;
  }
}

function canManageAccess(bot: DirectBot, actions: SkillAction[]) {
  return actions.length > 0 && (bot.skill === "installed" || bot.skill === "update");
}

function problemOf(group: DirectGroup) {
  if (group.kind === "dashboard") return t("管理技能需要直连插件，控制台连接不支持。");
  if (group.problem === "endpoint") return t("请核对 Hermes 允许的 Aleph 地址。");
  if (group.problem || !group.bots.length) return t("请检查 Hermes 连接和 aleph-link 插件。");
  if (group.bots.some((b) => !b.skill)) return t("请更新 Hermes 中的 aleph-link 插件以管理技能。");
}

interface PaneProps {
  indexer: IndexerConf | null;
  sums: ServiceStatus;
  onSaved: () => void;
}

export function SkillsPane({ indexer, sums, onSaved }: PaneProps) {
  const library = useLibrarySkills(sums);
  const hosts = useHosts();
  const panel = useGrantPanel(hosts);
  const [directory, setDirectory] = useState<DirectDirectory>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  useEffect(() => {
    const ctl = new AbortController();
    get<DirectDirectory>(directPath, ctl.signal).then((data) => {
      if (!ctl.signal.aborted) setDirectory(data);
    }, (e: Error) => {
      if (!ctl.signal.aborted) { setDirectory(undefined); setError(e.message); }
    }).finally(() => { if (!ctl.signal.aborted) setLoading(false); });
    return () => ctl.abort();
  }, [panel.rev]);

  const refresh = () => {
    setError("");
    setLoading(true);
    panel.refresh();
  };
  const { installed, update, examples } = skillUsage(directory?.groups ?? [], (b) => b.skill);
  const title = t("资源搜索与保存");
  const cards: SkillCard[] = [library.creator, {
    id: resourceSkill, title, icon: <ResourceIcon />,
    summary: t("查找资源、保存文件、跟踪下载。"),
    installed, update, unavailable: !!error || (!installed && directory?.groups.some((g) => !!problemOf(g))),
    preview: examples.length > 0 && <span className="skill-faces" aria-hidden>
      {examples.map(({ target }) => <span key={target.instance + "/" + target.identity}>
        <AssistantFace profile={target.profile} face={panel.faceOf(target)} size={19} />
      </span>)}
    </span>,
    detail: (close) => <ResourceSkillSheet {...{ title, panel, directory, loading, error, refresh, close, indexer, sums, onSaved }}
      onChange={(group, bot, skill) => {
        // 同名助手不共享安装状态，更新当前选中的那一行。
        setDirectory((d) => d && ({ ...d, groups: d.groups.map((g) => g !== group ? g : {
          ...g, bots: g.bots.map((b) => b === bot ? { ...b, skill, skill_version: skill === "installed" ? b.skill_latest : undefined } : b),
        }) }));
        // 同一实例可能通过两个地址接入。重新读取其他连接，不能把此连接的结果直接写给它们。
        if (directory?.groups.some((g) => g !== group && g.bots.some((b) =>
          b.target.instance === bot.target.instance && b.target.identity === bot.target.identity))) refresh();
      }} />,
  }, library.ebook, ...library.saved];
  return <>
    <SkillCatalog items={cards} loading={loading} />
    <ErrorLine error={library.error} />
    {library.error && <button className="link" type="button" onClick={library.refresh}>{t("再试一次")}</button>}
    <p className="set-foot">{t("最多 32 个自定义技能，仅保存在本机，不随备份导出。")}</p>
  </>;
}

interface ResourceSheetProps extends PaneProps {
  title: string;
  panel: ReturnType<typeof useGrantPanel>;
  directory?: DirectDirectory;
  loading: boolean;
  error: string;
  refresh: () => void;
  close: () => void;
  onChange: (group: DirectGroup, bot: DirectBot, state: "installed" | "disabled") => void;
}

function ResourceSkillSheet({ title: skillTitle, panel, directory, loading, error, refresh, close, indexer, sums, onSaved, onChange }: ResourceSheetProps) {
  const navigate = useNavigate();
  const hosts = useHosts();
  const [adding, setAdding] = useState(false);
  const [access, setAccess] = useState<{ conf: IndexerConf; bot: DirectBot; grant?: Grant }>();
  const lookup = useRef<AbortController | null>(null);
  const [query, setQuery] = useState("");
  const [pending, setPending] = useState<DirectBot>();
  const running = useRef(false);
  const busy = !!pending || loading || !!access;
  useEffect(() => () => lookup.current?.abort(), []);
  const change = async (group: DirectGroup, bot: DirectBot, action: SkillAction | "access") => {
    if (busy || running.current) return;
    const allowed = skillActions(group, bot);
    if (action === "access" ? !canManageAccess(bot, allowed) : !allowed.includes(action)) return;
    running.current = true;
    setPending(bot);
    try {
      if (action === "access") {
        // 点击时再读授权。目标仅在内存中传给编辑器，打开表单不会创建授权或写入密钥。
        const ctl = new AbortController();
        lookup.current = ctl;
        const conf = await get<IndexerConf>("/settings/indexer", ctl.signal);
        if (ctl.signal.aborted) return;
        if (!conf.connected) { navigate("/settings/indexer"); return; }
        const matches = (conf.grants ?? []).filter((g) => sameTarget(g.target, bot.target));
        if (matches.length > 1 || matches[0]?.target_hidden) throw new Error(tError("resource_target_invalid", "这个助手不可用或连接已变更，请刷新后重新选择。"));
        setAccess({ conf, bot, grant: matches[0] });
        return;
      }
      const label = [...new Set([nameOf(bot), profileOf(bot)]), group.url.replace(/^https?:\/\//, "")].join(" · ");
      if (action === "remove" && !(await ask(t("移除“{name}”的技能？助手授权会保留。", { name: label }), t("移除"), { danger: true }))) return;
      const result = await send<{ state: "installed" | "disabled"; skill_version?: string; skill_latest?: string }>(
        "POST", skillPath, skillRequest(bot, action),
      );
      if (result.state !== (action === "install" ? "installed" : "disabled") ||
          result.skill_latest !== bot.skill_latest || result.skill_version !== (action === "install" ? bot.skill_latest : undefined)) {
        throw new Error(tError("resource_target_invalid", "这个助手不可用或连接已变更，请刷新后重新选择。"));
      }
      onChange(group, bot, result.state);
      toast.ok(result.state === "disabled" ? t("技能已移除") : bot.skill === "update" ? t("技能已更新") : t("技能已安装"));
    } catch (e) {
      if (lookup.current?.signal.aborted) return;
      toast.error((e as Error).message);
      refresh();
    } finally { lookup.current = null; setPending(undefined); running.current = false; }
  };

  const filter = query.trim().toLowerCase();
  const groups = directory?.groups ?? [];
  // 只有后端已验证双向绑定的桥接实例才能显示 Hostower 名称。独立实例用连接地址区分。
  const direct = hosts && !panel.error && panel.data?.direct;
  const visible = groups.flatMap((group) => {
    const address = group.url.replace(/^https?:\/\//, "");
    const title = direct && direct.bridge && group.id === "direct" && group.kind === "plugin" &&
      group.bots.length && group.bots.every((b) => b.target.instance === direct.bridge)
      ? direct.host + " / " + direct.instance : address;
    const rows = group.bots.filter((b) => [title, address, nameOf(b), profileOf(b)].join(" ").toLowerCase().includes(filter));
    if (filter && !rows.length && ![title, address].join(" ").toLowerCase().includes(filter)) return [];
    return [{ group, address, title, rows }];
  });
  const search = t("搜索主机、实例或助手");
  const example = t("找 Ubuntu 桌面版，按做种数排序。");
  return <>
    <Sheet title={skillTitle} icon={<ResourceIcon />} sub={t("用 Aleph 搜索资源，交给 Lumibox 下载。")} quiet
      onClose={() => { if (!running.current || lookup.current) close(); }}>
      <div className="skill-library">
        <div className="skill-example">
          <div><strong>{t("试试这样说")}</strong><span>{example}</span></div>
          <CopyButton text={example} bare />
        </div>
        <p className="skill-note">{t("安装不改变权限。自动保存会直接提交下载。")}</p>
        <SkillServices ids={builtinRequirements[resourceSkill]} status={sums} resource />
        <div className="skill-toolbar">
          <h3>{t("安装到 Hermes")}</h3>
          <div>
            <button type="button" disabled={busy} onClick={() => setAdding(true)}><Plus size={16} aria-hidden />{t("连接 Hermes")}</button>
            <button type="button" className="icon-btn" aria-label={t("刷新")} title={t("刷新")} disabled={busy} onClick={refresh}>
              <RefreshCw size={16} aria-hidden />
            </button>
          </div>
        </div>
        {(query || groups.length > 1 || groups.some((g) => g.bots.length > 4)) && <div className="grant-filter">
          <label><Search size={17} aria-hidden /><input type="search" value={query} onChange={(e) => setQuery(e.target.value)} aria-label={search} placeholder={search} /></label>
        </div>}
        <ErrorLine error={error} />
        {loading && <p role="status">{t("正在读取…")}</p>}
        {!loading && !error && !visible.length && <p>{groups.length ? t("没有匹配的 Hermes 助手") : t("请先连接要安装技能的 Hermes 实例。")}</p>}
        {visible.map(({ group, address, title, rows }) => {
          const problem = problemOf(group);
          const latest = group.bots.find((b) => b.skill_latest)?.skill_latest;
          return <section className="skill-group" key={group.id}>
            <h4>
              <Server size={16} aria-hidden /><span>{title}{title !== address && <small>{address}</small>}</span>
              {!problem && latest && group.bots.every((b) => !b.skill_latest || b.skill_latest === latest) &&
                <span className="skill-available">{t("可安装 {v}", { v: "v" + latest })}</span>}
            </h4>
            {problem && <p>{problem}</p>}
            {group.kind === "plugin" && !group.problem && rows.map((bot) => {
              const { target } = bot;
              const name = nameOf(bot);
              const profile = profileOf(bot);
              const status = skillStatus(bot);
              const actions = skillActions(group, bot);
              const authorized = indexer?.grants?.some((g) => !g.target_hidden && sameTarget(g.target, target));
              const accessLabel = authorized ? t("管理权限") : t("授权");
              return <div className="skill-row" key={target.identity || target.profile || "default"}>
                <AssistantFace profile={target.profile} face={panel.faceOf(target)} />
                <div className="skill-name">
                  <strong>{name}</strong>
                  <small>{profile !== name && <span>{profile}</span>}{status}</small>
                </div>
                <div className="skill-actions">
                  {bot !== pending && canManageAccess(bot, actions) &&
                    <button type="button" className="skill-access" disabled={busy} aria-haspopup="dialog"
                      aria-label={[accessLabel, name, profile, title].join(" · ")} onClick={() => void change(group, bot, "access")}>
                      <KeyRound size={15} aria-hidden />{accessLabel}
                    </button>}
                  {bot === pending ? <LoaderCircle size={18} className="spin" aria-label={t("正在读取…")} /> : actions.map((action) => {
                    const install = action === "install";
                    const label = install ? (bot.skill === "update" ? t("更新技能") : t("安装")) : t("移除");
                    return <button key={action} type="button" className={install ? "btn btn-soft" : "skill-remove"} disabled={busy}
                      aria-label={[label, name, profile, title].join(" · ")} onClick={() => void change(group, bot, action)}>{label}</button>;
                  })}
                </div>
              </div>;
            })}
          </section>;
        })}
      </div>
    </Sheet>
    {adding && <AddHermesLink pluginOnly base={directory?.base} onClose={() => setAdding(false)} onAdded={() => { setAdding(false); setQuery(""); refresh(); }} />}
    {access && <AgentAccess conf={access.conf} onChange={() => { onSaved(); refresh(); }} focused={{
      editor: access.grant ? { grant: access.grant } : { choice: {
        target: access.bot.target, name: grantLabel(nameOf(access.bot), access.conf.grants ?? []),
      } },
      face: panel.faceOf(access.bot.target),
      onClose: () => setAccess(undefined),
    }} />}
  </>;
}
