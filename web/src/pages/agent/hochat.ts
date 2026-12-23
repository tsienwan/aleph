import type { ChatSummary, HoBrief, HoChat, HoModels, ModelPick, Peer } from "../../api";

// Hostower 会话里只算不画的部分；构建时用 scripts/hochat-check.ts 检查。

// 网址里 ?c=h.<编号> 是 Hostower 的会话，别的是 Aleph 自己的。
export const hoID = (c: string | null): string | null => (c?.startsWith("h.") ? c.slice(2) : null);
export const hoKey = (id: string) => `h.${id}`;

// 选的助手记成“主机/种类”，智能体后面再接“#编号”；主机名里可能有 /，从最后一个分开。
export const peerKey = (p: Peer) => `${p.host}/${p.kind}${p.profile ? `#${p.profile}` : ""}`;
export const samePeer = (a: Peer, b: Peer) => a.host === b.host && a.kind === b.kind && (a.profile ?? "") === (b.profile ?? "");
export function parsePeer(s: string | null): Peer | null {
  const i = s ? s.lastIndexOf("/") : -1;
  if (!s || i <= 0 || i === s.length - 1) return null;
  const [kind, profile] = s.slice(i + 1).split("#");
  return kind ? { host: s.slice(0, i), kind, ...(profile && { profile }) } : null;
}
// peerQuery 是地址里指明是哪个助手的几个参数。
export const peerQuery = (p: Peer) => ({ host: p.host, kind: p.kind, ...(p.profile && { profile: p.profile }) });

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

// 没答完时多久问一次：一开始勤一点，超过一分钟就放慢。
export const pollDelay = (waited: number) => (waited < 60_000 ? 2500 : 5000);

export type Row = { own: ChatSummary; ho?: undefined } | { ho: HoBrief; own?: undefined };
const time = (r: Row) => (r.own ? r.own.updated : Date.parse(r.ho.at) / 1000 || 0);

// mergeRows 把两边的会话排成一列，新的在前。
export function mergeRows(own: ChatSummary[], ho: HoBrief[]): Row[] {
  return [...own.map((x): Row => ({ own: x })), ...ho.map((x): Row => ({ ho: x }))].sort((a, b) => time(b) - time(a));
}

export interface Choices {
  known: boolean; // Hostower 读过它有哪些模型
  now: string; // 不指定时用的是哪个模型，不知道就是空的
  providers: { id: string; name: string; auth: string; models: { id: string; name: string; efforts: string[] }[] }[];
  expired: string[]; // 登录过期、模型没列出来的供应商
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
    expired: m.caps.providers.filter((p) => p.expired).map((p) => p.name || p.id),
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
    expired: [...new Set([...a.expired, ...b.expired])],
    follow: both(a.follow, b.follow),
  }));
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

// lastPick 是会话里上一条用的模型和思考强度；汇总那种不算，它是单独选的。
export function lastPick(c: HoChat): ModelPick {
  const x = c.turns.findLast((x) => !x.summary);
  return x ? { provider: x.provider, model: x.model, effort: x.effort } : {};
}
