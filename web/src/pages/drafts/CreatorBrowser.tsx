import { CheckCircle2, Download, ExternalLink, LoaderCircle, RefreshCw, ScanLine } from "lucide-react";
import { useEffect, useRef, useState, type PointerEvent } from "react";
import { send, useGet } from "../../api";
import { ask } from "../../components/Sheet";
import { Segments } from "../../components/ui";
import { t } from "../../i18n";
import { platformName, type Platform } from "../../draft";
import { hasCreatorPage, type CreatorAccount } from "../../creatorSites";
import { CreatorLogo } from "../../components/CreatorLogo";
import { updateCreatorAccount, localCreator, resultText, type BrowserReply, type Capabilities, type Transport } from "../../publication";

type Point = { x: number; y: number };
type Touch = Point & { to_x: number; to_y: number };
function VerificationScreen({ src, touch }: { src: string; touch: (pos: Touch) => void }) {
  const start = useRef<Point | null>(null);
  const point = (e: PointerEvent<HTMLImageElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const unit = (v: number) => Math.max(0, Math.min(0.9999, v));
    return { x: unit((e.clientX - rect.left) / rect.width), y: unit((e.clientY - rect.top) / rect.height) };
  };
  return (
    <div className="creator-screen">
      <img
        src={"data:image/jpeg;base64," + src}
        draggable={false}
        alt={t("创作页登录与验证画面")}
        onPointerDown={(e) => {
          if (e.isPrimary && e.button === 0) {
            start.current = point(e);
            e.currentTarget.setPointerCapture(e.pointerId);
          }
        }}
        onPointerCancel={() => {
          start.current = null;
        }}
        onPointerUp={(e) => {
          if (!start.current || !e.isPrimary) return;
          const end = point(e);
          touch({ ...start.current, to_x: end.x, to_y: end.y });
          start.current = null;
        }}
      />
      <p className="set-note">{t("可直接在画面中点击或拖动。登录二维码只供本人使用。")}</p>
    </div>
  );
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
  const current = useRef(0);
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
    const id = ++current.current;
    let timer = 0,
      checks = 0;
    const controller = new AbortController();
    const receive = (r: BrowserReply) => {
      if (current.current !== id) return;
      setReply(r);
      onRead.current?.(r.state === "account" && (!linked || r.account === identity) ? (r.account ?? "") : "");
    };
    const run = async (action: "probe" | "open" | "ping") => {
      try {
        const r = vps
          ? await send<BrowserReply>("POST", "/publisher/browser", { platform, profile, action: action === "open" ? "open" : "view" }, controller.signal)
          : await localCreator(action, platform);
        if (current.current !== id) return;
        if (action === "ping") {
          if (r.state !== "connected") {
            receive(r);
            return;
          }
          if (managing && !cycle) {
            receive({ state: "idle" });
            return;
          }
          void run(verification ? "probe" : "open");
          return;
        }
        if (r.state === "loading" || r.state === "identity") {
          if (++checks >= 16) {
            receive({ state: "identity" });
            return;
          }
          receive({ state: "loading" });
        } else {
          receive(r);
          checks = 0;
        }
        if (["login", "verify", "identity", "loading"].includes(r.state)) {
          timer = window.setTimeout(() => void run("probe"), r.screen ? 2200 : 1100);
        }
      } catch (e) {
        if (current.current === id) {
          receive({ state: "offline" });
          setMessage((e as Error).message);
        }
      }
    };
    setMessage("");
    if (binding.current && binding.current === identity) {
      binding.current = "";
      return () => {
        current.current++;
      };
    }
    if (available) {
      if (!vps) void run("ping");
      else if (!managing || cycle) {
        receive({ state: "loading" });
        void run(verification ? "probe" : "open");
      }
    }
    return () => {
      clearTimeout(timer);
      controller.abort();
      current.current++;
    };
  }, [platform, profile, linked, identity, provider, available, cycle, verification, managing, vps]);
  const interact = async (action: "touch" | "forget", touch?: Touch) => {
    if (pending) return;
    if (action === "forget" && !(await ask(t("清除这个平台在 VPS 上的登录状态？"), t("清除"), { danger: true }))) return;
    setPending(true);
    try {
      const r = await send<BrowserReply>("POST", "/publisher/browser", { platform, profile, action, touch });
      if (action === "forget") {
        current.current++;
        setReply(r);
        onRead.current?.("");
      }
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
                    : login
                      ? t("请完成平台验证")
                      : reply.state === "forgotten"
                        ? t("登录已清除")
                        : reply.state === "idle"
                          ? t("连接创作页")
                          : resultText(reply.state))}
              </strong>
              {account && managing && <span>{t("创作页当前登录账号")}</span>}
            </div>
            {login && !vps ? (
              <button className="link" type="button" onClick={() => void localCreator("focus", platform)}>
                {t("打开")}
                <ExternalLink size={14} />
              </button>
            ) : (
              reply.state !== "loading" &&
              (!verification || (!account && !login)) && (
                <button
                  type="button"
                  disabled={disabled || pending}
                  className={account ? "icon-btn" : "btn btn-soft btn-sm"}
                  aria-label={account ? t("刷新") : undefined}
                  onClick={() => {
                    onRead.current?.("");
                    setCycle((x) => x + 1);
                  }}
                >
                  {account ? <RefreshCw size={16} /> : t("连接")}
                </button>
              )
            )}
          </div>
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
          {login && vps && reply.screen && <VerificationScreen src={reply.screen} touch={(p) => void interact("touch", p)} />}
          {managing && vps && reply.state !== "forgotten" && (
            <button type="button" className="link creator-forget" disabled={pending} onClick={() => void interact("forget")}>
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
