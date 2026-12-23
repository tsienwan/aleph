import { useCallback, useEffect, useState } from "react";
import { get, useBoot } from "../api";
import type { HostsData } from "../api";
import { HostCard, Summary, sortHosts } from "../components/HostRow";
import { HostowerLogo } from "../components/Logos";
import { Empty, Page } from "../components/ui";
import { ago, t } from "../i18n";

// 主机页：只读的主机状态（Hostower 的指标令牌）。要查什么、做什么，在 Agent 页跟助手说。

const REFRESH = 15_000;

export default function Hosts() {
  const { boot } = useBoot();
  const connected = !!boot?.services?.hostower;
  const [data, setData] = useState<HostsData | null>(null);
  const [error, setError] = useState<string | null>(null);

  const loadHosts = useCallback(async () => {
    try {
      setData(await get<HostsData>("/hosts"));
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, []);

  useEffect(() => {
    if (!connected) return;
    loadHosts();
    const timer = window.setInterval(() => document.visibilityState === "visible" && loadHosts(), REFRESH);
    return () => window.clearInterval(timer);
  }, [connected, loadHosts]);

  if (boot && !connected) {
    return (
      <Page title={t("主机")}>
        <Empty icon={HostowerLogo} to="/settings/hostower" title={t("还没有连接 Hostower")} hint={t("在设置里填 Hostower 的地址和指标令牌，就能在这里看各台主机的状态。")} action={t("去设置")} />
      </Page>
    );
  }

  const hosts = sortHosts(data?.hosts ?? []);
  return (
    <Page title={t("主机")}>
      {data?.demo && <p className="form-hint">{t("这是演示数据。在设置里连接 Hostower 后显示真实的主机。")}</p>}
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
    </Page>
  );
}
