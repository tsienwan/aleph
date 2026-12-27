import type { ReactNode } from "react";
import type { AgentKind, HoAgent, HoChat, HoModels, HoSwitch, ModelPick, Peer } from "../../api";
import type { Person } from "./people";

// 会话页里只算不画的部分；构建时用 scripts/hochat-check.ts 检查。

// 网址里 ?c=h.<编号> 是 Hostower 的会话，别的是 Aleph 自己的。
export const hoID = (c: string | null): string | null => (c?.startsWith("h.") ? c.slice(2) : null);
export const hoKey = (id: string) => `h.${id}`;

// 只有直连 Hermes 才能请求同步删除。缺少核对标记时也要让后端拒绝，不能悄悄退成只删本地。
export function hermesDeleteOption(chat: { agent?: string; hermes_target?: string }, far = false): string | null {
  if (far || (chat.agent ?? "hermes") !== "hermes") return null;
  return `?hermes=${encodeURIComponent(chat.hermes_target ?? "")}`;
}

// 选的助手记成“主机/种类”，智能体后面再接“#编号”；主机名里可能有 /，从最后一个分开。
export const peerKey = (p: Peer) => `${p.host}/${p.kind}${p.profile ? `#${p.profile}` : ""}`;
export const samePeer = (a: Peer, b: Peer) => a.host === b.host && a.kind === b.kind && (a.profile ?? "") === (b.profile ?? "");
export function parsePeer(s: string | null): Peer | null {
  const i = s ? s.lastIndexOf("/") : -1;
  if (!s || i <= 0 || i === s.length - 1) return null;
  const [kind, profile] = s.slice(i + 1).split("#");
  return kind ? { host: s.slice(0, i), kind, ...(profile && { profile }) } : null;
}
// hostName 是一台主机给人看的名字：在 Hostower 起过别名就是别名，没有就是真名。认主机、发请求用的都是 p.host。
// 回复、文件里的都没带别名，所以先照 known（助手名单）里同一台主机的写；那里没有这台时看它自己带着的。
export const hostName = (p: Peer, known: Peer[] | null) => (known?.find((x) => x.host === p.host) ?? p).alias || p.host;
// peerQuery 是地址里指明是哪个助手的几个参数。
export const peerQuery = (p: Peer) => ({ host: p.host, kind: p.kind, ...(p.profile && { profile: p.profile }) });

// 合并只表示一起展示。经 Hostower 聊过的同名助手可能在同一主机的另一实例，
// 不能把它的话题转成直连授权。合并后只从实际的直连话题进入，交给后端核对。
// 经 Hostower 时保留主机真名与智能体编号，不能用别名、显示名或单独的编号代替。
export function proactivePath(p: Pick<Person, "agent" | "bot" | "peers" | "gone"> | undefined, current: string | null): string | undefined {
  if (!p || !current || p.gone || p.peers.length > 1) return;
  if (p.agent === "hermes") {
    if (hoID(current) !== null || (current === "new" && p.peers.length)) return;
    const id: Record<string, string> = current !== "new" ? { chat: current } : { bot: p.bot?.profile ?? "" };
    return "/proactive?" + new URLSearchParams(id);
  }
  const peer = p.peers[0];
  if (!p.agent && peer?.kind === "hermes" && peer.host)
    return "/proactive?" + new URLSearchParams(peerQuery(peer));
}

export const MAX_TEXT = 4000; // Hostower 一条消息最长多少字
export const length = (s: string) => [...s].length;

// 一份回复的状态归成几类：wait 等批准，run 正在回答，ok 做完了，calm 没做但不算出错，其余（包括不认识的）是 bad。
export type Kind = "wait" | "run" | "ok" | "calm" | "bad";
const KINDS: Record<string, Kind> = { pending: "wait", running: "run", ok: "ok", skipped: "calm", denied: "calm", expired: "calm", cancelled: "calm" };
export const stateKind = (state: string): Kind => (Object.hasOwn(KINDS, state) ? KINDS[state] : "bad");
export const isOpen = (state: string) => state === "pending" || state === "running";
export const isBusy = (c: HoChat | null) => !!c?.turns.some((x) => x.replies.some((r) => isOpen(r.state)));

// outcome 是最后一条的结果：有一份没做成就算没成，全做完才算成，别的（拒绝、过期、停下）是停了。
export function outcome(c: HoChat): "done" | "failed" | "stopped" {
  const all = c.turns.at(-1)?.replies.map((r) => stateKind(r.state)) ?? [];
  return all.includes("bad") ? "failed" : all.length > 0 && all.every((x) => x === "ok") ? "done" : "stopped";
}

const k = (s: string) => s; // 标出要翻译的键，显示的地方再翻
// swapKey 是换过备用模型时写在回答下面的一行：这条不是选定的模型答的，和那个模型为什么没用上。
// 没答成的（备用的也不行，或者半路停了）不能说是它答的；为什么没成，上面的原因里有。
export function swapKey({ why }: HoSwitch, answered: boolean): string {
  if (!answered) return k("{from} 没用上，换成备用模型 {model} 也没答成。");
  switch (why) {
    case "limit":
      return k("{from} 限流或额度用完了，这条由备用模型 {model} 回答。");
    case "busy":
      return k("{from} 那边出错或太忙，这条由备用模型 {model} 回答。");
    case "login":
      return k("{from} 的登录或 API Key 用不了，这条由备用模型 {model} 回答。");
    case "missing":
      return k("服务商说没有 {from} 这个模型，这条由备用模型 {model} 回答。");
    case "net":
      return k("连不上 {from}，这条由备用模型 {model} 回答。");
    default:
      return k("{from} 没用上，这条由备用模型 {model} 回答。");
  }
}

// timed 给还在答的写上是从什么时候开始的，按这台设备的钟：从收到这一刻往回推。
// 路上慢的那次会推得偏晚，和上一次的比，取早的那个，数字才不往回跳。
export function timed(c: HoChat, old: HoChat | null, now: number): HoChat {
  const was = new Map((old?.id === c.id ? old.turns : []).flatMap((x) => x.replies.map((r) => [`${r.request} ${peerKey(r)}`, r.since])));
  const turns = c.turns.map((x) => ({
    ...x,
    replies: x.replies.map((r) => (r.state === "running" && r.elapsed ? { ...r, since: Math.min(now - r.elapsed, was.get(`${r.request} ${peerKey(r)}`) ?? Infinity) } : r)),
  }));
  return { ...c, turns };
}

// 没答完时多久问一次：一开始勤一点，超过一分钟就放慢。
export const pollDelay = (waited: number) => (waited < 60_000 ? 2500 : 5000);

// moving 报告后面还有排着的、会自己接着发：上一条答完到下一条发出去之间也要接着问。
export const moving = (c: HoChat | null) => !!c?.queue?.length && !c.held;

// ---------- 是和谁聊的 ----------

// 会话按“和谁聊”归：直接连着的写种类（hermes），它里面的智能体写 hermes#编号，经 Hostower 的写 peerKey，几个一起聊的是一个群。
// 和直接连着的合并了的、住在直接连着的那个 Hermes 里的，不管从哪边聊都算同一个人。
export const isGroup = (key: string) => key.startsWith("g:");
export const groupKey = (peers: Peer[]) => `g:${peers.map(peerKey).sort().join("+")}`;
export const botKey = (profile: string) => `hermes#${profile}`;
export function keyOf(peers: Peer[], agents: HoAgent[] | null, own: AgentKind[]): string {
  if (peers.length !== 1) return groupKey(peers);
  const p = peers[0];
  const direct = own.includes(p.kind as AgentKind) && agents?.some((a) => a.own && !a.profile && a.host === p.host && a.kind === p.kind);
  return direct ? (p.profile ? botKey(p.profile) : p.kind) : peerKey(p);
}
// leadKey 是主 Agent 的那一行：Hostower 里指定了谁就是谁；没指定、没接 Hostower 或者没读成名单时，是直接连着的 Hermes。
// set 是那边说指定过没有：指定了、又不在名单里的，哪一行都不是。
export function leadKey(agents: HoAgent[] | null, own: AgentKind[], set?: boolean): string {
  const a = agents?.find((x) => x.lead);
  if (a) return keyOf([a], agents, own);
  return !set && own.includes("hermes") ? "hermes" : "";
}
// houses：它是一个 Hermes 自己，里面建过智能体。
export const houses = (p: Peer, agents: HoAgent[] | null) => p.kind === "hermes" && !p.profile && !!agents?.some((a) => a.profile && a.host === p.host && a.kind === p.kind);
// anyOnline：几个一起聊的，还有一个在线就能接着发，都不在线才算不在线；名单里没有的不知道在不在线，当它在线。
export const anyOnline = (peers: Peer[], agents: HoAgent[] | null) => !agents || peers.some((p) => agents.find((a) => samePeer(a, p))?.online ?? true);
// botState 是直接聊过的那个智能体现在怎样：own 能接着聊；apart 还在，只是和 Hostower 里的合并关掉了；gone 已经删掉。名单没读到时当它能聊。
export function botState(profile: string, agents: HoAgent[] | null): "own" | "apart" | "gone" {
  const all = agents?.filter((a) => a.kind === "hermes" && a.profile === profile);
  return !all || all.some((a) => a.own) ? "own" : all.length ? "apart" : "gone";
}
// linkKey 是 Hostower 自己的写法：主机/种类/编号。
export const linkKey = (p: Peer) => [p.host, p.kind, p.profile].filter(Boolean).join("/");

// ---------- 看到哪里了 ----------

// Seen 记着每个话题看到哪里：编号 → 那时的样子。FAR 这一条是说 Hostower 那边也读过了：
// 哪一边第一次读到，它已有的都算看过，不然后接上的那一边会全标成有新回复。
export type Seen = Record<string, string>;
const FAR = hoKey("");
export const firstSeen = (seen: Seen | null, id: string) => !seen || (hoID(id) !== null && !seen[FAR]);

// seeTopics 算出新的一份：第一次读到的、正开着的记成现在的样子，已经没有的丢掉。
// far 为假是没在用 Hostower（比如“主机”关着）：那边记着的都留着，再打开时接着算。
export function seeTopics(old: Seen | null, topics: { id: string; mark: string }[], far: boolean, viewing: string | null): Seen {
  const out: Seen = far ? { [FAR]: "1" } : Object.fromEntries(Object.entries(old ?? {}).filter(([id]) => hoID(id) !== null));
  for (const { id, mark } of topics) {
    const v = firstSeen(old, id) || id === viewing ? mark : old![id];
    if (v) out[id] = v;
  }
  return out;
}

// ---------- 怎么排 ----------

// bubbles 把一条回复按空行拆成几个气泡：列表、表格、代码、引用跟着前一段；带标题的、段落多的是一篇东西，不拆。
// 发布草稿那一块自己一个，它有自己的卡片。Hostower 里是同一套拆法。
export function bubbles(text: string): string[] {
  const blocks: string[] = [];
  let cur: string[] = [];
  let fence = "";
  const flush = () => {
    if (cur.length) blocks.push(cur.join("\n"));
    cur = [];
  };
  for (const line of text.split("\n")) {
    const m = /^\s*(`{3,}|~{3,})(.*)$/.exec(line);
    if (fence) {
      cur.push(line);
      if (m && m[1].startsWith(fence) && !m[2].trim()) {
        fence = "";
        if (isDraft(cur[0])) flush();
      }
      continue;
    }
    if (m) {
      fence = m[1];
      if (isDraft(line)) flush();
    }
    if (line.trim() || m) cur.push(line);
    else flush();
  }
  flush();
  if (blocks.some((b) => /^ {0,3}#{1,6}\s/.test(b))) {
    const whole: string[] = [];
    for (const b of blocks) {
      if (isDraft(b) || (whole.length > 0 && isDraft(whole.at(-1)!)) || whole.length === 0) whole.push(b);
      else whole[whole.length - 1] += `\n\n${b}`;
    }
    return whole;
  }
  const out: string[] = [];
  for (const b of blocks) {
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(b)) continue; // 单独一条分隔线：拆开的气泡之间不用再画
    const tail = !isDraft(b) && /^(\s{2,}|\s*([-*+]|\d+[.)])\s|\s*\||\s*>|\s*(`{3}|~{3}))/.test(b);
    if (out.length && !isDraft(out.at(-1)!) && !isDraft(b) && (tail || /[:：]\s*$/.test(out.at(-1)!))) out[out.length - 1] += `\n\n${b}`;
    else out.push(b);
  }
  return out.length > 6 && !out.some(isDraft) ? [text] : out;
}
export const isDraft = (block: string) => /^\s*(`{3,}|~{3,})\s*draft\b/.test(block);

// draftIn 从“确认发布”那条消息里取出草稿。围栏多长由后端按内容定（internal/server/drafts.go），结束的要和开头一样长。
export const draftIn = (text: string): string | null => /(`{3,}|~{3,})draft\n([\s\S]*)\n\1\s*$/.exec(text)?.[2] ?? null;

// plainLine 去掉 Markdown 的记号，压成一行，给列表用。
export const plainLine = (s: string) =>
  s
    .replace(/```\w*|^\s*(#{1,6}|>|[-*+]|\d+[.)])\s+/gm, " ")
    .replace(/\|[-: |]+\|/g, " ")
    .replace(/\*\*|__|`/g, "")
    .replace(/\|/g, " ")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\s+/g, " ")
    .trim();

// ---------- 点名、找队友 ----------

// Member 是群聊里能点名的人；label 在这个群里不重复。
export interface Member {
  key: string;
  label: string;
  face?: ReactNode;
}

// mentioned 是文字里点了谁的名；没点、全点了都是都回答（返回 null）。
export function mentioned<M extends Member>(text: string, members: M[]): M[] | null {
  const out: M[] = [];
  let s = text;
  for (const m of [...members].sort((a, b) => b.label.length - a.label.length)) {
    // 大小写不用打对；两个名字只差大小写时才要分清
    const twin = members.some((x) => x !== m && x.label.toLowerCase() === m.label.toLowerCase());
    const next = s.replace(new RegExp(`@${m.label.replace(/[\\^$.*+?()[\]{}|/]/g, "\\$&")}`, twin ? "gu" : "giu"), " ");
    if (next === s) continue;
    out.push(m);
    s = next;
  }
  return out.length && out.length < members.length ? out : null;
}

// askOf 认出“去问队友”的那条命令（internal/server/hostbots.go 教它这样写）：问了谁、说了什么。
export function askOf(command: string | undefined): { profile: string; text: string } | null {
  const m = /(?:^|[\s;&|"'(/])hermes\s+(?:-p|--profile)[\s=]+["']?([a-z0-9][a-z0-9_-]{0,63})["']?\s+chat\b/.exec(command ?? "");
  if (!m) return null;
  const said = /<<-?\s*(['"]?)(\w+)\1[^\n]*\n([\s\S]*?)(?:\n\s*\2\b|$)/.exec(command!)?.[3] ?? "";
  return { profile: m[1], text: said.trim() };
}

export interface Choices {
  known: boolean; // Hostower 读过它有哪些模型
  now: string; // 不指定时用的是哪个模型，不知道就是空的
  providers: { id: string; name: string; auth: string; models: { id: string; name: string; efforts: string[] }[] }[];
  expired: { id: string; name: string }[]; // 登录过期、模型没列出来的供应商
  follow: string[]; // 不指定模型时能选的思考强度
}

const both = (a: string[], b: string[]) => a.filter((x) => b.includes(x));

function one(m: HoModels): Choices {
  if (!m.caps) return { known: false, now: "", providers: [], expired: [], follow: m.efforts };
  const ok = m.caps.providers.filter((p) => !p.expired && p.models.length > 0);
  return {
    known: true,
    now: m.caps.model,
    providers: ok.map((p) => ({ id: p.id, name: p.name || p.id, auth: p.auth, models: p.models.map((x) => ({ id: x.id, name: x.name || x.id, efforts: x.efforts ?? m.efforts })) })),
    expired: m.caps.providers.filter((p) => p.expired).map((p) => ({ id: p.id, name: p.name || p.id })),
    follow: m.caps.follow,
  };
}

// choicesOf 是能选哪些模型和思考强度。几个同一种的助手一起问时，只留它们都有的。
export function choicesOf(list: HoModels[]): Choices {
  return list.map(one).reduce((a, b) => ({
    known: a.known && b.known,
    now: a.now === b.now ? a.now : "",
    providers: a.providers
      .map((p) => {
        const q = b.providers.find((x) => x.id === p.id);
        const models = p.models.flatMap((m) => {
          const n = q?.models.find((x) => x.id === m.id);
          return n ? [{ ...m, efforts: both(m.efforts, n.efforts) }] : [];
        });
        return { ...p, models };
      })
      .filter((p) => p.models.length > 0),
    expired: [...a.expired, ...b.expired.filter((p) => !a.expired.some((x) => x.id === p.id))],
    follow: both(a.follow, b.follow),
  }));
}

// 修改智能体时，跟随 Hermes 和指定模型的档位分别读取。清单未读到时只取接口
// 明说的通用档位；清单已有但找不到模型时，不挪用当前默认模型的档位。
export function editEfforts(choices: Choices | null, home: Choices | null, model: string, own?: string[]): string[] | undefined {
  if (!model) return home?.follow;
  return own ?? (choices?.known === false ? choices.follow : undefined);
}

const find = (c: Choices, p: ModelPick) => {
  for (const x of c.providers) {
    const m = !p.provider || x.id === p.provider ? x.models.find((m) => m.id === p.model) : undefined;
    if (m) return { provider: x.id, ...m };
  }
};

// fixPick 去掉现在选不了的：模型没了就用默认的，那一档思考强度没了就用默认的。
export function fixPick(c: Choices, p: ModelPick): Required<ModelPick> & { name: string; efforts: string[] } {
  const m = p.model ? find(c, p) : undefined;
  const efforts = m ? m.efforts : c.follow;
  return { provider: m?.provider ?? "", model: m?.id ?? "", name: m?.name ?? "", effort: p.effort && efforts.includes(p.effort) ? p.effort : "", efforts };
}

// pickNow 是按钮上写的、也是发出去用的那个选择。只有这次重新读到的清单（sure）才拿来去掉选不了的：
// 手上是上次的清单、或者还没有清单时，照原来选的写、照原来选的发——里面没有的可能是新加的模型，能不能用由 Hostower 判断。
export function pickNow(c: Choices | null, p: ModelPick, sure: boolean): ReturnType<typeof fixPick> {
  const fixed = c ? fixPick(c, p) : { provider: "", model: "", name: "", effort: "", efforts: [] };
  return c && sure ? fixed : { ...fixed, provider: p.provider ?? "", model: p.model ?? "", name: fixed.name || (p.model ?? ""), effort: p.effort ?? "" };
}

// lastPick 是会话里上一条用的模型和思考强度；汇总那种不算，它是单独选的。
export function lastPick(c: HoChat): ModelPick {
  const x = c.turns.findLast((x) => !x.summary && !x.proactive);
  return x ? { provider: x.provider, model: x.model, effort: x.effort } : {};
}
