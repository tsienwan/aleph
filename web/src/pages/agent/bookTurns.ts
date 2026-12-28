import { createContext, useLayoutEffect, useRef, useState } from "react";
import type { Posted } from "./outbox";

// 授权只跟随当前页面亲自发出的那条消息，既不写入会话，也不把模型回复当成授权。
export interface BookTurn {
  topic: string;
  request: string;
  used: boolean;
}

const empty: ReadonlyMap<string, BookTurn> = new Map();
export const BookTurns = createContext(empty);

export function useBookTurns(spot: string | null, born: { current: string }) {
  const [turns, setTurns] = useState(new Map<string, BookTurn>());
  const visit = useRef({ spot });
  useLayoutEffect(() => {
    // 新建话题首条消息成功时，临时地址会替换为会话编号。
    if (visit.current.spot?.startsWith("new:") && spot === born.current) visit.current.spot = spot;
    else if (spot !== visit.current.spot) {
      visit.current = { spot };
      setTurns(new Map());
    }
  }, [spot, born]);

  function track(request: string, give: (id: string, key: string) => Promise<Posted>) {
    if (!request) return give;
    const here = visit.current;
    return async (id: string, key: string) => {
      const posted = await give(id, key);
      if (posted?.key && visit.current === here) {
        const turn = { topic: posted.key, request, used: false };
        setTurns(old => new Map([...old].filter(([, t]) => t.topic === posted.key && !t.used).slice(-31)).set(id, turn));
      }
      return posted;
    };
  }
  const active = turns.size && turns.values().next().value?.topic === spot ? turns : empty;
  return { turns: active, track };
}
