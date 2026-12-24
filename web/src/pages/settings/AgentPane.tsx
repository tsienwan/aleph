import { ChevronRight, FileCode, KeyRound } from "lucide-react";
import { useState } from "react";
import { send, useBoot, useGet } from "../../api";
import type { CodexNode, HoAgent, ModelOptions } from "../../api";
import { sandboxName } from "../../components/Diagnostics";
import { Loading } from "../../components/Loading";
import { CodexLogo, HermesLogo, OpenClawLogo } from "../../components/Logos";
import type { IconType } from "../../components/Logos";
import { CopyButton } from "../../components/Markdown";
import { Sheet, ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { usePatient } from "../../keep";
import { HermesModels } from "./HermesModels";
import { HostowerRow } from "./HostowerPane";
import { SameAgent } from "./SameAgent";
import type { LinkResult } from "./HostowerPane";
import { Danger, ErrorLine, FormActions, Label, ServiceHead, Status, Tile, randomKey } from "./parts";

export interface AgentConf {
  connected: boolean;
  url: string;
  node?: CodexNode; // 只有 Codex 节点有
  error?: string;
}

// AgentSpec 是两种 Agent 不一样的地方：名字、路径、表单的字样和“帮我生成配置”给出的内容。
interface AgentSpec {
  kind: "hermes" | "openclaw" | "codex";
  hostower: boolean; // 能不能让 Hostower 一键开好
  name: string;
  icon: IconType;
  urlLabel: string;
  keyLabel: string;
  urlPlaceholder: string;
  keyPlaceholder: string;
  defaultUrl: string;
  defaultPort: number;
  note: string;
  linkHint: string;
  snippetName: string;
  snippetHint: string;
  snippet: (url: string, key: string) => { url: string; text: string };
  disconnectAsk: string;
  // fresh 为真时 Hostower 换上的新密钥要给你复制一次（OpenClaw 的控制界面要用它重新登录）
  showFresh: boolean;
}

// hermesSnippet 给出 Hermes 那边要加的几行配置。地址没填时按“Hermes 和 Aleph 在同一台机器上”填；
// 填的是内网地址时让 Hermes 监听那个地址。
function hermesSnippet(raw: string, key: string): { url: string; text: string } {
  let u = raw.trim() || "http://127.0.0.1:8642";
  let host = "127.0.0.1";
  let port = "8642";
  try {
    const p = new URL(u);
    if (/^\d+\.\d+\.\d+\.\d+$/.test(p.hostname)) host = p.hostname;
    if (p.protocol === "http:") port = p.port || "80";
    else host = "127.0.0.1"; // 走 https 时前面有反代，Hermes 只监听本机
  } catch {
    u = "http://127.0.0.1:8642";
  }
  return {
    url: u,
    text: `API_SERVER_ENABLED=true\nAPI_SERVER_KEY=${key}\nAPI_SERVER_HOST=${host}\nAPI_SERVER_PORT=${port}`,
  };
}

// clawSnippet 给出 OpenClaw 网关要加的配置（~/.openclaw/openclaw.json，JSON5）：打开对话接口、用令牌认证。
// 地址是本机回环时只监听本机；是内网地址时监听局域网（只在内网里用，公网要放在 https 反代后面）。
function clawSnippet(raw: string, token: string): { url: string; text: string } {
  const url = raw.trim() || "http://127.0.0.1:18789";
  let bind = "loopback";
  let port = "18789";
  try {
    const u = new URL(url);
    if (u.protocol === "http:") {
      port = u.port || "80";
      if (!["127.0.0.1", "localhost", "[::1]"].includes(u.hostname)) bind = "lan";
    }
  } catch {
    // 地址不对就按本机
  }
  return {
    url,
    text: `{
  gateway: {
    port: ${port},
    bind: "${bind}",
    auth: { mode: "token", token: "${token}" },
    http: { endpoints: { chatCompletions: { enabled: true } } },
  },
}`,
  };
}

export const hermesSpec = (): AgentSpec => ({
  kind: "hermes",
  name: "Hermes",
  icon: HermesLogo,
  urlLabel: t("接口地址"),
  keyLabel: t("接口密钥"),
  hostower: true,
  urlPlaceholder: "https://hermes.example.com",
  keyPlaceholder: "API_SERVER_KEY",
  defaultUrl: "http://127.0.0.1:8642",
  defaultPort: 8642,
  note: t(
    "填 Hermes 接口服务（API server）的地址和它配置里的 API_SERVER_KEY。要用 https；本机和内网地址（比如 WireGuard 里的地址）可以用 http。密钥加密保存在 Aleph 的后端，浏览器之后拿不到它。",
  ),
  linkHint: t(
    "支持在 Hostower 里装的 Hermes（容器版和命令行版都行）。会换掉 Hermes 的接口密钥并重启它，正在进行的对话会中断。",
  ),
  snippetName: ".env",
  snippetHint: t(
    "把下面几行加到 Hermes 所在机器的 ~/.hermes/.env 里（已有的同名行改掉），重启 Hermes（hermes gateway），再点“连接”。",
  ),
  snippet: hermesSnippet,
  disconnectAsk: t(
    "断开后，Aleph 会删掉保存的 Hermes 接口密钥。聊天记录留着，重新连上还能看。",
  ),
  showFresh: false,
});

export const clawSpec = (): AgentSpec => ({
  kind: "openclaw",
  name: "OpenClaw",
  icon: OpenClawLogo,
  urlLabel: t("网关地址"),
  keyLabel: t("网关令牌"),
  hostower: true,
  urlPlaceholder: "http://127.0.0.1:18789",
  keyPlaceholder: "gateway.auth.token",
  defaultUrl: "http://127.0.0.1:18789",
  defaultPort: 18789,
  note: t(
    "填 OpenClaw 网关的地址和网关令牌。网关要打开对话接口（chatCompletions）。要用 https；本机和内网地址可以用 http。令牌加密保存在 Aleph 的后端。",
  ),
  linkHint: t(
    "支持在 Hostower 里装的容器版 OpenClaw。会换掉网关令牌、打开对话接口并重建容器：正在进行的对话会中断，控制界面和别的客户端要用新令牌重新登录。",
  ),
  snippetName: "openclaw.json",
  snippetHint: t(
    "把下面的设置合并进 OpenClaw 所在机器的 ~/.openclaw/openclaw.json，运行 openclaw gateway restart，再点“连接”。",
  ),
  snippet: clawSnippet,
  disconnectAsk: t(
    "断开后，Aleph 会删掉保存的 OpenClaw 网关令牌。聊天记录留着，重新连上还能看。",
  ),
  showFresh: true,
});

// nodeSnippet 给出启动 Aleph 节点的命令（Linux 和 macOS）：先把生成的密钥写进密钥文件，再启动节点。
// 地址是本机或 https（前面有反代）时节点只监听本机；是内网的 http 地址时监听那个地址。
function nodeSnippet(raw: string, key: string): { url: string; text: string } {
  const url = raw.trim() || "http://127.0.0.1:7690";
  let addr = "127.0.0.1:7690";
  try {
    const u = new URL(url);
    if (u.protocol === "http:") addr = `${u.hostname.replace(/^\[|\]$/g, "")}:${u.port || "80"}`;
  } catch {
    // 地址不对就按本机
  }
  return {
    url,
    text: `mkdir -p ~/.config/aleph-node\nprintf '%s\\n' '${key}' > ~/.config/aleph-node/key\nchmod 600 ~/.config/aleph-node/key\naleph-node -addr ${addr} -key-file ~/.config/aleph-node/key -workdir ~/projects -sandbox read-only`,
  };
}

export const codexSpec = (): AgentSpec => ({
  kind: "codex",
  hostower: false,
  name: "Codex",
  icon: CodexLogo,
  urlLabel: t("节点地址"),
  keyLabel: t("访问密钥"),
  urlPlaceholder: "http://127.0.0.1:7690",
  keyPlaceholder: "anode_…",
  defaultUrl: "http://127.0.0.1:7690",
  defaultPort: 7690,
  note: t(
    "填 Aleph 节点的地址和访问密钥（节点第一次启动时生成，在它打印的密钥文件里）。要用 https；本机和内网地址可以用 http。密钥加密保存在 Aleph 的后端。",
  ),
  linkHint: t(
    "节点（aleph-node）装在有 Codex 的机器上，那台机器要先装好 Codex CLI 并登录。工作目录和沙箱在启动节点时定，Aleph 改不了；Codex 在这里没有审批，沙箱不允许的操作会直接失败。节点不读那台机器上 Codex 自己的配置（免得它放宽沙箱），里面设的 MCP 服务和模型不生效，登录信息照用。",
  ),
  snippetName: "shell",
  snippetHint: t(
    "在装着 Codex 的机器上运行下面几行（把 ~/projects 换成想让 Codex 工作的目录；要让它改文件，把 read-only 换成 workspace-write），再点“连接”。",
  ),
  snippet: nodeSnippet,
  disconnectAsk: t("断开后，Aleph 会删掉保存的节点访问密钥。聊天记录留着，重新连上还能看。"),
  showFresh: false,
});

// AgentPane 连接 Hermes 或 OpenClaw 的接口。接口密钥等于“能让 Agent 执行命令”，只保存在 Aleph 的后端。
export function AgentPane({ spec, onSaved }: { spec: AgentSpec; onSaved: () => void }) {
  const path = `/settings/${spec.kind}`;
  const loaded = useGet<Record<string, AgentConf>>(path);
  const [saved, setSaved] = useState<AgentConf | null>(null);
  const conf = saved ?? loaded.data?.[spec.kind] ?? null;
  // “断开连接”上面的两组：选模型时列哪几家、和 Hostower 里的合并。都有了结果再和它一起画，不然它刚画出来就被推下去；
  // 等久了先画它。连不上时不等，那时正要点它
  const on = !!conf?.connected;
  const { boot, error: noBoot } = useBoot();
  const models = useGet<ModelOptions>(on && spec.kind === "hermes" ? "/chats/models?agent=hermes" : null, 0, true);
  const hosts = useGet<{ agents: HoAgent[] }>(on && boot?.services?.hostower_chats ? "/hostower/agents" : null, 0, true);
  const patient = usePatient(on);
  const wait = patient && !conf?.error && ((!boot && !noBoot) || (spec.kind === "hermes" && !models.data && !models.error) || (!!boot?.services?.hostower_chats && !hosts.data && !hosts.error));
  // mode：choose 是还没连上时的两个入口；form 是填地址和密钥（连上之后点“更改”也是它）
  const [mode, setMode] = useState<"choose" | "form" | null>(null);
  const [url, setUrl] = useState("");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [snippet, setSnippet] = useState("");
  const [note, setNote] = useState<string | null>(null);
  // fresh 是 Hostower 刚换上的网关令牌：只在这个页面里留着给你复制，Aleph 的后端不会再把它交给浏览器。
  const [fresh, setFresh] = useState<string | null>(null);

  const connect = async (u: string, k: string, host = "") =>
    (await send<Record<string, AgentConf>>("PUT", path, { url: u, key: k, host }))[spec.kind];

  // linked 是 Hostower 开好以后：有地址就直接连（Agent 刚重启，连不上就隔几秒再试），
  // 没有地址（Agent 监听在所有地址上）就把密钥填好，让你补一个 Aleph 能访问到的地址。
  const linked = async (k: string, r: LinkResult) => {
    if (spec.showFresh) setFresh(k);
    setKey(k);
    setSnippet("");
    setMode("form");
    if (!r.url) {
      setUrl("");
      setNote(
        t(
          "Hostower 已经开好了。{name} 监听在所有地址上，填一个 Aleph 能访问到的地址（端口 {port}），再点“连接”。",
          { name: spec.name, port: r.port ?? spec.defaultPort },
        ),
      );
      return;
    }
    setUrl(r.url);
    setNote(t("Hostower 已经开好了，正在连接 {name}…", { name: spec.name }));
    setBusy(true);
    setError(null);
    for (let i = 0; i < 10; i++) {
      try {
        setSaved(await connect(r.url, k, r.host));
        setMode(null);
        setKey("");
        setNote(null);
        setBusy(false);
        onSaved();
        return;
      } catch (err) {
        if (i === 9) setError((err as Error).message);
        else await new Promise((ok) => window.setTimeout(ok, 4000));
      }
    }
    setNote(null);
    setBusy(false);
  };

  // generate 在浏览器里生成一个随机密钥，填进密钥框，并给出 Agent 那边要加的配置。
  const generate = () => {
    const k = randomKey();
    const s = spec.snippet(url, k);
    setUrl(s.url);
    setKey(k);
    setSnippet(s.text);
    setMode("form");
  };

  const run = async (p: Promise<AgentConf>, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      setSaved(await p);
      setMode(null);
      setKey("");
      setSnippet("");
      onSaved();
    } catch (err) {
      fail((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  // 一键开好以后：还在连接时放在表单里一起看，连上了单独一个弹窗，记下了才关
  const freshBox = fresh && (
    <div className="set-snippet">
      <p className="set-note">
        {t(
          "这是 {name} 的新令牌。它的控制界面和别的客户端要用它重新登录。它只显示这一次，离开这个页面就看不到了。",
          { name: spec.name },
        )}
      </p>
      <figure className="md-code">
        <figcaption className="md-code-head">
          <span>{spec.keyLabel}</span>
          <CopyButton text={fresh} label={t("复制令牌")} />
        </figcaption>
        <pre>
          <code>{fresh}</code>
        </pre>
      </figure>
    </div>
  );

  if (!conf) return loaded.error ? <ErrorLine error={loaded.error} /> : <Loading />;
  const Icon = spec.icon;

  const same = conf.connected && url === conf.url;
  const cancel = () => {
    setMode(null);
    setSnippet("");
    setNote(null);
    setError(null);
  };
  const sheet =
    mode === "form" ? (
      <Sheet title={t("连接 {name}", { name: spec.name })} keep onClose={cancel}>
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            run(connect(url, key));
          }}
        >
          {note && <p className="set-note set-note-strong">{note}</p>}
          <div className="set-fields">
            <label className="field">
              <span>{spec.urlLabel}</span>
              <input
                type="url"
                inputMode="url"
                required
                autoFocus
                autoComplete="off"
                spellCheck={false}
                placeholder={spec.urlPlaceholder}
                value={url}
                onChange={(e) => setUrl(e.target.value)}
              />
            </label>
            <label className="field">
              <span>{spec.keyLabel}</span>
              <input
                type="password"
                autoComplete="off"
                spellCheck={false}
                required={!same}
                placeholder={same ? t("不填就沿用已保存的") : spec.keyPlaceholder}
                value={key}
                onChange={(e) => setKey(e.target.value)}
              />
            </label>
          </div>
          <p className="set-note">{spec.note}</p>
          {snippet && (
            <div className="set-snippet">
              <p className="set-note">{spec.snippetHint}</p>
              <figure className="md-code">
                <figcaption className="md-code-head">
                  <span>{spec.snippetName}</span>
                  <CopyButton text={snippet} label={t("复制配置")} />
                </figcaption>
                <pre>
                  <code>{snippet}</code>
                </pre>
              </figure>
            </div>
          )}
          {freshBox}
          <ErrorLine error={error} />
          <FormActions
            busy={busy}
            busyLabel={t("正在连接…")}
            label={t("连接")}
            onCancel={cancel}
            extra={
              !same &&
              !snippet &&
              !fresh && (
                <button type="button" className="set-text-btn" onClick={generate}>
                  {t("还没配置过？帮我生成配置")}
                </button>
              )
            }
          />
        </form>
      </Sheet>
    ) : (
      fresh && (
        <Sheet title={t("{name} 的新令牌", { name: spec.name })} keep onClose={() => setFresh(null)}>
          {freshBox}
          <div className="sheet-actions">
            <button type="button" className="btn btn-primary" onClick={() => setFresh(null)}>
              {t("我记下了")}
            </button>
          </div>
        </Sheet>
      )
    );

  if (!conf.connected) {
    return (
      <>
        {/* 上面一块写清现在的状态，下面一组是三种连接方式，和设置页别处的列表一个样子 */}
        <div className="set-group">
          <div className="set-row set-state">
            <Tile icon={Icon} />
            <span className="row-text">
              <strong>{spec.name}</strong>
              <span>{t("连上之后就能在 Agent 页里用")}</span>
            </span>
            <Status ok={false}>{t("未连接")}</Status>
          </div>
        </div>
        <Label>{t("选一种方式连接")}</Label>
        <div className="set-group">
          {spec.hostower && <HostowerRow kind={spec.kind} onDone={linked} onError={toast.error} />}
          <button
            type="button"
            className="set-row set-row-btn"
            onClick={() => {
              setUrl("");
              setKey("");
              setMode("form");
            }}
          >
            <Tile icon={KeyRound} />
            <span className="row-text">
              <strong>{t("手动填写")}</strong>
              <span>{spec.kind === "codex" ? t("节点已经在运行时，填地址和访问密钥") : t("接口服务已经开好时，填地址和密钥")}</span>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </button>
          <button type="button" className="set-row set-row-btn" onClick={generate}>
            <Tile icon={FileCode} />
            <span className="row-text">
              <strong>{t("帮我生成配置")}</strong>
              <span>
                {spec.kind === "codex"
                  ? t("生成密钥和启动节点的命令")
                  : t("生成密钥和要加到 {file} 里的设置", { file: spec.snippetName })}
              </span>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </button>
        </div>
        <p className="set-foot">{spec.linkHint}</p>
        {sheet}
      </>
    );
  }

  return (
    <>
      <ServiceHead
        icon={Icon}
        title={conf.url}
        onEdit={() => {
          setUrl(conf.url);
          setKey("");
          setMode("form");
        }}
        facts={
          conf.error ? <Status ok={false}>{t("连不上")}</Status> : <Status ok>{t("已连接")}</Status>
        }
      />
      {conf.node && (
        <div className="set-group set-gap">
          <div className="set-row">
            <span className="row-text">
              <strong>{t("工作目录")}</strong>
              <span>{conf.node.workdir}</span>
            </span>
          </div>
          <div className="set-row">
            <span className="row-text">
              <strong>{t("沙箱")}</strong>
              <span>{sandboxName(conf.node.sandbox)}</span>
            </span>
          </div>
          <div className="set-row">
            <span className="row-text">
              <strong>{t("版本和模型")}</strong>
              <span>{[conf.node.version, conf.node.model || t("默认模型")].join(" · ")}</span>
            </span>
          </div>
        </div>
      )}
      {conf.error && <ErrorLine error={conf.error} />}
      {wait ? (
        <Loading />
      ) : (
        <>
          {models.data && <HermesModels list={models.data.providers} stale={!models.read} error={models.error} />}
          {hosts.data && <SameAgent kind={spec.kind} name={spec.name} agents={hosts.data.agents} stale={!hosts.read} error={hosts.error} />}
          <Danger
            title={t("断开连接")}
            hint={t("聊天记录留着，重新连上还能看")}
            disabled={busy}
            onClick={async () =>
              (await ask(spec.disconnectAsk, t("断开"), { danger: true })) &&
              run(send<Record<string, AgentConf>>("DELETE", path).then((r) => r[spec.kind]), toast.error)
            }
          />
        </>
      )}
      {sheet}
    </>
  );
}

// ---------- 登录与设备 ----------
