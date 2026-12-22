import { Check } from "lucide-react";
import { useState } from "react";
import { canVibrate, haptic, hapticsOn, setHaptics } from "../../haptics";
import { t } from "../../i18n";
import { getTheme, setTheme } from "../../theme";
import type { ThemeChoice } from "../../theme";
import { LangRow } from "./LangRow";
import { Label, Switch, themes } from "./parts";

export function GeneralPane() {
  const [theme, setChoice] = useState<ThemeChoice>(getTheme);
  const [vibrate, setVibrate] = useState(hapticsOn);
  return (
    <>
      <Label>{t("外观")}</Label>
      {/* 三张小预览：浅色、深色，跟随系统是一半浅一半深 */}
      <div className="set-themes" role="radiogroup" aria-label={t("外观")}>
        {themes.map((x) => (
          <button
            key={x.key}
            type="button"
            role="radio"
            aria-checked={theme === x.key}
            className="set-theme"
            onClick={() => {
              setTheme(x.key);
              setChoice(x.key);
              haptic("tap");
            }}
          >
            <span className={`set-theme-pic set-theme-${x.key}`} aria-hidden>
              <i />
              <i />
              <i />
            </span>
            <span className="set-theme-name">
              <span className="set-radio" aria-hidden>
                {theme === x.key && <Check size={12} strokeWidth={3} />}
              </span>
              {t(x.label)}
            </span>
          </button>
        ))}
      </div>
      <div className="set-group set-gap">
        <LangRow />
      </div>
      <Label>{t("这台设备")}</Label>
      <div className="set-group">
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
      <p className="set-foot">{t("外观和震动只对这台设备生效。")}</p>
    </>
  );
}

// ---------- 通知 ----------
