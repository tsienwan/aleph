import { MessageSquare } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { get, send, useBoot } from "../api";
import type { AgentKind, Attachment, Bot, BotJob, Chat, ChatMessage, ChatSummary, ChatView, HoReply, HoTurn, ModelOptions, ModelPick, Peer, Queued } from "../api";
import { Companion } from "../companion/Companion";
import { ctl } from "../companion/ctl";
import { usePref } from "../companion/prefs";
import type { Cue, Mood } from "../companion/sunny";
import { DraftCard } from "../components/DraftCard";
import { Loading } from "../components/Loading";
import { DraftSlot } from "../components/Markdown";
import { toast } from "../components/Sheet";
import { Empty, useMedia } from "../components/ui";
import { parseDraft } from "../draft";
import type { Platform } from "../draft";
import { haptic } from "../haptics";
import { netBack } from "../net";
import { t } from "../i18n";
import { useKept, useLastKnown, usePatient } from "../keep";
import { backForm, jobKey, jobPath, openForms, pullForm } from "./agent/botform";
import { ChatSheet } from "./agent/ChatSheet";
import { BookProposal } from "./agent/BookProposal";
import { creatorPrompt } from "./agent/SkillCreator";
import { contentPrompt, contentQuestion } from "./agent/skillText";
import { useHosts } from "../hosts";
import { recentMaterials } from "./drafts/ProductionMaterials";
import Production from "./drafts/Production";
import { useBookTurns, withBooks } from "./agent/bookTurns";
import { Composer, Welcome, putBack } from "./agent/Composer";
import { EditBot, useEditsAway } from "./agent/EditBot";
import { GroupSheet, LibrarySheet, ProfileSheet, useLibrary } from "./agent/Extras";
import { FindBar } from "./agent/FindBar";
import type { FindIn } from "./agent/FindBar";
import { MAX_TEXT, length, botKey, hoID, hoKey, keyOf, leadKey, mentioned, peerKey, proactivePath, samePeer } from "./agent/hochat";
import { HostowerThread } from "./agent/HostowerThread";
import { HostowerTools } from "./agent/HostowerTools";
import { MadeSlot, useMade } from "./agent/Made";
import { Answer, ApprovalCard, Bubble, QuestionCard, Speaker, UserMsg, confirmOf } from "./agent/Messages";
import { botNow, ownBots, peerName, tellApart } from "./agent/names";
import { NewBot } from "./agent/NewBot";
import { hand, useOutbox } from "./agent/outbox";
import type { Out, Posted } from "./agent/outbox";
import { groupOf, newGroup, peopleOf, stampOf, useUnread, whereOf } from "./agent/people";
import type { Person } from "./agent/people";
import { PeopleList } from "./agent/PeopleList";
import type { Hit } from "./agent/PeopleList";
import { PeerFace, faceOf } from "./agent/PersonFace";
import { ProactiveSheet, ProactiveStamp } from "./agent/Proactive";
import { Queue } from "./agent/Queue";
import { SpecialistReply, SpecialistSource, type Proposal } from "./agent/Specialist";
import type { Waiting } from "./agent/Queue";
import { TalkHead, merged } from "./agent/TalkHead";
import { lostNote, rereadModels, useHoChat, useHoList } from "./agent/useHostower";
import { useRun } from "./agent/useRun";
import { ChatDownloads, DownloadSlot } from "./downloads/ChatDownloads";

// 和 Agent 聊天，按“和谁聊”排：直接连在 Aleph 上的 Hermes、OpenClaw、Codex，Hermes 里的智能体，还有经 Hostower 聊的各台主机上的助手。
// 左边一人一行，和同一个人的几个会话是几个话题。手机上列表和对话是两屏，电脑上左右两栏。
// 网址：?c=会话编号（Hostower 的是 h.编号）；?w=谁&c=new 是和他开新话题；只有 ?w= 时打开最近的那个话题；?make= 是新建智能体。
// 回答由 Aleph 的后端从 Hermes 读，页面订阅后端的事件流；切到后台再回来会重新订阅，接着显示。
// Agent 的回答、思考过程、工具的预览和审批内容都来自远端：Markdown 组件只生成元素，其余按纯文本显示。

const NOBODY: Peer[] = [];
const NO_ONE: Person[] = [];
const NO_LINE: Queued[] = [];
const JUST_ON = { text: "" }; // 刚开始的一轮，还什么都没有
type Shown = { chat: Chat | null; run: string };
const NOTHING: Shown = { chat: null, run: "" };
const has = (c: Chat, id: string) => c.messages.some((m) => m.id === id) || !!c.queue?.some((q) => q.id === id);
// 选过的模型、能选的模型都按“和谁聊”分开记：Hermes 里的每个智能体各记各的
const slotOf = (a: AgentKind, b?: Bot) => (b ? `${a}.${b.profile}` : a);
const pickKey = (a: string) => (a === "hermes" ? "aleph.chat.model" : `aleph.chat.model.${a}`);

function savedPick(a: string): ModelPick {
  try {
    return JSON.parse(localStorage.getItem(pickKey(a)) || "{}") as ModelPick;
  } catch {
    return {};
  }
}

export default function Agent() {
  const { boot } = useBoot();
  const [params, setParams] = useSearchParams();
  const current = params.get("c");
  const [list, setList, listed] = useKept<ChatSummary[] | null>("chats", null);
  // 最后读回来的会话和它正在跑的那一轮；页面上用的是下面的 chat、runID。两样总是一起换，答完接着开始下一条时画面才不会空一下
  const [{ chat: got, run: gotRun }, show] = useState<Shown>(NOTHING);
  const now = useRef(NOTHING); // 和上面的一样，只是改完马上就能读到：发出去回来时要看手上的是哪一份
  const setView = useCallback((fn: (v: Shown) => Shown) => show((now.current = fn(now.current))), []);
  const setChat = useCallback((fn: (c: Chat | null) => Chat | null) => setView((v) => ({ ...v, chat: fn(v.chat) })), [setView]);
  const { outs, post, seen } = useOutbox(); // 刚发出、还没出现在记录里的那几条
  const [error, setError] = useState<string | null>(null);
  const { hermes, openclaw, codex, hostower_chats } = boot?.services ?? {};
  const own = useMemo(() => [hermes && "hermes", openclaw && "openclaw", codex && "codex"].filter((x): x is AgentKind => !!x), [hermes, openclaw, codex]);
  const hl = useHoList(!!hostower_chats);
  const connected = own.length > 0 || hl.on;
  const wide = useMedia("(min-width: 900px)");

  // ---------- 和谁聊 ----------
  // 主 Agent 是谁要等 Hostower 的名单：没读到之前先照上次的，免得皇冠先戴错人再摘掉
  const told = !!boot && (!hl.on || !!hl.agents);
  const leader = useLastKnown("aleph.lead", told || hl.trouble ? leadKey(hl.agents, own, hl.leadSet) : undefined, told);
  const people = useMemo(() => peopleOf(own, hl.agents, list ?? [], hl.list ?? [], hl.groups, leader), [own, hl.agents, list, hl.list, hl.groups, leader]);
  // 名单这次读全了。切走再回来时先画的是上次的，挑人、打开话题要等这次的
  const ready = (listed || !!error) && (!hl.on || (hl.listed && hl.met) || !!hl.trouble);
  // 第一次打开时等两边的名单都到了再列，免得先到的几行又被后到的挤开；Hostower 慢的话最多等一会儿，先列直接连着的
  const patient = usePatient();
  const listable = ready || (!!list && (!patient || !hl.on || (!!hl.list && !!hl.agents)));
  const who = params.get("w");
  const make = params.get("make");
  // 正要开的新话题是和谁：没写的是第一个能聊的人（主 Agent 在的那台主机可能正离线）。名单读全了才定，免得写到一半换了人；直接连着 Hermes 时，知道主 Agent 是谁、或者等了一会儿 Hostower 还没回，就先定
  const sure = ready || (own.includes("hermes") && (!hl.on || hl.met || !patient));
  const starting = useMemo(
    () => (current !== "new" ? undefined : who ? (people.find((p) => p.key === who) ?? groupOf(who, people, hl.groups)) : sure ? (people.find((p) => !p.gone && (p.agent || p.online)) ?? people.find((p) => !p.gone)) : undefined),
    [current, who, people, hl.groups, sure],
  );
  const far = starting && !starting.agent ? starting.peers : NOBODY;
  const born = useRef(""); // 刚从这里发出去的新话题
  // 只认现在开着的这个：换了话题，上一个的内容就不再画。刚发出第一条时，网址晚一步才换成它的编号，那一下也算
  const chat = got && (got.id === current || (current === "new" && got.id === born.current)) ? got : null;
  const runID = (chat && gotRun) || null;
  const hs = useHoChat(hl, current, far, (key) => {
    born.current = key;
    setParams({ c: key }, { replace: true });
  });
  const fixed = !!chat && chat.id === current;
  const person = useMemo<Person | undefined>(() => {
    if (!current || current === "new") return starting;
    const known = people.find((p) => p.topics.some((x) => x.id === current));
    if (known) return known;
    if (fixed) return people.find((p) => p.key === (chat.bot ? botKey(chat.bot.profile) : (chat.agent ?? "hermes")));
    return hs.chat ? people.find((p) => p.key === keyOf(hs.chat!.peers, hl.agents, own)) : undefined;
  }, [current, starting, people, fixed, chat, hs.chat, hl.agents, own]);
  const group = !!person && person.peers.length > 1;
  const unread = useUnread(people, listed && (!hl.on || hl.listed), hl.on, current);
  // 正在看的地方：几个人的新话题各算各的
  const spot = current === "new" ? `new:${person?.key ?? ""}` : current;
  const books = useBookTurns(spot, born);
  const here = useRef<string | null | undefined>(spot); // 请求回来时看还开着没有；离开这一页以后哪个都不是
  useLayoutEffect(() => {
    here.current = spot;
    return () => {
      here.current = undefined;
    };
  }, [spot]);
  // 现在按发送是发到哪里。新话题的第一条交成以后网址晚一步才换，那一下已经算在它里面，不然第二条会另开一个话题
  const into = () => (current === "new" && born.current) || spot;
  const files = useLibrary(person, hl.on);

  // 只说了和谁：打开最近的那个话题，没有就开新的。电脑上什么都没说时打开第一个人
  const landing = !current && !make ? (who ?? (wide ? people[0]?.key : undefined)) : undefined;
  const lost = current === "new" && !!who && !starting; // 要找的人不在了
  const settle = current === "new" && !who ? starting?.key : undefined; // 新话题没写和谁：定下来以后写进网址，名单再怎么排都不换人
  useEffect(() => {
    if (settle) setParams({ w: settle, c: "new" }, { replace: true });
  }, [settle, setParams]);
  useEffect(() => {
    if (!ready) return;
    if (lost) return setParams({}, { replace: true });
    if (!landing) return;
    const last = people.find((p) => p.key === landing)?.topics[0];
    setParams(last ? { c: last.id } : { w: landing, c: "new" }, { replace: true });
  }, [ready, landing, lost, people, setParams]);

  // 已有的对话固定用它开始时的 Agent；新话题用正在看的这个人
  const agent: AgentKind = fixed ? (chat.agent ?? "hermes") : (person?.agent ?? own[0] ?? "hermes");
  const bot: Bot | undefined = fixed ? chat.bot && botNow(chat.bot, hl.agents) : person?.bot;
  const slot = slotOf(agent, bot);
  const [optionsOf, setOptionsOf] = useState<Record<string, ModelOptions>>({});
  const options = optionsOf[slot] ?? null;
  const [picks, setPicks] = useState<Record<string, ModelPick>>({});
  const [seed, setSeed] = useState<{ text: string; n: number } | null>(null);
  const hosts = useHosts();
  const [find, setFind] = useState<(FindIn & { at: string }) | null>(null); // 在聊天中查找；at 是在哪个话题里
  const [sheet, setSheet] = useState<"library" | "profile" | "edit" | "group" | "rename" | "remove" | { proactive: string } | null>(null);
  const proactive = proactivePath(person, current);
  const pick = picks[slot] ?? savedPick(slot);

  const setPick = (p: ModelPick) => {
    setPicks((x) => ({ ...x, [slot]: p }));
    localStorage.setItem(pickKey(slot), JSON.stringify(p));
  };
  const listAsked = useRef(0);
  const loadList = useCallback((quiet = false) => {
    const me = ++listAsked.current;
    get<{ chats: ChatSummary[] }>("/chats").then(
      (d) => me === listAsked.current && setList(d.chats),
      (e: Error) => !quiet && me === listAsked.current && setError(e.message),
    );
  }, [setList]);

  const owed = useRef(""); // 有新的还没读到的话题：刚发了一条，或者刚答完一轮
  const revs = useRef(new Map<string, number>()); // 每个话题最新见过第几版：同时问了几次，旧的后回来就不要
  const take = useCallback(
    ({ chat, run, held, rev }: ChatView) => {
      if (here.current !== chat.id && born.current !== chat.id) return; // 等的时候已经去看别的了
      if (rev < (revs.current.get(chat.id) ?? 0)) return;
      revs.current.set(chat.id, rev);
      owed.current = "";
      setView(() => ({ chat: { ...chat, held }, run }));
      seen((o) => o.at === chat.id && (o.sent || has(chat, o.id)));
    },
    [seen, setView],
  );
  const loadChat = useCallback(
    (id: string) => {
      get<ChatView>(`/chats/${encodeURIComponent(id)}`).then(
        (d) => {
          if (here.current === id) setError(null);
          take(d);
        },
        (e: Error) => {
          if (here.current !== id) return;
          setError(e.message);
          if (owed.current === id) window.setTimeout(() => owed.current === id && here.current === id && loadChat(id), 4000); // 过几秒再读，画着的先留着
        },
      );
    },
    [take],
  );

  useEffect(() => {
    if (connected) loadList();
    return () => {
      listAsked.current++;
    };
  }, [connected, loadList]);

  // 主动消息没有浏览器发起的事件流。前台只定期读列表，正在看的话题确有新消息才取全文。
  useEffect(() => {
    if (!hermes) return;
    const refresh = () => document.visibilityState === "visible" && loadList(true);
    const timer = window.setInterval(refresh, 60_000);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [hermes, loadList]);
  useEffect(() => {
    const c = now.current.chat;
    if (!c || c.id !== current || now.current.run || (c.agent ?? "hermes") !== "hermes") return;
    if (list?.some((x) => x.id === c.id && x.updated > c.updated)) loadChat(c.id);
  }, [list, current, loadChat]);

  // 断网以后又连上：列表和开着的会话都重新读一遍
  useEffect(() => {
    const again = () => {
      if (connected) loadList();
      if (current && current !== "new" && !hoID(current)) loadChat(current);
    };
    window.addEventListener(netBack, again);
    return () => window.removeEventListener(netBack, again);
  }, [connected, current, loadList, loadChat]);

  const agentOn = own.includes(agent);
  useEffect(() => {
    if (!agentOn || optionsOf[slot]) return;
    const done = (o: ModelOptions) => setOptionsOf((x) => ({ ...x, [slot]: o }));
    get<ModelOptions>(`/chats/models?agent=${agent}${bot ? `&bot=${encodeURIComponent(bot.profile)}` : ""}`).then(done, () => done({ providers: [], efforts: agent === "hermes" ? ["none", "low", "medium", "high", "xhigh", "max"] : [] }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slot, agentOn]);

  useEffect(() => {
    setError(null);
    owed.current = "";
    setSheet((x) => (x === "rename" || x === "remove" || typeof x === "object" ? null : x)); // 不把上个话题的操作带过来
    if (born.current !== current) {
      born.current = ""; // 只在刚发出去那一下有用：以后再回到它就是普通的换话题
    }
    if (!current || current === "new" || hoID(current)) return setView(() => NOTHING);
    if (chat?.id !== current) loadChat(current);
    // 换会话时读；同一个会话的更新由回答结束或列表变化触发。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [spot, loadChat]);

  // 打开一个会话时，沿用它上次选的模型。画出来之前就换好，不会先闪一下上一个话题选的
  const chatID = chat?.id;
  useLayoutEffect(() => {
    if (chat?.model && (chat.model.model || chat.model.effort)) setPicks((x) => ({ ...x, [slotOf(chat.agent ?? "hermes", chat.bot)]: chat.model as ModelPick }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chatID]);

  const viaHo = !!hs.id || (current === "new" && !!person && !person.agent);

  // 小葵的反应：一轮回答结束时按结果演一下（只演这一页上看着它结束的那一轮）
  const [cue, setCue] = useState<{ c: Cue; n: number; secs?: number } | null>(null);
  const watched = useRef<{ id: string; at: number } | null>(null);
  const sunnyOn = usePref("show");
  const sunnyHome = useSyncExternalStore(ctl.subscribe, () => ctl.snapshot().home); // 站在输入框上时，对话最后几行给她让出位置
  const [talking, setTalking] = useState(false); // 最近一小会儿里回答的字还在往外冒

  const [run, linkDown] = useRun(runID, () => {
    if (chat) loadChat((owed.current = chat.id));
    loadList();
  });
  // 同时在回答的太多、排着的在等空位：后端有空了自己接着发，这里隔几秒看一眼
  const parked = chat?.held === "busy" ? chat.id : "";
  useEffect(() => {
    if (!parked) return;
    const timer = window.setInterval(() => document.visibilityState === "visible" && loadChat(parked), 3000);
    return () => window.clearInterval(timer);
  }, [parked, loadChat]);

  // 第一轮答完以后 Agent 会另外起一个标题，过几秒才到：标题还是第一条消息时，隔一会儿再看几次。
  const awaitTitle = !!chat && !chat.title_by && !runID && chat.messages.filter((x) => x.role === "assistant").length === 1 && chat.messages.some((x) => x.role === "assistant" && x.state === "completed");
  useEffect(() => {
    if (!awaitTitle || !chat) return;
    const id = chat.id;
    let stop = false;
    const check = () =>
      get<{ chat: Chat }>(`/chats/${encodeURIComponent(id)}`).then((d) => {
        if (stop || !d.chat.title_by) return;
        stop = true;
        setChat((c) => (c && c.id === id ? { ...c, title: d.chat.title, title_by: d.chat.title_by } : c));
        setList((l) => l && l.map((x) => (x.id === id ? { ...x, title: d.chat.title, title_by: d.chat.title_by } : x)));
      }, () => null);
    const timers = [3000, 8000, 16000, 30000, 60000].map((ms) => window.setTimeout(() => !stop && check(), ms));
    return () => {
      stop = true;
      timers.forEach(window.clearTimeout);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [awaitTitle, chat?.id]);

  const fetchMade = useMade(chat, setChat, setError);

  const renamed = (id: string, title: string) => {
    setChat((c) => (c && c.id === id ? { ...c, title, title_by: "user" } : c));
    setList((l) => l && l.map((x) => (x.id === id ? { ...x, title, title_by: "user" } : x)));
  };
  // 删掉开着的话题：接着看和这个人的上一个，没有了就是新话题
  const removed = (id: string) => {
    setList((l) => l && l.filter((x) => x.id !== id));
    if (here.current !== id) return; // 等的时候已经去看别的了
    const next = person?.topics.find((x) => x.id !== id);
    setParams(next ? { c: next.id } : person && !person.gone ? { w: person.key, c: "new" } : {}, { replace: true });
  };

  // 新内容出来时，如果本来就在底部附近，跟着滚到整页最底下，最后几行才不会被输入框挡住。
  const thread = useRef<HTMLDivElement>(null);
  const near = useRef(true);
  // 切换话题时回到页首的滚动事件可能晚到。新会话真正画出来时重新跟到底部，后续刷新才沿用阅读位置。
  const loadedTopic = hs.chat ? hoKey(hs.chat.id) : chat?.id;
  useLayoutEffect(() => {
    if (!loadedTopic) return;
    near.current = true;
    window.scrollTo({ top: document.documentElement.scrollHeight });
  }, [loadedTopic]);
  useEffect(() => {
    const onScroll = () => {
      near.current = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 240;
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);
  useEffect(() => {
    // 会话列表不滚；iPhone 从主屏幕打开时页面总比 innerHeight 高一截，没有内容也硬滚会让画面和点按的位置错开
    if (near.current && (chat || outs.length || run || hs.chat)) window.scrollTo({ top: document.documentElement.scrollHeight });
  }, [chat, run?.text, run?.think, run?.tools.length, run?.approval, run?.question, outs, hs.chat]);

  // 回答里的图片、文件取来以后会变高：本来在底部就跟着往下滚
  const grow = useCallback(() => {
    if (near.current) window.scrollTo({ top: document.documentElement.scrollHeight });
  }, []);
  const madeSlot = useMemo(() => ({ fetch: fetchMade, grow }), [fetchMade, grow]);

  const go = (to: { w?: string; c?: string; make?: string }) => {
    haptic("tap");
    near.current = true;
    setParams(to);
    if (window.scrollY > 0) window.scrollTo({ top: 0 });
  };
  const openPerson = (p: Person) => {
    if (p.key === person?.key && current) return;
    go(p.topics[0] ? { c: p.topics[0].id } : { w: p.key, c: "new" });
  };
  const openHit = (h: Hit, word: string) => {
    go({ c: h.id });
    if (h.mark) setFind({ at: h.id, word, mark: h.mark });
  };

  // ---------- 新建智能体 ----------
  const [arrive, setArrive] = useState<Peer | null>(null); // 刚建好的，等它出现在名单里就去和它聊
  const [review, setReview] = useState<{ item: Proposal; topic: string } | null>(null);
  const landed = arrive && people.find((p) => p.peers.length === 1 && samePeer(p.peers[0], arrive));
  const { loadAgents } = hl;
  useEffect(() => {
    if (!arrive) return;
    if (!make) return setArrive(null); // 没等它出现就去看别的了：不拽回来
    if (landed) {
      setArrive(null);
      setParams({ w: landed.key, c: "new" }, { replace: true });
      return;
    }
    void loadAgents();
    const timer = window.setInterval(loadAgents, 2500);
    return () => window.clearInterval(timer);
  }, [arrive, make, landed, loadAgents, setParams]);
  // 没建好就去看别的了：接着问，建好了、没建成都说一声，名单也跟着更新。正开着进度的那一个由它自己问
  useEffect(() => {
    if (!hl.on) return;
    let stop = false;
    const asking = new Set<string>();
    const misses = new Map<string, number>();
    let round = 0;
    const settle = (k: string, bot: BotJob) => {
      if (bot.state === "pending" || bot.state === "running") return;
      void loadAgents();
      if (bot.state === "ready") {
        pullForm(k);
        return toast.ok(t("{name} 建好了", { name: bot.name }));
      }
      backForm(k, bot);
      toast.error(t("{name} 没有建成，填好的还在，点“新建”接着改。{why}", { name: bot.name, why: bot.error ?? "" }));
    };
    const timer = window.setInterval(() => {
      if (document.visibilityState !== "visible") return;
      round++;
      for (const k of openForms()) {
        if (k === make || asking.has(k) || round % Math.min(2 ** (misses.get(k) ?? 0), 16)) continue; // 一直连不上就隔得越来越久
        const [host, profile] = [k.slice(0, k.lastIndexOf("/")), k.slice(k.lastIndexOf("/") + 1)];
        asking.add(k);
        get<{ bot: BotJob }>(jobPath(host, profile))
          .then(
            ({ bot }) => {
              misses.delete(k);
              if (!stop) settle(k, bot);
            },
            async (e: Error & { code?: string }) => {
              misses.set(k, (misses.get(k) ?? 0) + 1);
              if (stop || e.code !== "hostower_gone") return;
              // 那边已经没有这次的记录了：名单里有它就是建好了
              const list = await loadAgents();
              if (stop || !list) return;
              const a = list.find((x) => x.host === host && x.profile === profile);
              const name = (a ? pullForm(k) : backForm(k))?.name ?? profile;
              if (a) toast.ok(t("{name} 建好了", { name: a.name || name }));
              else toast.error(t("查不到 {name} 建得怎么样了，过一会儿看看名单里有没有它。", { name }));
            },
          )
          .finally(() => asking.delete(k));
      }
    }, 4000);
    return () => {
      stop = true;
      window.clearInterval(timer);
    };
  }, [hl.on, make, loadAgents]);
  // ---------- 修改智能体 ----------
  // 改好以后名单、头像和能选的模型都跟着换；直接连着的那个，默认模型变了也重新读
  const edited = (key: string) => {
    void loadAgents();
    rereadModels();
    const profile = key.slice(key.lastIndexOf("/") + 1);
    const at = slotOf("hermes", { profile, name: "" });
    if (optionsOf[at]) get<ModelOptions>(`/chats/models?agent=hermes&bot=${encodeURIComponent(profile)}&refresh=1`).then((o) => setOptionsOf((x) => ({ ...x, [at]: o })), () => null);
  };
  const editing = sheet === "edit" ? person?.cards[0] : undefined;
  useEditsAway(hl.on, editing ? jobKey(editing) : "", edited);

  // 正看着一个建到哪里时再点“新建”，是另外建一个：换一张表单。跟着网址一起换，免得新表单先拿着旧的编号去问
  const [shown, setShown] = useState({ make, nth: 0 });
  if (shown.make && !make && review) setReview(null);
  if (shown.make !== make) setShown({ make, nth: shown.nth + (make === "bot" && shown.make ? 1 : 0) });
  const newBot = (item?: Proposal) => {
    setReview(item && current ? { item, topic: current } : null);
    go({ make: "bot" });
  };
  const making = useMemo<Peer | null>(() => {
    const i = make?.lastIndexOf("/") ?? -1;
    return i > 0 ? { host: make!.slice(0, i), kind: "hermes", profile: make!.slice(i + 1) } : null;
  }, [make]);

  // sendText 把一条交给发件箱，一条一条地发。retry 是没做成的那条再发一次：不是从输入框来的，没发出去也不放回输入框
  const sendText = (text: string, files: Attachment[], skill?: ChatMessage["skill"], as: Platform | "" = "", retry = false): Promise<string> => {
    const from = into();
    if (!from) return Promise.resolve("");
    setError(null);
    near.current = true;
    const open = (key: string) => here.current === from || here.current === key || (!!key && born.current === key);
    const mine: ChatMessage = { role: "user", text, files, at: Math.floor(Date.now() / 1000), skill, draft: as || undefined };
    // key 空的是新话题的第一条
    const give = async (id: string, key: string): Promise<Posted> => {
      try {
        const r = await hand(() =>
          send<{ chat: string; run: string; queued: boolean; rev: number }>("POST", "/chats/send", {
            id,
            chat: key,
            agent,
            bot,
            text,
            files: files.map((f) => f.id),
            model: pick,
            skill,
            draft: as || undefined,
            first: retry,
          }),
        );
        loadList();
        if (!open(key)) return { key: r.chat, shown: true }; // 等的时候已经去看别的了
        if (!key) {
          born.current = r.chat;
          revs.current.set(r.chat, r.rev);
          setView(() => ({ chat: { id: r.chat, agent, bot, title: text || files[0]?.name || "", created: 0, updated: 0, model: pick, messages: [{ ...mine, id }] }, run: r.run }));
          setParams({ c: r.chat }, { replace: true });
          return { key: r.chat, shown: true };
        }
        // 接得上手上这一份的，直接画上；接不上的（中间又答完了一轮、停着的队伍接着发了）等会话读回来，这一条先照样画着
        revs.current.set(key, r.rev);
        const { chat: c, run } = now.current;
        const mineNow = c?.id === key && !has(c, id);
        if (mineNow && !r.queued && !run) setView(() => ({ chat: { ...c, messages: [...c.messages, { ...mine, id }] }, run: r.run }));
        else if (mineNow && r.queued && run && run === r.run && !retry) setView(() => ({ run, chat: { ...c, queue: [...(c.queue ?? []), { id, text, files, skill, draft: as || undefined }] } }));
        else {
          loadChat((owed.current = key));
          return { key, shown: false };
        }
        return { key, shown: true };
      } catch (e) {
        if (!open(key)) return toast.error(lostNote((e as Error).message, retry, files.length > 0)), null;
        setError((e as Error).message);
        setCue({ c: "failed", n: Date.now() });
        return null;
      }
    };
    return post({ at: from, text, files, skill, draft: as, n: 0 }, give).then((back) => (retry ? "" : back));
  };

  // 群聊里能点名的人；点了谁就只有谁回答
  const members = useMemo(() => (group && viaHo ? person.peers.map((x) => ({ key: peerKey(x), label: [peerName(x, hl.agents), tellApart(x, person.peers, hl.agents)].filter(Boolean).join("·"), peer: x, face: <PeerFace kind={x.kind} bot={faceOf(x, hl.agents)} size={26} /> })) : undefined), [group, viaHo, person, hl.agents]);
  const sendHo = (text: string, to?: Peer[], retry = false): Promise<string> => {
    const from = into();
    if (!from) return Promise.resolve("");
    near.current = true;
    const give = (id: string, key: string) => hs.give(id, key, text, to, retry);
    return post({ at: from, text, files: [], draft: "", n: hs.chat?.turns.length ?? 0 }, give).then((back) => (retry ? "" : back));
  };
  // 没做成的那条再发一次
  const again = useRef({ mine: (_: ChatMessage) => {}, far: (_: HoTurn, __: HoReply) => {} });
  again.current = {
    mine: (m) => void sendText(m.text, m.files ?? [], m.skill, m.draft ?? "", true),
    far: (x, r) => void sendHo(x.text, group ? [{ host: r.host, kind: r.kind, profile: r.profile }] : undefined, true),
  };
  const retryFar = useCallback((x: HoTurn, r: HoReply) => again.current.far(x, r), []);

  const halted = useRef(0); // 上一次点“停下”是什么时候
  const stop = async () => {
    if (!runID || (run && run.state !== "running")) return;
    if (Date.now() - halted.current < 1000) return; // 手快点了两下：排着的下一条可能已经接上了，别把它也停掉
    halted.current = Date.now();
    haptic("tap");
    try {
      await send("POST", `/chats/runs/${encodeURIComponent(runID)}/stop`);
    } catch (e) {
      setError((e as Error).message);
    }
  };

  // ---------- 排着队的几条 ----------
  const lined = async (method: "POST" | "DELETE", path: string) => {
    const id = chat?.id ?? "";
    try {
      const d = await hand(() => send<ChatView & { item?: Queued }>(method, `/chats/${encodeURIComponent(id)}/queue/${path}`));
      setError(null);
      take(d);
      return d.item;
    } catch (e) {
      loadChat(id); // 多半是刚好答完、已经发出去了
      throw e;
    }
  };
  // 撤回后只恢复用户原话，修改后重选本次技能。
  const withdraw = async (q: Waiting) => {
    const from = spot;
    const it = viaHo ? await hs.withdraw(q.id) : await lined("DELETE", encodeURIComponent(q.id));
    if (!it || !from) return;
    const prefix = creatorPrompt("", hosts);
    const value = it.text.startsWith(prefix) ? "/skill " + it.text.slice(prefix.length) : contentQuestion(it.text)?.body ?? it.text;
    putBack(from, value, it.files);
  };
  const [deaf, setDeaf] = useState(false); // 这个 Hermes 太旧，不能中途插话：试过一次就不再放这个按钮
  const tell = async (q: Waiting) => {
    try {
      await lined("POST", `${encodeURIComponent(q.id)}/tell`);
    } catch (e) {
      if ((e as { code?: string }).code === "steer_unsupported") setDeaf(true);
      throw e;
    }
  };

  // draft 代码块画成草稿卡片；正在写的那一条先不让存，等写完
  const slotFor = useCallback(
    (live: boolean) => (text: string) => {
      const d = parseDraft(text);
      return d ? <DraftCard draft={d} chat={chatID ?? null} live={live} /> : null;
    },
    [chatID],
  );
  const slotDone = useMemo(() => slotFor(false), [slotFor]);
  const slotLive = useMemo(() => slotFor(true), [slotFor]);

  useEffect(() => {
    if (!run) return;
    if (run.state === "running") {
      if (watched.current?.id !== run.id) watched.current = { id: run.id, at: Date.now() };
      return;
    }
    const w = watched.current;
    if (w?.id !== run.id) return;
    watched.current = null;
    // 几秒钟就答完、没用工具的简短回答不用跳起来欢呼，笑一下就好
    const quick = Date.now() - w.at < 5000 && run.tools.length === 0;
    const c: Cue = run.state === "completed" ? (quick ? "ok" : "done") : run.state === "failed" ? "failed" : "stopped";
    setCue({ c, n: Date.now(), secs: (Date.now() - w.at) / 1000 });
  }, [run]);

  // 字停下来超过 1.2 秒（模型在想下一步、等工具）就不算在说话了；这一轮结束、换了一轮也不算
  const textLen = run?.state === "running" ? run.text.length : 0;
  const lastLen = useRef(0);
  const quiet = useRef(0);
  useEffect(() => {
    const grew = textLen > lastLen.current;
    lastLen.current = textLen;
    window.clearTimeout(quiet.current);
    if (!grew) {
      setTalking(false);
      return;
    }
    setTalking(true);
    quiet.current = window.setTimeout(() => setTalking(false), 1200);
  }, [textLen]);
  useEffect(() => () => window.clearTimeout(quiet.current), []);

  useEffect(() => {
    if (hs.cue) setCue(hs.cue);
  }, [hs.cue]);

  const inChat = !!current || !!make;
  const running = !!runID && (!run || run.state === "running");
  // 这一轮刚答完、后面还排着，会话还没读回来：下一条已经开始了，“停下”先留着，不闪一下
  const passing = !!runID && !!run && !running && run.state !== "failed" && !!chat?.queue?.some((q) => !q.told);
  const messages = chat?.messages;
  // 还没出现在会话里的几条。前面没有别的时，第一条就是正在发的那条，其余的排在它后面
  const fresher = (o: Out) => (viaHo ? !hs.chat?.queue?.some((q) => q.id === o.id) && !hs.chat?.turns.slice(o.n).some((x) => !x.auto && !x.proactive && x.text.trim() === o.text) : !chat || !has(chat, o.id));
  const mine = outs.filter((o) => (o.at === spot || o.at === (chat?.id ?? (hs.chat ? hoKey(hs.chat.id) : ""))) && fresher(o));
  const line = (viaHo ? hs.chat?.queue : chat?.queue) ?? NO_LINE;
  const going = running || hs.running || line.length > 0;
  const first = going ? undefined : mine[0];
  const opening = !!current && current !== "new" && (hs.id ? !hs.chat : chat?.id !== current && !mine.length); // 点开了一个话题，内容还没取回来
  const nobody = current === "new" && !person; // 只接了 Hostower，那边又没有登记助手；或者名单还没读到
  const fresh = !!current && !opening && !nobody && !hs.id && !messages?.length && !mine.length && !run && !hs.chat && !books.turns.length;
  const off = !!person && !person.gone && !person.online && viaHo;
  const mute = nobody || !!person?.gone || (off && !hs.running) || (!!hs.id && !hs.chat && !!hs.error); // 没人能聊，或者这个话题打不开：不放一个用不了的输入框
  const twins = person?.agent && !person.bot && !person.peers.length ? (hl.agents ?? []).filter((a) => a.kind === person.agent && !a.own && !a.profile) : [];
  const twin = twins.length === 1 && !hl.agents!.some((a) => a.own && a.kind === person!.agent) ? twins[0] : undefined;

  const speaker = useMemo(() => {
    const mates = ownBots(hl.agents);
    return { kind: agent, bot, mate: (id: string) => mates.find((x) => x.profile === id)?.name || id };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [agent, bot?.profile, bot?.face, hl.agents]);
  // 未指定主智能体时走直连 Hermes，指定过的按会话原始身份核对。合并显示的同名联系人不算。
  const source = useMemo(() => {
    if (!hl.on || !hl.maker?.here || !hl.met || hl.trouble || !hl.agents?.length || group) return;
    const leads = hl.agents.filter((a) => a.lead);
    if (hs.chat) {
      const { peers, turns } = hs.chat;
      if (leads.length === 1 && peers.length === 1 && samePeer(peers[0], leads[0]) &&
        turns.some((x) => x.replies.some((r) => r.text?.includes("aleph-specialist")))) return peers[0];
    } else if (fixed && !chat.bot && agent === "hermes" && !hl.leadSet && !leads.length &&
      chat.messages.some((m) => m.role === "assistant" && m.text.includes("aleph-specialist"))) return "direct";
  }, [hl.on, hl.maker, hl.met, hl.trouble, hl.agents, hl.leadSet, group, hs.chat, fixed, chat, agent]);
  // 说过的那些：正在回答时一秒要画很多次，前面的不跟着重画
  const said = useMemo(
    () =>
      messages?.map((m, i) => {
        const old = messages[i - 1];
        const ask = i === messages.length - 1 && !running && m.role === "assistant" && !m.proactive ? messages.slice(0, i).findLast((x) => x.role === "user") : undefined;
        const recheck = ask && confirmOf(ask.text);
        const bubble = <Bubble m={m} question={old?.role === "user" && !old.draft && !old.skill ? old : undefined}
          onRetry={ask && !recheck ? () => again.current.mine(ask) : undefined} recheck={recheck} />;
        return (
          <div key={i} className="said">
            {m.role === "user" && m.at > 0 && (!old || m.at - old.at > 3600) && <time className="stamp">{stampOf(m.at)}</time>}
            {m.proactive && <ProactiveStamp at={m.at} />}
            {m.role === "assistant" && !m.proactive && m.state === "completed" && !m.error && old?.role === "user" && !old.draft && !old.skill && m.text.includes("aleph-specialist")
              ? <SpecialistReply question={old.text} text={m.text}>{bubble}</SpecialistReply> : bubble}
            {m.role === "assistant" && m.run && <DownloadSlot turn={m.run} />}
          </div>
        );
      }),
    [messages, running],
  );
  // 小葵的持续状态：等你批准 > 工具在跑 > 在出字 > 在想（刚发出、还没有任何输出）
  const live = run && run.state === "running" ? run : null;
  const mood: Mood = live && linkDown ? "wait" : live?.approval || live?.question ? "ask" : live?.stopping ? "idle" : live?.tools.some((x) => !x.done) ? "tool" : live && talking ? "talk" : first || running ? "think" : hs.asking ? "ask" : hs.running || hs.moving ? "think" : "idle";
  const problem = error ?? hs.error;

  if (boot && !connected)
    return (
      <div className="page">
        <Empty icon={MessageSquare} to="/settings/hermes" title={t("还没有连接 Agent")} hint={t("在设置里连接 Hermes、OpenClaw、Codex，或者填上 Hostower 的会话令牌，就能在这里和 Agent 对话。")} action={t("去设置")} />
      </div>
    );

  const queue = (
    <>
      {first && <UserMsg key={first.id} text={first.text} files={first.files} skill={first.skill} draft={first.draft || undefined} sending />}
      <Queue
        items={line}
        sending={mine.filter((o) => o !== first).map((o) => ({ ...o, draft: o.draft || undefined }))}
        held={viaHo ? hs.held : chat?.held}
        onBack={withdraw}
        onTell={!viaHo && agent === "hermes" && !deaf && !live?.approval ? tell : undefined} // 在等你同意时它接不了话
        onGo={async () => void (viaHo ? await hs.resume() : await lined("POST", "go"))}
      />
    </>
  );
  const noOne = <p className="ho-nobody">{hl.agents ? t("Hostower 里还没有能选的助手。先到它的“助手 → 团队”里登记一个。") : `${t("没读到 Hostower 上有哪些助手。")}${hl.trouble ?? ""}`}</p>;
  const bookLines = books.turns.map(({ id, after, request, task }) => ({
    after, node: <div className="said" key={`skill-${id}`}>
      <UserMsg text={request} files={"production" in task ? task.production.images : undefined} />
      <div className="reply">
        {"lookup" in task ? <>
          <p className="reply-note">{t("Aleph 直接检索，仅本页可见，未发送给智能体。")}</p>
          <BookProposal book={task.lookup.book} lookup={task.lookup} />
        </> : <Production request={task.production} />}
      </div>
    </div>,
  }));
  const talk = !!current && (
    <>
      <TalkHead
        p={person}
        where={person ? whereOf(person, people, hl.agents) : ""}
        now={current}
        title={fixed ? chat.title : (hs.chat?.title ?? person?.topics.find((x) => x.id === current)?.title ?? "")}
        url={hs.chat?.url}
        busy={running || hs.running || hs.moving || !!first}
        files={files?.reduce((n, x) => n + x.mine.length + x.far.length, 0) ?? 0}
        unread={unread}
        names={hl.names}
        acts={{
          back: () => go({}),
          open: (c) => go({ c }),
          fresh: () => { books.clear(); if (person) go({ w: person.key, c: "new" }); },
          find: () => setFind({ at: current, word: "" }),
          library: () => setSheet("library"),
          profile: () => setSheet("profile"),
          proactive: proactive ? () => setSheet({ proactive }) : undefined,
          rename: () => setSheet("rename"),
          remove: () => setSheet("remove"),
          merge: twin && (() => void hl.merge(twin, true).then((ok) => ok && toast.ok(merged(twin.kind)))),
        }}
      />
      <div className={group ? "thread thread-group" : "thread"} ref={thread}>
        {(opening || (nobody && !ready)) && !problem && <Loading />}
        {fresh && person && !mute && <Welcome p={person} lone={hl.leadSet === false} onPick={(text) => setSeed({ text, n: Date.now() })} />}
        {nobody && ready && noOne}
        <ChatDownloads chat={viaHo ? hs.chat?.id : chat?.agent === "hermes" ? chat.id : undefined} hostower={viaHo} active={viaHo ? hs.running || hs.moving : running} onGrow={grow}>
          <SpecialistSource source={source} topic={current} open={newBot}>
            <MadeSlot.Provider value={madeSlot}>
              <HostowerThread hs={hs} books={viaHo ? bookLines : undefined} onRetry={mute ? undefined : retryFar}>
                {viaHo && queue}
              </HostowerThread>
              <Speaker.Provider value={speaker}>
                <DraftSlot.Provider value={slotDone}>{viaHo ? said : withBooks(said, bookLines)}</DraftSlot.Provider>
                {/* 事件流还没接上时先画着“正在思考”；答完了、会话还没重新读回来时留着最后的样子：都免得闪一下空白 */}
                {(run || running) && (
                  <DraftSlot.Provider value={slotLive}>
                    <Answer m={run ?? JUST_ON} live={running} waiting={!!live?.approval || !!live?.question} />
                    {runID && <DownloadSlot turn={runID} />}
                  </DraftSlot.Provider>
                )}
                {!viaHo && queue}
              </Speaker.Provider>
            </MadeSlot.Provider>
          </SpecialistSource>
        </ChatDownloads>
        {live && <ApprovalCard key={live.approval?.id} run={live} onError={setError} grow={grow} />}
        {live && !live.approval && <QuestionCard key={live.question?.id} run={live} onError={setError} />}
        {problem && (
          <p className="form-error" role="alert">
            {problem}
          </p>
        )}
      </div>
      {find?.at === current && <FindBar key={current} root={thread} find={find} onClose={() => setFind(null)} />}
      <div className="talk-foot" aria-hidden />
      {!mute ? (
        <Composer
          id={spot ?? current}
          born={born.current}
          hint={group ? t("发到群里，输入 @ 点名") : person ? t("给 {name} 发消息", { name: person.name }) : t("给 Agent 发消息")}
          running={hs.id ? hs.running || hs.moving : running || passing} // 两条之间“停下”留着、先不能点，不闪一下
          stopping={hs.id ? hs.stopping || !hs.running : !!run?.stopping}
          wait={hs.id ? !hs.chat : !!current && current !== "new" && !fixed && !error}
          agent={agent}
          group={group}
          members={members}
          remote={viaHo ? <>{hs.ready && <HostowerTools choices={hs.choices} pick={hs.pick} onPick={hs.setPick} canWrite={hs.canWrite} write={hs.write} onWrite={hs.setWrite} />}</> : undefined}
          pick={pick}
          options={options}
          onPick={setPick}
          recipient={person?.name}
          onSend={async (text, files, skill) => {
            if (group) skill = undefined;
            // 只处理这次发送。书架和网页检索留在当前页，分工只展示候选，选中的素材才会写进需求。
            if (skill?.id === "ebook-library" || skill?.id === "aleph-production") {
              near.current = true;
              const task = skill.id === "ebook-library" ? { lookup: skill.lookup } : {
                production: {
                  brief: text, platforms: skill.platforms, images: files,
                  choices: viaHo ? recentMaterials(undefined, hs.chat?.turns) : recentMaterials(messages),
                  lead: viaHo ? undefined : { kind: agent, profile: bot?.profile ?? "" },
                },
              };
              books.append(text, task, (viaHo ? hs.chat?.turns : messages)?.length ?? 0);
              return "";
            }
            if (skill && !viaHo) {
              return sendText(text, files, skill.id === "custom"
                ? { id: skill.saved.id, revision: skill.saved.revision }
                : { id: skill.id });
            }
            if (skill?.id === "aleph-skill-creator") text = creatorPrompt(skill.request, hosts);
            else if (skill?.id === "custom") {
              text = [t("请按以下技能协助我。只使用已有权限，不要索取凭据。涉及写入或对外操作时，先向我确认。"),
                skill.saved.instructions, "", t("我的需求"), text].join("\n");
            } else if (skill) text = contentPrompt(skill.platform, text);
            if (viaHo && length(text) > MAX_TEXT) {
              toast.error(t("一条消息最多 {n} 字", { n: MAX_TEXT }));
              return spot ?? current;
            }
            return viaHo ? sendHo(text, members && mentioned(text, members)?.map((m) => m.peer)) : sendText(text, files);
          }}
          onStop={hs.id ? ((hs.running ? hs.chat?.mine : hs.moving) ? hs.stop : undefined) : stop}
          seed={seed}
          stage={sunnyOn ? <Companion mood={mood} cue={cue} tool={live?.tools.findLast((x) => !x.done)?.tool} ctx={{ idle: !first && !runID && !hs.running && !hs.moving && !linkDown && !problem && (fresh || !!chat || !!hs.chat), fresh, runId: runID ?? (hs.running && hs.chat ? `${hs.chat.id}#${hs.chat.turns.length}` : null) }} /> : undefined}
        />
      ) : (
        (person?.gone || off) && (
          <p className="talk-mute">
            {off ? (
              t("{name} 现在不在线，等它上线再接着聊。", { name: person!.name })
            ) : person!.agent && !person!.bot ? (
              <>
                {t("它现在没有连在 Aleph 上，只能看以前聊过的。")} <Link to={`/settings/${person!.agent}`}>{t("去设置")}</Link>
              </>
            ) : person!.apart ? (
              <>
                {t("它在的那个 Hermes 和 Hostower 里的合并关掉了，打开以后才能接着聊。")} <Link to="/settings/hermes">{t("去设置")}</Link>
              </>
            ) : group ? (
              t("群里有智能体已经删掉了，只能看以前聊过的。")
            ) : (
              t("它已经删掉了，只能看以前聊过的。")
            )}
          </p>
        )
      )}
    </>
  );

  const canGroup = people.filter((p) => p.peers.length === 1 && !p.gone && p.online).length > 1;
  return (
    <div className={`page agent ${inChat ? "agent-in" : ""} ${current && !mute && sunnyOn && sunnyHome ? "agent-sunny" : ""}`}>
      <aside className="agent-side">
        <h1 className="agent-title">Agent</h1>
        {error && !list && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <PeopleList
          people={listable ? people : NO_ONE}
          now={person?.key ?? ""}
          ready={ready}
          ho={hl}
          own={own}
          unread={unread}
          onOpen={openPerson}
          onHit={openHit}
          onBot={hl.maker ? () => (hl.maker!.here ? newBot() : void window.open(hl.maker!.url, "_blank", "noopener")) : undefined}
          onGroup={canGroup ? () => setSheet("group") : undefined}
        />
      </aside>
      <section className="agent-main" aria-label={t("对话")}>
        {make ? (
          <NewBot key={review ? "specialist" : shown.nth} at={making} agents={hl.agents} proposal={review?.item}
            onAt={(p) => setParams({ make: `${p.host}/${p.profile}` }, { replace: true })} onDone={setArrive}
            onClose={() => go(review ? { c: review.topic } : {})} />
        ) : (
          talk || (
            <div className="agent-pick">{ready && !people.length ? noOne : <Loading />}</div>
          )
        )}
      </section>
      {sheet === "group" && (
        <GroupSheet
          people={people}
          onClose={() => setSheet(null)}
          onName={hl.names ? hl.nameGroup : undefined}
          onStart={(picked) => {
            setSheet(null);
            go({ w: newGroup(picked), c: "new" });
          }}
        />
      )}
      {sheet === "profile" && person && <ProfileSheet key={person.key} p={person} onName={hl.names ? hl.nameGroup : undefined} onEdit={hl.canEdit && !person.gone ? () => setSheet("edit") : undefined} onClose={() => setSheet(null)} />}
      {person && proactive && typeof sheet === "object" && sheet?.proactive === proactive && (
        <ProactiveSheet
          key={proactive}
          p={person}
          path={proactive}
          onClose={() => setSheet(null)}
          onNew={() => {
            setSheet(null);
            go({ w: person.key, c: "new" });
          }}
        />
      )}
      {editing && <EditBot key={jobKey(editing)} card={editing} onDone={edited} onClose={() => setSheet(null)} />}
      {sheet === "library" && person && (
        <LibrarySheet
          p={person}
          list={person.topics.length || !ready ? files : []}
          onClose={() => setSheet(null)}
          onOpen={(c) => {
            setSheet(null);
            if (c !== current) go({ c });
          }}
        />
      )}
      {sheet === "rename" && hs.chat && <ChatSheet chat={hs.chat} far what="rename" onRenamed={hs.renamed} onClose={() => setSheet(null)} />}
      {(sheet === "rename" || sheet === "remove") && fixed && <ChatSheet key={sheet + chat.id} chat={chat} what={sheet} onRenamed={(x) => renamed(chat.id, x)} onRemoved={() => removed(chat.id)} onClose={() => setSheet(null)} />}
    </div>
  );
}
