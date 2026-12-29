import { useRef, useState, type ReactNode } from "react";
import type { BookLookup } from "../../bookIntent";

import type { ProductionRequest } from "../drafts/stages";

export type LocalTask = { lookup: BookLookup } | { production: ProductionRequest };
interface BookTurn { id: number; after: number; request: string; task: LocalTask }
export interface BookLine { after: number; node: ReactNode }

// 只保留当前话题的本页技能，按发送当时的消息数插入。之后再发普通消息，已挂载的卡片不重查。
export function withBooks(messages: ReactNode[] | undefined, books?: BookLine[]) {
  if (!books?.length) return messages;
  const lines = messages?.slice() ?? [];
  books.forEach(({ after, node }, i) => lines.splice(after + i, 0, node));
  return lines;
}

export function useBookTurns(spot: string | null, born: { current: string }) {
  const next = useRef(0);
  const [page, setPage] = useState<{ spot: string | null; turns: BookTurn[] }>({ spot, turns: [] });
  if (page.spot !== spot) {
    // 新话题第一次向远端发消息时临时地址会替换成会话编号。
    const same = page.spot?.startsWith("new:") && spot === born.current;
    setPage({ spot, turns: same ? page.turns : [] });
  }
  function append(request: string, task: LocalTask, after: number) {
    const turn = { id: ++next.current, request, task, after };
    setPage(old => ({ spot, turns: [...old.turns.slice(-31), turn] }));
  }
  return { turns: page.turns, append, clear: () => setPage({ spot, turns: [] }) };
}
