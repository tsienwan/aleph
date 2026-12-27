import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { get, send as post } from "../../api";
import type { HoAgent, HoBrief, HoChat, HoModels, ModelPick, Peer, Queued } from "../../api";
import type { Cue } from "../../companion/sunny";
import { toast } from "../../components/Sheet";
import { t, tError } from "../../i18n";
import { forget, keep, last as lastRead, useKept, usePatient } from "../../keep";
import { netBack } from "../../net";
import { choicesOf, hoID, hoKey, isBusy, lastPick, moving, outcome, peerKey, peerQuery, pickNow, pollDelay, samePeer, stateKind, timed } from "./hochat";
import type { Choices } from "./hochat";
import { hand } from "./outbox";
import type { Posted } from "./outbox";

// Hostower 那边的会话：useHoList 管会话列表和有哪些助手，useHoChat 管开着的这一个（或者正要开的新话题）、发送、停下、用什么模型。
// 会话只在 Hostower，没有事件流：没答完时隔几秒问一次，页面看不见时不问，回到前台马上问。
// 每个请求记着是为哪个会话、第几个发出的：已经换了会话、或者后发的先回来了，旧的结果就丢掉。

const pickKey = (k: string) => `aleph.chat.model.h.${k}`;
const visible = () => document.visibilityState === "visible";
const none: Peer[] = [];

function savedPick(k: string): ModelPick {
  try {
    return JSON.parse(localStorage.getItem(pickKey(k)) || "{}") as ModelPick;
  } catch {
    return {};
  }
}

// lostNote 是发出后去看别的了、结果没发出去时说的话：写的字放回了输入框，附件和“再试一次”的没有。
export const lostNote = (why: string, retry: boolean, files: boolean) =>
  retry ? t("刚才那条没有发出去。{why}", { why }) : files ? t("刚才那条没有发出去，附件要重新加。{why}", { why }) : t("刚才那条没有发出去，已经放回输入框。{why}", { why });

// QueueView 是只说排着的几条的回应。
type QueueView = Pick<HoChat, "queue" | "held" | "held_text">;

export type HoList = ReturnType<typeof useHoList>;
export type Hostower = ReturnType<typeof useHoChat>;

export function useHoList(on: boolean) {
  const [list, setList, listed] = useKept<HoBrief[] | null>("ho.chats", null);
  const [trouble, setTrouble] = useState<string | null>(null);
  const [agents, setAgents, met] = useKept<HoAgent[] | null>("ho.agents", null);
  const [agentsTrouble, setAgentsTrouble] = useState<string | null>(null); // 只有助手名单没读到
  const [groups, setGroups] = useKept<Record<string, string>>("ho.groups", {}); // 起过的群名：成员的 linkKey 排好序用 + 连起来 → 名字
  const [names, setNames] = useKept("ho.names", false); // 那边的版本让不让这里改会话和群的名字
  const [maker, setMaker] = useKept<{ here: boolean; url: string } | null>("ho.maker", null); // 能不能新建智能体：here 是直接在这里建，不然只能去 url；没有能放它的 Hermes 就是 null

  const [canEdit, setCanEdit] = useKept("ho.edit", false); // 那边的版本让不让这里改智能体
  const [leadSet, setLeadSet] = useKept<boolean | undefined>("ho.lead", undefined); // 那边指定过主 Agent 没有；旧一点的版本不说

  const listAsked = useRef(0);
  const load = useCallback((quiet = false) => {
    const me = ++listAsked.current;
    get<{ chats: HoBrief[]; groups: Record<string, string> }>("/hostower/chats").then(
      (d) => {
        if (me !== listAsked.current) return;
        setList(d.chats);
        setGroups(d.groups);
        setTrouble(null);
      },
      (e: Error) => !quiet && me === listAsked.current && setTrouble(e.message),
    );
  }, [setList, setGroups]);
  const loadAgents = useCallback(
    () =>
      get<{ agents: HoAgent[]; names: boolean; new_bot?: string; new_bots?: boolean; edit_bots?: boolean; lead_set?: boolean }>("/hostower/agents").then(
        (d) => {
          setNames(d.names);
          setCanEdit(!!d.edit_bots);
          setLeadSet(d.lead_set);
          setMaker(d.new_bot ? { here: !!d.new_bots, url: d.new_bot } : null);
          setAgents([...d.agents].sort((a, b) => Number(b.online) - Number(a.online) || Number(b.lead) - Number(a.lead)));
          setAgentsTrouble(null);
          return d.agents;
        },
        (e: Error) => {
          setAgentsTrouble(e.message);
          return null;
        },
      ),
    [setNames, setCanEdit, setLeadSet, setMaker, setAgents],
  );
  // 助手会上线、下线，也可能刚在 Hostower 里改了名字：回到前台时都再读一次。定时工作到点自己会发，会话列表也一样
  useEffect(() => {
    if (!on) return;
    const both = () => {
      load();
      loadAgents();
    };
    const back = () => visible() && both();
    both();
    window.addEventListener(netBack, both);
    document.addEventListener("visibilitychange", back);
    return () => {
      listAsked.current++;
      window.removeEventListener(netBack, both);
      document.removeEventListener("visibilitychange", back);
    };
  }, [on, load, loadAgents]);
  const waiting = !!list?.some((x) => x.open.length > 0);
  const hermes = !!list?.some((x) => x.peers.length === 1 && x.peers[0].kind === "hermes");
  useEffect(() => {
    if (!on || (!waiting && !hermes)) return;
    const timer = window.setInterval(() => visible() && load(!waiting), waiting ? 10_000 : 60_000);
    return () => window.clearInterval(timer);
  }, [on, waiting, hermes, load]);

  // merge 把 Hostower 里的这个助手和直接连着的合并，或者分开
  const merge = (p: Peer, own: boolean) =>
    post("PUT", "/hostower/agents/own", { host: p.host, kind: p.kind, on: own }).then(
      () => {
        forget("/hostower/agents"); // 设置页留着的那份写的还是改之前的
        loadAgents();
        return true;
      },
      (e: Error) => {
        toast.error(e.message);
        return false;
      },
    );
  // nameGroup 给群起名或改名；空的是回到写成员的名字
  const nameGroup = useCallback(
    async (peers: Peer[], name: string) => {
      await post("PUT", "/hostower/groups", { peers: peers.map(peerQuery), name });
      load();
    },
    [load],
  );
  return { on, list, listed, met, groups, names, canEdit, trouble: trouble ?? agentsTrouble, agents, leadSet, maker, load, loadAgents, merge, nameGroup };
}

// 改过智能体的默认模型以后，开着的几处都重新读一遍（rereadModels）；读到之前先留着旧的。
let edition = 0;
const readers = new Set<() => void>();
export function rereadModels() {
  edition++;
  readers.forEach((f) => f());
}
const watchModels = (f: () => void) => {
  readers.add(f);
  return () => void readers.delete(f);
};

const readModels = (p: Peer, signal?: AbortSignal) =>
  get<HoModels>(`/hostower/models?${new URLSearchParams(peerQuery(p))}`, signal);

// 修改智能体只用这次打开表单时读到的清单，不能把别的会话留下的模型写入配置。
// 重读失败时同一窗口、同一助手的选项仍可用。换助手时连首帧都不显示上一份。
export function useEditModels({ host, kind, profile }: Peer) {
  const key = peerKey({ host, kind, profile });
  const [rev, retry] = useState(0);
  const [last, setLast] = useState<{ key: string; rev: number; choices: Choices; failed: boolean }>();
  useEffect(() => {
    const ctl = new AbortController();
    readModels({ host, kind, profile }, ctl.signal).then(
      (data) => {
        if (!ctl.signal.aborted) setLast({ key, rev, choices: choicesOf([data]), failed: false });
      },
      () => {
        if (!ctl.signal.aborted) setLast((old) => ({
          key, rev, failed: true, choices: old?.key === key ? old.choices : choicesOf([{ caps: null, efforts: [] }]),
        }));
      },
    );
    return () => ctl.abort();
  }, [key, host, kind, profile, rev]);
  const current = last?.key === key ? last : null;
  return { choices: current?.choices ?? null, loading: current?.rev !== rev, failed: current?.failed, reload: () => retry((n) => n + 1) };
}

// useModels 读这几个助手能选哪些模型：先用上次读到的画，每次进来仍然都重新读一遍。
// sure 是这一次都重新读到了，没有之前不拿手上的清单去改选好的模型（见 pickNow）。读不到的不留下来。
export function useModels(peers: Peer[], on = true): { choices: Choices | null | "mixed"; sure: boolean } {
  const [got, setGot] = useState<Record<string, HoModels | null>>({}); // 这次问过的；null 是没读到
  const asked = useRef(new Map<string, number>()); // 问的是第几遍
  const names = peers.map(peerKey).join("\n");
  const nth = useSyncExternalStore(watchModels, () => edition);
  useEffect(() => {
    if (!on) return;
    for (const p of peers) {
      const k = peerKey(p);
      if (asked.current.get(k) === nth) continue;
      asked.current.set(k, nth);
      readModels(p).then(
        (m) => {
          if (asked.current.get(k) !== nth) return; // 又问了一遍，这是改之前的
          keep(`ho.models.${k}`, m);
          setGot((x) => ({ ...x, [k]: m }));
        },
        () => setGot((x) => ({ ...x, [k]: x[k] ?? null })),
      );
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [on, names, nth]);
  const choices = useMemo<Choices | null | "mixed">(() => {
    if (new Set(peers.map((p) => p.kind)).size > 1) return "mixed";
    const all = peers.flatMap((p) => {
      const k = peerKey(p);
      return got[k] ?? lastRead<HoModels>(`ho.models.${k}`) ?? (k in got ? { caps: null, efforts: [] } : []);
    });
    return all.length > 0 && all.length === peers.length ? choicesOf(all) : null;
  }, [peers, got]);
  return { choices, sure: peers.every((p) => got[peerKey(p)]) };
}

// fresh 是正要开的新话题里有谁（空的是这个话题不经 Hostower）。
export function useHoChat({ on, agents, load: loadList, list, trouble }: HoList, current: string | null, fresh: Peer[], open: (key: string) => void) {
  const id = on ? hoID(current) : null;
  const spot = current === "new" ? `new ${fresh.map(peerKey).join("+")}` : current; // 和不同的人开新话题，出的错、正在发的那条各是各的
  const [got, setGot] = useState<HoChat | null>(null);
  const [failed, setFailed] = useState<{ at: string | null; text: string; read?: boolean } | null>(null); // read：是读会话时出的错，再读到就收起来
  const [stopping, setStopping] = useState(false);
  const [cue, setCue] = useState<{ c: Cue; n: number } | null>(null);

  const here = useRef<string | null | undefined>(spot); // 现在开着的是哪个；离开这一页以后哪个都不是
  const last = useRef<HoChat | null>(null); // 最后拿到的那一份，给定时器看
  const asked = useRef(0);
  const taken = useRef(0);
  const again = useRef<((now?: boolean) => void) | null>(null); // 刚发出一条，从头开始问；now 是马上问
  const born = useRef(""); // 刚从这里开的新话题：网址晚一步才换成它的编号，那一下也算开着
  useEffect(() => {
    here.current = spot;
    setFailed(null);
    return () => {
      here.current = undefined;
    };
  }, [spot]);

  // ---------- 开着的会话 ----------
  // me 是第几次问的；发送、停下、撤回这些的结果用回来时的下一个号，还在路上的都不要了
  const take = useCallback(
    (me: number, got: HoChat) => {
      if (me < taken.current) return; // 后发的先回来了
      taken.current = me;
      const old = last.current;
      const c = timed(got, old, Date.now());
      last.current = c;
      setGot(c);
      if (old?.id !== c.id) return;
      const wait = (x: HoChat) => x.waiting.length > 0;
      if (isBusy(old) !== isBusy(c) || wait(old) !== wait(c)) loadList();
      if (isBusy(old) && !isBusy(c)) setCue({ c: outcome(c), n: Date.now() });
    },
    [loadList],
  );
  useEffect(() => {
    if (!id) return;
    const ctl = new AbortController();
    let timer = 0;
    let since = Date.now();
    const busy = () => last.current?.id === id && (isBusy(last.current) || moving(last.current));
    const soon = () => (isBusy(last.current) ? pollDelay(Date.now() - since) : 1000); // 答完了、下一条马上就发
    const later = (ms: number) => {
      window.clearTimeout(timer);
      if (!ctl.signal.aborted && visible()) timer = window.setTimeout(ask, ms);
    };
    const ask = async () => {
      window.clearTimeout(timer);
      const me = ++asked.current;
      try {
        const d = await get<{ chat: HoChat }>(`/hostower/chats/${encodeURIComponent(id)}`, ctl.signal);
        if (ctl.signal.aborted) return;
        take(me, d.chat);
        setFailed((x) => (x?.read ? null : x));
        if (busy()) later(soon());
      } catch (e) {
        if (ctl.signal.aborted) return;
        setFailed({ at: hoKey(id), text: (e as Error).message, read: true });
        if (busy()) later(5000);
      }
    };
    again.current = (now) => {
      since = Date.now();
      if (now) void ask();
      else if (busy()) later(soon());
    };
    if (last.current?.id !== id) void ask();
    else if (busy()) again.current(); // 刚发出第一条，内容已经有了
    const look = () => (visible() ? void ask() : window.clearTimeout(timer));
    const back = () => void ask();
    document.addEventListener("visibilitychange", look);
    window.addEventListener(netBack, back);
    return () => {
      ctl.abort();
      window.clearTimeout(timer);
      again.current = null;
      document.removeEventListener("visibilitychange", look);
      window.removeEventListener(netBack, back);
    };
  }, [id, take]);
  // 离开以后不留着：再打开要重新读，别的地方可能又说了几句
  useEffect(() => {
    if (id) born.current = ""; // 网址换过来了；以后再开新话题，不能还当成它
    if (id || current === "new") return;
    last.current = null;
    setGot(null);
  }, [id, current]);
  const patient = usePatient(spot);
  const mine = got && (got.id === id || (current === "new" && got.id === born.current));
  // 内容等助手名单到了再画：谁叫什么、在哪台主机要看名单，先画了过一会儿又得改。名单没读成、太慢就不等了
  const chat = mine && (agents || trouble || !patient) ? got : null;

  // ---------- 模型、思考强度、改文件 ----------
  const brief = list?.find((x) => x.id === id) ?? null; // 内容还没取回来时，标题先用列表里的
  // 智能体自己发来的消息只有列表先知道。已在轮询中的话题沿用原来的节奏。
  useEffect(() => {
    const seen = last.current;
    if (!id || seen?.id !== id || !brief || isBusy(seen) || moving(seen)) return;
    // 列表按最后一轮的时间排序，空会话才回退到创建时间。
    if (Date.parse(brief.at) > Date.parse(seen.turns.at(-1)?.at ?? seen.at)) again.current?.(true);
  }, [id, brief]);
  const peers = chat ? (brief?.peers ?? chat.peers) : id ? none : fresh; // 列表里的带着主机的别名，单独读的没有
  const { choices, sure } = useModels(brief?.peers ?? peers, on); // 列表里写着和谁聊的，不用等会话读到再去问
  const key = chat ? chat.id : peers.map(peerKey).sort().join("+");
  const [picks, setPicks] = useState<Record<string, ModelPick>>({});
  const [writeFor, setWriteFor] = useState(""); // 放开了改文件的是哪个会话（或正要和谁开新话题）；换到别的就又是只读
  useEffect(() => {
    setWriteFor((k) => (current === hoKey(k) ? k : "")); // 离开会话再回来也从只读开始
  }, [current]);
  const raw = picks[key] ?? (chat ? lastPick(chat) : key ? savedPick(key) : {});
  const pick = choices === "mixed" ? pickNow(null, {}, false) : pickNow(choices, raw, sure);
  // 输入框里那几个菜单等会话、模型清单、助手名单（有没有“只读”要看它）都有了再一起画：先写“默认模型”，过一会儿又得改掉，还会插进来一个思考强度。太慢就先写原来选的
  const ready = (!id || !!chat) && ((!!choices && !!agents) || !patient);
  const setPick = (p: ModelPick) => {
    setPicks((x) => ({ ...x, [key]: p }));
    if (!chat) localStorage.setItem(pickKey(key), JSON.stringify(p));
  };
  const canWrite = peers.length > 0 && !!agents && peers.every((p) => agents.some((a) => samePeer(a, p) && a.canWrite));
  const write = canWrite && writeFor === key;

  // ---------- 发送和停下 ----------
  // putQueue 换上只说了队伍的回应
  const putQueue = (cid: string, q: QueueView) => {
    const c = last.current;
    if (c?.id !== cid) return;
    take(++asked.current, { ...c, queue: q.queue, held: q.held, held_text: q.held_text });
    again.current?.();
  };
  // give 把一条交出去，给发件箱用（见 outbox.ts）：模型、改不改文件都按点发送时的来。to 是群聊里只要哪几个回答；key 空的是新开话题。
  const give = async (mid: string, key: string, text: string, to?: Peer[], retry = false): Promise<Posted> => {
    const from = spot;
    const cid = hoID(key);
    const open_ = () => here.current === from || here.current === key;
    setFailed(null);
    const p = { provider: pick.provider, model: pick.model, effort: pick.effort };
    try {
      const d = await hand(() =>
        post<{ chat?: HoChat; warning?: string } & QueueView>("POST", "/hostower/chats", { id: mid, ...(cid ? { chat: cid } : { agents: peers.map(peerQuery) }), text, write, provider: p.provider, model: p.model, effort: p.effort, ...(to && { to: to.map(peerQuery) }), ...(retry && { first: true }) }),
      );
      if (d.warning) toast.error(d.warning);
      loadList();
      const at = d.chat ? hoKey(d.chat.id) : key;
      if (!open_()) return { key: at, shown: true }; // 等的时候已经去看别的了
      if (!d.chat) {
        putQueue(cid!, d);
        return { key: at, shown: true };
      }
      if (!cid) {
        born.current = d.chat.id;
        setPicks((x) => ({ ...x, [d.chat!.id]: p }));
        if (write) setWriteFor(d.chat.id);
      }
      take(++asked.current, d.chat);
      if (cid) again.current?.();
      else open(at);
      return { key: at, shown: true };
    } catch (e) {
      if (!open_()) return toast.error(lostNote((e as Error).message, retry, false)), null; // 出的错写在那个会话里，现在看不到
      setFailed({ at: here.current ?? null, text: (e as Error).message });
      setCue({ c: "failed", n: Date.now() });
      again.current?.(true); // 可能其实发出去了，或者别处正在问：再读一次
      return null;
    }
  };
  // 撤回、接着发
  const line = async (method: "POST" | "DELETE", path: string) => {
    if (!id) return;
    try {
      const d = await hand(() => post<QueueView & { item?: Queued }>(method, `/hostower/chats/${encodeURIComponent(id)}/queue/${path}`));
      putQueue(id, d);
      return d.item;
    } catch (e) {
      again.current?.(true); // 多半是刚好发出去了
      throw e;
    }
  };
  const stop = async () => {
    if (!id) return;
    setStopping(true);
    try {
      const d = await post<{ chat: HoChat }>("POST", `/hostower/chats/${encodeURIComponent(id)}/stop`);
      if (here.current === spot) {
        take(++asked.current, d.chat);
        again.current?.();
      }
    } catch (e) {
      setFailed({ at: spot, text: (e as Error).message });
    } finally {
      setStopping(false);
    }
  };

  const running = isBusy(chat);
  // renamed：给开着的会话改好名了
  const renamed = (title: string) => {
    setGot((c) => (c && c.id === id ? { ...c, title } : c));
    loadList();
  };
  return {
    renamed,
    agents,
    brief,
    chat,
    id,
    peers,
    choices,
    ready,
    pick,
    setPick,
    canWrite,
    write,
    setWrite: (v: boolean) => setWriteFor(v ? key : ""),
    error: failed && failed.at === spot ? failed.text : null,
    running,
    moving: moving(chat),
    held: chat?.held ? (chat.held_text ? tError(chat.held, chat.held_text) : chat.held) : undefined,
    asking: !!chat?.turns.at(-1)?.replies.some((r) => stateKind(r.state) === "wait"),
    stopping,
    cue,
    give,
    withdraw: (q: string) => line("DELETE", encodeURIComponent(q)),
    resume: () => line("POST", "go"),
    stop,
  };
}
