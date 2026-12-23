import type { AgentKind, HoAgent, Peer } from "../../api";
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

// peerName 是一个助手的称呼：在 Hostower 登记过名字的用那个名字，没有就用它是哪一种。
// 和直接连在 Aleph 上的合并了的，两边叫同一个名字。
export function peerName(p: Peer, agents: HoAgent[] | null): string {
  const a = agents?.find((a) => samePeer(a, p));
  return a?.name || (a?.own ? AGENT_NAMES[a.kind as AgentKind] : kindName(p.kind));
}

// twinOf 是直接连着的这个 Agent 在 Hostower 里的那一个；没合并就没有。
export const twinOf = (a: AgentKind, agents: HoAgent[] | null) => agents?.find((x) => x.own && x.kind === a);

// ownName 是直接连着的 Agent 的称呼。
export const ownName = (a: AgentKind, agents: HoAgent[] | null) => twinOf(a, agents)?.name || AGENT_NAMES[a];
