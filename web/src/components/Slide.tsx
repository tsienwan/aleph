import { useRef, useState } from "react";
import type { CSSProperties, KeyboardEvent, PointerEvent } from "react";

// Slide 是一条横着拖的滑条：播放进度和音量都用它。值都是 0 到 1。
// live 为真时边拖边生效（音量）；为假时松手才算（进度：每拖一点就跳一次，网盘在远处会一直卡着）。
export function Slide({
  className = "",
  label,
  value,
  ahead = 0,
  live,
  text,
  hint,
  step,
  disabled,
  onHold,
  onChange,
}: {
  className?: string;
  label: string;
  value: number;
  ahead?: number; // 已经缓冲到哪
  live?: boolean;
  text: string; // 念给读屏软件听的现在的值
  hint?: (v: number) => string; // 指着、拖着的时候，上面浮出来的字
  step: number; // 按一下方向键走多少
  disabled?: boolean;
  onHold?: (on: boolean) => void; // 开始拖、松手
  onChange: (v: number) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const pointer = useRef<number | null>(null);
  const [drag, setDrag] = useState<number | null>(null);
  const [over, setOver] = useState<number | null>(null);
  const at = drag ?? value;
  const spot = drag ?? over;

  const where = (e: PointerEvent) => {
    const r = box.current!.getBoundingClientRect();
    return Math.min(1, Math.max(0, (e.clientX - r.left) / (r.width || 1)));
  };
  const down = (e: PointerEvent) => {
    if (disabled || !e.isPrimary || e.button !== 0 || pointer.current !== null) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    pointer.current = e.pointerId;
    const v = where(e);
    setDrag(v);
    onHold?.(true);
    if (live) onChange(v);
  };
  const move = (e: PointerEvent) => {
    const v = where(e);
    if (e.pointerType === "mouse") setOver(v);
    if (pointer.current !== e.pointerId) return;
    setDrag(v);
    if (live) onChange(v);
  };
  const end = (e: PointerEvent, ok: boolean) => {
    if (pointer.current !== e.pointerId) return;
    pointer.current = null;
    if (ok && !disabled && !live) onChange(where(e));
    setDrag(null);
    onHold?.(false);
  };
  const key = (e: KeyboardEvent) => {
    const to = { ArrowLeft: value - step, ArrowDown: value - step, ArrowRight: value + step, ArrowUp: value + step, PageDown: value - step * 5, PageUp: value + step * 5, Home: 0, End: 1 }[e.key];
    if (to === undefined || disabled) return;
    e.preventDefault();
    e.stopPropagation(); // 播放页自己也认方向键，别跳两次
    onChange(Math.min(1, Math.max(0, to)));
  };

  return (
    <div
      ref={box}
      className={`vslide ${drag !== null ? "vslide-drag" : ""} ${className}`}
      role="slider"
      tabIndex={disabled ? -1 : 0}
      aria-label={label}
      aria-disabled={disabled}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(at * 100)}
      aria-valuetext={drag !== null && hint ? hint(drag) : text}
      style={{ "--at": at, "--ahead": Math.max(at, ahead), "--spot": spot ?? 0 } as CSSProperties}
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={(e) => end(e, true)}
      onPointerCancel={(e) => end(e, false)}
      onLostPointerCapture={(e) => end(e, false)}
      onPointerLeave={() => setOver(null)}
      onKeyDown={key}
    >
      <span className="vslide-rail" aria-hidden>
        <span className="vslide-ahead" />
        <span className="vslide-done" />
      </span>
      <span className="vslide-knob" aria-hidden />
      {hint && spot !== null && !disabled && (
        <span className="vslide-hint" aria-hidden>
          {hint(spot)}
        </span>
      )}
    </div>
  );
}
