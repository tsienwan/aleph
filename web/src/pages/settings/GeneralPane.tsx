import { Check } from "lucide-react";
import { useState } from "react";
import { canVibrate, haptic, hapticsOn, setHaptics } from "../../haptics";
import { k, t } from "../../i18n";
import { accents, getAccent, getTheme, setAccent, setTheme } from "../../theme";
import type { Accent, ThemeChoice } from "../../theme";
import { LangRow } from "./LangRow";
import { Label, Switch, themes } from "./parts";

const accentNames: Record<Accent, string> = { default: k("默认"), violet: k("紫罗兰"), pink: k("樱粉"), orange: k("橘子"), teal: k("薄荷") };

export function GeneralPane() {
  const [accent, pickAccent] = useState<Accent>(getAccent);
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
      <Label>{t("主题色")}</Label>
      <div className="set-group accent-row" role="radiogroup" aria-label={t("主题色")}>
        {accents.map((a) => (
          <button
            key={a}
            type="button"
            role="radio"
            aria-checked={accent === a}
            className="accent"
            onClick={() => {
              setAccent(a);
              pickAccent(a);
              haptic("tap");
            }}
          >
            <span className={`accent-dot accent-${a}`} aria-hidden>
              {accent === a && <Check size={17} strokeWidth={3} />}
            </span>
            {t(accentNames[a])}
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
      <p className="set-foot">{t("外观、主题色和震动只对这台设备生效。")}</p>
    </>
  );
}

// ---------- 通知 ----------
