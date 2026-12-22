// 装到 iPhone 主屏幕以后，iOS 竖着打开时网页会比屏幕矮一截状态栏，底下那一条画不进去。
// 样式里让根元素用 100vh，多数时候 iOS 过一会儿会自己撑满并发出 resize；
// 没撑满时在 <html> 上记一笔 data-short，底栏就不再重复让出横条的位置。

/** 少掉的高度等于状态栏，机型不同在 20 到 70 之间；差得更多是分屏或别的窗口，不算。 */
export function isShort(screenHeight: number, width: number, height: number): boolean {
  const gap = screenHeight - height;
  return height > width && gap >= 20 && gap <= 70;
}

export function initViewport() {
  if (!(navigator as Navigator & { standalone?: boolean }).standalone) return; // 只有 iOS 上从主屏幕打开时才是 true
  const check = () => document.documentElement.toggleAttribute("data-short", isShort(window.screen.height, window.innerWidth, window.innerHeight));
  check();
  window.addEventListener("resize", check);
}
