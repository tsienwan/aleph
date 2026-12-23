import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { get, send as post } from "../../api";
import type { HoAgent, HoBrief, HoChat, HoModels, ModelPick, Peer } from "../../api";
import type { Cue } from "../../companion/sunny";
import { toast } from "../../components/Sheet";
import { netBack } from "../../net";
import { choicesOf, fixPick, hoID, hoKey, isBusy, lastPick, outcome, parsePeer, peerKey, peerQuery, pollDelay, samePeer, stateKind } from "./hochat";
import type { Choices } from "./hochat";

// useHostower 管 Hostower 那边的会话：列表、开着的这一个、发送、停下，还有新对话选了哪个助手、用什么模型。
// 会话只在 Hostower，没有事件流：没答完时隔几秒问一次，页面看不见时不问，回到前台马上问。
// 每个请求记着是为哪个会话、第几个发出的：已经换了会话、或者后发的先回来了，旧的结果就丢掉。

const PEER_KEY = "aleph.chat.peer";
const pickKey = (k: string) => `aleph.chat.model.h.${k}`;
const visible = () => document.visibilityState === "visible";

function savedPick(k: string): ModelPick {
  try {
    return JSON.parse(localStorage.getItem(pickKey(k)) || "{}") as ModelPick;
  } catch {
    return {};
  }
}

export type Hostower = ReturnType<typeof useHostower>;

// alone 是一个直接连在 Aleph 上的 Agent 都没有：新对话就用 Hostower 上的。
export function useHostower(on: boolean, alone: boolean, current: string | null, open: (key: string) => void) {
  const id = on ? hoID(current) : null;
  const [list, setList] = useState<HoBrief[] | null>(null);
  const [trouble, setTrouble] = useState<string | null>(null);
  const [agents, setAgents] = useState<HoAgent[] | null>(null);
  const [newBot, setNewBot] = useState<string | null>(null); // 在 Hostower 里新建智能体的地址；那边没有能放它的 Hermes 就没有
  const [got, setGot] = useState<HoChat | null>(null);
  const [failed, setFailed] = useState<{ at: string | null; text: string; read?: boolean } | null>(null); // read：是读会话时出的错，再读到就收起来
  const [sending, setSending] = useState<{ at: string | null; text: string } | null>(null);
  const [stopping, setStopping] = useState(false);
  const [cue, setCue] = useState<{ c: Cue; n: number } | null>(null);

  const here = useRef(current); // 现在开着的是哪个
  const last = useRef<HoChat | null>(null); // 最后拿到的那一份，给定时器看
  const asked = useRef(0);
  const taken = useRef(0);
  const again = useRef<(() => void) | null>(null); // 刚发出一条，从头开始问
  useEffect(() => {
    here.current = current;
    setFailed(null);
  }, [current]);

  // ---------- 列表和助手 ----------
  const listAsked = useRef(0);
  const loadList = useCallback(() => {
    const me = ++listAsked.current;
    get<{ chats: HoBrief[] }>("/hostower/chats").then(
      (d) => {
        if (me !== listAsked.current) return;
        setList(d.chats);
        setTrouble(null);
      },
      (e: Error) => me === listAsked.current && setTrouble(e.message),
    );
  }, []);
  const loadAgents = useCallback(() => {
    get<{ agents: HoAgent[]; new_bot?: string }>("/hostower/agents").then(
      (d) => {
        setNewBot(d.new_bot ?? null);
        setAgents([...d.agents].sort((a, b) => Number(b.online) - Number(a.online) || Number(b.lead) - Number(a.lead)));
      },
      () => null, // 读不到时列表顶上已经说了原因
    );
  }, []);
  const fresh = current === "new";
  useEffect(() => {
    if (!on) return;
    loadList();
    window.addEventListener(netBack, loadList);
    return () => window.removeEventListener(netBack, loadList);
  }, [on, loadList]);
  useEffect(() => {
    if (!on) return;
    loadAgents(); // 开新对话时再读一次：助手可能刚上线
    if (!fresh) return;
    const back = () => visible() && loadAgents(); // 去 Hostower 新建了智能体再回来，马上就能选
    document.addEventListener("visibilitychange", back);
    return () => document.removeEventListener("visibilitychange", back);
  }, [on, fresh, loadAgents]);
  const waiting = !!list?.some((x) => x.open.length > 0);
  useEffect(() => {
    if (!on || !waiting) return;
    const timer = window.setInterval(() => visible() && loadList(), 10_000);
    return () => window.clearInterval(timer);
  }, [on, waiting, loadList]);

  // ---------- 开着的会话 ----------
  const take = useCallback(
    (me: number, c: HoChat) => {
      if (me < taken.current) return; // 后发的先回来了
      taken.current = me;
      const old = last.current;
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
    const busy = () => last.current?.id === id && isBusy(last.current);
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
        if (busy()) later(pollDelay(Date.now() - since));
      } catch (e) {
        if (ctl.signal.aborted) return;
        setFailed({ at: hoKey(id), text: (e as Error).message, read: true });
        if (busy()) later(5000);
      }
    };
    again.current = () => {
      since = Date.now();
      later(pollDelay(0));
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
    if (id || fresh) return;
    last.current = null;
    setGot(null);
  }, [id, fresh]);
  const chat = got && got.id === id ? got : null;

  // ---------- 新对话选的助手 ----------
  const [picked, setPicked] = useState<Peer | null>(() => parsePeer(localStorage.getItem(PEER_KEY)));
  const setPeer = useCallback((p: Peer | null) => {
    setPicked(p && { ...peerQuery(p), name: p.name, face: p.face });
    if (p) localStorage.setItem(PEER_KEY, peerKey(p));
    else localStorage.removeItem(PEER_KEY);
  }, []);
  const online = agents?.filter((a) => a.online && !a.own); // 合并了的就用直接连着的那个，不再经 Hostower 开新对话
  // 用上次选的；它不在了或者不在线就不用，没有别的可选时用第一个在线的
  const kept = picked && (online ? online.find((a) => samePeer(a, picked)) : picked);
  const peer: Peer | null = (on && (kept || (alone && online?.[0]))) || null;

  // ---------- 模型、思考强度、改文件 ----------
  const peers = useMemo(() => (chat ? chat.peers : fresh && peer ? [peer] : []), [chat, fresh, peer]);
  const names = peers.map(peerKey).join("\n");
  const [models, setModels] = useState<Record<string, HoModels>>({});
  useEffect(() => {
    if (!on) return;
    for (const p of peers) {
      const k = peerKey(p);
      if (models[k]) continue;
      get<HoModels>(`/hostower/models?${new URLSearchParams(peerQuery(p))}`).then(
        (m) => setModels((x) => ({ ...x, [k]: m })),
        () => setModels((x) => ({ ...x, [k]: { caps: null, efforts: [] } })),
      );
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [on, names]);
  const choices = useMemo<Choices | null | "mixed">(() => {
    if (new Set(peers.map((p) => p.kind)).size > 1) return "mixed";
    const all = peers.map((p) => models[peerKey(p)]);
    return all.length > 0 && all.every(Boolean) ? choicesOf(all) : null;
  }, [peers, models]);
  const key = chat ? chat.id : peers[0] ? peerKey(peers[0]) : "";
  const [picks, setPicks] = useState<Record<string, ModelPick>>({});
  const [writeFor, setWriteFor] = useState(""); // 放开了改文件的是哪个会话（或新对话选的哪个助手）；换到别的就又是只读
  useEffect(() => {
    setWriteFor((k) => (current === hoKey(k) ? k : "")); // 离开会话再回来也从只读开始
  }, [current]);
  const raw = picks[key] ?? (chat ? lastPick(chat) : key ? savedPick(key) : {});
  const pick = choices && choices !== "mixed" ? fixPick(choices, raw) : { provider: "", model: "", name: "", effort: "", efforts: [] };
  const setPick = (p: ModelPick) => {
    setPicks((x) => ({ ...x, [key]: p }));
    if (!chat) localStorage.setItem(pickKey(key), JSON.stringify(p));
  };
  const canWrite = peers.length > 0 && !!agents && peers.every((p) => agents.some((a) => samePeer(a, p) && a.canWrite));
  const write = canWrite && writeFor === key;

  // ---------- 发送和停下 ----------
  const send = async (text: string): Promise<boolean> => {
    const from = current;
    const me = ++asked.current;
    setFailed(null);
    setSending({ at: from, text });
    // 模型清单还没读到时照原来选的发，由 Hostower 判断能不能用；读到了就只发现在能选的
    const p = choices === null ? { provider: raw.provider ?? "", model: raw.model ?? "", effort: raw.effort ?? "" } : pick;
    try {
      const d = await post<{ chat: HoChat; warning?: string }>("POST", "/hostower/chats", { ...(id ? { chat: id } : { agents: peers.map(peerQuery) }), text, write, provider: p.provider, model: p.model, effort: p.effort });
      if (d.warning) toast.error(d.warning);
      loadList();
      if (here.current !== from) return true; // 等的时候已经去看别的了
      take(me, d.chat);
      if (id) return again.current?.(), true;
      setPicks((x) => ({ ...x, [d.chat.id]: p }));
      if (write) setWriteFor(d.chat.id);
      open(hoKey(d.chat.id));
      return true;
    } catch (e) {
      setFailed({ at: from, text: (e as Error).message });
      setCue({ c: "failed", n: Date.now() });
      if (here.current === from) again.current?.(); // 可能其实发出去了，或者别处正在问：再读一次
      return false;
    } finally {
      setSending((x) => (x?.at === from ? null : x));
    }
  };
  const stop = async () => {
    if (!id) return;
    const me = ++asked.current;
    setStopping(true);
    try {
      const d = await post<{ chat: HoChat }>("POST", `/hostower/chats/${encodeURIComponent(id)}/stop`);
      if (here.current === current) take(me, d.chat);
    } catch (e) {
      setFailed({ at: current, text: (e as Error).message });
    } finally {
      setStopping(false);
    }
  };

  // merge 把 Hostower 里的这个助手和直接连着的合并，或者分开
  const merge = (p: Peer, on: boolean) =>
    post("PUT", "/hostower/agents/own", { host: p.host, kind: p.kind, on }).then(
      () => {
        setAgents((l) => l && l.map((a) => (a.kind === p.kind ? { ...a, own: on && a.host === p.host } : a)));
        return true;
      },
      (e: Error) => {
        toast.error(e.message);
        return false;
      },
    );

  const running = isBusy(chat);
  return {
    on,
    list,
    trouble,
    agents,
    newBot,
    brief: list?.find((x) => x.id === id) ?? null, // 内容还没取回来时，标题先用列表里的
    chat,
    id,
    peer,
    setPeer,
    merge,
    peers,
    choices,
    pick,
    setPick,
    canWrite,
    write,
    setWrite: (v: boolean) => setWriteFor(v ? key : ""),
    error: failed && failed.at === current ? failed.text : null,
    sending: sending && sending.at === current ? sending.text : null,
    running,
    asking: !!chat?.turns.at(-1)?.replies.some((r) => stateKind(r.state) === "wait"),
    stopping,
    cue,
    send,
    stop,
  };
}
