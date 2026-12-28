import { useEffect, useRef, useState } from "react";
import type { RefObject } from "react";
import { haptic } from "./haptics";
import { toggleFull } from "./playback";

// 画面上的手势（手机）、点击（鼠标）和快捷键（电脑），参考 YouTube：
// - 手机上点一下露出或收起控件；双击左边三分之一快退 10 秒、右边三分之一快进 10 秒，接着点还会继续累加。
// - 在画面上左右拖动调进度，松手才跳过去，拖的时候显示会跳到哪里。
// - 按住画面不动就用 2 倍速放，松手恢复。
// - 鼠标点一下暂停或接着放，双击全屏。
// 控件（带 data-vc 的）上的点击和拖动归它们自己，不算手势。

export interface Ripple {
  side: "back" | "fwd";
  secs: number;
  key: number;
}

export interface Scrub {
  delta: number; // 拖了多少秒（可正可负）
  target: number; // 松手会跳到的位置
}

const step = 10;
const twice = 260; // 两下隔多久以内算双击

export const clock = (s: number) => {
  s = Number.isFinite(s) ? Math.max(0, Math.round(s)) : 0;
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
};

export function toggle(media: HTMLMediaElement) {
  if (media.paused) media.play().catch(() => null);
  else media.pause();
}

export function seekBy(media: HTMLMediaElement, d: number) {
  if (!Number.isFinite(media.duration)) return;
  media.currentTime = Math.min(media.duration - 0.5, Math.max(0, media.currentTime + d));
}

export interface VideoActs {
  live?: boolean; // 边转边播还不能任意定位
  tap: () => void; // 手指点了一下画面
  away: () => void; // 双击快进快退了：控件让开
  hold: (on: boolean) => void; // 按住画面、松开
  busy: () => boolean; // 正开着菜单：这一下只用来关菜单
  keys: "page" | "dialog" | null; // 快捷键归不归它管：播放页归它，对话里的不归，弹窗里的预览只在弹窗开着时归它
  next?: (() => void) | null;
  prev?: (() => void) | null;
  rate: (dir: 1 | -1) => void;
  subs?: () => void;
  pip: () => void;
  help?: () => void;
}

export function useVideoGestures(stage: RefObject<HTMLElement | null>, video: HTMLVideoElement, acts: VideoActs): { ripple: Ripple | null; scrub: Scrub | null; skip: (dir: 1 | -1, secs: number) => void } {
  const [ripple, setRipple] = useState<Ripple | null>(null);
  const [scrub, setScrub] = useState<Scrub | null>(null);
  const act = useRef(acts);
  act.current = acts;

  // skip 快进快退，顺便显示提示；连续的同方向操作累加秒数。
  const shown = useRef<{ r: Ripple | null; timer: number }>({ r: null, timer: 0 });
  const skip = (dir: 1 | -1, secs: number) => {
    if (act.current.live) return;
    seekBy(video, dir * secs);
    const side = dir > 0 ? "fwd" : "back";
    const cur = shown.current;
    const r: Ripple = cur.r && cur.r.side === side ? { side, secs: cur.r.secs + secs, key: cur.r.key } : { side, secs, key: Date.now() };
    cur.r = r;
    setRipple(r);
    window.clearTimeout(cur.timer);
    cur.timer = window.setTimeout(() => {
      cur.r = null;
      setRipple(null);
    }, 700);
  };

  useEffect(() => {
    const el = stage.current;
    if (!el) return;
    let start: { x: number; y: number; t: number; w: number; base: number; id: number } | null = null;
    let swiping = false;
    let lastTap = { t: 0, side: "" as "" | Ripple["side"] | "mid" };
    let single = 0; // 点在两边时等一下，看是不是双击
    let delta = 0;
    let press = 0; // 等着看是不是按住不放
    let held = false;
    let mouse = false; // 这一下是不是鼠标点的画面
    let touched = false; // 这一下是不是手指点的画面
    const release = () => {
      window.clearTimeout(press);
      if (!held) return false;
      held = false;
      act.current.hold(false);
      return true;
    };
    const own = (e: Event) => !!(e.target as Element).closest("[data-vc]");

    const down = (e: PointerEvent) => {
      mouse = e.pointerType === "mouse" && e.button === 0 && !own(e) && !act.current.busy();
      touched = e.pointerType !== "mouse" && !own(e);
      if (e.pointerType === "mouse" || !e.isPrimary || own(e) || act.current.busy()) return;
      const rect = el.getBoundingClientRect();
      start = { x: e.clientX, y: e.clientY, t: Date.now(), w: rect.width, base: video.currentTime, id: e.pointerId };
      swiping = false;
      delta = 0;
      window.clearTimeout(press);
      press = window.setTimeout(() => {
        if (!start || swiping || video.paused) return;
        held = true;
        haptic("tap");
        act.current.hold(true);
      }, 450);
    };
    const move = (e: PointerEvent) => {
      if (!start || e.pointerId !== start.id || act.current.live || !Number.isFinite(video.duration)) return;
      const dx = e.clientX - start.x;
      const dy = e.clientY - start.y;
      if (held) return;
      if (Math.abs(dx) > 10 || Math.abs(dy) > 10) window.clearTimeout(press); // 手指动了就不是按住
      if (!swiping) {
        if (Math.abs(dx) < 16 || Math.abs(dx) < Math.abs(dy) * 1.5) return;
        swiping = true;
        haptic("tap");
      }
      // 拖满整个画面宽度是 90 秒（短视频是整个时长）
      const span = Math.min(90, video.duration);
      delta = (dx / start.w) * span;
      const target = Math.min(video.duration - 0.5, Math.max(0, start.base + delta));
      setScrub({ delta: target - start.base, target });
    };
    const up = (e: PointerEvent) => {
      if (!start || e.pointerId !== start.id) return;
      const s = start;
      start = null;
      if (release()) return;
      if (swiping) {
        swiping = false;
        if (!act.current.live && Number.isFinite(video.duration)) video.currentTime = Math.min(video.duration - 0.5, Math.max(0, s.base + delta));
        haptic("seek");
        window.setTimeout(() => setScrub(null), 400);
        return;
      }
      if (Date.now() - s.t > 300 || Math.hypot(e.clientX - s.x, e.clientY - s.y) > 16) return; // 长按、滚动页面都不算点
      const rect = el.getBoundingClientRect();
      const f = (e.clientX - rect.left) / rect.width;
      const side = f < 1 / 3 ? "back" : f > 2 / 3 ? "fwd" : "mid";
      const now = Date.now();
      const again = now - lastTap.t < twice && side === lastTap.side;
      const chained = shown.current.r !== null && shown.current.r.side === side; // 已经在快进快退了，再点一下就再跳
      lastTap = { t: now, side };
      window.clearTimeout(single);
      if (side === "mid" || act.current.live || !Number.isFinite(video.duration)) return act.current.tap();
      if (!again && !chained) {
        single = window.setTimeout(() => act.current.tap(), twice);
        return;
      }
      act.current.away();
      skip(side === "fwd" ? 1 : -1, step);
      haptic("seek");
    };
    const cancel = () => {
      start = null;
      release();
      if (swiping) {
        swiping = false;
        setScrub(null);
      }
    };
    const click = (e: MouseEvent) => mouse && !own(e) && toggle(video);
    // 手指抬起时控件刚好在手指底下冒出来，浏览器随后补的那次点击会落到控件上：本来只想看看控件，却暂停了或者换了一集。挡掉。
    const ghost = (e: MouseEvent) => {
      if (touched && e.detail > 0 && own(e)) {
        e.preventDefault();
        e.stopPropagation();
      }
    };
    const double = (e: MouseEvent) => mouse && !own(e) && toggleFull(el, video);
    // 按住时安卓会弹出视频的菜单，挡掉；电脑上右键照常
    const menu = (e: Event) => (e as PointerEvent).pointerType !== "mouse" && e.preventDefault();
    const on: [string, (e: never) => unknown][] = [
      ["pointerdown", down],
      ["pointermove", move],
      ["pointerup", up],
      ["pointercancel", cancel],
      ["click", click],
      ["dblclick", double],
      ["contextmenu", menu],
    ];
    on.forEach(([name, fn]) => el.addEventListener(name, fn as EventListener));
    el.addEventListener("click", ghost, true);
    return () => {
      release();
      window.clearTimeout(single);
      on.forEach(([name, fn]) => el.removeEventListener(name, fn as EventListener));
      el.removeEventListener("click", ghost, true);
    };
  }, [stage, video]); // eslint-disable-line react-hooks/exhaustive-deps

  // 电脑上的快捷键，播放页的一览见 pages/play/PlaySheet.tsx 里的 KeysSheet，改了要一起改。
  // 输入框里打字、开着别的弹窗时不管；键盘正停在某个按钮上时，空格和回车是按那个按钮。
  const { keys } = acts;
  useEffect(() => {
    if (!keys) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || !stage.current) return;
      const t = e.target as HTMLElement | null;
      const dialog = document.querySelector("dialog[open]");
      if (keys === "page" ? dialog : !dialog?.contains(stage.current)) return;
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
      const k = e.key.toLowerCase();
      if (k === " " && t?.matches(":is(button, a, [role=slider], summary):focus-visible")) return;
      let handled = true;
      if (k === " " || k === "k") toggle(video);
      else if (k === "j") skip(-1, step);
      else if (k === "l") skip(1, step);
      else if (k === "arrowleft") skip(-1, 5);
      else if (k === "arrowright") skip(1, 5);
      else if (k === "f") toggleFull(stage.current, video);
      else if (k === "m") video.muted = !video.muted;
      else if (/^[0-9]$/.test(k) && !act.current.live && Number.isFinite(video.duration)) video.currentTime = (video.duration * Number(k)) / 10;
      else if (e.key === ">") act.current.rate(1);
      else if (e.key === "<") act.current.rate(-1);
      else if (k === "c" && act.current.subs) act.current.subs();
      else if (k === "i") act.current.pip();
      else if (e.key === "?" && act.current.help) act.current.help();
      else if (k === "n" && e.shiftKey && act.current.next) act.current.next();
      else if (k === "p" && e.shiftKey && act.current.prev) act.current.prev();
      else handled = false;
      if (handled) e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [stage, video, keys]); // eslint-disable-line react-hooks/exhaustive-deps

  return { ripple, scrub, skip };
}
