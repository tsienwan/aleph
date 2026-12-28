import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode, RefObject } from "react";
import { createPortal } from "react-dom";
import { Captions, CaptionsOff, Check, ChevronsLeft, ChevronsRight, FastForward, LoaderCircle, Maximize, Minimize, Pause, PictureInPicture2, Play, RotateCcw, RotateCw, SkipForward, Volume1, Volume2, VolumeX } from "lucide-react";
import { clock, toggle, useVideoGestures } from "../gestures";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { HOLD_RATE, RATES, canFull, canPip, isFull, nextRate, rateText, toggleFull, togglePip } from "../playback";
import { Slide } from "./Slide";
import { useMedia } from "./ui";

const EDGE = 12; // 弹出的单子离屏幕边上至少留这么多

// 播放画面上的控件：自己画的，不用浏览器自带的那一套（每个浏览器长得都不一样，也改不了样子）。
// 播放页、文件预览和对话里的视频都用它：盖在画面上的玻璃，放着的时候过一会儿自己收起。

/** 跟着 video 或 audio 走的那些状态；放到哪了变得勤，单独由 Seek 看。 */
export function useMediaState(media: HTMLMediaElement) {
  const read = () => ({
    playing: !media.paused,
    begun: !media.paused || media.played.length > 0 || media.currentTime > 0, // 放过没有：没放过时只画一个大的播放按钮
    waiting: !media.paused && !media.ended && media.readyState < 3,
    muted: media.muted || media.volume === 0,
    volume: media.volume,
    duration: Number.isFinite(media.duration) ? media.duration : 0,
    rate: media.playbackRate,
  });
  const [state, setState] = useState(read);
  useEffect(() => {
    const update = () =>
      setState((old) => {
        const now = read();
        return (Object.keys(now) as (keyof typeof now)[]).some((k) => now[k] !== old[k]) ? now : old;
      });
    const events = ["play", "playing", "pause", "waiting", "seeking", "seeked", "canplay", "timeupdate", "loadedmetadata", "durationchange", "volumechange", "ratechange", "ended", "emptied"];
    events.forEach((e) => media.addEventListener(e, update));
    update();
    return () => events.forEach((e) => media.removeEventListener(e, update));
  }, [media]); // eslint-disable-line react-hooks/exhaustive-deps
  return state;
}

/** solo 让同时只有一个在响：这个开始放时，页面上别的视频、音频都停下。 */
export function solo(media: HTMLMediaElement) {
  const quiet = () => document.querySelectorAll<HTMLMediaElement>("video, audio").forEach((m) => m !== media && !m.paused && m.pause());
  media.addEventListener("play", quiet);
  return () => media.removeEventListener("play", quiet);
}

interface TimelineProps {
  duration: number;
  onHold?: (on: boolean) => void;
}

/** Seek 是现在放到哪、进度条和总时长。 */
export function Seek({ media, duration, start = 0, onSeek, onHold }: TimelineProps & { media: HTMLMediaElement; start?: number; onSeek?: (time: number) => void }) {
  const [at, setAt] = useState(media.currentTime + start);
  const [ahead, setAhead] = useState(0);
  useEffect(() => {
    const update = () => {
      setAt(media.currentTime + start);
      let end = 0;
      for (let i = 0; i < media.buffered.length; i++) if (media.buffered.start(i) <= media.currentTime + 1) end = Math.max(end, media.buffered.end(i));
      setAhead(end + start);
    };
    const events = ["timeupdate", "seeking", "progress", "loadedmetadata", "emptied", "ended"];
    events.forEach((e) => media.addEventListener(e, update));
    update();
    return () => events.forEach((e) => media.removeEventListener(e, update));
  }, [media, start]);
  const seek = (to: number) => {
    if (onSeek) onSeek(to);
    else media.currentTime = Math.max(0, to - start);
    setAt(to); // 先画到那里，不等视频真的跳过去
  };
  return <Timeline at={at} ahead={ahead} duration={duration} onHold={onHold} onSeek={seek} />;
}

// 准备首个可播片段时还没有媒体时间轴，仍可按片源时长重新选择播放位置。
export function Timeline({ at, ahead, duration, onHold, onSeek }: TimelineProps & { at: number; ahead: number; onSeek: (time: number) => void }) {
  return (
    <>
      <span className="vc-time vc-at">{clock(at)}</span>
      <Slide
        className="vc-seek"
        label={t("进度")}
        value={duration ? Math.min(1, at / duration) : 0}
        ahead={duration ? Math.min(1, ahead / duration) : 0}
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
      <span className="vc-time vc-dur">{clock(duration)}</span>
    </>
  );
}

interface Choice {
  value: string;
  label: string;
}

/** 倍速的选项。 */
export const rateChoices: Choice[] = RATES.map((r) => ({ value: String(r), label: rateText(r) }));

/** Pick 是控件里点开还有选项的按钮：像下拉框一样贴着按钮弹出一列，每行一项。center 是字居中（倍速这种很短的）。 */
export function Pick({ label, icon, on, disabled, center, value, options, onPick, onOpen }: { label: string; icon: ReactNode; on?: boolean; disabled?: boolean; center?: boolean; value: string; options: Choice[]; onPick: (v: string) => void; onOpen?: (open: boolean) => void }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const put = useCallback(
    (v: boolean) => {
      setOpen(v);
      onOpen?.(v);
    },
    [onOpen],
  );
  // 它放在画面外面（画面太小，手机上放不下）：按按钮的位置摆，上下哪边宽就往哪边开；放不下时每行矮一点，再不够才滚
  useLayoutEffect(() => {
    const el = pop.current;
    if (!open || !el) return;
    const b = btn.current!.getBoundingClientRect();
    const { clientWidth: W, clientHeight: H } = document.documentElement;
    const above = b.top - 14 - EDGE;
    const below = H - b.bottom - 10 - EDGE;
    const up = above > below;
    const room = Math.max(above, below);
    el.style.maxHeight = `${room}px`;
    el.style.setProperty("--fit", `${Math.floor((room - 12) / options.length) - 2}px`);
    const w = el.offsetWidth;
    el.style.left = `${Math.max(EDGE, Math.min(center ? b.left + b.width / 2 - w / 2 : b.right - w + 4, W - w - EDGE))}px`;
    el.style.top = `${up ? b.top - 14 - el.offsetHeight : b.bottom + 10}px`;
    el.style.transformOrigin = up ? "bottom" : "top";
    el.querySelector<HTMLElement>("[aria-checked=true]")?.scrollIntoView({ block: "nearest" });
  }, [open, center, options.length]);
  useEffect(() => {
    if (!open) return;
    const el = pop.current!;
    const b = btn.current!;
    const from = b.getBoundingClientRect();
    const inside = (e: Event) => el.contains(e.target as Node) || b.contains(e.target as Node);
    // 等这一下点完再关：画面那边要知道菜单还开着，这一下才不会顺便把视频停了
    const away = (e: PointerEvent) => {
      if (inside(e)) return;
      window.setTimeout(() => put(false));
      // 手机上点画面中间是想把单子关掉，那里正好是播放和快进的大按钮：这一下不算按到它们
      if (e.pointerType === "mouse" || !(e.target as Element).closest(".vc-mid")) return;
      const eat = (c: MouseEvent) => c.stopPropagation();
      document.addEventListener("click", eat, { capture: true, once: true });
      window.setTimeout(() => document.removeEventListener("click", eat, true), 600);
    };
    const moved = () => {
      const now = b.getBoundingClientRect();
      if (Math.abs(now.top - from.top) + Math.abs(now.left - from.left) > 4) put(false); // 滚走了，不再贴着按钮
    };
    const shut = () => put(false);
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" || e.key === "Tab") {
        e.preventDefault();
        e.stopPropagation(); // 只关菜单，不把外面的预览也关了
        if (el.contains(document.activeElement)) b.focus();
        return put(false);
      }
      const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
      if (!step) return;
      e.preventDefault();
      e.stopPropagation();
      const items = [...el.querySelectorAll<HTMLButtonElement>("[role=menuitemradio]")];
      const i = items.indexOf(document.activeElement as HTMLButtonElement);
      items[i < 0 ? items.findIndex((x) => x.ariaChecked === "true") : (i + step + items.length) % items.length]?.focus();
    };
    document.addEventListener("pointerdown", away, true);
    document.addEventListener("scroll", moved, true);
    window.addEventListener("keydown", key, true);
    window.addEventListener("resize", shut);
    document.addEventListener("fullscreenchange", shut);
    return () => {
      document.removeEventListener("pointerdown", away, true);
      document.removeEventListener("scroll", moved, true);
      window.removeEventListener("keydown", key, true);
      window.removeEventListener("resize", shut);
      document.removeEventListener("fullscreenchange", shut);
    };
  }, [open, put]);
  useEffect(() => () => onOpen?.(false), [onOpen]);
  const host = () => (document.fullscreenElement?.contains(btn.current) ? document.fullscreenElement : (btn.current?.closest("dialog") ?? document.body));
  return (
    <>
      <button ref={btn} type="button" className={on ? "vc-ib vc-on" : "vc-ib"} disabled={disabled} aria-haspopup="menu" aria-expanded={open} aria-label={label} title={open ? undefined : label} onClick={() => put(!open)}>
        {icon}
      </button>
      {open &&
        createPortal(
          <div ref={pop} className={`vc-pop${center ? " vc-pop-center" : ""}`} role="menu" aria-label={label} data-vc onClick={(e) => e.stopPropagation()}>
            {options.map((o) => (
              <button
                key={o.value}
                type="button"
                role="menuitemradio"
                aria-checked={o.value === value}
                onClick={() => {
                  put(false);
                  onPick(o.value);
                }}
              >
                <span>{o.label}</span>
                {!center && o.value === value && <Check size={16} strokeWidth={2.4} aria-hidden />}
              </button>
            ))}
          </div>,
          host(),
        )}
    </>
  );
}

export interface SubPick {
  value: string; // 空字符串是关着
  options: { value: string; label: string }[]; // 空的就是没有字幕
  note: string; // 没有字幕、还在读的时候按钮上写什么
  onPick: (v: string) => void;
}

interface Props {
  video: HTMLVideoElement;
  stage: RefObject<HTMLElement | null>; // 画面框：手势在它上面，全屏的也是它
  keys: "page" | "dialog" | null; // 快捷键归不归它管，见 gestures.ts
  auto?: boolean; // 打开就会自己放
  totalDuration?: number; // 转换时浏览器报告的是片段时长，不等于全片时长
  start?: number;
  onSeek?: (time: number) => void;
  rate?: number; // 倍速要记住的（播放页）由外面管；不给就只管这一个视频
  onRate?: (n: number) => void;
  onHold?: (on: boolean) => void;
  subs?: SubPick;
  onSubs?: () => void; // 快捷键 C
  onNext?: (() => void) | null;
  onPrev?: (() => void) | null;
  onHelp?: () => void;
}

const rest = 2800; // 放着的时候，控件多久没人碰就收起

export function Controls({ video, stage, keys, auto, totalDuration, start = 0, onSeek, rate, onRate, onHold, subs, onSubs, onNext, onPrev, onHelp }: Props) {
  const s = useMediaState(video);
  const duration = totalDuration ?? (s.duration ? start + s.duration : 0);
  const mouse = useMedia("(hover: hover) and (pointer: fine)");
  const [width, setWidth] = useState(0);
  const [on, setOn] = useState(true);
  const [held, setHeld] = useState(false); // 按住画面，正在 2 倍速
  const [full, setFull] = useState(false);
  const [open, setOpen] = useState(0); // 开着几个菜单、正拖着几条滑条：开着的时候不收起
  const timer = useRef(0);
  const menu = useRef(false);

  // 控件什么时候露出来：停着时一直在；放着时动一下鼠标、点一下画面才出来，过一会儿收起
  const wake = useCallback((forever = false) => {
    window.clearTimeout(timer.current);
    setOn(true);
    if (!forever) timer.current = window.setTimeout(() => setOn(false), rest);
  }, []);
  const sleep = useCallback(() => {
    window.clearTimeout(timer.current);
    setOn(false);
  }, []);
  useEffect(() => {
    wake(!s.playing);
    return () => window.clearTimeout(timer.current);
  }, [s.playing, wake]);
  const busy = useCallback((v: boolean) => {
    setOpen((n) => Math.max(0, n + (v ? 1 : -1)));
  }, []);
  const menuOpen = useCallback(
    (v: boolean) => {
      if (menu.current === v) return;
      menu.current = v;
      busy(v);
      if (!v) wake(video.paused);
    },
    [busy, wake, video],
  );
  const drag = useCallback(
    (v: boolean) => {
      busy(v);
      if (!v) wake(video.paused);
    },
    [busy, wake, video],
  );
  // 暂停后跳到片头会换新流，浏览器的 played 会清空，此时也要保留进度条。
  const begun = s.begun || (!!onSeek && duration > 0);
  const shown = begun && (on || open > 0);

  useEffect(() => {
    const el = stage.current;
    if (!el) return;
    const size = new ResizeObserver(() => {
      setWidth(el.clientWidth);
      el.classList.toggle("vp-low", el.clientHeight < 240);
    });
    size.observe(el);
    const move = (e: PointerEvent) => e.pointerType === "mouse" && wake(video.paused);
    const out = (e: PointerEvent) => e.pointerType === "mouse" && !video.paused && sleep();
    const focus = (e: FocusEvent) => (e.target as Element).matches?.(":focus-visible") && wake(video.paused);
    // 收起来的控件键盘进不去：按 Tab 时先露出来，这一下就能停到上面；停在控件上接着按键，也不收起
    const tab = (e: KeyboardEvent) => (e.key === "Tab" || el.contains(e.target as Node)) && wake(video.paused);
    const change = () => setFull(isFull());
    document.addEventListener("keydown", tab);
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerleave", out);
    el.addEventListener("focusin", focus);
    document.addEventListener("fullscreenchange", change);
    document.addEventListener("webkitfullscreenchange", change);
    change();
    return () => {
      size.disconnect();
      document.removeEventListener("keydown", tab);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerleave", out);
      el.removeEventListener("focusin", focus);
      document.removeEventListener("fullscreenchange", change);
      document.removeEventListener("webkitfullscreenchange", change);
    };
  }, [stage, video, wake, sleep]);

  // 字幕要不要抬高、鼠标指针要不要藏，由画面框上的 data-ui 决定（styles/22-video.css）
  useEffect(() => {
    const el = stage.current;
    if (!el) return;
    el.dataset.ui = shown ? "on" : begun ? "off" : "idle";
    return () => void delete el.dataset.ui;
  }, [stage, shown, begun]);

  const now = rate ?? s.rate;
  const setRate = (n: number) => {
    if (onRate) return onRate(n);
    video.defaultPlaybackRate = n;
    video.playbackRate = n;
  };
  const fast = (v: boolean) => {
    setHeld(v);
    if (onHold) return onHold(v);
    video.playbackRate = v ? HOLD_RATE : video.defaultPlaybackRate;
  };
  const { ripple, scrub, skip } = useVideoGestures(stage, video, {
    tap: () => {
      if (!begun) toggle(video);
      else if (shown) sleep();
      else wake(video.paused);
    },
    away: sleep,
    hold: fast,
    duration,
    start,
    onSeek,
    busy: () => menu.current,
    keys,
    next: onNext,
    prev: onPrev,
    rate: (d) => setRate(nextRate(now, d)),
    subs: onSubs,
    pip: () => canPip(video) && togglePip(video),
    help: onHelp,
  });

  const wide = mouse && width >= 640; // 放得下时全排在底下一条里；窄的画面和手机上，选项放到右上角
  const play = s.playing ? t("暂停") : t("播放");
  const press = () => {
    haptic("tap");
    toggle(video);
  };
  const silence = () => {
    if (s.muted && !video.volume) video.volume = 1;
    video.muted = !s.muted;
  };
  const VolumeIcon = s.muted ? VolumeX : s.volume < 0.5 ? Volume1 : Volume2;
  const mute = (
    <button type="button" className="vc-ib" onClick={silence} aria-label={s.muted ? t("取消静音") : t("静音")} title={s.muted ? t("取消静音") : t("静音")}>
      <VolumeIcon size={19} strokeWidth={1.9} aria-hidden />
    </button>
  );
  const next = onNext && (
    <button type="button" className="vc-ib" onClick={onNext} aria-label={t("下一集")} title={t("下一集")}>
      <SkipForward size={18} strokeWidth={1.9} fill="currentColor" aria-hidden />
    </button>
  );
  const picks = (
    <>
      {subs && (
        <Pick
          label={subs.options.length ? t("字幕") : subs.note}
          icon={subs.value ? <Captions size={20} strokeWidth={1.9} aria-hidden /> : <CaptionsOff size={20} strokeWidth={1.9} aria-hidden />}
          on={!!subs.value}
          disabled={!subs.options.length}
          value={subs.value}
          options={[{ value: "", label: t("关闭字幕") }, ...subs.options]}
          onPick={subs.onPick}
          onOpen={menuOpen}
        />
      )}
      <Pick label={t("倍速")} icon={<span className="vc-rate">{rateText(now)}</span>} on={now !== 1} center value={String(now)} options={rateChoices} onPick={(r) => setRate(Number(r))} onOpen={menuOpen} />
      {canPip(video) && (
        <button type="button" className="vc-ib" onClick={() => togglePip(video)} aria-label={t("画中画")} title={t("画中画")}>
          <PictureInPicture2 size={18} strokeWidth={1.9} aria-hidden />
        </button>
      )}
    </>
  );
  const FullIcon = full ? Minimize : Maximize;
  const fullText = full ? t("退出全屏") : t("全屏");
  const PlayIcon = s.playing ? Pause : Play;

  return (
    <div className={`vc ${shown ? "vc-shown" : ""} ${auto ? "vc-auto" : ""}`}>
      {/* 鼠标点控件时不让焦点落到上面：不然接着按空格又按了一次这个按钮，而不是暂停 */}
      <div className="vc-in" onMouseDown={(e) => e.preventDefault()}>
        {!begun && (
          <button type="button" className="vc-big" data-vc onClick={press} aria-label={t("播放")} title={t("播放")}>
            <Play size={28} strokeWidth={0} fill="currentColor" aria-hidden />
          </button>
        )}
        {!begun && duration > 0 && <span className="vc-len">{clock(duration)}</span>}
        {begun && (
          <div className="vc-ui" inert={!shown}>
            {!mouse && (
              <div className="vc-mid">
                {duration > 0 && <button type="button" className="vc-round" data-vc onClick={() => (skip(-1, 10), wake(video.paused))} aria-label={t("快退 {n} 秒", { n: 10 })}>
                  <RotateCcw size={27} strokeWidth={1.6} aria-hidden />
                  <small aria-hidden>10</small>
                </button>}
                <button type="button" className="vc-big" data-vc onClick={press} aria-label={play}>
                  {s.waiting ? <LoaderCircle size={28} strokeWidth={2} className="spin" aria-hidden /> : <PlayIcon size={28} strokeWidth={0} fill="currentColor" aria-hidden />}
                </button>
                {duration > 0 && <button type="button" className="vc-round" data-vc onClick={() => (skip(1, 10), wake(video.paused))} aria-label={t("快进 {n} 秒", { n: 10 })}>
                  <RotateCw size={27} strokeWidth={1.6} aria-hidden />
                  <small aria-hidden>10</small>
                </button>}
              </div>
            )}
            {!wide && (
              <div className="vc-top" data-vc>
                {next}
                {picks}
                {!mouse && mute}
              </div>
            )}
            <div className="vc-bar" data-vc>
              {mouse && (
                <button type="button" className="vc-ib" onClick={press} aria-label={play} title={play}>
                  <PlayIcon size={20} strokeWidth={0} fill="currentColor" aria-hidden />
                </button>
              )}
              {wide && next}
              {mouse && (
                <div className={wide ? "vc-vol" : "vc-vol vc-vol-min"}>
                  {mute}
                  {wide && (
                    <Slide
                      className="vc-loud"
                      label={t("音量")}
                      value={s.muted ? 0 : s.volume}
                      live
                      text={`${Math.round((s.muted ? 0 : s.volume) * 100)}%`}
                      step={0.05}
                      onHold={drag}
                      onChange={(v) => {
                        video.muted = false;
                        video.volume = v;
                      }}
                    />
                  )}
                </div>
              )}
              <Seek media={video} duration={duration} start={start} onSeek={onSeek} onHold={drag} />
              {wide && picks}
              {canFull(video) && (
                <button type="button" className="vc-ib" onClick={() => stage.current && toggleFull(stage.current, video)} aria-label={fullText} title={fullText}>
                  <FullIcon size={18} strokeWidth={2} aria-hidden />
                </button>
              )}
            </div>
          </div>
        )}
        {s.waiting && (mouse || !shown) && (
          <span className="vc-wait" role="status" aria-label={t("正在读取…")}>
            <LoaderCircle size={30} strokeWidth={2} className="spin" aria-hidden />
          </span>
        )}
      </div>
      {ripple && (
        <div key={ripple.key} className={`seek-ripple seek-${ripple.side}`} aria-live="polite">
          {ripple.side === "back" ? <ChevronsLeft size={26} strokeWidth={2} aria-hidden /> : <ChevronsRight size={26} strokeWidth={2} aria-hidden />}
          <span>{ripple.side === "back" ? t("快退 {n} 秒", { n: ripple.secs }) : t("快进 {n} 秒", { n: ripple.secs })}</span>
        </div>
      )}
      {scrub && (
        <div className="seek-scrub" aria-live="polite">
          <strong>
            {scrub.delta >= 0 ? "+" : "−"}
            {clock(Math.abs(scrub.delta))}
          </strong>
          <span>
            {clock(scrub.target)} / {clock(duration)}
          </span>
        </div>
      )}
      {held && (
        <div className="watch-note watch-fast" role="status">
          <FastForward size={15} fill="currentColor" strokeWidth={0} aria-hidden /> {t("{n} 倍速", { n: HOLD_RATE })}
        </div>
      )}
    </div>
  );
}

/** Clip 是一段单独的视频（文件预览、对话里 Agent 做的），连同它的控件。换一段时用 key 换掉整个。 */
export function Clip({ src, className, autoPlay, keys = null, onError }: { src: string; className: string; autoPlay?: boolean; keys?: "dialog" | null; onError: () => void }) {
  const stage = useRef<HTMLDivElement>(null);
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  useEffect(() => (video ? solo(video) : undefined), [video]);
  return (
    <div className={`vp ${className}`} ref={stage}>
      <video ref={setVideo} src={src} autoPlay={autoPlay} playsInline preload="metadata" onError={onError} />
      {video && <Controls video={video} stage={stage} keys={keys} auto={autoPlay} />}
    </div>
  );
}
