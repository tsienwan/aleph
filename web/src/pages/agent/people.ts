import { useEffect, useMemo, useState } from "react";
import type { AgentKind, Bot, ChatSummary, HoAgent, HoBrief, Peer } from "../../api";
import { t } from "../../i18n";
import { anyOnline, botKey, botState, firstSeen, groupKey, hoKey, hostName, houses, isGroup, keyOf, linkKey, peerKey, plainLine, samePeer, seeTopics } from "./hochat";
import type { Seen } from "./hochat";
import { AGENT_NAMES, kindName, nthOf, ownBots, ownName, peerName, toBot, twinOf } from "./names";

// 会话页按“和谁聊”排：一个 Agent、一个智能体是一行，几个一起聊过就是一个群；和同一个人的几个会话是几个话题。
// Aleph 自己的会话和 Hostower 那边的归在一起：同一个人不管从哪边聊的，都在他名下。

export interface Topic {
  id: string; // 网址里 ?c= 的值
  title: string;
  at: number; // 秒
  last: string;
  busy: boolean;
  wait: boolean; // 在等你批准
  bad: boolean;
}

export interface Person {
  key: string; // 见 hochat.ts 的 keyOf
  agent?: AgentKind; // 直接连在 Aleph 上的；没有就是经 Hostower 聊
  bot?: Bot; // 直接连着的那个 Hermes 里的智能体
  peers: Peer[]; // 在 Hostower 里是谁；直接连着、那边又没有登记的是空的
  cards: HoAgent[]; // 现在还在的
  name: string;
  duty: string;
  members?: string; // 起过名字的群：成员都叫什么
  lead: boolean; // 主 Agent：Hostower 里指定的那个，没有就是直接连着的 Hermes
  gone: boolean; // 已经删掉了，只能看
  apart?: boolean; // gone 的一种：其实还在，只是和 Hostower 里的合并关掉了
  online: boolean;
  bare?: boolean; // 建过智能体的 Hermes 自己，没聊过、也不是主 Agent：平时找的是里面的智能体，列表里不单独占一行，搜得到
  topics: Topic[]; // 新的在前
}

const topicOf = (c: ChatSummary): Topic => ({ id: c.id, title: c.title || t("新对话"), at: c.updated, last: c.last ?? "", busy: c.running, wait: false, bad: !!c.bad });
const farTopic = (c: HoBrief): Topic => ({ id: hoKey(c.id), title: c.title || t("新对话"), at: Date.parse(c.at) / 1000 || 0, last: plainLine(c.last ?? ""), busy: c.open.length > 0, wait: c.waiting, bad: c.bad });

// peopleOf：leader 是主 Agent 的那一行（见 leadKey），还不知道是谁时是空的。
export function peopleOf(own: AgentKind[], agents: HoAgent[] | null, list: ChatSummary[], far: HoBrief[], groups: Record<string, string>, leader: string): Person[] {
  const m = new Map<string, Person>();
  const put = (p: Omit<Person, "topics" | "lead" | "gone" | "online"> & Partial<Person>) => {
    const full: Person = { lead: false, gone: false, online: true, topics: [], ...p };
    m.set(p.key, full);
    return full;
  };
  for (const a of own) {
    const twin = twinOf(a, agents);
    put({ key: a, agent: a, peers: twin ? [twin] : [], cards: twin ? [twin] : [], name: ownName(a, agents), duty: twin?.duty ?? "" });
  }
  const mine = own.includes("hermes") ? ownBots(agents) : [];
  for (const a of mine) put({ key: botKey(a.profile!), agent: "hermes", bot: toBot(a), peers: [a], cards: [a], name: a.name || a.profile!, duty: a.duty, online: a.online });
  // 别的主机上的：先是智能体，再是助手
  for (const a of [...(agents ?? [])].sort((x, y) => Number(!!y.profile) - Number(!!x.profile))) {
    const key = keyOf([a], agents, own);
    if (!m.has(key)) put({ key, peers: [a], cards: [a], name: peerName(a, agents), duty: a.duty, online: a.online });
  }
  for (const c of list) {
    const kind = c.agent ?? "hermes";
    const key = c.bot ? botKey(c.bot.profile) : kind;
    // 名单里没有它了：智能体删掉了、和 Hostower 里的合并关掉了，或者这种 Agent 现在没连着
    const bot = c.bot && botState(c.bot.profile, agents);
    const p = m.get(key) ?? put({ key, agent: kind, bot: c.bot, peers: [], cards: [], name: c.bot?.name || AGENT_NAMES[kind], duty: "", gone: bot ? bot !== "own" : !own.includes(kind), apart: bot === "apart" });
    p.topics.push(topicOf(c));
  }
  for (const c of far) {
    const key = keyOf(c.peers, agents, own);
    let p = m.get(key);
    if (!p) {
      const cards = c.peers.map((x) => agents?.find((a) => samePeer(a, x)));
      p = put({
        key,
        peers: c.peers,
        cards: cards.filter((x) => !!x),
        ...groupName(c.peers, c.peers.map((x) => peerName(x, agents)), groups),
        duty: "",
        gone: !!agents && c.peers.some((x, i) => x.profile && !cards[i]),
        online: anyOnline(c.peers, agents),
      });
    }
    p.topics.push(farTopic(c));
  }
  const lead = m.get(leader);
  if (lead) lead.lead = true;
  for (const p of m.values()) p.topics.sort((a, b) => b.at - a.at);
  for (const p of m.values()) p.bare = isBare(p, mine.length > 0, agents);
  // 主 Agent 一直在最前面；别的聊过的按最近排，没聊过的保持原来的先后
  return [...m.values()].sort((a, b) => Number(b.lead) - Number(a.lead) || (b.topics[0]?.at ?? 0) - (a.topics[0]?.at ?? 0) || Number(!!a.bare) - Number(!!b.bare));
}

// isBare：mine 是直接连着的 Hermes 里有没有智能体。
function isBare(p: Person, mine: boolean, agents: HoAgent[] | null): boolean {
  if (p.lead || p.gone || p.topics.length || p.bot) return false;
  if (p.agent) return p.agent === "hermes" && mine;
  return p.peers.length === 1 && houses(p.peers[0], agents);
}

// groupName：群起过名字的用名字，没起过的写成员。
function groupName(peers: Peer[], names: string[], groups: Record<string, string>): { name: string; members?: string } {
  const own = groups[peers.map(linkKey).sort().join("+")];
  const all = names.join(t("、"));
  return own ? { name: own, members: all } : { name: all };
}

// groupOf 是还没聊过的群：按编号里的成员拼出来，有成员不在了就没有这个群。
export function groupOf(key: string, people: Person[], groups: Record<string, string>): Person | undefined {
  if (!isGroup(key)) return undefined;
  const list = key.slice(2).split("+").map((x) => people.find((p) => p.peers.length === 1 && peerKey(p.peers[0]) === x));
  if (list.length < 2 || list.some((p) => !p)) return undefined;
  const all = list as Person[];
  const peers = all.map((p) => p.peers[0]);
  return { key, peers, cards: all.flatMap((p) => p.cards), ...groupName(peers, all.map((p) => p.name), groups), duty: "", lead: false, gone: false, online: all.some((p) => p.online), topics: [] };
}
export const newGroup = (list: Person[]) => groupKey(list.map((p) => p.peers[0]));

// goneText 说不能再聊的那个现在怎样：智能体是删掉了；直接连着的、合并关掉了的是没有连接。
export const goneText = (p: Person) => ((p.peers.length || p.bot) && !p.apart ? t("已删除") : t("没有连接"));

// intro 是名字下面的一句：它负责什么，没写就说是哪一种；名字里已经看得出来就是空的。
// 从哪边连的、在哪台主机不写在这里，“查看资料”里有；重名时才用 whereOf 写出主机。
export function intro(p: Person): string {
  if (p.duty) return p.duty;
  if (p.peers.length > 1) return p.members ?? t("{n} 个成员", { n: p.peers.length });
  const one = p.peers[0];
  const kind = p.bot || one?.profile ? t("智能体") : p.agent ? AGENT_NAMES[p.agent] : one ? kindName(one.kind) : "";
  return p.name === kind ? "" : kind;
}

// whereOf 只在名单里有重名的时候才有：在哪台主机，同一台上还重名的再写第几个。直接连着的那个不写，别的写了就分得清。
export function whereOf(p: Person, people: Person[], agents: HoAgent[] | null): string {
  if (p.peers.length !== 1 || (p.agent && !p.bot) || !people.some((x) => x.key !== p.key && x.name === p.name)) return "";
  return hostName(p.peers[0], agents) + nthOf(p.peers[0], agents ?? [], agents);
}

// ---------- 时间 ----------

const lang = () => document.documentElement.lang || undefined;
const days = (sec: number) => Math.round((new Date().setHours(0, 0, 0, 0) - new Date(sec * 1000).setHours(0, 0, 0, 0)) / 86_400_000);
const clock = (sec: number) => new Intl.DateTimeFormat(lang(), { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(sec * 1000);

// shortTime：今天写几点，昨天写昨天，一周内写星期几，更早写日期。
export function shortTime(sec: number): string {
  if (!sec || sec < 1e9) return "";
  const n = days(sec);
  if (n <= 0) return clock(sec);
  if (n === 1) return new Intl.RelativeTimeFormat(lang(), { numeric: "auto" }).format(-1, "day");
  const d = new Date(sec * 1000);
  if (n < 7) return new Intl.DateTimeFormat(lang(), { weekday: "short" }).format(d);
  return new Intl.DateTimeFormat(lang(), { month: "numeric", day: "numeric", year: d.getFullYear() === new Date().getFullYear() ? undefined : "numeric" }).format(d);
}
// stampOf 是对话中间的时间：不是今天的前面加上哪天。
export const stampOf = (sec: number) => (days(sec) <= 0 ? clock(sec) : `${shortTime(sec)} ${clock(sec)}`);
// dayTime 单独看也说得清是哪天几点：今天 20:16、昨天 20:16、12/3 20:16。
export const dayTime = (sec: number) => (!sec ? "" : days(sec) <= 0 ? `${new Intl.RelativeTimeFormat(lang(), { numeric: "auto" }).format(0, "day")} ${clock(sec)}` : stampOf(sec));

// ---------- 未读 ----------

// 每个话题看到哪里记在这台设备上：最后一次的时间，加上答完了没有。怎么算见 hochat.ts 的 seeTopics。
const READ = "aleph.chat.read";
const markOf = (x: Topic) => `${Math.floor(x.at)}${x.busy ? "…" : ""}`;
function readMap(): Seen | null {
  try {
    return JSON.parse(localStorage.getItem(READ) ?? "null") as Seen | null;
  } catch {
    return null;
  }
}

// ready 是两边的会话都读到了（读不到不算）：没读全就记的话，后来的那一半会全算没看过。far 是在用 Hostower。
export function useUnread(people: Person[], ready: boolean, far: boolean, viewing: string | null): (x: Topic) => boolean {
  const [map, setMap] = useState(readMap);
  const [front, setFront] = useState(() => document.visibilityState === "visible");
  const topics = useMemo(() => people.flatMap((p) => p.topics), [people]);
  useEffect(() => {
    const f = () => setFront(document.visibilityState === "visible");
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);
  useEffect(() => {
    if (!ready) return;
    const old = map ?? {};
    const next = seeTopics(map, topics.map((x) => ({ id: x.id, mark: markOf(x) })), far, front ? viewing : null);
    if (map && Object.keys(next).length === Object.keys(old).length && Object.entries(next).every(([k, v]) => old[k] === v)) return;
    localStorage.setItem(READ, JSON.stringify(next));
    setMap(next);
  }, [topics, ready, far, viewing, front, map]);
  return (x) => !firstSeen(map, x.id) && x.id !== viewing && !x.busy && map![x.id] !== markOf(x);
}
