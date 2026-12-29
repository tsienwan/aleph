import { CheckCircle2, Download, ExternalLink, LoaderCircle, Maximize2, Minimize2, RefreshCw, ScanLine, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState, type PointerEvent } from "react";
import { send, useGet } from "../../api";
import { ask } from "../../components/Sheet";
import { Segments } from "../../components/ui";
import { t } from "../../i18n";
import { platformName, type Platform } from "../../draft";
import { hasCreatorPage, type CreatorAccount } from "../../creatorSites";
import { CreatorLogo } from "../../components/CreatorLogo";
import { updateCreatorAccount, localCreator, resultText, type BrowserReply, type Capabilities, type Transport } from "../../publication";
import { creatorMonitor, creatorTouch, loginPanel, type Touch } from "./creatorMonitor";

function VerificationScreen({ reply, touch }: { reply: BrowserReply; touch: (pos: Touch) => void }) {
  const start = useRef<{ x: number; y: number; id: number } | null>(null);
  const [full, setFull] = useState(false);
  const crop = loginPanel(reply.panel);
  const panel = full ? undefined : crop;
  const point = (e: PointerEvent<HTMLImageElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const unit = (v: number) => Math.max(0, Math.min(0.9999, v));
    return { x: unit((e.clientX - rect.left) / rect.width), y: unit((e.clientY - rect.top) / rect.height) };
  };
  return (
    <div className="creator-screen">
      <div className="creator-viewport" style={panel?.box}>
        {reply.screen ? (
          <img
            style={panel?.image}
            src={"data:image/jpeg;base64," + reply.screen}
            draggable={false}
            alt={t("创作页登录与验证画面")}
            onPointerDown={(e) => {
              if (e.isPrimary && e.button === 0) {
                start.current = { ...point(e), id: e.pointerId };
                e.currentTarget.setPointerCapture(e.pointerId);
              }
            }}
            onLostPointerCapture={() => {
              start.current = null;
            }}
            onPointerUp={(e) => {
              if (start.current?.id !== e.pointerId) return;
              const from = start.current;
              start.current = null;
              touch(creatorTouch(from, point(e), e.currentTarget.getBoundingClientRect(), e.pointerType));
            }}
          />
        ) : (
          <div className="creator-screen-wait" role="status">
            <LoaderCircle className="spin" size={24} aria-hidden />
            {t("正在更新登录画面…")}
          </div>
        )}
      </div>
      <div className="creator-screen-tools">
        <p className="set-note">{t("可直接在画面中点击或拖动。登录二维码只供本人使用。")}</p>
        {crop && (
          <button type="button" className="icon-btn" onClick={() => setFull(!full)} aria-label={full ? t("放大登录框") : t("查看完整画面")}>
            {full ? <Maximize2 size={16} /> : <Minimize2 size={16} />}
          </button>
        )}
      </div>
    </div>
  );
}

function loginProblem(state: string) {
  switch (state) {
    case "login_error":
      return t("小红书返回了登录错误页。请稍后重试，或使用本机 Chrome 登录。");
    case "outside":
      return t("页面已离开创作站点，已停止显示和操作。");
    case "page_unavailable":
      return t("VPS 浏览器无法加载创作页，请检查网络后重试。");
    case "unrecognized":
      return t("暂时无法识别登录画面，请刷新重试。");
  }
}

export function CreatorBrowser({
  platform,
  capabilities,
  target,
  profile = target?.id,
  onBound,
  provider,
  change,
  onAccount,
  managing,
  verification = false,
  disabled = false,
}: {
  platform: Platform;
  capabilities?: Capabilities;
  target?: CreatorAccount;
  profile?: string;
  onBound?: (a: CreatorAccount) => void;
  provider: Transport;
  change?: (v: Transport) => void;
  onAccount?: (s: string) => void;
  managing?: boolean;
  verification?: boolean;
  disabled?: boolean;
}) {
  const { data, error } = useGet<Capabilities>(capabilities ? null : "/publisher");
  const caps = capabilities ?? data;
  const [reply, setReply] = useState<BrowserReply>({ state: "idle" });
  const [message, setMessage] = useState("");
  const [cycle, setCycle] = useState(0);
  const [pending, setPending] = useState(false);
  const monitor = useRef<ReturnType<typeof creatorMonitor> | null>(null);
  const onRead = useRef(onAccount);
  useEffect(() => {
    onRead.current = onAccount;
  }, [onAccount]);
  const vps = provider === "vps";
  const identity = target?.identity;
  const linked = !!target;
  const binding = useRef("");
  const available = !!caps?.sites[platform] && (!vps || caps.vps);
  useEffect(() => {
    setMessage("");
    if (binding.current && binding.current === identity) {
      binding.current = "";
      return;
    }
    if (!available) return;
    const receive = (r: BrowserReply, error = "") => {
      setMessage(error);
      setReply(r);
      onRead.current?.(r.state === "account" && (!linked || r.account === identity) ? (r.account ?? "") : "");
    };
    const session = creatorMonitor((step, signal) => {
      if (!vps) return localCreator(step === "open" ? "open" : "probe", platform);
      const action = step === "open" ? "open" : step === "probe" ? "view" : "touch";
      const touch = typeof step === "object" ? step : undefined;
      return send<BrowserReply>("POST", "/publisher/browser", { platform, profile, action, touch }, signal);
    }, receive, vps);
    monitor.current = session;
    const connect = () => {
      if (managing && !cycle) return receive({ state: "idle" });
      receive({ state: "loading" });
      session.start(verification ? "probe" : "open");
    };
    if (vps) connect();
    else {
      void localCreator("ping", platform).then((r) => {
        if (monitor.current !== session) return;
        if (r.state === "connected") connect();
        else receive(r);
      }).catch((e: Error) => {
        if (monitor.current === session) receive({ state: "offline" }, e.message);
      });
    }
    return () => {
      session.stop();
      monitor.current = null;
    };
  }, [platform, profile, linked, identity, provider, available, cycle, verification, managing, vps]);
  const forget = async () => {
    if (pending || !(await ask(t("清除这个平台在 VPS 上的登录状态？"), t("清除"), { danger: true }))) return;
    setPending(true);
    try {
      const r = await send<BrowserReply>("POST", "/publisher/browser", { platform, profile, action: "forget" });
      monitor.current?.stop();
      setReply(r);
      onRead.current?.("");
    } catch (e) {
      setMessage((e as Error).message);
    } finally {
      setPending(false);
    }
  };
  const account = reply.state === "account" ? reply.account : "";
  const mismatch = !!(account && target?.identity && account !== target.identity);
  const bind = async () => {
    if (!account || !target || pending) return;
    setPending(true);
    setMessage("");
    try {
      const res = await updateCreatorAccount({ platform, id: target.id, ver: target.ver, action: "bind", identity: account, provider });
      const fresh = res.accounts.find((a) => a.id === target.id);
      if (fresh) {
        binding.current = account;
        onBound?.(fresh);
        onRead.current?.(account);
      }
    } catch (e) {
      setMessage((e as Error).message);
    } finally {
      setPending(false);
    }
  };
  const login = reply.state === "login" || reply.state === "verify";
  const updating = reply.state === "refreshing";
  const frame = vps && (updating || (login && !!reply.screen));
  const problem = vps && loginProblem(reply.state);
  const reconnect = () => {
    onRead.current?.("");
    setCycle((x) => x + 1);
  };
  return (
    <div className="creator-control">
      {change && (
        <Segments<Transport>
          value={provider}
          options={[
            { key: "vps", label: t("VPS 浏览器") },
            { key: "chrome", label: t("本机 Chrome") },
          ]}
          onChange={(v) => {
            if (!disabled && provider !== v) {
              onRead.current?.("");
              change(v);
            }
          }}
        />
      )}
      {error ? (
        <p className="form-error">{error}</p>
      ) : !caps ? (
        <LoaderCircle className="spin" size={16} />
      ) : !available ? (
        <div className="creator-help">
          <strong>{t("未启用 VPS 浏览器")}</strong>
          <p className="set-note">{t("部署时同时加载 docker-compose.browser.yml，即可用手机扫码登录和投稿。也可切换到本机 Chrome。")}</p>
        </div>
      ) : reply.state === "missing" ? (
        <div className="creator-help">
          <p className="set-note">{t("解压扩展包，在 Chrome 扩展程序页开启开发者模式，加载解压后的目录，再刷新 Aleph。")}</p>
          <a className="link" href="/api/v1/publisher/extension.zip" download>
            <Download size={15} />
            {t("下载 Chrome 扩展")}
          </a>
        </div>
      ) : (
        <>
          {problem ? (
            <div className="creator-problem" role="alert">
              <TriangleAlert size={20} aria-hidden />
              <p>{problem}</p>
              <div>
                {!verification && (
                  <button className="btn btn-soft btn-sm" type="button" disabled={disabled || pending} onClick={reconnect}>
                    {t("重新打开登录页")}
                  </button>
                )}
                {(verification || reply.state === "unrecognized") && (
                  <button className="link" type="button" disabled={disabled || pending} onClick={() => monitor.current?.start("probe")}>
                    {t("刷新")}
                  </button>
                )}
              </div>
            </div>
          ) : (
            <div className={"creator-identity" + (account ? " creator-connected" : "")} aria-live="polite">
              {!target && !managing && hasCreatorPage(platform) && <CreatorLogo platform={platform} size={28} />}
              {account && !managing && <span className="creator-where">{target ? t("当前登录") : platformName(platform)}</span>}
              {account && !mismatch && (!target || target.identity) ? (
                <CheckCircle2 size={20} className="creator-ok" />
              ) : reply.state === "loading" ? (
                <LoaderCircle size={18} className="spin" />
              ) : (
                <ScanLine size={20} />
              )}
              <div className="row-text">
                <strong dir="auto">
                  {account ||
                    (reply.state === "loading"
                      ? t("正在核对登录账号…")
                      : login || frame
                        ? t("请完成平台验证")
                        : reply.state === "forgotten"
                          ? t("登录已清除")
                          : reply.state === "idle"
                            ? t("连接创作页")
                            : resultText(reply.state === "closed" ? "offline" : reply.state))}
                </strong>
                {account && managing && <span>{t("创作页当前登录账号")}</span>}
              </div>
              {login && !vps ? (
                <button className="link" type="button" onClick={() => void localCreator("focus", platform)}>
                  {t("打开")}
                  <ExternalLink size={14} />
                </button>
              ) : frame ? (
                <button
                  type="button"
                  className="icon-btn"
                  disabled={updating || pending || disabled}
                  aria-label={t("刷新")}
                  onClick={() => monitor.current?.start("probe")}
                >
                  <RefreshCw size={16} />
                </button>
              ) : (
                reply.state !== "loading" &&
                (!verification || (!account && !login)) && (
                  <button
                    type="button"
                    disabled={disabled || pending}
                    className={account ? "icon-btn" : "btn btn-soft btn-sm"}
                    aria-label={account ? t("刷新") : undefined}
                    onClick={reconnect}
                  >
                    {account ? <RefreshCw size={16} /> : t("连接")}
                  </button>
                )
              )}
            </div>
          )}
          {mismatch && (
            <p role="alert" className="form-error">
              {t("请切换到「{name}」再刷新，当前登录账号不匹配。", { name: target!.identity! })}
            </p>
          )}
          {account && target && !target.identity && onBound && (
            <button type="button" className="btn btn-soft creator-bind" disabled={pending || disabled} onClick={() => void bind()}>
              {t("将「{name}」关联到「{alias}」", { name: account, alias: target.alias })}
            </button>
          )}
          {!vps && (mismatch || managing) && <p className="set-note">{t("本机 Chrome 使用当前浏览器的登录。在创作页切换账号后，请刷新核对。")}</p>}
          {frame && <VerificationScreen reply={reply} touch={(p) => !pending && !disabled && monitor.current?.touch(p)} />}
          {managing && vps && reply.state !== "forgotten" && (
            <button type="button" className="link creator-forget" disabled={pending} onClick={() => void forget()}>
              {t("清除 VPS 登录")}
            </button>
          )}
          {message && (
            <p className="form-error" role="alert">
              {message}
            </p>
          )}
        </>
      )}
    </div>
  );
}
