import { useEffect, useRef, useState } from "react";
import type { RunView } from "../../api";
import { suspect } from "../../net";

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
    let quiet = 0;
    const up = () => {
      window.clearTimeout(quiet);
      window.clearTimeout(downTimer);
      downTimer = 0;
      setDown(false);
    };
    // 后端隔 15 秒至少来一条，太久没有就是连接断了、浏览器却没发现：重新接上
    const listen = (ms: number) => {
      window.clearTimeout(quiet);
      quiet = window.setTimeout(wake, ms);
    };
    const open = () => {
      if (done || es) return;
      listen(15_000); // 刚接上马上就有一整份；没有的话，多半是浏览器又用了一条已经断了的旧连接
      let last: RunView | null = null; // 这条连接拼到哪了；每条新连接的第一条都是整份，断开时漏掉的字不会少
      let since = 0;
      es = new EventSource(`/api/v1/chats/runs/${encodeURIComponent(runID)}/stream?delta=1`, { withCredentials: true });
      es.onmessage = (ev) => {
        up();
        listen(40_000);
        const d = JSON.parse(ev.data) as RunView | Added;
        const v: RunView = "add" in d ? { ...d.run, text: (last?.text ?? "") + d.add.text, think: (last?.think ?? "") + d.add.think, tools: d.run.tools ?? last?.tools ?? [] } : d;
        // 后端说已经过了多久，从收到这一刻往回推。路上慢了会推得偏晚，跟着改数字就往回跳，所以只往早改；等过你同意的那一段不算，才往后挪
        const from = Date.now() - (v.elapsed ?? 0);
        v.since = since = !last || last.approval || last.question ? from : Math.min(since, from);
        last = v;
        setView(v);
        if (v.state !== "running") {
          done = true;
          es?.close();
          end.current();
        }
      };
      es.onerror = () => {
        // 服务端回了错误（这一轮已经不在了，比如 Aleph 重启过；或者前面的代理回 502）时，浏览器不会再连；断网时它还想接着连。
        window.clearTimeout(quiet);
        const refused = es?.readyState === EventSource.CLOSED;
        es?.close();
        es = null;
        if (done) return;
        if (refused) end.current(); // 重新读会话：这一轮没了就收尾，不会一直停在“正在回答…”
        else suspect(); // 看看是不是断网；是的话，连上以后页面会重新读会话（netBack）
        if (!downTimer) downTimer = window.setTimeout(() => setDown(true), 3000);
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
