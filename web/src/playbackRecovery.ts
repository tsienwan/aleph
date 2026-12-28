// 切回前台时，手机可能仍报告正在播放，实际媒体时钟却已停住。
// 只在这次返回后短暂观察，留出浏览器自行续接和已缓冲画面播完的时间。
export function watchForeground(video: HTMLVideoElement, signal: AbortSignal, reconnect: (time: number) => boolean) {
  let hiddenAt: number | undefined;
  let checks = 0;
  let timer = 0;
  // 系统释放媒体后可能连时钟也清零。用户主动定位、换源时会先清掉旧断点。
  const position = () => video.currentTime === 0 && video.readyState < 2 ? hiddenAt ?? 0 : video.currentTime;
  const cancel = () => {
    window.clearTimeout(timer);
    timer = 0;
  };
  const reset = () => {
    cancel();
    checks = 0;
    hiddenAt = undefined;
  };
  const hide = () => {
    cancel();
    checks = 0;
    hiddenAt = position();
  };
  const observe = () => {
    if (!checks || timer || video.paused || video.ended || video.error || document.hidden) return;
    const before = position();
    timer = window.setTimeout(() => {
      timer = 0;
      if (signal.aborted || document.hidden || video.paused || video.ended || video.error) return;
      checks--;
      const now = position();
      if (!video.seeking && Math.abs(now - before) <= 0.05 && reconnect(now)) return reset();
      hiddenAt = now;
      if (checks) observe();
      else reset();
    }, 2500);
  };
  const show = () => {
    if (document.hidden || hiddenAt === undefined || checks) return;
    checks = 10;
    observe();
  };
  document.addEventListener("visibilitychange", () => document.hidden ? hide() : show(), { signal });
  window.addEventListener("pagehide", e => e.persisted ? hide() : reset(), { signal });
  window.addEventListener("pageshow", e => { if (e.persisted) show(); }, { signal });
  // 用户暂停、睡眠定时和锁屏暂停都优先。等再次点播放后才检查。
  video.addEventListener("pause", cancel, { signal });
  video.addEventListener("play", observe, { signal });
  video.addEventListener("seeking", reset, { signal });
  video.addEventListener("ended", reset, { signal });
  signal.addEventListener("abort", reset, { once: true });
  return { position, reset };
}
