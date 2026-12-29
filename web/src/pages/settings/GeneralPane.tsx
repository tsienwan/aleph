import { Check, ChevronRight } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { useBoot, useGet } from "../../api";
import type { HostowerSettings } from "../../api";
import { toast } from "../../components/Sheet";
import { canVibrate, haptic, hapticsOn, setHaptics } from "../../haptics";
import { showHosts, useHosts, useHostsAllowed } from "../../hosts";
import { k, t } from "../../i18n";
import { accents, getAccent, getTheme, setAccent, setTheme } from "../../theme";
import type { Accent, ThemeChoice } from "../../theme";
import { VideoCache } from "./VideoCache";
import { HiddenFolderSwitch } from "./HiddenFolderSwitch";
import { LangRow } from "./LangRow";
import { Label, RadioCards, Switch, themes } from "./parts";

const accentNames: Record<Accent, string> = { default: k("默认"), violet: k("紫罗兰"), pink: k("樱粉"), orange: k("橘子"), teal: k("薄荷") };

// Dot 是单选的圆点，选中时里面打勾。
function Dot({ on }: { on: boolean }) {
  return (
    <span className="set-radio" aria-hidden>
      {on && <Check size={12} strokeWidth={3} />}
    </span>
  );
}

// HostsGroup 是要不要显示主机的开关。打开了还没连 Hostower 时，下面多一行带你去连。
// 连没连先看上次读到的，没有就看启动信息：一进来就知道有没有这一行，不会晚一拍把下面的推下去。演示数据里启动信息总说连着，不看它。
function HostsGroup() {
  const on = useHosts();
  const { boot } = useBoot();
  const { data } = useGet<HostowerSettings>("/settings/hostower", 0, true);
  const linked = data?.hostower.connected ?? (boot?.demo ? false : boot?.services?.hostower);
  const [busy, setBusy] = useState(false);
  const change = async (v: boolean) => {
    haptic("tap");
    setBusy(true);
    try {
      await showHosts(v);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <Label>{t("功能")}</Label>
      <div className="set-group">
        <div className="set-row">
          <span className="row-text">
            <strong>{t("主机")}</strong>
            <span>{t("连上 Hostower，看服务器状态、收告警、接那边的会话。关着时，相关的页签、设置和提醒都收起来。")}</span>
          </span>
          <Switch on={on} label={t("主机")} disabled={busy} onChange={change} />
        </div>
        {on && linked === false && (
          <Link to="/settings/hostower" className="set-row set-row-link">
            <span className="row-text">
              <strong>{t("连接 Hostower")}</strong>
              <span>{t("有两种令牌，用哪样填哪个，都在 Hostower 的网页上签发")}</span>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </Link>
        )}
      </div>
    </>
  );
}

export function GeneralPane() {
  const allowed = useHostsAllowed();
  const { boot } = useBoot();
  const [accent, pickAccent] = useState<Accent>(getAccent);
  const [theme, setChoice] = useState<ThemeChoice>(getTheme);
  const [vibrate, setVibrate] = useState(hapticsOn);
  return (
    <>
      <Label>{t("外观")}</Label>
      {/* 三张小预览：浅色、深色，跟随系统是一半浅一半深 */}
      <RadioCards
        label={t("外观")}
        className="set-themes"
        items={themes}
        value={theme}
        onPick={(v) => {
          setTheme(v);
          setChoice(v);
          haptic("tap");
        }}
      >
        {(key, on, name) => (
          <>
            <span className={`set-theme-pic set-theme-${key}`} aria-hidden>
              <i />
              <i />
              <i />
            </span>
            <span className="set-theme-name">
              <Dot on={on} />
              {name}
            </span>
          </>
        )}
      </RadioCards>
      <Label>{t("主题色")}</Label>
      {/* 每张用自己的颜色画一个小界面：气泡、进度条、按钮。data-accent 让卡片里的颜色和选了以后界面上的是同一份 */}
      <RadioCards
        label={t("主题色")}
        className="set-themes set-accents"
        items={accents.map((key) => ({ key, label: accentNames[key] }))}
        value={accent}
        onPick={(v) => {
          setAccent(v);
          pickAccent(v);
          haptic("tap");
        }}
      >
        {(key, on, name) => (
          <>
            <span className="set-theme-pic set-accent-pic" data-accent={key} aria-hidden>
              <i />
              <i />
              <i />
              {on && <Dot on />}
            </span>
            <span className="set-theme-name">{name}</span>
          </>
        )}
      </RadioCards>
      <div className="set-group set-gap">
        <LangRow />
      </div>
      {allowed && <HostsGroup />}
      {boot && !boot.demo && <VideoCache />}
      <Label>{t("这台设备")}</Label>
      <div className="set-group">
        <HiddenFolderSwitch />
        <div className="set-row">
          <span className="row-text">
            <strong>{t("震动反馈")}</strong>
            <span>
              {canVibrate
                ? t("点页签、快进快退、划掉小窗时轻轻震一下")
                : t("这台设备的浏览器不支持震动（比如 iPhone 上的 Safari），开着也不会震")}
            </span>
          </span>
          <Switch
            on={vibrate}
            label={t("震动反馈")}
            onChange={(v) => {
              setHaptics(v);
              setVibrate(v);
              haptic("tap");
            }}
          />
        </div>
      </div>
      <p className="set-foot">{t("外观、主题色和震动只对这台设备生效。")}</p>
    </>
  );
}

// ---------- 通知 ----------
