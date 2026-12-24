import { ChevronsUpDown } from "lucide-react";
import { useState } from "react";
import { send } from "../../api";
import { PickMenu } from "../../components/PickMenu";
import { toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { ErrorLine, Label, Switch } from "./parts";

interface Conf {
  offline: boolean;
  disk: number; // 用到百分之几时提醒，0 是不提醒
  mem: number;
  traffic: number;
}

export interface AlertsData {
  alerts: Conf;
  ready: boolean;
}

const steps = ["0", "70", "80", "85", "90", "95"] as const;

// Alerts 是主机告警：哪台主机连不上了、磁盘、内存、流量快满了，铃铛里提醒，也能推送。没填指标令牌时看不到主机状态，不显示。
// data 由 HostowerPane 读好；stale 是画的还是上次读到的：改一项要把整份交回去，等这次的到了才能改。error 是这次没读出来。
export function Alerts({ data, stale, error }: { data: AlertsData; stale: boolean; error: string | null }) {
  const [saved, setSaved] = useState<Conf | null>(null);
  const conf = saved ?? data.alerts;
  if (!data.ready) return null;
  const put = async (next: Conf) => {
    setSaved(next);
    try {
      setSaved((await send<{ alerts: Conf }>("PUT", "/settings/alerts", next)).alerts);
    } catch (e) {
      setSaved(conf);
      toast.error((e as Error).message);
    }
  };
  const label = (n: number) => (n ? t("用到 {n}%", { n }) : t("不提醒"));
  const pick = (what: "disk" | "mem" | "traffic", title: string, hint: string) => (
    <PickMenu
      title={title}
      className="set-row set-row-btn"
      disabled={stale}
      value={String(conf[what])}
      options={[...new Set<string>([...steps, String(conf[what])])].sort((a, b) => Number(a) - Number(b)).map((v) => ({ key: v, label: label(Number(v)) }))}
      onPick={(v) => put({ ...conf, [what]: Number(v) })}
    >
      <span className="row-text">
        <strong>{title}</strong>
        <span>{hint}</span>
      </span>
      <span className="set-val">{label(conf[what])}</span>
      <ChevronsUpDown size={16} className="set-chev" aria-hidden />
    </PickMenu>
  );
  return (
    <>
      <Label>{t("主机告警")}</Label>
      <div className="set-group">
        <div className="set-row">
          <span className="row-text">
            <strong>{t("主机连不上")}</strong>
            <span>{t("连着两次看不到它才提醒")}</span>
          </span>
          <Switch on={conf.offline} disabled={stale} label={t("主机连不上")} onChange={(v) => put({ ...conf, offline: v })} />
        </div>
        {pick("disk", t("磁盘快满了"), t("哪一块盘先到就提醒哪一块"))}
        {pick("mem", t("内存占得太多"), t("要连着几分钟都这么高，一下子的不算"))}
        {pick("traffic", t("流量快用完了"), t("按 Hostower 里设的每月流量算"))}
      </div>
      <ErrorLine error={error} />
      <p className="set-foot">{t("每分钟看一次。提醒在铃铛里，在通知里可以打开推送；好了以后自己收起来。")}</p>
    </>
  );
}
