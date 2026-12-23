import { Ellipsis, ExternalLink, PencilLine, ShieldAlert, TriangleAlert } from "lucide-react";
import { useMemo, useState } from "react";
import { get } from "../../api";
import type { HoAgent, HoBrief, HoChat, HoReply, HoTurn, Made, Peer } from "../../api";
import { Act, Acts } from "../../components/Acts";
import { HostowerLogo } from "../../components/Logos";
import { CopyButton, Markdown } from "../../components/Markdown";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { isOpen, peerKey, peerQuery, samePeer, stateKind } from "./hochat";
import { MadeFiles } from "./Made";
import { EFFORTS, UserMsg } from "./Messages";
import { kindName, peerLogo, peerName } from "./names";
import type { Hostower } from "./useHostower";

// Hostower 的一个会话：你说的话、每个助手的回复、等批准时的卡片。
// 回复、文件名都来自远端主机：Markdown 组件只生成元素，其余按纯文本显示。

// stateText 把没做成的状态说成平常的话。
function stateText(state: string): string {
  switch (state) {
    case "failed":
    case "error":
      return t("没有做成");
    case "skipped":
      return t("跳过了，没有执行");
    case "denied":
      return t("没有批准，所以没有执行");
    case "rejected":
      return t("Hostower 不允许这样做，没有执行");
    case "expired":
      return t("一直没有批准，已经过期了");
    case "cancelled":
      return t("已停止");
    case "interrupted":
      return t("做到一半断了");
    case "lost":
      return t("找不到这次的记录了");
    default:
      return t("没有做成（{state}）", { state });
  }
}

const inline = /\.(png|jpe?g|gif|webp)$/i; // 图片直接显示；别的点开才去取：Hostower 每读一次文件都要到主机上去，还要写审计

function Files({ chat, turn, r }: { chat: string; turn: number; r: HoReply }) {
  const [got, setGot] = useState<Record<string, Pick<Made, "file" | "state">>>({});
  const path = (p: string) => `/hostower/chats/${encodeURIComponent(chat)}/file?${new URLSearchParams({ turn: String(turn), ...peerQuery(r), path: p })}`;
  const made = r.files.map((p): Made => {
    const name = p.split(/[\\/]/).pop() || p;
    return { path: p, name, url: `/api/v1${path(p)}`, ...(got[p] ?? (inline.test(name) ? { file: { id: p, name, size: 0, type: "image/png" } } : {})) };
  });
  const take = async (p: string) => {
    const put = (v: Pick<Made, "file" | "state">) => setGot((x) => ({ ...x, [p]: v }));
    put({ state: "loading" });
    try {
      const f = await get<{ name: string; size: number; type: string }>(`${path(p)}&info=1`);
      put({ file: { id: p, ...f } });
      return f.type;
    } catch (e) {
      const code = (e as { code?: string }).code;
      put({ state: code === "hostower_gone" ? "gone" : code === "hostower_file_too_large" ? "big" : "failed" });
      return null;
    }
  };
  return <MadeFiles made={made} from={r.host} onFetch={take} />;
}

function Reply({ chat, turn, r, agents, named }: { chat: HoChat; turn: number; r: HoReply; agents: HoAgent[] | null; named: boolean }) {
  const kind = stateKind(r.state);
  // 回复里只有编号；它已经删掉时，名字和头像用会话里记着的
  const who = chat.peers.find((p) => samePeer(p, r)) ?? r;
  const Logo = peerLogo(who, agents);
  if (kind === "wait" && !named && chat.waiting.length > 0) return null; // 下面的卡片已经说了
  const name = peerName(who, agents);
  return (
    <div className="msg msg-agent">
      <span className="msg-avatar ho-avatar" aria-hidden>
        <Logo size={24} />
      </span>
      <div className="msg-body">
        {named && (
          <p className="ho-who">
            <span className="ho-who-logo">
              <Logo size={16} />
            </span>
            <strong>{name}</strong>
            <span>{[name !== kindName(r.kind) && (r.profile ? t("智能体") : kindName(r.kind)), r.host].filter(Boolean).join(" · ")}</span>
          </p>
        )}
        {kind === "wait" && <p className="msg-note">{t("等你批准")}</p>}
        {kind === "run" && (
          <p className="typing" aria-label={t("正在回答…")}>
            <span />
            <span />
            <span />
          </p>
        )}
        {kind === "ok" && (r.text ? <Markdown text={r.text} /> : <p className="msg-note">{t("做完了，没有回复内容。")}</p>)}
        {kind === "calm" && <p className="msg-note">{stateText(r.state)}</p>}
        {kind === "bad" && (
          <p className="ho-bad">
            <TriangleAlert size={16} aria-hidden />
            <span>{stateText(r.state)}</span>
          </p>
        )}
        {(kind === "calm" || kind === "bad") && r.text && <pre className="ho-out">{r.text}</pre>}
        {r.files.length > 0 && <Files chat={chat.id} turn={turn} r={r} />}
        {r.text && !isOpen(r.state) && (
          <div className="msg-actions">
            <CopyButton text={r.text} label={t("复制回答")} bare />
          </div>
        )}
      </div>
    </div>
  );
}

function Said({ turn }: { turn: HoTurn }) {
  const used = [turn.model, turn.effort && t(EFFORTS[turn.effort] ?? turn.effort)].filter(Boolean).join(" · ");
  return (
    <div className="ho-said">
      <UserMsg text={turn.summary ? t("把上面的回复汇总成一份。") : turn.text} />
      {(turn.write || used) && (
        <p className="ho-used">
          {turn.write && (
            <span className="ho-write">
              <PencilLine size={12} aria-hidden />
              {t("可改文件")}
            </span>
          )}
          {used && <span>{used}</span>}
        </p>
      )}
    </div>
  );
}

const clock = (at: string) => new Intl.DateTimeFormat(document.documentElement.lang || undefined, { timeStyle: "short" }).format(new Date(at));

// WaitCard 在等批准时出现。Aleph 不能批准，只给一个去 Hostower 的链接；批准以后这里自己接着显示。
function WaitCard({ chat, agents }: { chat: HoChat; agents: HoAgent[] | null }) {
  const replies = chat.turns.at(-1)?.replies ?? [];
  const who = (id: string): Peer | undefined => {
    const r = replies.find((r) => r.request === id);
    return r && (chat.peers.find((p) => samePeer(p, r)) ?? r);
  };
  return (
    <div className="approval" role="group" aria-label={t("在等你批准")}>
      <div className="approval-head">
        <span className="approval-icon" aria-hidden>
          <ShieldAlert size={18} />
        </span>
        <strong>{t("在等你批准")}</strong>
      </div>
      <p className="approval-text">{chat.mine ? t("从 Aleph 发的按 AI 发起处理，要到 Hostower 里批准。批准以后这里自动接着显示。") : t("要到 Hostower 里批准。批准以后这里自动接着显示。")}</p>
      <ul className="ho-waits">
        {chat.waiting.map((w) => {
          const p = who(w.id);
          return (
            <li key={w.id}>
              <span className={`lv lv-${w.level}`}>{w.level}</span>
              <span className="ho-wait-text">
                {p && <strong>{[peerName(p, agents), p.host].join(" · ")}</strong>}
                {w.expiresAt && <small>{t("{time} 以前有效", { time: clock(w.expiresAt) })}</small>}
              </span>
              {w.approve_url && (
                <a className="btn btn-primary" href={w.approve_url} target="_blank" rel="noopener noreferrer">
                  {t("去批准")}
                  <ExternalLink size={15} strokeWidth={2} aria-hidden />
                </a>
              )}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export function HostowerThread({ hs }: { hs: Hostower }) {
  const { chat, agents } = hs;
  const many = (chat?.peers.length ?? 0) > 1;
  const turns = useMemo(
    () =>
      chat?.turns.map((x, i) => (
        <div key={i} className="ho-turn">
          <Said turn={x} />
          {x.replies.map((r) => (
            <Reply key={peerKey(r)} chat={chat} turn={i} r={r} agents={agents} named={many} />
          ))}
        </div>
      )),
    [chat, agents, many],
  );
  return (
    <>
      {turns}
      {hs.sending !== null && <UserMsg text={hs.sending} sending />}
      {chat && chat.waiting.length > 0 && <WaitCard chat={chat} agents={agents} />}
      {chat && hs.running && !chat.mine && (
        <p className="ho-elsewhere">
          {t("这一条不是从 Aleph 发的，要停下来得到 Hostower 里停。")}
          {chat.url && (
            <a href={chat.url} target="_blank" rel="noopener noreferrer">
              {t("在 Hostower 上打开")}
            </a>
          )}
        </p>
      )}
    </>
  );
}

// isOwn 是只跟一个助手聊、它又和直接连着的合并了的会话。
export const isOwn = (peers: Peer[], agents: HoAgent[] | null) => peers.length === 1 && !!agents?.some((a) => a.own && samePeer(a, peers[0]));

// whoLine 是一个会话跟谁聊的：一个就写名字和主机，几个就写有几个。
// 和直接连着的合并了的，写它是在 Hostower 里聊的，好和 Aleph 自己的会话分清。
export function whoLine(peers: Peer[], agents: HoAgent[] | null): string {
  if (isOwn(peers, agents)) return `${peerName(peers[0], agents)} · Hostower`;
  return peers.length === 1 ? `${peerName(peers[0], agents)} · ${peers[0].host}` : t("{n} 个助手", { n: peers.length });
}

// HostowerHead 是对话顶上那一行。标题在 Hostower 里改，这里只能打开那边。
export function HostowerHead({ hs }: { hs: Hostower }) {
  const [open, setOpen] = useState(false);
  const c = hs.chat ?? hs.brief;
  const title = c?.title || t("对话");
  return (
    <>
      <div className="ho-head">
        <h2 className="ellipsis" title={title}>
          {title}
        </h2>
        {c && (
          <p>
            <HostowerLogo size={12} />
            <span className="ellipsis">{whoLine(c.peers, hs.agents)}</span>
          </p>
        )}
      </div>
      {c && (
        <button type="button" className="icon-btn" onClick={() => setOpen(true)} aria-label={t("“{name}”的更多操作", { name: title })} title={t("更多")} aria-haspopup="dialog">
          <Ellipsis size={20} aria-hidden />
        </button>
      )}
      {open && c && <HostowerSheet chat={c} onClose={() => setOpen(false)} />}
    </>
  );
}

// HostowerSheet 是这类会话的“更多”：改名和删除都在 Hostower 里做。
export function HostowerSheet({ chat, onClose }: { chat: HoBrief | HoChat; onClose: () => void }) {
  return (
    <Sheet narrow title={chat.title || t("对话")} sub={t("会话存在 Hostower，改名和删除都在那边。")} onClose={onClose}>
      <Acts>
        <Act icon={ExternalLink} label={t("在 Hostower 上打开")} href={chat.url} onClick={onClose} />
      </Acts>
    </Sheet>
  );
}
