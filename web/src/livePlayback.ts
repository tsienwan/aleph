import { containsTime } from "./compatibility";

// 原生 HLS 可以按分片定位。连续 MP4 在部分浏览器的 seekable 里只有零，
// 即使转好了也会把 currentTime 悄悄改回开头。仅在这种情况下静音解码关键帧
// 到目标之间的短片段，定位完成之前不显示画面、上报进度或改变记住的倍速。
export function openLive(
  video: HTMLVideoElement, src: string, target: number, wantsPlay: () => boolean,
  ready: () => void, fail: () => void,
) {
  const ctl = new AbortController();
  const { signal } = ctl;
  const hls = src.endsWith(".m3u8");
  const muted = video.muted;
  const rate = video.defaultPlaybackRate;
  let preroll = false;
  let timer = 0;
  const timeout = window.setTimeout(() => finish(false), 20000);
  signal.addEventListener("abort", () => {
    window.clearTimeout(timeout);
    window.clearInterval(timer);
    if (preroll || hls) {
      video.muted = muted;
      video.playbackRate = rate;
    }
    video.preload = "metadata";
  }, { once: true });
  function finish(ok: boolean) {
    if (signal.aborted) return;
    if (!ok || !wantsPlay()) video.pause();
    ctl.abort();
    if (!ok) return fail();
    ready();
    if (wantsPlay()) void video.play().catch(() => {});
  }
  function advance() {
    if (signal.aborted) return;
    const left = target - video.currentTime;
    if (left <= 0.06) {
      if (left <= -0.6) return finish(false);
      // 暂停时正好落在关键帧，Chrome 可能只绘制画面，不会刷新已加载的字幕。
      // 让媒体时钟静音走一帧再停。不支持自动播放时仍可保留已经定位的画面。
      if (!preroll && !hls && !wantsPlay() && Array.from(video.textTracks).some(track => track.mode === "showing")) {
        preroll = true;
        video.muted = true;
        const first = video.currentTime;
        const limit = performance.now() + 350;
        timer = window.setInterval(() => {
          if (video.currentTime >= first + 0.02 || performance.now() >= limit) finish(true);
        }, 25);
        void video.play().catch(() => finish(true));
        return;
      }
      return finish(true);
    }
    // 极长关键帧间隔或不能定位的源，交给精确转码，避免客户端空转。
    if (left > 12) return finish(false);
    if (!preroll) {
      preroll = true;
      video.muted = true;
      try { video.playbackRate = video.videoWidth > 1920 ? 2 : 4; } catch { return finish(false); }
      // 画面被加载提示挡住时，桌面 Chrome 可能不提交任何可见帧。
      // 按媒体时钟检查，后台定时器变慢时仍由 timeupdate 驱动。
      timer = window.setInterval(advance, 25);
      video.addEventListener("timeupdate", advance, { signal });
      void video.play().catch(() => finish(false));
    }
    if (left < 0.25 && video.playbackRate !== rate) video.playbackRate = rate;
  }
  // Safari 的原生 HLS 在真正调用 play 之前可能只加载元数据。
  video.addEventListener(hls ? "loadedmetadata" : "loadeddata", () => {
    if (Math.abs(target - video.currentTime) > 0.06 && containsTime(video.seekable, target)) {
      video.addEventListener("seeked", advance, { once: true, signal });
      video.currentTime = target;
    } else advance();
  }, { once: true, signal });
  video.preload = "auto";
  if (hls) video.muted = true;
  video.src = src;
  if (hls) void video.play().catch(() => {});
  return () => ctl.abort();
}
