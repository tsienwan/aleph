import type { BotChange, BotFallback, BotJob, BotTune, ModelRef } from "../../api";

// 修改智能体时只算不画的部分：哪几项改过、备用模型怎么排；还有改了一半的、交出去没做完的，存在这台设备上。
// 构建时用 scripts/botedit-check.ts 检查。

// BotNow 是一个智能体的全部内容：读到的是一份，表单里正在改的也是一份。
export type BotNow = Required<BotChange>;

export function nowOf(b: BotJob): BotNow | null {
  const e = b.edit;
  return e ? { name: b.name, face: b.face, duty: e.duty, persona: e.persona, tune: { provider: e.provider, model: e.model, effort: e.effort }, fallback: e.fallback } : null;
}

// ---------- 改过哪几项 ----------

const FIELDS = ["name", "face", "duty", "persona", "tune", "fallback"] as const;
type Field = (typeof FIELDS)[number];

const oneLine = (s: string) => s.trim().replace(/\s+/g, " ");
// tidy 是交出去的写法，和 Hostower 存的一样：只多了几个空格、空行的不算改过。
function tidy(x: BotNow): BotNow {
  const { provider, model, effort } = x.tune;
  return {
    name: x.name.trim(),
    face: x.face,
    duty: oneLine(x.duty),
    persona: x.persona.replace(/\r\n?/g, "\n").trim(),
    tune: { provider: model ? provider : "", model, effort },
    fallback: { mode: x.fallback.mode, list: x.fallback.mode === "own" ? x.fallback.list.map(({ provider, model }) => ({ provider, model })) : [] },
  };
}

// changesOf 是要交出去的几项：和读到的 was 不一样的，再加上 also 里的（上次交过、没做成的，内容可能已经和读到的一样了）。
export function changesOf(was: BotNow, form: BotNow, also: readonly string[] = []): BotChange {
  const [a, b] = [tidy(was), tidy(form)];
  return Object.fromEntries(FIELDS.filter((f) => also.includes(f) || JSON.stringify(a[f]) !== JSON.stringify(b[f])).map((f) => [f, b[f]])) as BotChange;
}
export const isEmpty = (c: BotChange) => Object.keys(c).length === 0;
export const everything = FIELDS as readonly Field[];

// ---------- 模型 ----------

// 是不是同一个模型，和 Hostower 的算法一样：大小写不分；自己加的接口有时写成 custom:<名字>；没写供应商的只看名字。
const bare = (p: string) => p.toLowerCase().replace(/^custom:/, "");
export const sameHouse = (a: string, b: string) => bare(a) === bare(b);
export const sameModel = (a: ModelRef, b: ModelRef) => a.model.toLowerCase() === b.model.toLowerCase() && (!a.provider || !b.provider || sameHouse(a.provider, b.provider));

// mainOf 是默认模型实际上是哪个：没单独选的是 Hermes 用的那个，不知道就是 null。
export const mainOf = (tune: BotTune, hermes: ModelRef | null): ModelRef | null => (tune.model ? tune : hermes?.model ? hermes : null);

// clashes 是备用里和默认模型一样的。
export const clashes = (f: BotFallback, main: ModelRef | null) => (f.mode === "own" && main ? f.list.filter((m) => sameModel(m, main)) : []);

// ownList 是第一次改成“自己选”时先摆上的：从 Hermes 现在的那几个改起，和默认模型一样的不要。
export const ownList = (hermes: ModelRef[], main: ModelRef | null, max: number) => hermes.filter((m) => !main || !sameModel(m, main)).slice(0, max);

export function moved(list: ModelRef[], i: number, by: -1 | 1): ModelRef[] {
  const out = [...list];
  if (out[i + by]) [out[i], out[i + by]] = [out[i + by], out[i]];
  return out;
}

// mustDrop 是要先去掉才能存的备用。只在这次动过模型时才算——原来就那样的，不妨碍改别的。
export const mustDrop = (form: BotNow, main: ModelRef | null, c: BotChange) => (c.tune || c.fallback ? clashes(form.fallback, main) : []);

// blocked 是现在存不了：名字空着，或者说自己选却一个没选。
export const blocked = (form: BotNow, c: BotChange) => !form.name.trim() || (c.fallback?.mode === "own" && !c.fallback.list.length);

// ---------- 存在这台设备上的 ----------

// Draft 是一个智能体改过的几项；sent 是交出去了、还在等批准或者正在做。
export interface Draft {
  change: BotChange;
  sent?: boolean;
}

const KEY = "aleph.bot.edit"; // 退出登录时清掉（offline.ts）

function read(): Record<string, Draft> {
  try {
    return JSON.parse(localStorage.getItem(KEY) || "{}") as Record<string, Draft>;
  } catch {
    return {}; // 存坏了就当没有
  }
}

// key 是“主机/编号”（botform.ts 的 jobKey）。
export const draftOf = (key: string): Draft | undefined => read()[key];

export function keepDraft(key: string, d: Draft | null) {
  const all = read();
  if (d && !isEmpty(d.change)) all[key] = d;
  else delete all[key];
  try {
    if (Object.keys(all).length) localStorage.setItem(KEY, JSON.stringify(all));
    else localStorage.removeItem(KEY);
  } catch {
    // 存不下就算了
  }
}

// openEdits 是交出去还没有结果的。
export const openEdits = () =>
  Object.entries(read())
    .filter(([, d]) => d.sent)
    .map(([k]) => k);
