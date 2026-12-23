import { ChevronLeft, FilePenLine, MessageSquare } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { get, send, useBoot } from "../api";
import type { AgentKind, Attachment, Bot, Chat, ChatMessage, ChatSummary, ModelOptions, ModelPick, Peer } from "../api";
import { Companion } from "../companion/Companion";
import { usePref } from "../companion/prefs";
import type { Cue, Mood } from "../companion/sunny";
import { DraftCard } from "../components/DraftCard";
import { Loading } from "../components/Loading";
import { DraftSlot } from "../components/Markdown";
import { Empty } from "../components/ui";
import { parseDraft } from "../draft";
import type { Platform } from "../draft";
import { haptic } from "../haptics";
import { netBack } from "../net";
import { t } from "../i18n";
import { ChatHead, ChatList } from "./agent/ChatList";
import { Composer, Welcome } from "./agent/Composer";
import { hoID, samePeer } from "./agent/hochat";
import { HostowerHead, HostowerThread } from "./agent/HostowerThread";
import { HostowerTools, WhoMenu } from "./agent/HostowerTools";
import { MadeSlot, useMade } from "./agent/Made";
import { Answer, ApprovalCard, BotSlot, Bubble, QuestionCard, UserMsg } from "./agent/Messages";
import { botNow, ownBots, ownName, peerName, toBot } from "./agent/names";
import { useHostower } from "./agent/useHostower";
import { useRun } from "./agent/useRun";

// 和 Agent 聊天：直接连在 Aleph 上的 Hermes、OpenClaw、Codex，还有经 Hostower 聊的各台主机上的助手（?c=h.编号，见 useHostower）。
// 手机上会话列表和对话是两屏（?c=会话编号 进入对话，?c=new 是新对话），电脑上左右两栏。
// 回答由 Aleph 的后端从 Hermes 读，页面订阅后端的事件流；切到后台再回来会重新订阅，接着显示。
// Agent 的回答、思考过程、工具的预览和审批内容都来自远端：Markdown 组件只生成元素，其余按纯文本显示。

const AGENT_KEY = "aleph.chat.agent";
const BOT_KEY = "aleph.chat.bot"; // 新对话选的是 Hermes 里的哪个智能体（编号）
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
  const [list, setList] = useState<ChatSummary[] | null>(null);
  const [chat, setChat] = useState<Chat | null>(null);
  const [runID, setRunID] = useState<string | null>(null);
  const [pending, setPending] = useState<{ text: string; files: Attachment[] } | null>(null); // 刚发出、还没出现在记录里的那条
  const [error, setError] = useState<string | null>(null);
  const agents = (["hermes", "openclaw", "codex"] as AgentKind[]).filter((a) => boot?.services?.[a]);
  const hs = useHostower(!!boot?.services?.hostower_chats, agents.length === 0, current, (key) => setParams({ c: key }, { replace: true }));
  const connected = agents.length > 0 || hs.on;
  const [newAgent, setNewAgent] = useState<AgentKind>(() => (localStorage.getItem(AGENT_KEY) as AgentKind) || "hermes");
  // 已有的对话固定用它开始时的 Agent；新对话用选的那个（没连上就换成连上的第一个）。
  const fixed = !!chat && chat.id === current;
  const agent: AgentKind = fixed ? (chat.agent ?? "hermes") : agents.includes(newAgent) ? newAgent : (agents[0] ?? "hermes");
  const [newBot, setNewBot] = useState(() => localStorage.getItem(BOT_KEY) ?? "");
  const bots = agents.includes("hermes") ? ownBots(hs.agents) : [];
  const picked = bots.find((x) => x.profile === newBot && x.online);
  const bot: Bot | undefined = fixed ? chat.bot && botNow(chat.bot, hs.agents) : agent === "hermes" && picked ? toBot(picked) : undefined;
  const slot = slotOf(agent, bot);
  const [optionsOf, setOptionsOf] = useState<Record<string, ModelOptions>>({});
  const options = optionsOf[slot] ?? null;
  const [picks, setPicks] = useState<Record<string, ModelPick>>({});
  const [seed, setSeed] = useState<{ text: string; n: number } | null>(null);
  const [draft, setDraft] = useState<Platform | "">("");
  const ownNav = useRef(false); // 新对话发出第一条后换到它的编号：这不算换对话，草稿开关不复位
  const pick = picks[slot] ?? savedPick(slot);

  const setPick = (p: ModelPick) => {
    setPicks((x) => ({ ...x, [slot]: p }));
    localStorage.setItem(pickKey(slot), JSON.stringify(p));
  };
  const choosePeer = (p: Peer | null) => {
    setError(null); // 上一个发不出去的报错和换的这个无关
    hs.setPeer(p);
  };
  const chooseAgent = (a: AgentKind, b?: Bot) => {
    choosePeer(null);
    setNewAgent(a);
    localStorage.setItem(AGENT_KEY, a);
    setNewBot(b?.profile ?? "");
    localStorage.setItem(BOT_KEY, b?.profile ?? "");
  };

  const loadList = useCallback(() => {
    get<{ chats: ChatSummary[] }>("/chats").then(
      (d) => setList(d.chats),
      (e: Error) => setError(e.message),
    );
  }, []);

  const loadChat = useCallback((id: string) => {
    get<{ chat: Chat; run: string }>(`/chats/${encodeURIComponent(id)}`).then(
      (d) => {
        setChat(d.chat);
        setRunID(d.run || null);
        setPending(null);
      },
      (e: Error) => setError(e.message),
    );
  }, []);

  useEffect(() => {
    if (connected) loadList();
  }, [connected, loadList]);

  // 断网以后又连上：列表和开着的会话都重新读一遍
  useEffect(() => {
    const again = () => {
      if (connected) loadList();
      if (current && current !== "new" && !hoID(current)) loadChat(current);
    };
    window.addEventListener(netBack, again);
    return () => window.removeEventListener(netBack, again);
  }, [connected, current, loadList, loadChat]);

  const agentOn = agents.includes(agent);
  useEffect(() => {
    if (!agentOn || optionsOf[slot]) return;
    const done = (o: ModelOptions) => setOptionsOf((x) => ({ ...x, [slot]: o }));
    get<ModelOptions>(`/chats/models?agent=${agent}${bot ? `&bot=${encodeURIComponent(bot.profile)}` : ""}`).then(done, () => done({ providers: [], efforts: agent === "hermes" ? ["none", "low", "medium", "high", "xhigh", "max"] : [] }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slot, agentOn]);

  useEffect(() => {
    setError(null);
    if (ownNav.current) ownNav.current = false;
    else setDraft("");
    if (!current || current === "new" || hoID(current)) {
      setChat(null);
      setRunID(null);
      setPending(null);
      return;
    }
    if (chat?.id !== current) loadChat(current);
    // 只在换会话时读；同一个会话的更新由回答结束时触发。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current, loadChat]);

  // 打开一个会话时，沿用它上次选的模型。
  const chatID = chat?.id;
  useEffect(() => {
    if (chat?.model && (chat.model.model || chat.model.effort)) setPicks((x) => ({ ...x, [slotOf(chat.agent ?? "hermes", chat.bot)]: chat.model as ModelPick }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chatID]);

  const peer = hs.peer; // 新对话选的是 Hostower 上的哪个助手
  const viaHo = !!hs.id || (current === "new" && !!peer);
  // 新对话选的是智能体：开场放它的头像和它负责什么
  const chosen = viaHo ? hs.agents?.find((a) => a.profile && peer && samePeer(a, peer)) : bot && picked;
  const hello = chosen && { face: chosen.face, duty: chosen.duty };

  // 小葵的反应：一轮回答结束时按结果演一下（只演这一页上看着它结束的那一轮）
  const [cue, setCue] = useState<{ c: Cue; n: number; secs?: number } | null>(null);
  const watched = useRef<{ id: string; at: number } | null>(null);
  const sunnyOn = usePref("show");
  const [talking, setTalking] = useState(false); // 最近一小会儿里回答的字还在往外冒

  const [run, linkDown] = useRun(runID, () => {
    if (current && current !== "new") loadChat(current);
    loadList();
  });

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
  // 列表里删掉的正好是开着的那个，就回到没选会话的样子
  const removed = (id: string) => {
    setList((l) => l && l.filter((x) => x.id !== id));
    if (id === current) setParams({});
  };

  // 新内容出来时，如果本来就在底部附近，跟着滚到整页最底下，最后几行才不会被输入框挡住。
  const near = useRef(true);
  useEffect(() => {
    const onScroll = () => {
      near.current = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 240;
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);
  useEffect(() => {
    // 会话列表不滚；iPhone 从主屏幕打开时页面总比 innerHeight 高一截，没有内容也硬滚会让画面和点按的位置错开
    if (near.current && (chat || pending || run || hs.chat || hs.sending !== null)) window.scrollTo({ top: document.documentElement.scrollHeight });
  }, [chat, run?.text, run?.think, run?.tools.length, run?.approval, run?.question, pending, hs.chat, hs.sending]);

  // 回答里的图片取来以后会变高：本来在底部就跟着往下滚
  const grow = useCallback(() => {
    if (near.current) window.scrollTo({ top: document.documentElement.scrollHeight });
  }, []);
  const madeSlot = useMemo(() => ({ fetch: fetchMade, grow }), [fetchMade, grow]);

  const go = (id: string) => {
    haptic("tap");
    setParams(id ? { c: id } : {});
    if (window.scrollY > 0) window.scrollTo({ top: 0 });
  };

  const sendText = async (text: string, files: Attachment[]) => {
    setError(null);
    setPending({ text, files });
    near.current = true;
    const mine: ChatMessage = { role: "user", text, files, at: 0, draft: draft || undefined };
    try {
      const r = await send<{ chat: string; run: string }>("POST", "/chats/send", {
        chat: current && current !== "new" ? current : "",
        agent,
        bot,
        text,
        files: files.map((f) => f.id),
        model: pick,
        draft,
      });
      if (r.chat !== current) {
        setChat({ id: r.chat, agent, bot, title: text || files[0]?.name || "", created: 0, updated: 0, model: pick, messages: [mine] });
        ownNav.current = true;
        setParams({ c: r.chat }, { replace: true });
      } else {
        setChat((c) => (c ? { ...c, messages: [...c.messages, mine] } : c));
      }
      setPending(null);
      setRunID(r.run);
      loadList();
      return true;
    } catch (e) {
      setPending(null);
      setError((e as Error).message);
      setCue({ c: "failed", n: Date.now() });
      return false;
    }
  };

  const sendHo = (text: string) => {
    near.current = true;
    return hs.send(text);
  };

  const stop = async () => {
    if (!runID) return;
    haptic("tap");
    try {
      await send("POST", `/chats/runs/${encodeURIComponent(runID)}/stop`);
    } catch (e) {
      setError((e as Error).message);
    }
  };

  // draft 代码块画成草稿卡片；正在写的那一条先不让存，等写完
  const slotFor = (live: boolean) => (text: string) => {
    const d = parseDraft(text);
    return d ? <DraftCard draft={d} chat={chat?.id ?? null} live={live} /> : null;
  };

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

  const inChat = !!current;
  const running = !!runID && (!run || run.state === "running");
  const messages = chat?.messages ?? [];
  const opening = inChat && current !== "new" && (hs.id ? !hs.chat : chat?.id !== current && !pending); // 点开了一个会话，内容还没取回来
  const nobody = current === "new" && agents.length === 0 && !peer; // 只接了 Hostower，那边又没有在线的助手
  const fresh = inChat && !opening && !nobody && !hs.id && messages.length === 0 && !pending && !run && hs.sending === null;
  const mute = nobody || (!!hs.id && !hs.chat && !!hs.error); // 没人能聊，或者这个会话打不开：不放一个用不了的输入框
  // 小葵的持续状态：等你批准 > 工具在跑 > 在出字 > 在想（刚发出、还没有任何输出）
  const live = run && run.state === "running" ? run : null;
  const mood: Mood = live && linkDown ? "wait" : live?.approval || live?.question ? "ask" : live?.stopping ? "idle" : live?.tools.some((x) => !x.done) ? "tool" : live && talking ? "talk" : pending || live ? "think" : hs.asking ? "ask" : hs.running || hs.sending !== null ? "think" : "idle";
  const problem = error ?? hs.error;

  if (boot && !connected)
    return (
      <div className="page">
        <Empty icon={MessageSquare} to="/settings/hermes" title={t("还没有连接 Agent")} hint={t("在设置里连接 Hermes、OpenClaw、Codex，或者填上 Hostower 的会话令牌，就能在这里和 Agent 对话。")} action={t("去设置")} />
      </div>
    );

  return (
    <div className={`page agent ${inChat ? "agent-in" : ""} ${inChat && sunnyOn ? "agent-sunny" : ""}`}>
      <aside className="agent-side">
        <div className="agent-side-head">
          <h1 className="agent-title">Agent</h1>
          <Link to="/drafts" className="pill-btn pill-soft agent-drafts">
            <FilePenLine size={16} aria-hidden /> {t("草稿")}
          </Link>
        </div>
        {error && !list ? (
          <p className="form-error" role="alert">
            {error}
          </p>
        ) : (
          <ChatList list={list} hs={hs} current={current} onPick={go} onRenamed={renamed} onRemoved={removed} />
        )}
      </aside>
      <section className={fresh ? "agent-main agent-fresh" : "agent-main"} aria-label={t("对话")}>
        {inChat ? (
          <>
            <header className="agent-head">
              <button type="button" className="icon-btn agent-back" aria-label={t("返回")} onClick={() => go("")}>
                <ChevronLeft size={22} aria-hidden />
              </button>
              {hs.id ? <HostowerHead key={current} hs={hs} /> : <ChatHead key={current} chat={chat && chat.id === current ? chat : null} onRenamed={renamed} onRemoved={removed} />}
            </header>
            <div className="thread">
              {(opening || (nobody && !hs.agents && !hs.trouble)) && !problem && <Loading />}
              {fresh && <Welcome agent={viaHo && peer ? peerName(peer, hs.agents) : bot ? bot.name : ownName(agent, hs.agents)} bot={hello} remote={viaHo} onPick={(text) => setSeed({ text, n: Date.now() })} />}
              {nobody && (hs.agents || hs.trouble) && <p className="ho-nobody">{hs.agents ? (hs.agents.length ? t("Hostower 上没有在线的助手，现在开不了新对话。") : t("Hostower 里还没有能选的助手。先到它的“Agent 协作 → 助手团队”里登记一个。")) : `${t("没读到 Hostower 上有哪些助手。")}${hs.trouble}`}</p>}
              <HostowerThread hs={hs} />
              <BotSlot.Provider value={bot}>
                <DraftSlot.Provider value={slotFor(false)}>
                  <MadeSlot.Provider value={madeSlot}>
                    {messages.map((m, i) => (
                      <Bubble key={i} m={m} />
                    ))}
                  </MadeSlot.Provider>
                </DraftSlot.Provider>
              </BotSlot.Provider>
              {pending && <UserMsg text={pending.text} files={pending.files} draft={draft || undefined} sending />}
              {run && run.state === "running" && (
                <BotSlot.Provider value={bot}>
                  <DraftSlot.Provider value={slotFor(true)}>
                    <Answer m={run} live waiting={!!run.approval || !!run.question} />
                  </DraftSlot.Provider>
                </BotSlot.Provider>
              )}
              {run && run.state === "running" && <ApprovalCard key={run.approval?.id} run={run} onError={setError} />}
              {run && run.state === "running" && !run.approval && <QuestionCard key={run.question?.id} run={run} onError={setError} />}
              {problem && (
                <p className="form-error" role="alert">
                  {problem}
                </p>
              )}
            </div>
            {!mute && (
              <Composer
                running={hs.id ? hs.running : running}
                stopping={hs.id ? hs.stopping : !!run?.stopping}
                agent={agent}
                who={current === "new" && <WhoMenu own={agents} agent={agent} bot={bot} hs={hs} peer={peer} onAgent={chooseAgent} onPeer={choosePeer} />}
                remote={viaHo ? <HostowerTools choices={hs.choices} pick={hs.pick} onPick={hs.setPick} canWrite={hs.canWrite} write={hs.write} onWrite={hs.setWrite} /> : undefined}
                pick={pick}
                options={options}
                onPick={setPick}
                onSend={viaHo ? sendHo : sendText}
                onStop={hs.id ? (hs.chat?.mine ? hs.stop : undefined) : stop}
                seed={seed}
                draft={draft}
                onDraft={setDraft}
                stage={sunnyOn ? <Companion mood={mood} cue={cue} tool={live?.tools.findLast((x) => !x.done)?.tool} ctx={{ idle: !pending && !runID && !hs.running && hs.sending === null && !linkDown && !problem && (fresh || !!chat || !!hs.chat), fresh, runId: runID ?? (hs.running && hs.chat ? `${hs.chat.id}#${hs.chat.turns.length}` : null) }} /> : undefined}
              />
            )}
          </>
        ) : (
          <div className="agent-pick">
            <MessageSquare size={34} strokeWidth={1.5} aria-hidden />
            <p>{t("选一个对话，或者开始新对话。")}</p>
          </div>
        )}
      </section>
    </div>
  );
}
