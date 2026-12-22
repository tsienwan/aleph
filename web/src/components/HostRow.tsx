import { useEffect, useRef } from "react";
import type { Host } from "../api";
import { humanSize } from "../files";
import { t } from "../i18n";

// 主机列表（分层行）：手机上一台主机三层——名字和系统、CPU / 内存 / 磁盘三列、网速和流量；
// 电脑上同样的格子排成一行，所有数字成列对齐（表头是 HostHead）。
// 只放基本信息；挂载点、负载、内核这些细节在 Hostower 里看。
// 颜色只是辅助：数字总是写出来，离线用空心圈和文字表示。

export function tone(v: number): "ok" | "warn" | "bad" {
  return v >= 90 ? "bad" : v >= 75 ? "warn" : "ok";
}

// 流量这类大数：十以上不带小数，读起来更干净（773 GB、931 GB）。
function size(n: number): string {
  const s = humanSize(n);
  const m = /^(\d+(?:\.\d+)?)(.*)$/.exec(s);
  return m && Number(m[1]) >= 10 ? `${Math.round(Number(m[1]))}${m[2]}` : s;
}

// 系统名写短一点：去掉 “GNU/Linux” 和括号里的代号（Debian GNU/Linux 12 (bookworm) → Debian 12）。
function shortOS(os: string): string {
  return os.replace(/\s*GNU\/Linux/, "").replace(/\s*\([^)]*\)\s*$/, "").trim();
}

export function rate(n: number): string {
  return `${humanSize(Math.round(n))}/s`;
}

// 运行时间只写到天，不满一天写小时。
function uptimeShort(sec: number): string {
  const d = Math.floor(sec / 86400);
  return d > 0 ? t("{n} 天", { n: d }) : t("{h} 小时", { h: Math.floor(sec / 3600) });
}

// 最满的那个挂载点代表这台主机的磁盘。
const diskOf = (h: Host) => h.disks.reduce<Host["disks"][number] | null>((m, d) => (!m || d.used > m.used ? d : m), null);
const trafficOf = (h: Host) => (h.traffic_limit ? ((h.traffic_used ?? 0) / h.traffic_limit) * 100 : 0);

// 需要注意的项数：离线算一项，用到 90% 以上的每项算一项。
export function alertCount(hosts: Host[]): number {
  let n = 0;
  for (const h of hosts) {
    if (!h.up) n++;
    else if (h.known) n += [h.cpu, h.mem, diskOf(h)?.used ?? 0, trafficOf(h)].filter((v) => v >= 90).length;
  }
  return n;
}

// 有问题的排前面，离线的排最后，其余按名字。
export function sortHosts(hosts: Host[]): Host[] {
  const rank = (h: Host) => (!h.up ? 2 : alertCount([h]) ? 0 : 1);
  return [...hosts].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

function Meter({ value, className = "" }: { value: number; className?: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    ref.current?.style.setProperty("--v", `${Math.max(0, Math.min(100, value))}%`);
  }, [value]);
  return <span ref={ref} className={`meter meter-${tone(value)} ${className}`} aria-hidden />;
}

function Metric({ label, value }: { label: string; value: number }) {
  const v = Math.round(value);
  return (
    <span className={`hm hm-${tone(value)}`} role="img" aria-label={`${label} ${v}%`}>
      <span className="hm-top">
        <span className="hm-k">{label}</span>
        <strong className="num">{v}%</strong>
      </span>
      <Meter value={value} />
    </span>
  );
}

// HostHead 是电脑上的表头；手机上不显示。
export function HostHead() {
  return (
    <div className="hhead" aria-hidden>
      <span>{t("主机")}</span>
      <span>{t("CPU")}</span>
      <span>{t("内存")}</span>
      <span>{t("磁盘")}</span>
      <span>{t("网速")}</span>
      <span>{t("本期流量")}</span>
      <span className="hhead-end">{t("运行")}</span>
    </div>
  );
}

export function HostRow({ host }: { host: Host }) {
  const live = host.up && host.known;
  const disk = diskOf(host);
  const spec = [host.os ? shortOS(host.os) : "", host.ncpu ? t("{n} 核", { n: host.ncpu }) : "", host.mem_total ? humanSize(host.mem_total) : ""].filter(Boolean).join(" · ");
  return (
    <article className={`hr ${live ? "" : "hr-idle"}`}>
      <div className="hr-main">
        <span className="hr-name">
          <span className={`hdot ${host.up ? "hdot-ok" : "hdot-off"}`} aria-hidden />
          <strong className="ellipsis">{host.name}</strong>
        </span>
        {live ? (
          <>
            <span className="hr-meta ellipsis">{spec}</span>
            <span className="hr-up num">
              <span className="hr-up-k">{t("运行")} </span>
              {uptimeShort(host.uptime)}
            </span>
            <span className="hr-cpu">
              <Metric label={t("CPU")} value={host.cpu} />
            </span>
            <span className="hr-mem">
              <Metric label={t("内存")} value={host.mem} />
            </span>
            <span className="hr-disk">
              {disk ? <Metric label={t("磁盘")} value={disk.used} /> : <span className="dim">—</span>}
            </span>
            <span className="hr-net num" aria-label={t("下行 {a}，上行 {b}", { a: rate(host.rx), b: rate(host.tx) })}>
              <span>
                <span className="net-down" aria-hidden>
                  ↓
                </span>
                {rate(host.rx)}
              </span>
              <span>
                <span className="net-up" aria-hidden>
                  ↑
                </span>
                {rate(host.tx)}
              </span>
            </span>
            <span className={`hr-quota ${host.traffic_limit ? "" : "hr-quota-none"}`}>
              {host.traffic_limit ? (
                <>
                  <span className="hr-quota-text num">
                    <span className="hr-quota-k">{t("流量")} </span>
                    <strong>{size(host.traffic_used ?? 0)}</strong>
                    <span className="dim"> / {size(host.traffic_limit)}</span>
                  </span>
                  <Meter value={trafficOf(host)} />
                </>
              ) : (
                <span className="dim">{t("不限")}</span>
              )}
            </span>
          </>
        ) : (
          <span className="hr-state">{!host.up ? t("离线 · Hostower 连不上这台主机") : t("在线 · 还没有采样数据")}</span>
        )}
      </div>
    </article>
  );
}

// Summary 是标题下面的一句话：几台在线、几项需要注意、什么时候更新的。
export function Summary({ hosts, when }: { hosts: Host[]; when: string }) {
  const online = hosts.filter((h) => h.up).length;
  const n = alertCount(hosts);
  return (
    <p className="hsum">
      <strong className="num">
        {online}/{hosts.length}
      </strong>{" "}
      {t("在线")}
      {" · "}
      {n > 0 ? <span className="hsum-bad">{t("{n} 项需要注意", { n })}</span> : <span>{t("一切正常")}</span>}
      {" · "}
      {t("{when}更新", { when })}
      <span className="hsum-wide">{" · " + t("每 15 秒刷新")}</span>
    </p>
  );
}
