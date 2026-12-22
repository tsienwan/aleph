import { Bell, BellOff, ChevronRight, LoaderCircle } from "lucide-react";
import { useEffect, useState } from "react";
import { send, useGet } from "../../api";
import { toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { useHosts } from "../../hosts";
import { ago, k, t, useLang } from "../../i18n";
import { PushDenied, currentSub, isIOS, permission, pushSupported, standalone, subscribe, unsubscribe } from "../../push";
import type { PushConf } from "../../push";
import { deviceIcon } from "./AccountPane";
import { Label, Switch, Tile } from "./parts";

// pushEvents 是能推送的几类事，和后端的 pushEvents 一样。
const pushEvents = [
  { key: "approval", label: k("Hostower 有请求等你批准"), hint: k("点开直接去 Hostower 的审批页") },
  { key: "agent", label: k("Agent 在等你确认"), hint: k("它要做危险的事，先停下来问你") },
  { key: "agent_done", label: k("Agent 回答完了"), hint: k("只提醒跑了半分钟以上的回答") },
  { key: "update", label: k("追的作品有更新"), hint: k("正在看的和收藏的，多了新的一集、一话或一章") },
  { key: "download_done", label: k("下载完成"), hint: k("Lumibox 的离线下载做完了") },
  { key: "download", label: k("下载失败"), hint: k("Lumibox 里的离线下载出错") },
  { key: "host", label: k("主机告警"), hint: k("主机连不上，磁盘、内存或流量快满了；在 Hostower 那一项里设多少算满") },
  { key: "login", label: k("登录提醒"), hint: k("有新设备登录，或者有人连着输错密码") },
];

// 主机收起来时不会有这两类事，不列出来；选过什么照样留着
const hostEvents = ["approval", "host"];

// NotifyPane 管推送通知：这台设备开不开、推哪几类事、哪些设备在收。
export function NotifyPane({ onSaved }: { onSaved: () => void }) {
  const lang = useLang();
  const hosts = useHosts();
  const [rev, setRev] = useState(0);
  const { data: conf, error: loadError } = useGet<PushConf>("/push", rev);
  const [mine, setMine] = useState<string | null | undefined>(undefined); // 这台设备的推送地址；undefined 是还没查
  const [busy, setBusy] = useState(false);
  const [events, setEvents] = useState<string[] | null>(null);

  useEffect(() => {
    currentSub()
      .then((s) => setMine(s?.endpoint ?? null))
      .catch(() => setMine(null));
  }, []);

  const on = !!mine && !!conf?.subs.some((s) => s.endpoint === mine);
  const perm = permission();
  const needHome = isIOS() && !standalone();
  const can = pushSupported() && !needHome;
  const chosen = events ?? conf?.events ?? [];

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
      setRev((r) => r + 1);
      onSaved();
    } catch (err) {
      toast.error(
        err instanceof PushDenied
          ? t("浏览器没给通知权限。到浏览器的网站设置里允许 Aleph 发通知，再回来打开。")
          : (err as Error).message,
      );
    } finally {
      setBusy(false);
    }
  };

  const toggle = (v: boolean) =>
    run(async () => {
      if (v) {
        if (!conf) return;
        const sub = await subscribe(conf.key, lang);
        setMine(sub.endpoint);
      } else {
        await unsubscribe();
        setMine(null);
      }
      haptic("tap");
    });

  const test = () =>
    run(async () => {
      const res = await send<{ results: { name: string; ok: boolean; error?: string }[] }>(
        "POST",
        "/push/test",
        on ? { endpoint: mine } : {},
      );
      const bad = res.results.filter((r) => !r.ok);
      if (bad.length) throw new Error(bad.map((r) => `${r.name || t("未知设备")}：${r.error}`).join("；"));
      toast.ok(t("发出去了，几秒内应该能收到。"));
    });

  const setEvent = (key: string, v: boolean) => {
    const next = pushEvents.map((e) => e.key).filter((x) => (x === key ? v : chosen.includes(x)));
    setEvents(next);
    run(async () => {
      setEvents((await send<{ events: string[] }>("PUT", "/push/events", { events: next })).events);
    });
  };

  if (loadError)
    return (
      <p className="form-error" role="alert">
        {loadError}
      </p>
    );
  if (!conf || mine === undefined) return null;

  let state: string;
  if (needHome) state = t("先把 Aleph 添加到主屏幕，再从主屏幕打开，才能开通知");
  else if (!pushSupported())
    state = window.isSecureContext
      ? t("这个浏览器不支持网页通知")
      : t("要用 https 的域名（或 localhost）打开 Aleph 才能开通知");
  else if (perm === "denied") state = t("浏览器不让 Aleph 发通知，要先到浏览器的网站设置里允许");
  else state = on ? t("有事要你处理时，这台设备会收到通知") : t("没开");

  return (
    <>
      <Label>{t("这台设备")}</Label>
      <div className="set-group">
        <div className="set-row">
          <Tile icon={on ? Bell : BellOff} />
          <span className="row-text">
            <strong>{t("在这台设备上收通知")}</strong>
            <span>{state}</span>
          </span>
          <Switch on={on} label={t("在这台设备上收通知")} onChange={toggle} disabled={busy || !can || perm === "denied"} />
        </div>
        {conf.subs.length > 0 && (
          <button type="button" className="set-row set-row-btn" disabled={busy} onClick={test}>
            <span className="row-text">
              <strong>{t("发一条试试")}</strong>
              <span>{on ? t("只发给这台设备") : t("发给所有收通知的设备")}</span>
            </span>
            {busy ? (
              <LoaderCircle size={18} className="spin set-chev" aria-hidden />
            ) : (
              <ChevronRight size={18} aria-hidden className="set-chev" />
            )}
          </button>
        )}
      </div>
      {needHome && (
        <p className="set-foot">
          {t("iPhone 和 iPad 上：在 Safari 里点“分享”→“添加到主屏幕”，然后从主屏幕上的 Aleph 图标打开，回到这里打开通知。需要 iOS 16.4 以上。")}
        </p>
      )}

      <Label>{t("推送哪些事")}</Label>
      <div className="set-group">
        {pushEvents.filter((e) => hosts || !hostEvents.includes(e.key)).map((e) => (
          <div key={e.key} className="set-row">
            <span className="row-text">
              <strong>{t(e.label)}</strong>
              <span>{t(e.hint)}</span>
            </span>
            <Switch on={chosen.includes(e.key)} label={t(e.label)} onChange={(v) => setEvent(e.key, v)} />
          </div>
        ))}
      </div>

      <Label>{t("收通知的设备")}</Label>
      <div className="set-group">
        {conf.subs.length === 0 && (
          <div className="set-row">
            <span className="row-text">
              <span>{t("还没有设备打开通知。")}</span>
            </span>
          </div>
        )}
        {conf.subs.map((s) => (
          <div key={s.id} className="set-row">
            <Tile icon={deviceIcon(s.name)} />
            <span className="row-text">
              <strong className="ellipsis">
                {s.name || t("未知设备")}
                {s.endpoint === mine && <span className="tag tag-after">{t("这台设备")}</span>}
              </strong>
              <span>{t("{when}打开的", { when: ago(s.added) })}</span>
            </span>
            <button
              type="button"
              className="btn btn-soft btn-sm"
              disabled={busy}
              onClick={() =>
                run(async () => {
                  if (s.endpoint === mine) {
                    await unsubscribe();
                    setMine(null);
                  } else await send("POST", "/push/unsubscribe", { id: s.id });
                })
              }
            >
              {t("去掉")}
            </button>
          </div>
        ))}
      </div>
      <p className="set-foot">
        {t(
          "通知经浏览器厂商的推送服务（Google、Apple、Mozilla、Microsoft）送到设备上，内容在 Aleph 里用这台设备的密钥加密过，它们看不到。Aleph 正开着并且在前台时不另外弹通知。",
        )}
      </p>
    </>
  );
}

// ---------- Lumibox ----------
