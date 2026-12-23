import { useEffect, useRef, useState } from "react";
import type { RunView } from "../../api";

// Added 是事件流中间的那些条：文字和思考只带新增的一截，工具没变时是 null，其余的照现在的样子（见后端的 runData）。
interface Added {
  add: { text: string; think: string };
  run: Omit<RunView, "tools"> & { tools: RunView["tools"] | null };
}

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
      let last: RunView | null = null; // 这条连接拼到哪了；每条新连接的第一条都是整份，断开时漏掉的字不会少
      es = new EventSource(`/api/v1/chats/runs/${encodeURIComponent(runID)}/stream?delta=1`, { withCredentials: true });
      es.onmessage = (ev) => {
        up();
        const d = JSON.parse(ev.data) as RunView | Added;
        const v: RunView = "add" in d ? { ...d.run, text: (last?.text ?? "") + d.add.text, think: (last?.think ?? "") + d.add.think, tools: d.run.tools ?? last?.tools ?? [] } : d;
        last = v;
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
