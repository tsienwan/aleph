import type { AgentKind, Bot, HoAgent, Peer } from "../../api";
import { faceIcon } from "../../components/BotFace";
import { AntigravityLogo, ClaudeLogo, CodexLogo, HermesLogo, HostowerLogo, OpenClawLogo } from "../../components/Logos";
import type { IconType } from "../../components/Logos";
import { samePeer } from "./hochat";

// 直接连在 Aleph 上的几种 Agent。
export const AGENT_NAMES: Record<AgentKind, string> = { hermes: "Hermes", openclaw: "OpenClaw", codex: "Codex" };
export const AGENT_LOGOS: Record<AgentKind, IconType> = { hermes: HermesLogo, openclaw: OpenClawLogo, codex: CodexLogo };

// 经 Hostower 聊的助手：名字和 Hostower 页面上一样。
const KINDS: Record<string, { name: string; logo: IconType }> = {
  claude: { name: "Claude Code", logo: ClaudeLogo },
  codex: { name: "Codex CLI", logo: CodexLogo },
  agy: { name: "Antigravity CLI", logo: AntigravityLogo },
  openclaw: { name: "OpenClaw", logo: OpenClawLogo },
  hermes: { name: "Hermes Agent", logo: HermesLogo },
};
export const kindName = (kind: string) => KINDS[kind]?.name ?? kind;
export const kindLogo = (kind: string) => KINDS[kind]?.logo ?? HostowerLogo;
const findPeer = (p: Peer, agents: HoAgent[] | null) => agents?.find((a) => samePeer(a, p));
export const peerLogo = (p: Peer, agents: HoAgent[] | null) => (p.profile ? faceIcon(findPeer(p, agents)?.face ?? p.face) : kindLogo(p.kind));

// peerName 是一个助手的称呼：在 Hostower 登记过名字的用那个名字，没有就用它是哪一种。
// 和直接连在 Aleph 上的合并了的，两边叫同一个名字。
export function peerName(p: Peer, agents: HoAgent[] | null): string {
  const a = findPeer(p, agents);
  if (p.profile) return a?.name || p.name || p.profile;
  return a?.name || (a?.own ? AGENT_NAMES[a.kind as AgentKind] : kindName(p.kind));
}

// twinOf 是直接连着的这个 Agent 在 Hostower 里的那一个；没合并就没有。
export const twinOf = (a: AgentKind, agents: HoAgent[] | null) => agents?.find((x) => x.own && x.kind === a && !x.profile);

// ownName 是直接连着的 Agent 的称呼。
export const ownName = (a: AgentKind, agents: HoAgent[] | null) => twinOf(a, agents)?.name || AGENT_NAMES[a];

// ownBots 是直接连着的那个 Hermes 里的智能体：不经 Hostower，直接和它说话。
export const ownBots = (agents: HoAgent[] | null) => agents?.filter((x) => x.own && x.kind === "hermes" && x.profile) ?? [];
export const toBot = (a: HoAgent): Bot => ({ profile: a.profile!, name: a.name || a.profile!, face: a.face });

// botNow 是会话里的那个智能体现在叫什么、长什么样；在 Hostower 里读不到时用开始聊的时候记下的。
export function botNow(b: Bot, agents: HoAgent[] | null): Bot {
  const a = ownBots(agents).find((x) => x.profile === b.profile);
  return a ? toBot(a) : b;
}
