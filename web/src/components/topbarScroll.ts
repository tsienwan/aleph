// 吸顶标签也读这个状态。切页时清除旧值，短页即使没有 scroll 事件也能显示顶栏。
export function watchTopbar() {
  const root = document.documentElement;
  // Safari 到达两端时会弹性滚动，回弹不算改变方向。
  const position = () => Math.max(0, Math.min(window.scrollY, root.scrollHeight - root.clientHeight));
  let last = 0;
  let frame: number | undefined;
  const reset = () => {
    if (frame !== undefined) cancelAnimationFrame(frame);
    delete root.dataset.topbar;
    // 返回时浏览器可能在路由提交后才恢复原滚动位置。等首帧布局稳定再记起点，
    // 期间的自动滚动不是用户下滑，不能把刚恢复的顶栏再次收起。
    frame = requestAnimationFrame(() => {
      last = position();
      frame = undefined;
    });
  };
  const onScroll = () => {
    if (frame !== undefined) return;
    frame = requestAnimationFrame(() => {
      frame = undefined;
      const y = position();
      if (y < 56 || y < last - 6) {
        if (root.dataset.topbar === "hidden") root.dataset.topbar = "shown";
      } else if (y > last + 6) {
        if (root.dataset.topbar !== "hidden") root.dataset.topbar = "hidden";
      } else return;
      last = y;
    });
  };
  reset();
  window.addEventListener("pageshow", reset);
  window.addEventListener("scroll", onScroll, { passive: true });
  return () => {
    window.removeEventListener("scroll", onScroll);
    window.removeEventListener("pageshow", reset);
    if (frame !== undefined) cancelAnimationFrame(frame);
    delete root.dataset.topbar;
  };
}
