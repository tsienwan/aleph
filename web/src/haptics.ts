// 震动反馈：手机上按到、拖到位、关掉时轻轻震一下。只有支持 navigator.vibrate 的浏览器有（安卓上的 Chrome 有，
// iPhone 上的 Safari 没有）。可以在设置里关掉，记在这台设备上。

const key = "aleph.haptics";

export const canVibrate = typeof navigator !== "undefined" && typeof navigator.vibrate === "function";

export function hapticsOn(): boolean {
  return localStorage.getItem(key) !== "0";
}

export function setHaptics(on: boolean) {
  if (on) localStorage.removeItem(key);
  else localStorage.setItem(key, "0");
}

const patterns = { tap: 8, seek: 14, done: [10, 40, 10] } as const;

export function haptic(kind: keyof typeof patterns = "tap") {
  if (!canVibrate || !hapticsOn()) return;
  try {
    navigator.vibrate(patterns[kind] as number | number[]);
  } catch {
    // 有的浏览器在没有用户手势时会拒绝，不要紧
  }
}
