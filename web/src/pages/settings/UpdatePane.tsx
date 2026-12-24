import { ArrowUpRight, CircleArrowUp, CircleCheck, CircleDashed } from "lucide-react";
import { useEffect, useState } from "react";
import { get, send, useGet } from "../../api";
import type { HostowerSettings } from "../../api";
import { BrandMark } from "../../components/BrandMark";
import { Loading } from "../../components/Loading";
import { ask, toast } from "../../components/Sheet";
import { useHosts } from "../../hosts";
import { ago, t, tError } from "../../i18n";
import { ErrorLine, Label, Switch } from "./parts";

// 后端给的一句说明：code 查词典，message 是中文原文
interface Note {
  code: string;
  message: string;
}
export interface UpdateState {
  current: string;
  latest?: string;
  url?: string;
  newer: boolean;
  checked_at?: number; // 毫秒
  can_apply: boolean; // 能不能自己升级；不能时 reason 说明为什么
  reason?: Note;
  managed?: boolean; // 由部署它的工具（比如 Hostower）更新
  state: "idle" | "checking" | "downloading" | "restarting";
  error?: Note;
  failed?: string; // 上次没能启动的版本
  auto: boolean;
}

const say = (n: Note) => tError(n.code, n.message);

// UpdatePane 看有没有新版本，选自动还是手动升级。由 Hostower 装的只看，不在这里升级。
export function UpdatePane({ onSaved }: { onSaved: () => void }) {
  const hosts = useHosts();
  const loaded = useGet<UpdateState>("/update");
  const ho = useGet<HostowerSettings>("/settings/hostower", 0, true);
  const [fresh, setFresh] = useState<UpdateState | null>(null);
  const [checking, setChecking] = useState(false);
  const [saving, setSaving] = useState(false);
  const [lost, setLost] = useState(false); // 切换时服务会断一下
  const st = fresh ?? loaded.data;
  const working = st?.state === "downloading" || st?.state === "restarting";
  const from = st?.current;

  // 升级时每隔一会儿看一次；换成新版本以后刷新页面，界面也跟着换
  useEffect(() => {
    if (!working) return;
    const id = window.setInterval(async () => {
      try {
        const n = await get<UpdateState>("/update");
        setLost(false);
        if (n.current !== from) window.location.reload();
        else setFresh(n);
      } catch {
        setLost(true);
      }
    }, 1500);
    return () => window.clearInterval(id);
  }, [working, from]);

  if (!st && loaded.error) return <ErrorLine error={loaded.error} />;
  // 由 Hostower 更新时，“去 Hostower”要知道它的地址：两样都有了再画，不然按钮晚一拍冒出来，把左边的字挤窄
  if (!st || (st.managed && hosts && !ho.data && !ho.error)) return <Loading />;

  const run = async (job: () => Promise<UpdateState>) => {
    try {
      setFresh(await job());
      onSaved();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  const check = async () => {
    setChecking(true);
    await run(() => send<UpdateState>("POST", "/update/check"));
    setChecking(false);
  };
  const apply = async () => {
    if (await ask(t("升级到 {v}？会重启一下，正在放的视频、上传和回答会断开。", { v: st.latest ?? "" }), t("现在升级"))) run(() => send<UpdateState>("POST", "/update/apply"));
  };
  const auto = async (on: boolean) => {
    setSaving(true);
    await run(() => send<UpdateState>("PUT", "/update", { auto: on }));
    setSaving(false);
  };
  const crashed = !!st.failed && st.failed === st.latest;
  const problem = st.error && !working ? say(st.error) : null;
  const when = st.checked_at ? t("{when}检查过", { when: ago(st.checked_at / 1000) }) : t("还没有检查过");
  const host = st.managed && hosts ? ho.data?.hostower : undefined;
  // 主机收起来时不提 Hostower
  const reason = st.reason && (st.reason.code === "update_hostower" && !hosts ? t("这个 Aleph 由安装它的工具更新，这里只看有没有新版本。") : say(st.reason));

  return (
    <>
      {/* 下半块一直都在，检查完只换里面的字，页面不会跳 */}
      <div className="up-card">
        <div className="up-now">
          <span className="up-mark" aria-hidden>
            <BrandMark size={40} live={checking || working} />
          </span>
          <span className="up-text">
            <strong>Aleph {st.current}</strong>
            <span>{when}</span>
          </span>
          <button type="button" className="btn btn-soft btn-sm" disabled={checking || working} onClick={check}>
            {checking ? t("正在检查…") : t("检查更新")}
          </button>
        </div>
        <div className="up-new" role="status">
          <span className={st.newer ? "up-mark up-mark-new" : st.latest ? "up-mark up-mark-ok" : "up-mark up-mark-none"} aria-hidden>
            {st.newer ? <CircleArrowUp size={24} strokeWidth={1.8} /> : st.latest ? <CircleCheck size={24} strokeWidth={1.8} /> : <CircleDashed size={24} strokeWidth={1.8} />}
          </span>
          <span className="up-text">
            <strong>{st.newer ? t("有新版本 {v}", { v: st.latest ?? "" }) : st.latest ? t("已经是最新版本") : t("点“检查更新”看看有没有新版本")}</strong>
            {st.newer && (working || crashed || (st.can_apply && st.auto)) && (
              <span>
                {st.state === "restarting" || lost
                  ? t("正在切换到新版本，马上回来…")
                  : working
                    ? t("正在下载并校验…")
                    : crashed
                      ? t("上次换过去没能启动，已经退回现在这一版。")
                      : t("没人在用的时候会自己升级。")}
              </span>
            )}
            {st.newer && st.url && !working && (
              <a href={st.url} target="_blank" rel="noopener noreferrer" className="up-link">
                {t("看看改了什么")}
                <ArrowUpRight size={14} aria-hidden />
              </a>
            )}
          </span>
          {st.newer && st.can_apply && (
            <button type="button" className="btn btn-primary btn-sm" disabled={working} onClick={apply}>
              {t("现在升级")}
            </button>
          )}
          {st.newer && host?.connected && host.url && (
            <a className="btn btn-primary btn-sm" href={`${host.url.replace(/\/+$/, "")}/apps`} target="_blank" rel="noopener noreferrer">
              {t("去 Hostower")}
            </a>
          )}
        </div>
      </div>
      <ErrorLine error={problem} />
      {st.can_apply ? (
        <>
          <Label>{t("升级方式")}</Label>
          <div className="set-group">
            <div className="set-row">
              <span className="row-text">
                <strong>{t("自动升级")}</strong>
                <span>{t("每 6 小时看一次，有新版本就等没人在用时换过去。关着时只提示。")}</span>
              </span>
              <Switch on={st.auto} label={t("自动升级")} disabled={saving} onChange={auto} />
            </div>
          </div>
          <p className="set-foot">{t("新版本要通过发布签名校验才会用；换过去没能启动，就自动退回原来的版本。")}</p>
        </>
      ) : (
        reason && <p className="set-foot">{reason}</p>
      )}
    </>
  );
}
