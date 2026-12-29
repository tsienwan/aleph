import { useCallback, useRef, useState } from "react";
import type { Attachment, SkillRef } from "../../api";
import type { Platform } from "../../draft";

// 发件箱：连着按几次发送时一条一条地交给后端，先后不会乱；新话题的后几条要等第一条有了会话编号才知道发给谁。
// 交给后端以后，要不要排队是后端的事。

// Out 是按了发送、还没在会话里读到的一条。
export interface Out {
  id: string; // 这一条的编号，跟着它进会话：没收到回应再交一次时，后端靠它认出是同一条
  at: string; // 发在哪个话题里：网址里 c 的写法，新话题是“new:和谁”
  text: string;
  files: Attachment[];
  draft: Platform | "";
  skill?: SkillRef;
  n: number; // 发的时候 Hostower 的会话里有几条：那边没有编号，靠它认出已经在会话里了
  sent?: boolean; // 后端已经收下了，等会话读回来
}

// Posted 是交成了：key 是在哪个话题里；shown 是会话里已经画着它了，没有的话先留着，等会话读回来。
export type Posted = { key: string; shown: boolean } | null;

const wait = (ms: number) => new Promise((done) => window.setTimeout(done, ms));

// hand 交一次；网络断了一下就隔一会儿再交：同一个编号不会发成两条，撤回两次也还是那一条。
export async function hand<T>(post: () => Promise<T>): Promise<T> {
  for (const ms of [800, 2500]) {
    try {
      return await post();
    } catch (e) {
      if ((e as { code?: string }).code !== "network") throw e;
      await wait(ms);
    }
  }
  return post();
}

// Line 是一个话题里等着交的几条。有一条没交成，后面等着的也都不交了，一起还回去；
// 从最后一条还起：输入框是把还回来的接在最前面，这样放回去的先后才和写的时候一样。
class Line {
  key: string; // 哪个话题；新话题在第一条交成以前是空的
  private jobs: { run: () => Promise<boolean>; done: (ok: boolean) => void }[] = [];
  private on = false;

  constructor(key: string) {
    this.key = key;
  }

  push(run: () => Promise<boolean>): Promise<boolean> {
    return new Promise((done) => {
      this.jobs.push({ run, done });
      if (!this.on) void this.pump();
    });
  }

  private async pump() {
    this.on = true;
    while (this.jobs.length) {
      if (await this.jobs[0].run()) this.jobs.shift()!.done(true);
      else for (const x of this.jobs.splice(0).reverse()) x.done(false);
    }
    this.on = false;
  }
}

export function useOutbox() {
  const [outs, setOuts] = useState<Out[]>([]);
  const lines = useRef(new Map<string, Line>());

  // post 把一条排进发件箱。give 真的去交，参数是话题（新话题的第一条是空的）。
  // 返回空的是交成了；没交成时是该把它放回哪个话题的输入框。
  const post = useCallback((o: Omit<Out, "id">, give: (id: string, key: string) => Promise<Posted>): Promise<string> => {
    const id = `m_${[...crypto.getRandomValues(new Uint8Array(12))].map((x) => x.toString(16).padStart(2, "0")).join("")}`;
    const line = lines.current.get(o.at) ?? new Line(o.at.startsWith("new:") ? "" : o.at);
    lines.current.set(o.at, line);
    setOuts((l) => [...l, { ...o, id }]);
    const drop = () => setOuts((l) => l.filter((x) => x.id !== id));
    return line
      .push(async () => {
        const got = await give(id, line.key);
        if (!got) return false;
        if (!line.key) {
          line.key = got.key;
          lines.current.delete(o.at);
          lines.current.set(got.key, line);
          setOuts((l) => l.map((x) => (x.at === o.at ? { ...x, at: got.key } : x)));
        }
        if (got.shown) drop();
        else setOuts((l) => l.map((x) => (x.id === id ? { ...x, sent: true } : x)));
        return true;
      })
      .then((ok) => {
        if (ok) return "";
        drop();
        return line.key || o.at;
      });
  }, []);

  // seen 在会话读回来以后，把已经在里面的收走。
  const seen = useCallback((inIt: (o: Out) => boolean) => setOuts((l) => (l.some(inIt) ? l.filter((x) => !inIt(x)) : l)), []);
  return { outs, post, seen };
}
