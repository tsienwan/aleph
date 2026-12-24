import type { CSSProperties } from "react";
import type { Bot, HoAgent, Peer } from "../../api";
import { BotFace, crownSink } from "../../components/BotFace";
import type { Mood } from "../../components/BotFace";
import { t } from "../../i18n";
import { samePeer } from "./hochat";
import { AGENT_LOGOS, kindLogo } from "./names";
import type { Person } from "./people";

// 头像：智能体是它自己的脸，别的是官方标志；mood 给了才会动。群里的叠在一起，最多两个；主 Agent 戴一顶小皇冠。

const px = (size: number) => ({ "--px": `${size}px` }) as CSSProperties;

export function PeerFace({ kind, bot, size, mood, follow }: { kind: string; bot?: Pick<Bot, "face">; size: number; mood?: Mood; follow?: boolean }) {
  if (bot) return <BotFace face={bot.face} size={size} live={!!mood} follow={follow} mood={mood ?? "idle"} />;
  const Logo = AGENT_LOGOS[kind as keyof typeof AGENT_LOGOS] ?? kindLogo(kind);
  return (
    <span className={`p-logo${mood === "busy" ? " p-busy" : ""}`} style={px(size)} aria-hidden>
      <Logo size={size} />
    </span>
  );
}

// 皇冠紧跟在脸后面：BotFace 会让它跟着身子一起动；face 是智能体的脸，右上角缺一块的形状往下多贴一点。
function LeadMark({ face }: { face?: string }) {
  return (
    <svg className="lead-mark" style={{ "--sink": crownSink(face) } as CSSProperties} viewBox="0 0 32 28" role="img" aria-label={t("主 Agent")} data-tip={t("主 Agent")}>
      <path d="M6 23.6 4.4 12.4Q8.4 16.6 11.4 15.8 14.6 14.8 16 9 17.4 14.8 20.6 15.8 23.6 16.6 27.6 12.4L26 23.6Q16 19 6 23.6z" />
      <circle cx="3.6" cy="7.2" r="1.9" />
      <circle cx="16" cy="3.4" r="2.2" />
      <circle cx="28.4" cy="7.2" r="1.9" />
    </svg>
  );
}

// faceOf 是一个助手现在长什么样：名单里有就用名单里的，删掉了的用会话里记着的。
export const faceOf = (p: Peer, agents: HoAgent[] | null) => (p.profile ? { face: agents?.find((a) => samePeer(a, p))?.face ?? p.face } : undefined);

export function PersonFace({ p, size, mood, follow }: { p: Person; size: number; mood?: Mood; follow?: boolean }) {
  const cls = `p-face${p.gone ? " p-gone" : ""}`;
  if (p.peers.length > 1)
    return (
      <span className={`${cls} p-two`} style={px(size)}>
        {p.peers.slice(0, 2).map((x, i) => (
          <PeerFace key={i} kind={x.kind} bot={faceOf(x, p.cards)} size={Math.round(size * 0.64)} mood={mood} />
        ))}
      </span>
    );
  const one = p.peers[0];
  const bot = p.bot ?? (one && faceOf(one, p.cards));
  return (
    <span className={cls} style={px(size)}>
      <PeerFace kind={p.agent ?? one?.kind ?? ""} bot={bot} size={size} mood={mood} follow={follow} />
      {p.lead && <LeadMark face={bot && (bot.face || "ball.ink")} />}
    </span>
  );
}
