import { ChevronRight } from "lucide-react";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import { useBoot, useGet } from "../api";
import type { Boot, CodexSettings, HermesSettings, HostowerSettings, OpenClawSettings, SettingsData } from "../api";
import { DiagnosticsCard } from "../components/Diagnostics";
import { Loading } from "../components/Loading";
import { useMedia } from "../components/ui";
import { pref } from "../companion/prefs";
import { hapticsOn } from "../haptics";
import { useHosts } from "../hosts";
import { ago, getLangChoice, languages, t } from "../i18n";
import type { PasskeyList } from "../passkey";
import type { PushConf } from "../push";
import { getTheme } from "../theme";
import { AccountPane } from "./settings/AccountPane";
import { CredentialsPane } from "./settings/CredentialsPane";
import type { SessionInfo } from "./settings/AccountPane";
import { BackupPane } from "./settings/BackupPane";
import type { BackupState } from "./settings/BackupPane";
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
import { SkillsPane } from "./settings/SkillsPane";
import { SunnyPane } from "./settings/SunnyPane";
import type { SunnyConf } from "./settings/SunnyPane";
import { UpdatePane } from "./settings/UpdatePane";
import type { UpdateState } from "./settings/UpdatePane";
import { Label, Status, Tile, hostOf, themes } from "./settings/parts";
import { shownSections } from "./settings/sections";
import type { SectionDef, SectionId } from "./settings/sections";

// 设置页分成几项：手机上先列出各项、点进去看一项；电脑上左边是目录、右边是当前这一项。
// 每一项有自己的地址（/settings/lumibox 这样），刷新、返回都停在原处。

// useLatest 和 useGet 一样，但重新读取的时候先留着上一次的结果，目录上的状态不会闪一下；从别的页签回来也先画上次的。
function useLatest<T>(path: string, rev: number): T | null {
  const { data } = useGet<T>(path, rev, true);
  const last = useRef<T | null>(null);
  if (data) last.current = data;
  return data ?? last.current;
}

export interface Summary {
  status?: { ok: boolean; text: string };
  sub?: string;
  wait?: boolean; // 会有一行小字、还没读到：手机上先占着那一行，标题不会等它来了再往上挪
}

// useSummaries 是目录上每一项的状态和一行小字。哪一项改过（rev 变了）就重新读一遍。
// 第一次还没读到时，连没连上先照启动信息写（on），不用等每个接口都回来（Codex 要现场去问节点）。
function useSummaries(lb: Lumibox | undefined, on: Boot["services"], rev: number, ix: IndexerConf | null): Record<SectionId, Summary> {
  const meta = useLatest<{ tmdb: boolean }>("/settings/meta", rev);
  const sunny = useLatest<SunnyConf>("/settings/sunny", rev);
  const hermes = useLatest<HermesSettings>("/settings/hermes", rev);
  const claw = useLatest<OpenClawSettings>("/settings/openclaw", rev);
  const cx = useLatest<CodexSettings>("/settings/codex", rev);
  const ho = useLatest<HostowerSettings>("/settings/hostower", rev);
  const me = useLatest<PasskeyList>("/auth/me", rev);
  const sess = useLatest<{ sessions: SessionInfo[] }>("/auth/sessions", rev);
  const push = useLatest<PushConf>("/push", rev);
  const up = useLatest<UpdateState>("/update", rev);
  const bk = useLatest<BackupState>("/backup", rev);
  const state = (ok: boolean | undefined) => (ok === undefined ? undefined : { ok, text: ok ? t("已连接") : t("未连接") });
  const conn = (c: Pick<AgentConf, "connected" | "url"> | null | undefined, known?: boolean): Summary => ({
    status: state(c ? c.connected : known),
    sub: c?.connected ? hostOf(c.url) : undefined,
    wait: !c && known !== false,
  });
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
    sunny: sunny ? { sub: !pref("show") ? t("没显示") : sunny.connected ? sunny.model : t("还不会聊天") } : { wait: true },
    shortcuts: {},
    skills: {},
    credentials: {},
    ledger: {},
    memory: {},
    lumibox: {
      status: state(lb ? lb.connected : on?.lumibox),
      sub: lb?.connected ? `${hostOf(lb.url)} · ${lb.read_only ? t("只读") : t("可读写")}` : undefined,
      wait: !lb && on?.lumibox !== false,
    },
    indexer: conn(ix),
    notify: push
      ? { sub: push.subs.length ? t("{n} 台设备在收", { n: push.subs.length }) : t("没开") }
      : { wait: true },
    meta: meta ? { sub: meta.tmdb ? t("TMDB 已填密钥") : t("TMDB 还没填密钥") } : { wait: true },
    hermes: conn(hermes?.hermes, on?.hermes),
    openclaw: conn(claw?.openclaw, on?.openclaw),
    codex: conn(cx?.codex, on?.codex),
    hostower: conn(ho?.hostower, on?.hostower),
    account: {
      sub: sess && me ? `${t("{n} 台设备", { n: sess.sessions.length })} · ${keys ? t("{n} 个 Passkey", { n: keys }) : t("没有 Passkey")}` : undefined,
      wait: !sess || !me,
    },
    backup: bk ? { sub: bk.snapshots[0] ? t("最近一份：{when}", { when: ago(bk.snapshots[0].at) }) : t("还没有备份") } : { wait: true },
    diagnostics: {},
    update: up ? { sub: up.newer ? t("有新版本 {v}", { v: up.latest ?? "" }) : up.current } : { wait: true },
  };
}

const ShortcutsPane = lazy(() => import("./shortcuts/Library"));
const LedgerPane = lazy(() => import("./shortcuts/LedgerPane"));

function grouped(hosts: boolean): { group: string | null; items: SectionDef[] }[] {
  const out: { group: string | null; items: SectionDef[] }[] = [];
  for (const s of shownSections(hosts)) {
    const g = s.group(hosts);
    const last = out[out.length - 1];
    if (last && last.group === g) last.items.push(s);
    else out.push({ group: g, items: [s] });
  }
  return out;
}

// SettingsIndex 是手机上的设置首页：分组列出各项，每项带状态和一行小字，点进去是那一项。
function SettingsIndex({ sums }: { sums: Record<SectionId, Summary> }) {
  const hosts = useHosts();
  return (
    <div className="page set-index">
      <header className="page-head">
        <h1>{t("设置")}</h1>
      </header>
      {grouped(hosts).map(({ group, items }, i) => (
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
                    {(sum.sub || sum.wait) && <span className="ellipsis">{sum.sub || "\u00a0"}</span>}
                  </span>
                  {sum.status && <Status ok={sum.status.ok}>{sum.status.text}</Status>}
                  <ChevronRight size={18} aria-hidden className="set-chev" />
                </Link>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

export default function Settings() {
  const { section } = useParams();
  const { boot } = useBoot();
  const hosts = useHosts();
  const wide = useMedia("(min-width: 900px)");
  const loaded = useGet<SettingsData>("/settings", 0, true);
  const [saved, setSaved] = useState<SettingsData | null>(null);
  // 目录上的小字先用上次读到的；Lumibox 那一页改目录时要把整份交回去，等这次读到的
  const settings = saved ?? (loaded.read ? loaded.data : null);
  const [rev, setRev] = useState(0);
  const bump = () => setRev((r) => r + 1);
  const indexer = useLatest<IndexerConf>("/settings/indexer", rev);
  const sums = useSummaries((saved ?? loaded.data)?.lumibox, boot?.demo ? undefined : boot?.services, rev, indexer);
  const version = boot?.version ?? "…";

  // 换到另一项时回到顶上（手机上从目录点进来、电脑上切换左边的目录）
  useEffect(() => {
    window.scrollTo({ top: 0 });
  }, [section]);

  const sections = shownSections(hosts);
  const cur = sections.find((s) => s.id === section);
  if (section && !cur) return <Navigate to="/settings" replace />;
  const id: SectionId | null = cur?.id ?? (wide ? "general" : null);
  if (!id) return <SettingsIndex sums={sums} />;
  const def = sections.find((s) => s.id === id)!;

  let pane: ReactNode;
  switch (id) {
    case "credentials":
      pane = <CredentialsPane sections={sections} sums={sums} />;
      break;
    case "skills":
      pane = <SkillsPane indexer={indexer} onSaved={bump} sums={sums} />;
      break;
    case "shortcuts":
      pane = <Suspense fallback={null}><ShortcutsPane /></Suspense>;
      break;
    case "ledger":
      pane = <Suspense fallback={null}><LedgerPane /></Suspense>;
      break;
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
      ) : (
        <Loading />
      );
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
    case "backup":
      pane = <BackupPane onSaved={bump} />;
      break;
    case "diagnostics":
      pane = <DiagnosticsCard />;
      break;
    case "update":
      pane = <UpdatePane onSaved={bump} />;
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
        {body}
      </div>
    );
  }
  return (
    <div className="page set-split">
      <nav className="set-nav" aria-label={t("设置")}>
        <h1>{t("设置")}</h1>
        {grouped(hosts).map(({ group, items }, i) => (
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
