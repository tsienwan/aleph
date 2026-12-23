import { useEffect, useLayoutEffect, useRef } from "react";
import type { Context } from "./chatter";
import { ctl } from "./ctl";
import type { Cue, Mood } from "./sunny";

// Agent 对话页的输入框里留给小葵的位置：挂上时她过来站在输入框上，卸载时还回去（她自己由 ctl.ts 管）。
// 按住能把她拎走，放到屏幕边上；拖回输入框上沿就又站回来。
// tool 是正在跑的工具的名字：她按它挑动作（搜东西时张望、写东西时记笔记……）。
export function Companion({ mood, cue, ctx, tool = "" }: { mood: Mood; cue: { c: Cue; n: number; secs?: number } | null; ctx: Context; tool?: string }) {
  const slot = useRef<HTMLDivElement>(null);
  const played = useRef(cue?.n ?? 0); // 打开页面之前就有的那次反应不补演

  useLayoutEffect(() => (slot.current ? ctl.dock(slot.current) : undefined), []);

  const { idle, fresh, runId } = ctx;
  useEffect(() => {
    ctl.agentState(mood, { idle, fresh, runId }, tool);
  }, [mood, idle, fresh, runId, tool]);

  useEffect(() => {
    if (!cue || cue.n === played.current) return;
    played.current = cue.n;
    ctl.cue(cue.c, cue.secs);
  }, [cue]);

  return <div className="sunny-slot" ref={slot} aria-hidden />;
}
