export function containsTime(ranges: TimeRanges, time: number) {
  for (let i = 0; i < ranges.length; i++) if (ranges.start(i) <= time && ranges.end(i) >= time) return true;
  return false;
}

// 在目标位置拿到画面后才交还给播放器。预读时不显示画面、上报进度或改变记住的倍速。
export function openLive(
  video: HTMLVideoElement, src: string, target: number, wantsPlay: () => boolean,
  ready: () => void, fail: () => void,
  needTap?: (play: (() => void) | undefined) => void,
) {
  const ctl = new AbortController();
  const { signal } = ctl;
  const hls = src.split("?")[0].endsWith(".m3u8");
  const muted = video.muted;
  const rate = video.defaultPlaybackRate;
  let preroll = false;
  let requested = false;
  let blocked = false;
  let timer = 0;
  let waitRange = 0;
  let timeout = 0;
  // 切换应用期间，系统可能挂起媒体加载。回到前台才开始计算等待时间。
  const deadline = () => {
    window.clearTimeout(timeout);
    if (!document.hidden && !blocked) timeout = window.setTimeout(() => finish(false), hls ? 6500 : 20000);
  };
  document.addEventListener("visibilitychange", () => {
    deadline();
    if (document.hidden) {
      window.clearTimeout(waitRange);
      window.clearInterval(timer);
    } else if (!blocked) {
      if ((preroll || hls) && video.paused) prime();
      if (preroll) resumePreroll();
      else locate();
    }
  }, { signal });
  deadline();
  signal.addEventListener("abort", () => {
    window.clearTimeout(timeout);
    window.clearTimeout(waitRange);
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
  // 手机可能要求用户亲手点播放。暂停超时，点击时同步启动原来的流，保留定位目标。
  function prime() {
    void video.play().catch((error: Error) => {
      if (signal.aborted || blocked || error.name === "AbortError") return;
      if (error.name !== "NotAllowedError" || !needTap) return finish(false);
      blocked = true;
      window.clearTimeout(waitRange);
      window.clearInterval(timer);
      deadline();
      needTap(() => {
        if (signal.aborted || !blocked) return;
        blocked = false;
        needTap(undefined);
        deadline();
        prime();
        if (preroll) resumePreroll();
        else locate();
      });
    });
  }
  function resumePreroll() {
    window.clearInterval(timer);
    timer = window.setInterval(advance, 25);
    advance();
  }
  function advance() {
    if (signal.aborted || blocked || document.hidden || video.seeking || video.readyState < 2) return;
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
      if (video.paused) prime();
    }
    if (left < 0.25 && video.playbackRate !== rate) video.playbackRate = rate;
  }
  // 原生 HLS 可能先解出画面，稍后才公布可定位区间。跳转后有些手机也不再触发
  // seeked。以实际媒体时钟和当前帧为准，不能只等某一个事件。
  function locate() {
    window.clearTimeout(waitRange);
    if (signal.aborted || blocked || document.hidden || preroll || !video.readyState) return;
    const left = target - video.currentTime;
    if (!video.seeking) {
      if (left >= -0.6 && left <= 0.06) {
        if (video.readyState >= 2) return advance();
      } else if (!requested && containsTime(video.seekable, target)) {
        requested = true;
        try { video.currentTime = target; } catch { return finish(false); }
      } else if (video.readyState >= 2 && (!hls || left > 0 && left <= 12)) {
        // 仅解码关键帧到断点的短距离。远处的断点等待清单覆盖，避免从头播放。
        return advance();
      }
    }
    waitRange = window.setTimeout(locate, 150);
  }
  if (hls) video.addEventListener("loadedmetadata", locate, { signal });
  for (const event of ["loadeddata", "canplay", "seeked", "playing"]) video.addEventListener(event, locate, { signal });
  video.preload = "auto";
  if (hls) video.muted = true;
  if (video.getAttribute("src") === src) video.load();
  else video.src = src;
  if (hls) prime();
  return () => ctl.abort();
}
