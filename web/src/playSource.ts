import { get, send } from "./api";
import type { RemuxJob } from "./api";
import { canStart, conversionStart, initialPosition, playableMP4, playbackMode, unsupportedContainer, wholeDuration } from "./compatibility";
import type { Probe } from "./compatibility";
import { tError } from "./i18n";
import { containsTime, openLive } from "./livePlayback";
import { watchForeground } from "./playbackRecovery";
export { conversionStatus } from "./conversionStatus";

interface Source {
  kind: "video" | "file";
  dir: string;
  name: string;
  part: string;
  playback_key?: string;
}

export interface Conversion extends RemuxJob {
  live?: boolean;
  forced?: boolean;
  resume?: number;
  opening?: "buffering" | "gesture" | "finishing";
}

export const streamQuery = (n: Source) =>
  `kind=${n.kind}&dir=${encodeURIComponent(n.dir)}&name=${encodeURIComponent(n.name)}&part=${encodeURIComponent(n.part)}` +
  (n.playback_key ? `&playback_key=${encodeURIComponent(n.playback_key)}` : "");

// 离线保存需要完整的 MP4，不能存播放列表或正在写入的片段，也不参与小窗的取消逻辑。
export const needsConvert = (file: string) => /\.(mkv|avi|ts|flv|wmv|mov|mpg|mpeg|rmvb|rm|3gp)$/i.test(file);

export async function remuxReady(n: Source, onProgress: (j: RemuxJob) => void, signal: AbortSignal, options?: { play: string; force: boolean; codecs: string[]; start: number; exact: boolean }): Promise<string> {
  const { kind, dir, name, part, playback_key } = n;
  let j = await send<RemuxJob>("POST", "/remux", { kind, dir, name, part, playback_key, ...options }, signal);
  signal.throwIfAborted();
  while (j.state === "waiting" || j.state === "running") {
    onProgress(j);
    await new Promise((r) => setTimeout(r, options && !j.ready ? 450 : 1000));
    signal.throwIfAborted();
    j = await get<RemuxJob>(`/remux/${j.id}`, signal);
    signal.throwIfAborted();
  }
  if (j.state !== "done") {
    const message = j.error || tError("video_convert", "转换未完成，请尝试播放原片。");
    throw Object.assign(new Error(j.error_code ? tError(j.error_code, message) : message), { code: j.error_code, mode: j.mode });
  }
  onProgress(j);
  return `/api/v1/remux/${j.id}/file`;
}

const playID = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");

// WebKit 在换源后可能继续读取旧请求。原片和转换分别使用独立播放编号，
// 服务端可以只释放本次播放，不会误停别的窗口或离线保存。
function stop(path: "stream" | "remux", play: string) {
  void fetch(`/api/v1/${path}/stop?play=${play}`, {
    method: "POST", mode: "same-origin", keepalive: true,
  }).catch(() => {});
}

// 一次只保留当前片源的探测、轮询和服务端任务。小窗和播放页共用同一个实例。
export class PlaySource {
  private readonly video: HTMLVideoElement;
  private readonly onJob: (value: Conversion | null) => void;
  private readonly onFailed: (failed: boolean) => void;
  private readonly onFallback: (error: string) => void;
  private active?: AbortController;
  private foreground?: ReturnType<typeof watchForeground>;
  private releaseLive?: () => void;
  private tapToPlay?: () => void;
  private transport: "hls" | "mp4" | "exact" = "mp4";
  private current?: Source;
  private auto = false;
  private intent = true;
  private awaiting = false;
  private exact = false;
  private resume = 0;
  private knownDuration = 0;
  private skippedIntro = false;
  job: Conversion | null = null;

  constructor(video: HTMLVideoElement, onJob: (v: Conversion | null) => void, onFailed: (v: boolean) => void, onFallback: (error: string) => void) {
    this.video = video;
    this.onJob = onJob;
    this.onFailed = onFailed;
    this.onFallback = onFallback;
  }

  private update(job: Conversion | null) {
    if (job?.duration) this.knownDuration = job.duration;
    else if (job && this.knownDuration) job = { ...job, duration: this.knownDuration };
    this.job = job;
    this.onJob(job);
  }

  private replace() {
    this.active?.abort();
    this.active = new AbortController();
    this.awaiting = false;
    this.onFailed(false);
    this.foreground = watchForeground(this.video, this.active.signal, (time) => this.reconnect(time));
    return this.active.signal;
  }

  // 失效的连接仍可能报告可定位范围。直接重新读取同一个任务，不取消转换、探测或换播放编号。
  private reconnect(local: number) {
    const job = this.job;
    const src = this.video.getAttribute("src");
    if (!src || this.preparing || !Number.isFinite(local)) return false;
    if (this.loadFinishedFile(local, true)) return true;
    if (job?.live && !canStart(job.ready ?? 0, local)) return false;
    this.intent = true;
    this.resume = local + (job?.start ?? 0);
    this.exact = true;
    this.skippedIntro = false;
    if (job?.live) this.openAt(job);
    else this.load(src, true);
    return true;
  }

  // 成片就绪时先让当前连接继续播放。只有缓冲外定位、断流或解码出错才换到成片。
  private loadFinishedFile(local: number, play: boolean) {
    const job = this.job;
    if (job?.state !== "done" || !job.live) return false;
    this.intent = play;
    this.resume = local + (job.start ?? 0);
    this.skippedIntro = false;
    this.exact = true;
    this.update({ ...job, live: false });
    this.load(`/api/v1/remux/${job.id}/file`, play);
    return true;
  }

  recoverEarlyEnd() {
    const job = this.job;
    return this.video.ended && !!job?.ready && this.video.currentTime + 2 < job.ready &&
      this.loadFinishedFile(this.video.currentTime, true);
  }

  private load(src: string, play: boolean) {
    this.foreground?.reset();
    if (this.video.getAttribute("src") === src) this.video.load();
    else this.video.src = src;
    if (play) void this.video.play().catch(() => {}); // 不允许自动播放时保留播放按钮
  }

  get preparing() {
    return !!this.job && !this.job.live && this.job.state !== "done";
  }

  // 锁屏操作可能发生在预读期间。此时只更新目标状态，不打断静音定位。
  setPlaying(play: boolean) {
    this.intent = play;
    if (this.preparing) return;
    if (play) void this.video.play().catch(() => {});
    else this.video.pause();
  }

  get position() {
    if (this.preparing) return this.resume;
    return (this.foreground?.position() ?? this.video.currentTime) + (this.job?.start ?? 0);
  }

  private remember() {
    if (this.awaiting || this.preparing) return;
    if (this.video.readyState >= 1 || this.position > 0) {
      this.resume = this.position;
      this.exact = true;
    }
  }

  // 进度、手势和缓存共用原片时间。只有与 video 元素交互时才换成片段内的相对时间。
  takePosition(intro: number) {
    const skipped = this.skippedIntro;
    this.skippedIntro = false;
    if (this.awaiting) return { time: 0, skipped };
    const { resume, exact } = this;
    const start = this.job?.start ?? 0;
    const duration = wholeDuration(this.video.duration, this.job);
    this.resume = 0;
    this.exact = false;
    if (!exact) return initialPosition(resume, intro, duration);
    return { time: Math.max(0, Math.min(resume, (duration || Infinity) - 0.1) - start), skipped };
  }

  start(n: Source, resume: number, canConvert: boolean, saved: boolean, intro: number) {
    this.current = n;
    this.resume = resume;
    this.exact = false;
    this.skippedIntro = false;
    this.knownDuration = 0;
    this.intent = true;
    this.auto = canConvert && navigator.onLine !== false;
    const file = n.part || n.name;
    // MKV 容器能打开不代表音轨能播放。先共用服务端探测结果，避免原片和转换并行抢网盘。
    const needsMP4 = unsupportedContainer(file, this.can);
    if (this.auto && !saved && (needsMP4 || /\.mkv$/i.test(file))) {
      const signal = this.replace();
      this.video.pause();
      this.video.removeAttribute("src");
      this.video.load();
      this.update({ id: "", state: "running", progress: 0, resume });
      const { kind, dir, name, part, playback_key } = n;
      void send<Probe>("POST", "/remux/probe", { kind, dir, name, part, playback_key }, signal)
        .then(async (data) => {
          const mode = await playbackMode(data, file, this.can, navigator.mediaCapabilities);
          if (signal.aborted) return;
          this.knownDuration = data.duration;
          if (mode === "direct" && !needsMP4) return this.original(false, this.intent);
          // 转换任务直接从片头之后开始，避免等首帧才发现需要再请求一次。
          const pos = initialPosition(this.resume, intro, data.duration);
          this.resume = pos.time;
          this.exact = true;
          this.skippedIntro = pos.skipped;
          this.convert(mode === "encode", true);
        })
        .catch(() => {
          if (signal.aborted) return;
          if (needsMP4) this.convert(false, true);
          else this.original(true, this.intent);
        });
    } else this.original(this.auto && !saved, true);
  }

  private can = (type: string) => this.video.canPlayType(type);

  private original(check: boolean, play: boolean) {
    const n = this.current;
    if (!n) return;
    const signal = this.replace();
    const id = playID();
    signal.addEventListener("abort", () => stop("stream", id), { once: true });
    this.update(null);
    if (check || (this.auto && needsConvert(n.part || n.name))) {
      // 浏览器拿到片头才探测音视频编码，给首帧让路。检查不成功也不打断直放。
      const { kind, dir, name, part, playback_key } = n;
      const probe = async () => {
        const data = await send<Probe>("POST", "/remux/probe", { kind, dir, name, part, playback_key }, signal);
        signal.throwIfAborted();
        const mode = await playbackMode(data, part || name, this.can, navigator.mediaCapabilities);
        if (!signal.aborted && mode !== "direct" && !this.video.ended) this.convert(mode === "encode");
      };
      if (check) this.video.addEventListener("loadedmetadata", () => void probe().catch(() => {}), { once: true, signal });
      // 某些浏览器声称支持容器却一直不触发 loadedmetadata 或 error。
      if (needsConvert(part || name)) {
        const timer = window.setTimeout(() => {
          if (!this.video.readyState) this.convert(false);
        }, 6000);
        signal.addEventListener("abort", () => window.clearTimeout(timer), { once: true });
      }
    }
    this.load(`/api/v1/stream?${streamQuery(n)}&play=${id}`, play);
  }

  // 用户选择原片后不再自动重试，防止在原片和转码之间来回跳。
  restore = () => {
    if (this.video.readyState && !this.awaiting && !this.video.error) this.intent = !this.video.paused;
    this.remember();
    this.auto = false;
    this.original(false, this.intent);
  };

  adapt = () => this.convert(false);
  force = () => this.convert(true);
  retry = () => {
    if (this.tapToPlay) return this.tapToPlay();
    this.convert(!!this.job?.forced, true, this.awaiting ? this.resume : this.video.currentTime ? this.position : this.job?.resume);
  };

  // 连续点按时从最新的定位目标累加，换流期间不能使用已经清零的媒体时钟。
  skip = (seconds: number) => this.seek(this.position + seconds);

  seek = (time: number) => {
    if (!Number.isFinite(time)) return;
    const v = this.video;
    const job = this.job;
    const duration = wholeDuration(v.duration, job);
    if (!duration) return;
    const target = Math.max(0, Math.min(time, duration - 0.1));
    const local = target - (job?.start ?? 0);
    if (!job || (local >= 0 && job.state === "done")) {
      if (job?.live && (!containsTime(v.buffered, local) || !containsTime(v.seekable, local))) {
        this.loadFinishedFile(local, !v.paused || v.ended);
        return;
      }
      v.currentTime = local;
      return;
    }
    if (job.state === "running" && local >= 0 && local < (job.ready ?? 0)) {
      if (job.live && containsTime(v.seekable, local) && v.seekable.end(v.seekable.length - 1) > 0) {
        v.currentTime = local;
        return;
      }
      // 连续 MP4 的 seekable 可能只有零，但服务器已有这个位置。只换读取位置，
      // 不取消任务和状态轮询，否则会丢掉整段已经转换好的内容。
      if (job.live || this.awaiting) {
        if (job.live) this.intent = !v.paused || v.ended;
        this.resume = target;
        this.exact = true;
        this.skippedIntro = false;
        this.openAt(job);
        return;
      }
    }
    this.convert(!!job.forced, false, target, false, true);
  };

  private openAt(job: Conversion) {
    this.foreground?.reset();
    const v = this.video;
    const local = Math.max(0, this.resume - (job.start ?? 0));
    const path = (this.transport === "hls" ? "live.m3u8" : "live.mp4") + (local > 0 ? "?at=" + local : "");
    const signal = this.active!.signal;
    this.awaiting = true;
    this.clearLive();
    this.update({ ...job, live: false, resume: this.resume, opening: "buffering" });
    v.pause();
    this.releaseLive = openLive(v, `/api/v1/remux/${job.id}/${path}`, local, () => this.intent, () => {
      if (signal.aborted || this.job?.state !== "running") return;
      this.awaiting = false;
      this.exact = false;
      this.resume = 0;
      this.update({ ...this.job, live: true, resume: undefined, opening: undefined });
    }, () => {
      if (!signal.aborted) this.liveFailed();
    }, (play) => {
      if (signal.aborted || !this.job?.opening) return;
      this.tapToPlay = play;
      this.update({ ...this.job, opening: play ? "gesture" : "buffering" });
    });
  }

  private clearLive() {
    this.releaseLive?.();
    this.releaseLive = undefined;
    this.tapToPlay = undefined;
  }

  private liveFailed() {
    const job = this.job;
    if (job?.state !== "running") return;
    this.remember();
    if (this.transport === "hls") {
      // 清单卡住时优先读同一任务的连续 MP4，保留已生成的分片和原来的断点。
      this.transport = "mp4";
      this.openAt(job);
    } else if (this.transport === "mp4") {
      this.convert(true, false, this.resume, true);
    } else {
      // 兼容流也无法起播，保留断点，等带索引的成片就绪。
      this.awaiting = true;
      this.clearLive();
      this.update({ ...job, live: false, resume: this.resume, opening: "finishing" });
      this.video.removeAttribute("src");
      this.video.load();
    }
  }

  private convert(force: boolean, opening = false, target?: number, sequential = false, seeking = false) {
    const n = this.current;
    if (!n) return;
    const v = this.video;
    const previous = this.job;
    if (!opening && !v.error && v.readyState && !this.awaiting) {
      this.intent = !v.paused || v.ended;
      this.knownDuration = wholeDuration(v.duration, previous) || this.knownDuration;
    }
    const canRestore = !opening && !previous && !v.error && v.readyState >= 1;
    if (target !== undefined) {
      this.skippedIntro = false;
      this.resume = target;
      this.exact = true;
    } else if (!opening) this.remember();
    const signal = this.replace();
    const hls = !!this.can("application/vnd.apple.mpegurl") &&
      ("webkitSupportsPresentationMode" in v || "webkitEnterFullscreen" in v || !this.can("video/mp4"));
    this.transport = sequential ? "exact" : hls ? "hls" : "mp4";
    const id = playID();
    let posted = false;
    signal.addEventListener("abort", () => {
      this.clearLive();
      if (posted) stop("remux", id);
    }, { once: true });
    v.pause();
    v.removeAttribute("src");
    v.load();
    const start = conversionStart(this.resume);
    this.update({ id: "", state: "waiting", progress: 0, forced: force, resume: this.resume });
    const options = { play: id, force, codecs: playableMP4(this.can), start, exact: sequential };
    let streaming = false;
    let continuing = false;
    const changed = (job: RemuxJob) => {
      if (job.state === "done") {
        continuing = streaming && !this.awaiting && !v.error && !v.ended && v.readyState >= 2;
        if (streaming && !this.awaiting) {
          this.intent = !v.paused || v.ended;
          if (!continuing) this.remember();
        }
        this.clearLive();
        this.awaiting = false;
        this.onFailed(false);
        this.update({ ...job, forced: force, live: continuing });
        return;
      }
      if (!streaming && canStart(job.ready ?? 0, this.resume, job.start)) {
        streaming = true;
        this.openAt({ ...job, forced: force });
        return;
      }
      this.update({ ...job, forced: force, live: streaming && !this.awaiting, resume: this.resume,
        opening: this.awaiting ? this.job?.opening : undefined });
    };
    // 拖动只在松手时提交。锁屏连续点快进时，再合并短时间内的多次跨片定位。
    const request = async () => {
      if (seeking) await new Promise((resolve) => setTimeout(resolve, 160));
      signal.throwIfAborted();
      posted = true;
      return remuxReady(n, changed, signal, options);
    };
    request()
      .then((src) => {
        if (!signal.aborted && !continuing) this.load(src, this.intent);
      })
      .catch((e: Error & { mode?: string; code?: string }) => {
        if (signal.aborted) return;
        if (streaming) {
          if (v.readyState && !this.awaiting) this.intent = !v.paused;
          this.remember();
        }
        if (!force && e.mode === "copy" && e.code === "video_convert") {
          this.convert(true, false, this.awaiting ? this.job?.resume : this.resume);
          return;
        }
        if (canRestore) {
          this.auto = false;
          this.original(false, this.intent);
          this.onFallback(e.message);
          return;
        }
        if (this.awaiting) this.resume = this.job?.resume ?? this.resume;
        this.active?.abort();
        v.pause();
        v.removeAttribute("src");
        v.load();
        this.update({ id: "", state: "failed", progress: 0, error: e.message, forced: force, resume: this.resume });
      });
  }

  error = () => {
    const src = this.video.getAttribute("src");
    if (!src || !this.current || !this.video.error) return;
    if (this.loadFinishedFile(this.video.currentTime, this.intent)) return;
    if (this.auto && !this.job && src?.startsWith("/api/v1/stream?")) {
      this.convert(false);
    } else if (this.job?.state === "running") {
      this.liveFailed();
    } else if (this.job?.state === "done" && this.job.mode !== "encode" && !this.job.forced) {
      this.convert(true, false, this.video.currentTime ? this.position : this.resume);
    } else this.onFailed(true);
  };

  stop() {
    this.active?.abort();
    this.current = undefined;
    this.job = null;
    this.video.pause();
    this.video.removeAttribute("src");
    this.video.load();
  }
}
