export interface Verification {
  id: number;
  passkey: boolean;
  finish: (ok: boolean) => void;
}

// 多个请求共用一次验证。离开页面时只撤回相应请求，最后一个请求撤回才关闭弹窗。
export function verificationQueue(show: (view: Verification | null) => void) {
  const waiting = new Set<(ok: boolean) => void>();
  let id = 0;
  const settle = (ok: boolean) => {
    for (const finish of waiting) finish(ok);
  };
  const ask = (passkey: boolean, signal?: AbortSignal | null) => new Promise<boolean>((resolve) => {
    if (signal?.aborted) return resolve(false);
    const abort = () => finish(false);
    const finish = (ok: boolean) => {
      signal?.removeEventListener("abort", abort);
      waiting.delete(finish);
      if (!waiting.size) show(null);
      resolve(ok);
    };
    signal?.addEventListener("abort", abort, { once: true });
    waiting.add(finish);
    if (waiting.size === 1) {
      const current = ++id;
      show({
        id: current,
        passkey,
        finish(ok) {
          if (id === current) settle(ok);
        },
      });
    }
  });
  return { ask, cancel: () => settle(false) };
}
