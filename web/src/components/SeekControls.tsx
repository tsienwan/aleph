import { RotateCcw, RotateCw } from "lucide-react";
import { clock } from "../gestures";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { Slide } from "./Slide";

// 小窗和播放页共用全片时间轴。拖动只更新预览，松手时才请求定位。
export function SeekBar({ at, ahead, duration, onHold, onSeek, mini }: {
  at: number;
  ahead?: number;
  duration: number;
  onHold?: (on: boolean) => void;
  onSeek: (time: number) => void;
  mini?: boolean;
}) {
  return (
    <Slide
      className={mini ? "mini-progress" : "vc-seek"}
      label={t("进度")}
      value={duration ? Math.min(1, at / duration) : 0}
      ahead={duration && ahead ? Math.min(1, ahead / duration) : 0}
      text={`${clock(at)} / ${clock(duration)}`}
      hint={(v) => clock(v * duration)}
      step={duration ? 5 / duration : 0}
      disabled={!duration}
      onHold={onHold}
      onChange={(v) => {
        onSeek(Math.max(0, Math.min(duration - 0.1, v * duration)));
        haptic("seek");
      }}
    />
  );
}

export function SkipButton({ direction, onSkip, mini, disabled }: {
  direction: -1 | 1;
  onSkip: (direction: -1 | 1, seconds: number) => void;
  mini?: boolean;
  disabled?: boolean;
}) {
  const seconds = 10;
  const Icon = direction < 0 ? RotateCcw : RotateCw;
  const label = direction < 0 ? t("快退 {n} 秒", { n: seconds }) : t("快进 {n} 秒", { n: seconds });
  return (
    <button type="button" className={mini ? "ib mini-skip" : "vc-round"} data-vc disabled={disabled}
      onClick={() => onSkip(direction, seconds)} aria-label={label} title={mini ? label : undefined}>
      <Icon size={mini ? 24 : 27} strokeWidth={1.6} aria-hidden />
      <small aria-hidden>{seconds}</small>
    </button>
  );
}
