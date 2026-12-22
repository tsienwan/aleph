import { useEffect, useRef, useState } from "react";
import type { RefObject } from "react";
import { haptic } from "./haptics";

// 播放器上的手势（手机）和快捷键（电脑），参考 YouTube：
// - 双击左边三分之一快退 10 秒、右边三分之一快进 10 秒；接着点还会继续累加。
// - 在画面上左右拖动调进度，松手才跳过去，拖的时候显示会跳到哪里。
// - 按住画面不动就用 2 倍速放，松手恢复。
// - 底部 56 像素是原生的控制条，不管那里的手势。
// 安卓上的 Chrome 自带的控制条本来就会双击快进快退；所以双击后先等一下，看视频是不是已经跳了，
// 跳了就只显示提示，不再跳一次。

export interface Ripple {
  side: "back" | "fwd";
  secs: number;
  key: number;
}

export interface Scrub {
  delta: number; // 拖了多少秒（可正可负）
  target: number; // 松手会跳到的位置
}

const bar = 56;
const step = 10;

export const clock = (s: number) => {
  s = Math.max(0, Math.round(s));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
};

export interface VideoKeys {
  next: (() => void) | null;
  prev: (() => void) | null;
  rate: (dir: 1 | -1) => void;
  subs: () => void;
  pip: () => void;
  help: () => void;
  hold: (on: boolean) => void; // 按住画面、松开
}

export function useVideoGestures(
  stage: RefObject<HTMLElement | null>,
  video: HTMLVideoElement,
  keys: VideoKeys,
): { ripple: Ripple | null; scrub: Scrub | null } {
  const [ripple, setRipple] = useState<Ripple | null>(null);
  const [scrub, setScrub] = useState<Scrub | null>(null);
  const act = useRef(keys);
  act.current = keys;

  // show 显示一次快进快退的提示；连续的同方向操作累加秒数。
  const shown = useRef<{ r: Ripple | null; timer: number }>({ r: null, timer: 0 });
  const show = (side: Ripple["side"], secs: number) => {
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

  const seekBy = (d: number) => {
    if (!video.duration) return;
    video.currentTime = Math.min(video.duration - 0.5, Math.max(0, video.currentTime + d));
  };

  // 手机上的触摸手势
  useEffect(() => {
    const el = stage.current;
    if (!el) return;
    let start: { x: number; y: number; t: number; w: number; base: number; id: number } | null = null;
    let swiping = false;
    let lastTap = { t: 0, side: "" as "" | Ripple["side"] | "mid" };
    let delta = 0;
    let press = 0; // 等着看是不是按住不放
    let held = false;
    const release = () => {
      window.clearTimeout(press);
      if (!held) return false;
      held = false;
      act.current.hold(false);
      return true;
    };

    const sideOf = (x: number, rect: DOMRect): Ripple["side"] | "mid" => {
      const f = (x - rect.left) / rect.width;
      return f < 1 / 3 ? "back" : f > 2 / 3 ? "fwd" : "mid";
    };

    const down = (e: PointerEvent) => {
      if (e.pointerType === "mouse" || !e.isPrimary) return;
      const rect = el.getBoundingClientRect();
      if (e.clientY > rect.bottom - bar) return;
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
      if (!start || e.pointerId !== start.id || !video.duration) return;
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
        if (video.duration) video.currentTime = Math.min(video.duration - 0.5, Math.max(0, s.base + delta));
        haptic("seek");
        window.setTimeout(() => setScrub(null), 400);
        return;
      }
      if (Date.now() - s.t > 300) return; // 长按不算点
      const rect = el.getBoundingClientRect();
      const side = sideOf(e.clientX, rect);
      const now = Date.now();
      const repeat = now - lastTap.t < 320 && side === lastTap.side;
      const chained = shown.current.r !== null && shown.current.r.side === side; // 已经在快进快退了，再点一下就再跳
      lastTap = { t: now, side };
      if (side === "mid" || !(repeat || chained)) return;
      const before = video.currentTime;
      const dir = side === "fwd" ? 1 : -1;
      window.setTimeout(() => {
        // 浏览器自己已经跳过了（安卓 Chrome 自带的双击），就不再跳
        const moved = (video.currentTime - before) * dir;
        if (moved < step * 0.6) seekBy(dir * step);
        show(side, step);
        haptic("seek");
      }, 90);
    };
    const cancel = () => {
      start = null;
      release();
      if (swiping) {
        swiping = false;
        setScrub(null);
      }
    };
    el.addEventListener("pointerdown", down);
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
    el.addEventListener("pointercancel", cancel);
    // 按住时安卓会弹出视频的菜单，挡掉；电脑上右键照常
    const menu = (e: Event) => (e as PointerEvent).pointerType !== "mouse" && e.preventDefault();
    el.addEventListener("contextmenu", menu);
    return () => {
      release();
      el.removeEventListener("contextmenu", menu);
      el.removeEventListener("pointerdown", down);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", up);
      el.removeEventListener("pointercancel", cancel);
    };
  }, [stage, video]); // eslint-disable-line react-hooks/exhaustive-deps

  // 电脑上的快捷键，一览见 pages/play/PlaySheet.tsx 里的 KeysSheet，改了要一起改。
  // 输入框里打字、开着弹窗时不管；焦点在视频本身上时，空格和方向键交给浏览器。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const t = e.target as HTMLElement | null;
      if (document.querySelector("dialog[open]")) return;
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
      const onVideo = t === video;
      const k = e.key.toLowerCase();
      let handled = true;
      if ((k === " " && !onVideo) || k === "k") {
        if (video.paused) video.play().catch(() => null);
        else video.pause();
      } else if (k === "j") (seekBy(-step), show("back", step));
      else if (k === "l") (seekBy(step), show("fwd", step));
      else if (k === "arrowleft" && !onVideo) (seekBy(-5), show("back", 5));
      else if (k === "arrowright" && !onVideo) (seekBy(5), show("fwd", 5));
      else if (k === "f") {
        if (document.fullscreenElement) document.exitFullscreen().catch(() => null);
        else video.requestFullscreen?.().catch(() => null);
      } else if (k === "m") video.muted = !video.muted;
      else if (/^[0-9]$/.test(k) && video.duration) video.currentTime = (video.duration * Number(k)) / 10;
      else if (e.key === ">") act.current.rate(1);
      else if (e.key === "<") act.current.rate(-1);
      else if (k === "c") act.current.subs();
      else if (k === "i") act.current.pip();
      else if (e.key === "?") act.current.help();
      else if (k === "n" && e.shiftKey && act.current.next) act.current.next();
      else if (k === "p" && e.shiftKey && act.current.prev) act.current.prev();
      else handled = false;
      if (handled) e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [video]); // eslint-disable-line react-hooks/exhaustive-deps

  return { ripple, scrub };
}
