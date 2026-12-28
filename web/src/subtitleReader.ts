import type { Cue } from "./subs";

interface Segment {
  from: number;
  until: number;
  cues: Cue[];
}

const maxAt = 7 * 24 * 60 * 60;

export interface SubtitlePosition {
  time: number; // 全片时间，已包括转换起点
  duration: number;
  shift: number; // 正数表示推迟显示
  playing: boolean;
  rate: number;
}

interface Options {
  signal: AbortSignal;
  embedded: boolean;
  load: (at: number | null, signal: AbortSignal, quick: boolean) => Promise<Response>;
  parse: (data: ArrayBuffer) => Cue[];
  show: (cues: Cue[]) => void;
  status: (loading: boolean, failed: boolean, progress: number | null) => void;
}

// 两段的交界有重叠，字幕时间都是全片时间。相同台词只放一条，保留较长的结尾。
function merge(parts: Segment[]): Cue[] {
  const lines = new Map<string, Cue>();
  for (const { cues } of parts) {
    for (const c of cues) {
      const key = `${c.start}|${c.text}`;
      if ((lines.get(key)?.end ?? 0) < c.end) lines.set(key, c);
    }
  }
  return [...lines.values()].sort((a, b) => a.start - b.start);
}

// 每选一条字幕建一个读取器。只跟随播放事件，不按定时器拉取分段。null 表示正在换源或拖动。
export function readSubtitles({ signal, embedded, load, parse, show, status }: Options) {
  let parts: Segment[] = [];
  let pending: AbortController | null = null;
  let target: number | null = null; // null 表示整条字幕（外挂、旧接口或不支持分段）
  let quick = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let position: SubtitlePosition | null = null;
  let complete = false;
  let failedAt: number | null = null;
  let missed: number | null = null;
  const cancel = () => {
    clearTimeout(timer);
    pending?.abort();
    pending = null;
  };
  signal.addEventListener("abort", cancel, { once: true });

  // 已加载的区间即使没有台词也算在内，不能在对白空档反复请求。
  const coveredUntil = (at: number) => {
    let end = at;
    for (const part of parts) if (part.from <= end) end = Math.max(end, part.until);
    return end;
  };
  const cursor = (p: SubtitlePosition) => Math.max(0, Math.floor(p.time - p.shift));
  const covered = () => !!position && coveredUntil(cursor(position)) > cursor(position);

  const request = async (at: number | null, retry = 0) => {
    if (signal.aborted) return;
    const polling = pending && target === null;
    cancel();
    target = at;
    const task = new AbortController();
    pending = task;
    const loading = !covered();
    quick = at !== null && loading;
    if (!polling && loading) status(true, false, null);
    try {
      const res = await load(at, task.signal, quick);
      if (task.signal.aborted) return;
      // 服务器不支持这一轨分段，或是还只支持整轨的旧版本。
      if (at !== null && res.status === 422) return void request(null);
      if (res.status === 202) {
        const { progress } = (await res.json()) as { progress: number };
        if (task.signal.aborted) return;
        target = null;
        status(true, false, Number.isFinite(progress) ? progress : null);
        timer = setTimeout(() => void request(null), 2000);
        return;
      }
      if (res.status === 503 && at !== null && retry < 2 && !covered()) {
        timer = setTimeout(() => void request(at, retry + 1), 1500 * (retry + 1));
        return;
      }
      if (!res.ok) throw new Error(String(res.status));
      const data = await res.arrayBuffer();
      if (task.signal.aborted) return;
      const cues = parse(data);
      const from = res.headers.get("X-Aleph-Sub-From");
      const until = res.headers.get("X-Aleph-Sub-Until");
      if (from === null && until === null) {
        if (!cues.length) throw new Error("empty");
        show(cues);
        complete = true;
        parts = [];
      } else {
        if (at === null || !from?.trim() || !until?.trim() || !Number.isFinite(+from) || !Number.isFinite(+until)
          || +from < 0 || +from > at || +until <= at) throw new Error("range");
        parts.push({ from: +from, until: +until, cues });
        // 保留当前位置附近几段，长片播放和反复拖动不会积攒整部影片的字幕。
        if (parts.length > 4) parts = parts.sort((a, b) => Math.abs(a.from - at) - Math.abs(b.from - at)).slice(0, 4);
        parts.sort((a, b) => a.from - b.from);
        show(merge(parts));
      }
      pending = null;
      missed = null;
      status(false, false, null);
    } catch {
      if (task.signal.aborted) return;
      pending = null;
      if (at !== null && covered()) {
        // 预取失败不盖住画面，等真正越过边界再读一次。
        missed = at;
        return;
      }
      if (at === null) complete = true;
      else failedAt = at;
      status(false, true, null);
    }
  };

  if (!embedded && !signal.aborted) void request(null);
  return (next: SubtitlePosition | null) => {
    position = next;
    if (signal.aborted || complete || !embedded || (pending && target === null)) return;
    if (!next) {
      cancel();
      failedAt = missed = null;
      status(false, false, null);
      return;
    }
    const at = cursor(next);
    if (!Number.isFinite(at)) return;
    if (at > maxAt) return void request(null);
    const end = coveredUntil(at);
    if (end > at) {
      if (failedAt !== null) {
        failedAt = null;
        status(false, false, null);
      }
      const ahead = Math.max(15, 12 * next.rate);
      if (!pending && next.playing && end - at <= ahead && (!next.duration || end < next.duration - next.shift)
        && Math.ceil(end) <= maxAt && Math.ceil(end) !== missed) void request(Math.ceil(end));
      return;
    }
    // 预取任务跨过边界后继续使用；反复触发 timeupdate 不重发，也不为同一失败区间刷请求。
    const near = (start: number | null) => start !== null && at >= start - 10 && at < start + (quick ? 20 : 90);
    if ((pending && near(target)) || near(failedAt)) return;
    failedAt = null;
    void request(at);
  };
}
