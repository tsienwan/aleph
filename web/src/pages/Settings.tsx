import { Activity, Bell, BookHeart, Bot, ChevronLeft, ChevronRight, Flower2, Globe, HardDrive, Info, PackageSearch, Server, ShieldCheck, SlidersHorizontal, Sparkles, SquareTerminal } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import { useBoot, useGet } from "../api";
import type { CodexSettings, HermesSettings, HostowerSettings, OpenClawSettings, SettingsData } from "../api";
import { DiagnosticsCard } from "../components/Diagnostics";
import { useMedia } from "../components/ui";
import { pref } from "../companion/prefs";
import { hapticsOn } from "../haptics";
import { getLangChoice, languages, t } from "../i18n";
import type { PasskeyList } from "../passkey";
import type { PushConf } from "../push";
import { getTheme } from "../theme";
import { AccountPane } from "./settings/AccountPane";
import type { SessionInfo } from "./settings/AccountPane";
import { AgentPane, clawSpec, codexSpec, hermesSpec } from "./settings/AgentPane";
import type { AgentConf } from "./settings/AgentPane";
import { GeneralPane } from "./settings/GeneralPane";
import { HostowerPane } from "./settings/HostowerPane";
import { IndexerPane } from "./settings/IndexerPane";
import type { IndexerConf } from "./settings/IndexerPane";
import { LumiboxPane } from "./settings/LumiboxPane";
import type { Lumibox } from "./settings/LumiboxPane";
import { MemoryPane } from "./settings/MemoryPane";
import { MetaPane } from "./settings/MetaPane";
import { NotifyPane } from "./settings/NotifyPane";
import { SunnyPane } from "./settings/SunnyPane";
import type { SunnyConf } from "./settings/SunnyPane";
import { Label, Status, Tile, hostOf, themes } from "./settings/parts";

// 设置页分成几项：手机上先列出各项、点进去看一项；电脑上左边是目录、右边是当前这一项。
// 每一项有自己的地址（/settings/lumibox 这样），刷新、返回都停在原处。

type SectionId =
  | "general"
  | "sunny"
  | "memory"
  | "notify"
  | "lumibox"
  | "indexer"
  | "meta"
  | "hermes"
  | "openclaw"
  | "codex"
  | "hostower"
  | "account"
  | "diagnostics";

interface SectionDef {
  id: SectionId;
  icon: LucideIcon;
  group: () => string | null;
  label: () => string;
  lead?: () => string;
}

const sections: SectionDef[] = [
  { id: "general", icon: SlidersHorizontal, group: () => null, label: () => t("通用") },
  {
    id: "sunny",
    icon: Flower2,
    group: () => null,
    label: () => t("小葵"),
    lead: () => t("陪你看片、看书、聊天的小伙伴。点她一下就能说话，按住能把她拎起来，拖到屏幕边上会扒住，再往外就收起来。"),
  },
  {
    id: "memory",
    icon: BookHeart,
    group: () => null,
    label: () => t("她记得的事"),
    lead: () => t("你们一起看过的、聊过的点点滴滴。小事会慢慢淡忘，珍藏的一直都在。"),
  },
  {
    id: "notify",
    icon: Bell,
    group: () => null,
    label: () => t("通知"),
    lead: () => t("有事要你处理时推到手机或电脑上，Aleph 没开着也收得到。"),
  },
  {
    id: "lumibox",
    icon: HardDrive,
    group: () => t("媒体"),
    label: () => "Lumibox",
    lead: () => t("视频、漫画、小说和文件页的内容都从这里来。"),
  },
  {
    id: "indexer",
    icon: PackageSearch,
    group: () => t("媒体"),
    label: () => t("资源搜索"),
    lead: () => t("在搜索页的“网上的资源”里找，看中哪条点一下，就由 Lumibox 下载。"),
  },
  {
    id: "meta",
    icon: Globe,
    group: () => t("媒体"),
    label: () => t("联网查资料"),
    lead: () => t("在作品的详情页点“换封面和简介”，从这几个网站查。"),
  },
  {
    id: "hermes",
    icon: Bot,
    group: () => t("Agent 和主机"),
    label: () => "Hermes",
    lead: () => t("接上以后就能在 Agent 页和 Hermes 聊天；它要做危险的事时会先停下来问你。"),
  },
  {
    id: "openclaw",
    icon: Sparkles,
    group: () => t("Agent 和主机"),
    label: () => "OpenClaw",
    lead: () => t("接上以后就能在 Agent 页和 OpenClaw 聊天。它的对话接口不报告工具进度，也不能在 Aleph 里审批。"),
  },
  {
    id: "codex",
    icon: SquareTerminal,
    group: () => t("Agent 和主机"),
    label: () => "Codex",
    lead: () => t("经 Aleph 节点和另一台机器上的 Codex 聊天：能看到它跑的命令和改的文件，能随时停下。"),
  },
  {
    id: "hostower",
    icon: Server,
    group: () => t("Agent 和主机"),
    label: () => "Hostower",
    lead: () => t("看主机状态，也能派任务；派出去的命令照常由 Hostower 判级，Aleph 不能批准任何请求。"),
  },
  {
    id: "account",
    icon: ShieldCheck,
    group: () => t("账号"),
    label: () => t("登录与设备"),
    lead: () => t("每次登录 30 天内有效。看到不认识的设备就让它退出，再换掉密码。"),
  },
  {
    id: "diagnostics",
    icon: Activity,
    group: () => t("账号"),
    label: () => t("连接诊断"),
    lead: () => t("出问题时先在这里查一遍。"),
  },
];

// useLatest 和 useGet 一样，但重新读取的时候先留着上一次的结果，目录上的状态不会闪一下。
function useLatest<T>(path: string, rev: number): T | null {
  const { data } = useGet<T>(path, rev);
  const last = useRef<T | null>(null);
  if (data) last.current = data;
  return data ?? last.current;
}

interface Summary {
  status?: { ok: boolean; text: string };
  sub?: string;
}

// useSummaries 是目录上每一项的状态和一行小字。哪一项改过（rev 变了）就重新读一遍。
function useSummaries(lb: Lumibox | undefined, rev: number): Record<SectionId, Summary> {
  const meta = useLatest<{ tmdb: boolean }>("/settings/meta", rev);
  const ix = useLatest<IndexerConf>("/settings/indexer", rev);
  const sunny = useLatest<SunnyConf>("/settings/sunny", rev);
  const hermes = useLatest<HermesSettings>("/settings/hermes", rev);
  const claw = useLatest<OpenClawSettings>("/settings/openclaw", rev);
  const cx = useLatest<CodexSettings>("/settings/codex", rev);
  const ho = useLatest<HostowerSettings>("/settings/hostower", rev);
  const me = useLatest<PasskeyList>("/auth/me", rev);
  const sess = useLatest<{ sessions: SessionInfo[] }>("/auth/sessions", rev);
  const push = useLatest<PushConf>("/push", rev);
  const conn = (c: Pick<AgentConf, "connected" | "url"> | null | undefined): Summary =>
    c
      ? {
          status: c.connected ? { ok: true, text: t("已连接") } : { ok: false, text: t("未连接") },
          sub: c.connected ? hostOf(c.url) : undefined,
        }
      : {};
  const theme = themes.find((x) => x.key === getTheme());
  const lang = getLangChoice();
  const langLabel = lang === "system" ? t("跟随系统") : languages.find((l) => l.code === lang)?.name;
  const keys = me?.passkeys.length ?? 0;
  return {
    general: {
      sub: [theme && t(theme.label), langLabel, hapticsOn() ? t("震动开") : t("震动关")]
        .filter(Boolean)
        .join(" · "),
    },
    sunny: sunny ? { sub: !pref("show") ? t("没显示") : sunny.connected ? sunny.model : t("还不会聊天") } : {},
    memory: {},
    lumibox: lb
      ? {
          status: lb.connected ? { ok: true, text: t("已连接") } : { ok: false, text: t("未连接") },
          sub: lb.connected
            ? `${hostOf(lb.url)} · ${lb.read_only ? t("只读") : t("可读写")}`
            : undefined,
        }
      : {},
    indexer: conn(ix),
    notify: push
      ? { sub: push.subs.length ? t("{n} 台设备在收", { n: push.subs.length }) : t("没开") }
      : {},
    meta: meta ? { sub: meta.tmdb ? t("TMDB 已填密钥") : t("TMDB 还没填密钥") } : {},
    hermes: conn(hermes?.hermes),
    openclaw: conn(claw?.openclaw),
    codex: conn(cx?.codex),
    hostower: conn(ho?.hostower),
    account: {
      sub: [
        sess && t("{n} 台设备", { n: sess.sessions.length }),
        me && (keys ? t("{n} 个 Passkey", { n: keys }) : t("没有 Passkey")),
      ]
        .filter(Boolean)
        .join(" · "),
    },
    diagnostics: {},
  };
}

function grouped(): { group: string | null; items: SectionDef[] }[] {
  const out: { group: string | null; items: SectionDef[] }[] = [];
  for (const s of sections) {
    const g = s.group();
    const last = out[out.length - 1];
    if (last && last.group === g) last.items.push(s);
    else out.push({ group: g, items: [s] });
  }
  return out;
}

// SettingsIndex 是手机上的设置首页：分组列出各项，每项带状态和一行小字，点进去是那一项。
function SettingsIndex({
  sums,
  version,
}: {
  sums: Record<SectionId, Summary>;
  version: string;
}) {
  return (
    <div className="page set-index">
      <header className="page-head">
        <h1>{t("设置")}</h1>
      </header>
      {grouped().map(({ group, items }, i) => (
        <div key={group ?? i}>
          {group && <Label>{group}</Label>}
          <div className="set-group">
            {items.map((s) => {
              const sum = sums[s.id];
              return (
                <Link key={s.id} to={`/settings/${s.id}`} className="set-row set-row-link">
                  <Tile icon={s.icon} />
                  <span className="row-text">
                    <strong>{s.label()}</strong>
                    {sum.sub && <span className="ellipsis">{sum.sub}</span>}
                  </span>
                  {sum.status && <Status ok={sum.status.ok}>{sum.status.text}</Status>}
                  <ChevronRight size={18} aria-hidden className="set-chev" />
                </Link>
              );
            })}
            {isLast(items) && (
              <div className="set-row">
                <Tile icon={Info} />
                <span className="row-text">
                  <strong>{t("版本")}</strong>
                </span>
                <span className="mono set-val">{version}</span>
              </div>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}

// 版本放在最后一组的末尾。
function isLast(items: SectionDef[]): boolean {
  return items[items.length - 1].id === sections[sections.length - 1].id;
}

export default function Settings() {
  const { section } = useParams();
  const { boot } = useBoot();
  const wide = useMedia("(min-width: 900px)");
  const loaded = useGet<SettingsData>("/settings");
  const [saved, setSaved] = useState<SettingsData | null>(null);
  const settings = saved ?? loaded.data;
  const [rev, setRev] = useState(0);
  const bump = () => setRev((r) => r + 1);
  const sums = useSummaries(settings?.lumibox, rev);
  const version = boot?.version ?? "…";

  // 换到另一项时回到顶上（手机上从目录点进来、电脑上切换左边的目录）
  useEffect(() => {
    window.scrollTo({ top: 0 });
  }, [section]);

  const cur = sections.find((s) => s.id === section);
  if (section && !cur) return <Navigate to="/settings" replace />;
  const id: SectionId | null = cur?.id ?? (wide ? "general" : null);
  if (!id) return <SettingsIndex sums={sums} version={version} />;
  const def = sections.find((s) => s.id === id)!;

  let pane: ReactNode;
  switch (id) {
    case "general":
      pane = <GeneralPane />;
      break;
    case "sunny":
      pane = <SunnyPane onSaved={bump} />;
      break;
    case "memory":
      pane = <MemoryPane />;
      break;
    case "lumibox":
      pane = settings ? (
        <LumiboxPane
          lb={settings.lumibox}
          onChange={(s) => {
            setSaved(s);
            bump();
          }}
        />
      ) : loaded.error ? (
        <p className="form-error" role="alert">
          {t("读不到设置。")} {loaded.error}
        </p>
      ) : null;
      break;
    case "notify":
      pane = <NotifyPane onSaved={bump} />;
      break;
    case "indexer":
      pane = <IndexerPane onSaved={bump} />;
      break;
    case "meta":
      pane = <MetaPane onSaved={bump} />;
      break;
    case "hermes":
      pane = <AgentPane key="hermes" spec={hermesSpec()} onSaved={bump} />;
      break;
    case "openclaw":
      pane = <AgentPane key="openclaw" spec={clawSpec()} onSaved={bump} />;
      break;
    case "codex":
      pane = <AgentPane key="codex" spec={codexSpec()} onSaved={bump} />;
      break;
    case "hostower":
      pane = <HostowerPane onSaved={bump} />;
      break;
    case "account":
      pane = <AccountPane onSaved={bump} />;
      break;
    case "diagnostics":
      pane = <DiagnosticsCard />;
      break;
  }
  const body = (
    <div className="set-pane" key={id}>
      <h2 className="set-title">{def.label()}</h2>
      {def.lead && <p className="set-lead">{def.lead()}</p>}
      {pane}
    </div>
  );

  if (!wide) {
    return (
      <div className="page set-sub">
        <Link to="/settings" className="set-back">
          <ChevronLeft size={22} aria-hidden />
          {t("设置")}
        </Link>
        {body}
      </div>
    );
  }
  return (
    <div className="page set-split">
      <nav className="set-nav" aria-label={t("设置")}>
        <h1>{t("设置")}</h1>
        {grouped().map(({ group, items }, i) => (
          <div key={group ?? i} className="set-nav-group">
            {group && <h3 className="set-label">{group}</h3>}
            {items.map((s) => {
              const st = sums[s.id].status;
              return (
                <Link
                  key={s.id}
                  to={`/settings/${s.id}`}
                  className="set-nav-item"
                  aria-current={s.id === id ? "page" : undefined}
                >
                  <Tile icon={s.icon} />
                  <span className="set-nav-label">{s.label()}</span>
                  {st && (
                    <Status ok={st.ok}>
                      <span className={st.ok ? undefined : "sr-only"}>{st.text}</span>
                    </Status>
                  )}
                </Link>
              );
            })}
          </div>
        ))}
        <p className="set-ver">Aleph {version}</p>
      </nav>
      {body}
    </div>
  );
}
