import { get, send } from "./api";
import type { RemuxJob } from "./api";
import { containsTime, liveSource, playableMP4, playbackMode, unsupportedContainer } from "./compatibility";
import type { Probe } from "./compatibility";
import { t, tError } from "./i18n";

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
}

export function conversionStatus(job: Conversion): string | null {
  if (job.state === "failed") return t("转换失败：{error}", { error: job.error ?? "" });
  if (job.state === "waiting") return t("排队中");
  if (job.state !== "running") return null;
  if (!job.mode) return t("正在读取视频信息…");
  return job.duration ? t("转换中 {pct}%", { pct: Math.round(job.progress * 100) }) : t("正在转换视频…");
}

export const streamQuery = (n: Source) =>
  `kind=${n.kind}&dir=${encodeURIComponent(n.dir)}&name=${encodeURIComponent(n.name)}&part=${encodeURIComponent(n.part)}` +
  (n.playback_key ? `&playback_key=${encodeURIComponent(n.playback_key)}` : "");

// 离线保存需要完整的 MP4，不能存播放列表或正在写入的片段，也不参与小窗的取消逻辑。
export const needsConvert = (file: string) => /\.(mkv|avi|ts|flv|wmv|mov|mpg|mpeg|rmvb|rm|3gp)$/i.test(file);

export async function remuxReady(n: Source, onProgress: (j: RemuxJob) => void, signal: AbortSignal, options?: { play: string; force: boolean; codecs: string[] }): Promise<string> {
  const { kind, dir, name, part, playback_key } = n;
  let j = await send<RemuxJob>("POST", "/remux", { kind, dir, name, part, playback_key, ...options }, signal);
  signal.throwIfAborted();
  while (j.state === "waiting" || j.state === "running") {
    onProgress(j);
    await new Promise((r) => setTimeout(r, 1000));
    signal.throwIfAborted();
    j = await get<RemuxJob>(`/remux/${j.id}`, signal);
    signal.throwIfAborted();
  }
  if (j.state !== "done") {
    const message = j.error || tError("video_convert", "转换未完成，请尝试播放原片。");
    throw new Error(j.error_code ? tError(j.error_code, message) : message);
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
  private buffering?: AbortController;
  private current?: Source;
  private auto = false;
  private liveFailed = false;
  private exact = false;
  private resume = 0;
  job: Conversion | null = null;

  constructor(video: HTMLVideoElement, onJob: (v: Conversion | null) => void, onFailed: (v: boolean) => void, onFallback: (error: string) => void) {
    this.video = video;
    this.onJob = onJob;
    this.onFailed = onFailed;
    this.onFallback = onFallback;
  }

  private update(job: Conversion | null) {
    this.job = job;
    this.onJob(job);
  }

  private replace() {
    this.active?.abort();
    this.active = new AbortController();
    this.liveFailed = false;
    this.onFailed(false);
    return this.active.signal;
  }

  private load(src: string, play: boolean) {
    this.video.src = src;
    if (play) void this.video.play().catch(() => {}); // 不允许自动播放时保留播放按钮
  }

  private remember() {
    if (this.buffering || this.liveFailed) return;
    if (this.video.readyState >= 1 || this.video.currentTime > 0) {
      this.resume = this.video.currentTime;
      this.exact = true;
    }
  }

  // 调用者只在加载完元数据后取一次续播位置。换源时要连开头几秒一起接上。
  takePosition(intro: number) {
    if (this.buffering) return { time: 0, skipped: false };
    const { resume, exact } = this;
    this.resume = 0;
    this.exact = false;
    const duration = this.job?.live ? this.job.duration || Infinity : this.video.duration;
    if (exact) return { time: Math.max(0, Math.min(resume, duration - 0.1)), skipped: false };
    if (resume > 5 && resume < duration - 10) return { time: resume, skipped: false };
    if (intro > 0 && intro < duration - 30 && !this.job?.live) return { time: intro, skipped: true };
    return { time: 0, skipped: false };
  }

  start(n: Source, resume: number, canConvert: boolean, saved: boolean) {
    this.current = n;
    this.resume = resume;
    this.exact = false;
    this.auto = canConvert && navigator.onLine !== false;
    if (this.auto && !saved && unsupportedContainer(n.part || n.name, this.can)) this.convert(false, true);
    else this.original(this.auto && !saved, true);
  }

  private can = (type: string) => this.video.canPlayType(type);

  private original(check: boolean, play: boolean) {
    const n = this.current;
    if (!n) return;
    const signal = this.replace();
    const id = playID();
    signal.addEventListener("abort", () => stop("stream", id), { once: true });
    this.update(null);
    if (check) {
      // 浏览器拿到片头才探测音视频编码，给首帧让路。检查不成功也不打断直放。
      const { kind, dir, name, part, playback_key } = n;
      const probe = async () => {
        const data = await send<Probe>("POST", "/remux/probe", { kind, dir, name, part, playback_key }, signal);
        signal.throwIfAborted();
        const mode = await playbackMode(data, part || name, this.can, navigator.mediaCapabilities);
        if (!signal.aborted && mode !== "direct" && !this.video.ended) this.convert(mode === "encode");
      };
      this.video.addEventListener("loadedmetadata", () => void probe().catch(() => {}), { once: true, signal });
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
    this.remember();
    this.auto = false;
    this.original(false, true);
  };

  force = () => this.convert(true);

  // 已直放了几秒才切换到渐进式 MP4：等目标帧进缓冲区并确认跳转成功，再开始放。
  // 不支持在本地缓冲里定位的设备回到等待状态，完整文件就绪后从原位置继续。
  private bufferOpening(src: string, play: boolean, parent: AbortSignal) {
    const v = this.video;
    const ctl = this.buffering = new AbortController();
    const { signal } = ctl;
    const target = this.resume;
    const waitForFile = () => {
      this.liveFailed = true;
      ctl.abort();
      v.removeAttribute("src");
      v.load();
    };
    const timer = window.setTimeout(waitForFile, 8000);
    parent.addEventListener("abort", () => ctl.abort(), { once: true, signal });
    signal.addEventListener("abort", () => {
      window.clearTimeout(timer);
      this.buffering = undefined;
      v.preload = "metadata";
    }, { once: true });
    let seeking = false;
    const seek = () => {
      if (seeking || !v.readyState) return;
      // 即便目标帧已在缓冲区，浏览器也可能只接受 0 秒这一个跳转位置。
      if (v.readyState >= 3 && !containsTime(v.seekable, target)) return waitForFile();
      if (!containsTime(v.buffered, target) || !containsTime(v.seekable, target)) return;
      seeking = true;
      v.addEventListener("seeked", () => {
        if (Math.abs(v.currentTime - target) > 0.5 || !this.job) return waitForFile();
        ctl.abort();
        this.resume = 0;
        this.exact = false;
        this.update({ ...this.job, live: true });
        if (play) void v.play().catch(() => {});
      }, { signal, once: true });
      v.currentTime = target;
    };
    for (const event of ["progress", "loadedmetadata", "canplay"]) v.addEventListener(event, seek, { signal });
    v.preload = "auto";
    this.load(src, false);
  }

  private convert(force: boolean, opening = false) {
    const n = this.current;
    if (!n) return;
    const v = this.video;
    const play = opening || v.readyState === 0 || !v.paused || !!v.error;
    const canRestore = !opening && !this.job && !v.error && v.readyState >= 1;
    if (!opening) this.remember();
    const signal = this.replace();
    const id = playID();
    signal.addEventListener("abort", () => stop("remux", id), { once: true });
    v.pause();
    v.removeAttribute("src");
    v.load();
    this.update({ id: "", state: "waiting", progress: 0, forced: force, resume: this.resume });
    // 部分 Chromium 也声称能读 HLS，却不刷新增长中的 EVENT 列表。
    // 苹果原生播放器走 HLS，其他能增量读 MP4 的浏览器用连续响应。
    const hls = !!this.can("application/vnd.apple.mpegurl") && ("webkitSupportsPresentationMode" in v || "webkitEnterFullscreen" in v || !this.can("video/mp4"));
    const options = { play: id, force, codecs: playableMP4(this.can) };
    let streaming = false;
    let continuePlaying = play;
    const changed = (job: RemuxJob) => {
      if (job.state === "done") {
        if (this.buffering) this.buffering.abort();
        else if (streaming && !this.liveFailed && v.readyState) {
          continuePlaying = !v.paused || v.ended;
          this.remember();
        }
        this.liveFailed = false;
        this.update({ ...job, forced: force });
        return;
      }
      const src = !streaming && liveSource(job.id, job.ready ?? 0, this.resume, hls);
      if (src) {
        streaming = true;
        if (!hls && this.resume > 0.75) this.bufferOpening(src, play, signal);
        else {
          if (!hls) this.resume = 0;
          this.load(src, play);
        }
      }
      this.update({ ...job, forced: force, live: streaming && !this.liveFailed && !this.buffering, resume: this.resume });
    };
    remuxReady(n, changed, signal, options)
      .then((src) => {
        if (!signal.aborted) this.load(src, continuePlaying);
      })
      .catch((e: Error) => {
        if (signal.aborted) return;
        if (streaming) {
          if (v.readyState && !this.buffering && !this.liveFailed) continuePlaying = !v.paused;
          this.remember();
        }
        if (canRestore) {
          // 原片本来能放，换源失败后按原来的暂停状态和位置恢复。
          this.auto = false;
          this.original(false, continuePlaying);
          this.onFallback(e.message);
          return;
        }
        this.active?.abort();
        v.pause();
        v.removeAttribute("src");
        v.load();
        this.update({ id: "", state: "failed", progress: 0, error: e.message, forced: force, resume: this.resume });
      });
  }

  // 流式 MP4 不兼容时等完整文件。已转封装的文件仍解不了，最后尝试一次强制重编码。
  error = () => {
    const src = this.video.getAttribute("src");
    if (!src || !this.current) return;
    if (this.job?.live || (this.buffering && this.job)) {
      this.remember();
      this.liveFailed = true;
      this.buffering?.abort();
      this.update({ ...this.job, live: false });
    } else if (this.auto && !this.job && src.startsWith("/api/v1/stream?")) {
      this.convert(false);
    } else if (this.job?.state === "done" && this.job.mode !== "encode" && !this.job.forced) {
      this.convert(true);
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
