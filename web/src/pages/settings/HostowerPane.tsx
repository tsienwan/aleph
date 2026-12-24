import { ChevronRight, KeyRound, LoaderCircle } from "lucide-react";
import { useState } from "react";
import { send, useGet } from "../../api";
import type { HostowerSettings } from "../../api";
import { Loading } from "../../components/Loading";
import { HostowerLogo } from "../../components/Logos";
import { Sheet, ask, toast } from "../../components/Sheet";
import { Pill } from "../../components/ui";
import { t } from "../../i18n";
import { usePatient } from "../../keep";
import { Alerts } from "./Alerts";
import type { AlertsData } from "./Alerts";
import { Danger, ErrorLine, FormActions, Label, ServiceHead, Status, Tile, randomKey } from "./parts";

type HostowerConf = HostowerSettings["hostower"];

// HostowerPane 连接 Hostower。两个令牌各管一件事，都只在 Hostower 的网页上由所有者签发：
// 指标令牌只能读主机状态；会话令牌能看“助手”里的会话、接着说。哪个都不能批准请求。
export function HostowerPane({ onSaved }: { onSaved: () => void }) {
  const loaded = useGet<HostowerSettings>("/settings/hostower");
  const [saved, setSaved] = useState<HostowerConf | null>(null);
  const conf = saved ?? loaded.data?.hostower ?? null;
  // 主机告警在“断开连接”上面：有了结果再一起画，不然它刚画出来就被推下去；等久了先画它
  const watch = !!conf?.connected && conf.metrics;
  const alerts = useGet<AlertsData>(watch ? "/settings/alerts" : null, saved ? 1 : 0, true);
  const patient = usePatient(watch);
  const [editing, setEditing] = useState(false);
  const [url, setUrl] = useState("");
  const [metrics, setMetrics] = useState("");
  const [chat, setChat] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = async (p: Promise<HostowerSettings>, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      setSaved((await p).hostower);
      setEditing(false);
      setMetrics("");
      setChat("");
      onSaved();
    } catch (err) {
      fail((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  if (!conf) return loaded.error ? <ErrorLine error={loaded.error} /> : <Loading />;
  const edit = () => {
    setUrl(conf.url);
    setMetrics("");
    setChat("");
    setError(null);
    setEditing(true);
  };
  const same = conf.connected && url === conf.url;
  const fields = [
    { label: t("指标令牌（看主机状态）"), hint: "htm_…", has: conf.metrics, value: metrics, set: setMetrics, note: t("只能读主机状态。") },
    { label: t("会话令牌（接会话）"), hint: "htc_…", has: conf.chats, value: chat, set: setChat, note: t("看 Hostower 里和助手的会话、接着说。在 Hostower 的“设置 → 安全 → 会话接入”里签发。") },
  ];
  const sheet = editing && (
    <Sheet title={t("连接 Hostower")} keep onClose={() => setEditing(false)}>
      <form
        className="set-form"
        onSubmit={(e) => {
          e.preventDefault();
          run(
            send<HostowerSettings>("PUT", "/settings/hostower", {
              url,
              metrics_token: metrics,
              chat_token: chat,
            }),
          );
        }}
      >
        <label className="field">
          <span>{t("地址")}</span>
          <input
            type="url"
            inputMode="url"
            required
            autoFocus
            autoComplete="off"
            spellCheck={false}
            placeholder="https://hostower.example.com"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
          />
        </label>
        {fields.map((f) => (
          <label key={f.label} className="field">
            <span>{f.label}</span>
            <input
              type="password"
              autoComplete="off"
              spellCheck={false}
              placeholder={same && f.has ? t("不填就沿用已保存的") : f.hint}
              value={f.value}
              onChange={(e) => f.set(e.target.value)}
            />
            <small>{f.note}</small>
          </label>
        ))}
        <p className="set-note">{t("至少填一个令牌，哪个都不能批准请求。令牌加密保存在 Aleph 的后端，浏览器之后拿不到它们。")}</p>
        <ErrorLine error={error} />
        <FormActions
          busy={busy}
          busyLabel={t("正在连接…")}
          label={t("连接")}
          onCancel={() => setEditing(false)}
        />
      </form>
    </Sheet>
  );
  if (!conf.connected) {
    return (
      <>
        <div className="set-group">
          <div className="set-row set-state">
            <Tile icon={HostowerLogo} />
            <span className="row-text">
              <strong>Hostower</strong>
              <span>{t("连上之后能看主机状态、接着聊那边的会话")}</span>
            </span>
            <Status ok={false}>{t("未连接")}</Status>
          </div>
        </div>
        <Label>{t("连接方式")}</Label>
        <div className="set-group">
          <button type="button" className="set-row set-row-btn" onClick={edit}>
            <Tile icon={KeyRound} />
            <span className="row-text">
              <strong>{t("填地址和令牌")}</strong>
              <span>{t("有两种令牌，用哪样填哪个，都在 Hostower 的网页上签发")}</span>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </button>
        </div>
        {sheet}
      </>
    );
  }
  return (
    <>
      <ServiceHead
        icon={HostowerLogo}
        title={conf.url}
        onEdit={edit}
        facts={<Status ok>{t("已连接")}</Status>}
      />
      <Label>{t("令牌")}</Label>
      <div className="set-group">
        <div className="set-row">
          <span className="row-text">
            <strong>{t("主机状态")}</strong>
            <span>{t("指标令牌，只读")}</span>
          </span>
          <Pill ok={conf.metrics}>{conf.metrics ? t("已填") : t("没填")}</Pill>
        </div>
        <div className="set-row">
          <span className="row-text">
            <strong>{t("会话")}</strong>
            <span>{t("会话令牌，不能批准")}</span>
          </span>
          <Pill ok={conf.chats}>{conf.chats ? t("已填") : t("没填")}</Pill>
        </div>
      </div>
      {watch && patient && !alerts.data && !alerts.error ? (
        <Loading />
      ) : (
        <>
          {alerts.data && <Alerts data={alerts.data} stale={!alerts.read} error={alerts.error} />}
          <Danger
            title={t("断开连接")}
            hint={t("删掉 Aleph 里保存的 Hostower 令牌")}
            disabled={busy}
            onClick={async () =>
              (await ask(t("断开后，Aleph 会删掉保存的 Hostower 令牌。Hostower 里的令牌要你自己去停用或吊销。"), t("断开"), { danger: true })) &&
              run(send<HostowerSettings>("DELETE", "/settings/hostower"), toast.error)
            }
          />
        </>
      )}
      {sheet}
    </>
  );
}

// ---------- 用 Hostower 一键开启 Agent 接口 ----------

// Hostower 的“一键开启 Agent 接口”页面传回来的结果，只取连上它要用的。结果里没有密钥，密钥是 Aleph 自己生成的那份。
// host 是它在哪台主机上：记下来，才知道和 Hostower 会话里的哪个助手是同一个。哪个实例不取。
export interface LinkResult {
  ok: boolean;
  error?: string;
  kind?: string;
  host?: string;
  port?: number;
  url?: string;
}

function linkError(code: string | undefined): string {
  if (code === "denied") return t("在 Hostower 里被拒绝或取消了。");
  if (code === "bad-key" || code === "no-key")
    return t("密钥没有交接成功，再试一次。");
  if (code === "closed") return t("Hostower 的窗口关掉了，还没有完成。");
  if (code === "blocked")
    return t("浏览器拦住了弹出窗口，允许这个网站弹出窗口后再试。");
  if (code === "unsupported")
    return t("这个版本的 Hostower 还不能开启这种 Agent，先升级 Hostower。");
  return t("Hostower 里的请求没有完成（{state}）。", { state: code || "?" });
}

// linkAgent 打开 Hostower 的“开启 Agent 接口”页面（kind 说是哪种 Agent），把密钥交给它，等它把结果传回来。
// 只认 Hostower 那个来源、只认自己打开的那个窗口发来的消息；密钥只通过 postMessage 交给 Hostower 的来源，不进网址。
// 所有者要在 Hostower 里确认、选实例、批准，可能要等一阵，所以不设超时，窗口关掉就算结束。
function linkAgent(
  hostower: string,
  kind: string,
  key: string,
  onWait: () => void,
): Promise<LinkResult> {
  return new Promise((resolve) => {
    const origin = new URL(hostower).origin;
    const win = window.open(
      `${origin}/link/agent?kind=${encodeURIComponent(kind)}&from=${encodeURIComponent(window.location.origin)}`,
      "hostower-agent",
    );
    if (!win) return resolve({ ok: false, error: "blocked" });
    let done = false;
    const finish = (r: LinkResult) => {
      if (done) return;
      done = true;
      window.removeEventListener("message", onMessage);
      window.clearInterval(watch);
      resolve(r);
    };
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== origin || e.source !== win) return;
      const m = e.data as { type?: string; v?: number } & LinkResult;
      if (!m || m.v !== 1) return;
      if (m.type === "hostower.agent.ready") {
        onWait();
        win.postMessage({ type: "hostower.agent.key", v: 1, key }, origin);
      } else if (m.type === "hostower.agent.result") {
        finish({
          ok: !!m.ok,
          error: m.error,
          kind: m.kind,
          host: typeof m.host === "string" ? m.host : undefined,
          port: m.port,
          url: m.url,
        });
      }
    };
    window.addEventListener("message", onMessage);
    const watch = window.setInterval(
      () => win.closed && finish({ ok: false, error: "closed" }),
      1000,
    );
  });
}

// hostowerOrigin 取出 Hostower 的来源。密钥要交给它，所以只认 https；本机回环地址可以用 http。看不懂时返回空。
function hostowerOrigin(raw: string): string {
  try {
    const u = new URL(raw.trim());
    const local = u.protocol === "http:" && ["localhost", "127.0.0.1", "[::1]"].includes(u.hostname);
    return (u.protocol === "https:" || local) && !u.username && !u.password ? u.origin : "";
  } catch {
    return "";
  }
}

// HostowerRow 是“连接方式”里“用 Hostower 一键开启”那一行。它只用 Hostower 的网址打开那边的页面，由所有者在那里登录、批准，
// 用不到令牌，也读不到主机，所以主机收起来、甚至在部署时禁用了也照样能用。没连着 Hostower 时，点它先填网址（不保存）。
export function HostowerRow({
  kind,
  onDone,
  onError,
}: {
  kind: string;
  onDone: (key: string, r: LinkResult) => void;
  onError: (error: string) => void;
}) {
  const ho = useGet<HostowerSettings>("/settings/hostower", 0, true);
  const [state, setState] = useState<"idle" | "open" | "wait">("idle");
  const [addr, setAddr] = useState("");
  const [asking, setAsking] = useState(false);
  const [bad, setBad] = useState<string | null>(null);
  const known = ho.data?.hostower.url ?? "";
  const start = async (url: string) => {
    setState("open");
    const key = randomKey(); // 64 位十六进制，符合 Hostower 对密钥格式的要求
    const r = await linkAgent(url, kind, key, () => setState("wait"));
    setState("idle");
    if (r.ok) onDone(key, r);
    else onError(linkError(r.error));
  };
  const sub =
    state === "open"
      ? t("在 Hostower 里确认…")
      : state === "wait"
        ? t("等 Hostower 批准和执行…")
        : t("在 Hostower 上打开接口服务，地址和密钥自动填好");
  return (
    <>
      {/* 有没有连着、连的是哪个，以这次读到的为准：密钥要交给它。读不出来就问你填 */}
      <button type="button" className="set-row set-row-btn" disabled={state !== "idle" || (!ho.read && !ho.error)} onClick={() => (ho.read && known ? start(known) : setAsking(true))}>
        <Tile icon={HostowerLogo} />
        <span className="row-text">
          <strong>
            {t("用 Hostower 一键开启")}
            {known && <span className="set-badge">{t("推荐")}</span>}
          </strong>
          <span>{sub}</span>
        </span>
        {state === "idle" ? (
          <ChevronRight size={18} aria-hidden className="set-chev" />
        ) : (
          <LoaderCircle size={18} aria-hidden className="spin set-chev" />
        )}
      </button>
      {asking && (
        <Sheet title={t("用 Hostower 一键开启")} keep onClose={() => setAsking(false)}>
          <form
            className="set-form"
            onSubmit={(e) => {
              e.preventDefault();
              const origin = hostowerOrigin(addr);
              if (!origin) return setBad(t("地址必须是 https 开头的网址（只有本机可以用 http）。"));
              setBad(null);
              setAsking(false);
              void start(origin);
            }}
          >
            <label className="field">
              <span>{t("地址")}</span>
              <input
                type="url"
                inputMode="url"
                required
                autoFocus
                autoComplete="off"
                spellCheck={false}
                placeholder="https://hostower.example.com"
                value={addr}
                onChange={(e) => setAddr(e.target.value)}
              />
            </label>
            <p className="set-note">{t("会打开 Hostower 的页面，由它的所有者登录并批准。这里只用这个地址，不需要令牌，也不会带来主机的数据。")}</p>
            <ErrorLine error={bad} />
            <FormActions busy={false} busyLabel={t("正在连接…")} label={t("打开 Hostower")} onCancel={() => setAsking(false)} />
          </form>
        </Sheet>
      )}
    </>
  );
}

// ---------- Hermes、OpenClaw 和 Codex ----------
