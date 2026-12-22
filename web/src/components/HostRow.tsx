import { ServerOff } from "lucide-react";
import { useEffect, useRef } from "react";
import type { Host } from "../api";
import { humanSize } from "../files";
import { t } from "../i18n";

// 一台主机一张卡片：名字和系统、三个用量圆环、网速和流量。卡片窄的时候上下排，宽的时候圆环在左、网速流量在右。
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
    ref.current?.style.setProperty("--v", `${value > 0 ? Math.max(1.5, Math.min(100, value)) : 0}%`);
  }, [value]);
  return <span ref={ref} className={`meter meter-${tone(value)} ${className}`} aria-hidden />;
}

// Gauge 是一项用量：圆环里写百分比，下面是名字和总量。
function Gauge({ label, value, total }: { label: string; value: number; total: string }) {
  const v = Math.round(value);
  return (
    <div className={`gauge gauge-${tone(value)}`} role="img" aria-label={`${label} ${v}%${total ? ` · ${total}` : ""}`}>
      <span className="gauge-dial">
        <svg viewBox="0 0 64 64" aria-hidden>
          <circle className="gauge-track" cx="32" cy="32" r="28.5" />
          {v > 0 && <circle className="gauge-arc" cx="32" cy="32" r="28.5" pathLength="100" strokeDasharray={`${Math.min(100, v)} 100`} />}
        </svg>
        <strong className="num">
          {v}
          <small>%</small>
        </strong>
      </span>
      <span className="gauge-name">{label}</span>
      <span className="gauge-total num">{total || "—"}</span>
    </div>
  );
}

export function HostCard({ host }: { host: Host }) {
  const live = host.up && host.known;
  const disk = diskOf(host);
  return (
    <article className={`card hc ${live ? "" : "hc-idle"}`}>
      <header className="hc-head">
        <span className={`hdot ${host.up ? "hdot-ok" : "hdot-off"}`} aria-hidden />
        <strong className="ellipsis">{host.name}</strong>
        <span className="hc-sub ellipsis num">{live ? [host.os ? shortOS(host.os) : "", t("运行 {when}", { when: uptimeShort(host.uptime) })].filter(Boolean).join(" · ") : host.up ? t("在线") : t("离线")}</span>
      </header>
      {live ? (
        <div className="hc-body">
          <div className="hc-gauges">
            <Gauge label={t("CPU")} value={host.cpu} total={host.ncpu ? t("{n} 核", { n: host.ncpu }) : ""} />
            <Gauge label={t("内存")} value={host.mem} total={host.mem_total ? size(host.mem_total) : ""} />
            <Gauge label={t("磁盘")} value={disk?.used ?? 0} total={disk ? size(disk.size) : ""} />
          </div>
          <dl className="hc-stats num">
            <div>
              <dt>{t("网速")}</dt>
              <dd className="hc-net" aria-label={t("下行 {a}，上行 {b}", { a: rate(host.rx), b: rate(host.tx) })}>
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
              </dd>
            </div>
            <div>
              <dt>{t("本期流量")}</dt>
              <dd>
                {host.traffic_limit ? (
                  <>
                    {size(host.traffic_used ?? 0)}
                    <span className="hc-of"> / {size(host.traffic_limit)}</span>
                  </>
                ) : (
                  <span className="hc-of">{t("不限")}</span>
                )}
              </dd>
              {!!host.traffic_limit && <Meter value={trafficOf(host)} />}
            </div>
          </dl>
        </div>
      ) : (
        <p className="hc-state">
          <ServerOff size={22} strokeWidth={1.6} aria-hidden />
          {host.up ? t("还没有采样数据") : t("Hostower 连不上这台主机")}
        </p>
      )}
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
