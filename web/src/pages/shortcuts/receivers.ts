import { get, send, type Boot, type HoAgent, type Peer, type HermesSettings, type HostowerSettings } from "../../api";
import { t } from "../../i18n";
import type { Action } from "../../shortcuts";
import { panelPath, type Directory } from "../../resourcePair";
import { hoKey, peerQuery, samePeer } from "../agent/hochat";

export type Options = { items: Record<Action, { agent: string; link: string }> };
export const optionsPath = "/settings/shortcuts";
export interface Receiver { id: string; name: string; location?: string; face?: string; peer?: Peer; online: boolean }
export interface Roster { canCreate?: boolean; directory?: Directory; main?: Receiver; bots: Receiver[] }

// 会话清单只按主机、服务和智能体编号区分。同一主机若有多个容器，无论哪个在线，都不代为挑选。
export function instanceAt(directory: Directory, host: string) {
  const matches = directory.targets?.filter((x) => x.host === host && !x.profile);
  return matches?.length === 1 && matches[0].online ? matches[0].instance : undefined;
}
export function availableHomes(agents: HoAgent[], directory?: Directory) {
  const homes = agents.filter((a) => a.kind === "hermes" && a.container && !a.profile);
  return homes.filter((a) => a.online && (!directory || (instanceAt(directory, a.host) && homes.filter((b) => samePeer(a, b)).length === 1)));
}

export function rosterOf(list: HoAgent[], set: boolean, panel: string, directory: Directory | null, hermes: string): Roster {
  const bots: Receiver[] = [];
  const leads = list.filter((a) => a.lead);
  let main: Receiver | undefined;
  // 会话接口按主机、服务、profile 寻址。重复映射或面板记录对不上时不使用该目标。
  for (const a of list) {
    if (list.filter((x) => samePeer(x, a)).length !== 1) continue;
    const homes = directory?.targets?.filter((x) => x.host === a.host && x.profile === (a.profile || "")) ?? [];
    if (a.kind === "hermes" && (a.profile || a.container) && (directory?.url !== panel || homes.length !== 1)) continue;
    const home = a.kind === "hermes" && (a.profile || a.container) ? homes[0] : undefined;
    const id = JSON.stringify([panel, a.host, home?.instance ?? "", a.kind, a.profile || ""]);
    const name = a.name || a.title || a.profile || a.kind;
    const location = a.host + (home ? " / " + home.instance : "");
    const r = { id, name, location, face: a.face, peer: peerQuery(a), online: a.online && (!home || home.online) };
    if (a.profile) bots.push(r);
    if (leads.length === 1 && a.lead) main = r;
  }
  if (!set && !leads.length && hermes) main = { id: JSON.stringify(["direct", hermes]), name: "Hermes", online: true };
  return { main, bots, directory: panel && directory?.url === panel ? directory : undefined };
}

export async function roster(signal?: AbortSignal): Promise<Roster> {
  const { services, no_hosts } = await get<Boot>("/boot", signal);
  const panel = !no_hosts && services?.hostower_chats;
  const [people, dir, host, direct] = await Promise.all([
    panel ? get<{ agents: HoAgent[]; lead_set?: boolean; new_bots?: boolean; new_bot?: string }>("/hostower/agents", signal) : null,
    panel ? get<Directory>(panelPath, signal).catch(() => null) : null,
    panel ? get<HostowerSettings>("/settings/hostower", signal) : null,
    services?.hermes ? get<HermesSettings>("/settings/hermes", signal) : null,
  ]);
  const list = rosterOf(people?.agents ?? [], !!people?.lead_set, host?.hostower.url ?? "", dir, direct?.hermes.connected ? direct.hermes.url : "");
  list.canCreate = !!(people?.new_bot && people?.new_bots && list.directory && availableHomes(people.agents, list.directory).length);
  return list;
}

export function resolveReceiver(list: Roster | null, id: string) {
  return id ? list?.bots.find((x) => x.id === id) : list?.main;
}

export const unavailable = () => t("接收智能体不可用或已变更，请重新选择。");

export async function assignCreated(task: Action, peer: Peer, expected: Directory, verified?: Roster) {
  const list = verified ?? await roster();
  const owner = expected.targets?.filter((x) => x.host === peer.host && !x.profile);
  const targets = list.directory?.targets?.filter((x) => x.host === peer.host && x.profile === peer.profile);
  if (expected.url !== list.directory?.url || owner?.length !== 1 || targets?.length !== 1 || targets[0].instance !== owner[0].instance) throw new Error(unavailable());
  const matches = list.bots.filter((x) => x.online && x.peer && samePeer(x.peer, peer));
  if (matches.length !== 1) throw new Error(unavailable());
  await send("PUT", optionsPath, { id: task, agent: matches[0].id, only_if_empty: true });
}

// 只向用户刚才确认的收件人发送。重读设置及名单，防止切换连接后发给同名的另一人。
export async function deliver(task: Action, agent: string, current: Receiver, text: string, id: string) {
  const [list, options] = await Promise.all([roster(), get<Options>(optionsPath)]);
  const target = resolveReceiver(list, agent);
  if (!target?.online || current.id !== target.id || options.items[task]?.agent !== agent) throw new Error(unavailable());
  if (target.peer) {
    const r = await send<{ chat?: { id: string }; warning?: string }>("POST", "/hostower/chats", {
      id, agents: [peerQuery(target.peer)], text, write: false,
    });
    if (!r.chat?.id) throw new Error(r.warning || unavailable());
    return hoKey(r.chat.id);
  }
  const r = await send<{ chat: string }>("POST", "/chats/send", { id, agent: "hermes", text, files: [] });
  return r.chat;
}
