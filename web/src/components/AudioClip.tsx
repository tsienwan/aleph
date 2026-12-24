import { useEffect, useState } from "react";
import { LoaderCircle, Pause, Play, RotateCcw, RotateCw, Volume2, VolumeX } from "lucide-react";
import { seekBy, toggle } from "../gestures";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { rateText } from "../playback";
import { Pick, Rates, Seek, solo, useMediaState } from "./VideoControls";
import { useMedia } from "./ui";

// AudioClip 是一段声音的播放条。big 是文件预览里那张卡：进度一行，下面一排按钮；不然就一行（对话里的卡片）。
export function AudioClip({ src, big, autoPlay, onError }: { src: string; big?: boolean; autoPlay?: boolean; onError: () => void }) {
  const [audio, setAudio] = useState<HTMLAudioElement | null>(null);
  return (
    <div className={big ? "tune tune-big" : "tune"}>
      <audio ref={setAudio} src={src} autoPlay={autoPlay} preload="metadata" onError={onError} />
      {audio && <Bar audio={audio} big={big} />}
    </div>
  );
}

const nothing = () => {};
const TURNS = [1, 1.25, 1.5, 2, 0.75]; // 一行的那种，点一下换到下一档

function Bar({ audio, big }: { audio: HTMLAudioElement; big?: boolean }) {
  const s = useMediaState(audio);
  const mouse = useMedia("(hover: hover) and (pointer: fine)");
  useEffect(() => solo(audio), [audio]);
  // 预览里只有这一段声音：空格、方向键直接管它
  useEffect(() => {
    if (!big) return;
    const key = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === " " && !(e.target as Element).matches(":is(button, a):focus-visible")) toggle(audio);
      else if (e.key === "ArrowLeft" || e.key === "ArrowRight") seekBy(audio, e.key === "ArrowLeft" ? -5 : 5);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [audio, big]);

  const setRate = (r: number) => {
    audio.defaultPlaybackRate = r;
    audio.playbackRate = r;
  };
  const size = big ? 26 : 18;
  const play = (
    <button
      type="button"
      className="tune-play"
      onClick={() => {
        haptic("tap");
        toggle(audio);
      }}
      aria-label={s.playing ? t("暂停") : t("播放")}
      title={s.playing ? t("暂停") : t("播放")}
    >
      {s.waiting && s.begun ? <LoaderCircle size={size} strokeWidth={2} className="spin" aria-hidden /> : s.playing ? <Pause size={size} strokeWidth={0} fill="currentColor" aria-hidden /> : <Play size={size} strokeWidth={0} fill="currentColor" aria-hidden />}
    </button>
  );
  const rate = (
    <Pick label={t("倍速")} icon={<span className="vc-rate">{rateText(s.rate)}</span>} on={s.rate !== 1} mouse={mouse} strip onOpen={nothing}>
      {(close) => (
        <Rates
          value={s.rate}
          onPick={(r) => {
            close();
            setRate(r);
          }}
        />
      )}
    </Pick>
  );
  if (!big)
    return (
      <>
        {play}
        <Seek media={audio} duration={s.duration} />
        {/* 卡片里只有一行：点一下换下一档，不另外弹出一张单子 */}
        <button type="button" className={s.rate !== 1 ? "vc-ib vc-on" : "vc-ib"} onClick={() => setRate(TURNS[(TURNS.indexOf(s.rate) + 1) % TURNS.length])} aria-label={`${t("倍速")} ${rateText(s.rate)}`} title={t("倍速")}>
          <span className="vc-rate">{rateText(s.rate)}</span>
        </button>
      </>
    );
  const jump = (d: 1 | -1) => (
    <button type="button" className="vc-round" onClick={() => (haptic("seek"), seekBy(audio, d * 10))} aria-label={d < 0 ? t("快退 {n} 秒", { n: 10 }) : t("快进 {n} 秒", { n: 10 })} title={d < 0 ? t("快退 {n} 秒", { n: 10 }) : t("快进 {n} 秒", { n: 10 })}>
      {d < 0 ? <RotateCcw size={27} strokeWidth={1.6} aria-hidden /> : <RotateCw size={27} strokeWidth={1.6} aria-hidden />}
      <small aria-hidden>10</small>
    </button>
  );
  return (
    <>
      <div className="tune-line">
        <Seek media={audio} duration={s.duration} />
      </div>
      <div className="tune-keys">
        <div>
          <button type="button" className="vc-ib" onClick={() => (audio.muted = !audio.muted)} aria-label={s.muted ? t("取消静音") : t("静音")} title={s.muted ? t("取消静音") : t("静音")}>
            {s.muted ? <VolumeX size={20} strokeWidth={1.9} aria-hidden /> : <Volume2 size={20} strokeWidth={1.9} aria-hidden />}
          </button>
        </div>
        <div>
          {jump(-1)}
          {play}
          {jump(1)}
        </div>
        <div>{rate}</div>
      </div>
    </>
  );
}
