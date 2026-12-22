import { useEffect, useRef, useState } from "react";
import type { RunView } from "../../api";

// useRun 订阅一轮回答。页面切回前台时重新订阅（手机切到后台时浏览器可能断开事件流）。
// 第二个返回值：事件流断开超过 3 秒（还在重连），这时 view 是断开前的样子，不一定是现在的。
export function useRun(runID: string | null, onEnd: () => void): [RunView | null, boolean] {
  const [view, setView] = useState<RunView | null>(null);
  const [down, setDown] = useState(false);
  const end = useRef(onEnd);
  end.current = onEnd;
  useEffect(() => {
    if (!runID) {
      setView(null);
      return;
    }
    let es: EventSource | null = null;
    let done = false;
    let downTimer = 0;
    const up = () => {
      window.clearTimeout(downTimer);
      downTimer = 0;
      setDown(false);
    };
    const open = () => {
      if (done || es) return;
      es = new EventSource(`/api/v1/chats/runs/${encodeURIComponent(runID)}/stream`, { withCredentials: true });
      es.onmessage = (ev) => {
        up();
        const v = JSON.parse(ev.data) as RunView;
        setView(v);
        if (v.state !== "running") {
          done = true;
          es?.close();
          end.current();
        }
      };
      es.onerror = () => {
        // 服务端说这一轮已经不在了（结束很久），或者网络断了：关掉，交给页面重新读会话。
        es?.close();
        es = null;
        if (!downTimer && !done) downTimer = window.setTimeout(() => setDown(true), 3000);
        if (document.visibilityState === "visible") window.setTimeout(open, 1500);
      };
    };
    const wake = () => {
      if (document.visibilityState !== "visible") return;
      es?.close();
      es = null;
      open();
    };
    open();
    document.addEventListener("visibilitychange", wake);
    return () => {
      done = true;
      up();
      es?.close();
      document.removeEventListener("visibilitychange", wake);
    };
  }, [runID]);
  return [view && view.id === runID ? view : null, down];
}
