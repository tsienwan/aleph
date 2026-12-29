import { CalendarClock, ExternalLink, PencilLine, ShieldAlert, Shuffle } from "lucide-react";
import { useMemo, useState } from "react";
import type { ReactNode } from "react";
import { get } from "../../api";
import type { HoAgent, HoChat, HoReply, HoTurn, Made, Peer } from "../../api";
import { t } from "../../i18n";
import { hostName, isBusy, isOpen, moving, peerKey, peerQuery, samePeer, stateKind, swapKey } from "./hochat";
import { MadeFiles } from "./Made";
import { DownloadSlot } from "../downloads/ChatDownloads";
import { Bubbles, Fail, Live, Under, UserMsg } from "./Messages";
import { withBooks, type BookLine } from "./bookTurns";
import { SpecialistReply } from "./Specialist";
import { Ticker } from "./Ticker";
import { peerName, tellApart } from "./names";
import { stampOf } from "./people";
import { ProactiveStamp } from "./Proactive";
import { PeerFace, faceOf } from "./PersonFace";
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

// auto 为 false 时图片也先不取：资料库里一下子列出很多，点了哪个才取哪个。
export function Files({ chat, turn, r, from }: { chat: string; turn: number; r: HoReply; from: string }) {
  const list = useMemo(() => r.files.map((path) => ({ chat, turn, host: r.host, kind: r.kind, profile: r.profile, path })), [chat, turn, r]);
  return <FarFiles list={list} from={from} />;
}

// FarFiles 是在 Hostower 那边的一组文件：可以来自几条回答，取的时候要说清是哪一条里的。from（在哪台主机上）和 when 见 MadeFiles。
export function FarFiles({ list, from, when }: { list: (Peer & { chat: string; turn: number; path: string })[]; from: string; when?: (i: number) => string }) {
  const [got, setGot] = useState<Record<string, Pick<Made, "file" | "state">>>({});
  const items = list.map((f) => ({ id: `${f.turn} ${f.host}/${f.kind}/${f.profile ?? ""} ${f.path}`, url: `/hostower/chats/${encodeURIComponent(f.chat)}/file?${new URLSearchParams({ turn: String(f.turn), ...peerQuery(f), path: f.path })}`, f }));
  const made = items.map(({ id, url, f }): Made => {
    const name = f.path.split(/[\\/]/).pop() || f.path;
    return { path: id, name, url: `/api/v1${url}`, ...(got[id] ?? (inline.test(name) ? { file: { id, name, size: 0, type: "image/png" } } : {})) };
  });
  const take = async (id: string) => {
    const it = items.find((x) => x.id === id);
    if (!it) return null;
    const put = (v: Pick<Made, "file" | "state">) => setGot((x) => ({ ...x, [id]: v }));
    put({ state: "loading" });
    try {
      const f = await get<{ name: string; size: number; type: string }>(`${it.url}&info=1`);
      put({ file: { id, ...f } });
      return f.type;
    } catch (e) {
      const code = (e as { code?: string }).code;
      put({ state: code === "hostower_gone" ? "gone" : code === "hostower_file_too_large" ? "big" : "failed" });
      return null;
    }
  };
  return <MadeFiles made={made} from={from} onFetch={take} when={when && ((id) => when(items.findIndex((x) => x.id === id)))} />;
}

function Reply({ chat, peers, turn, r, agents, group, onRetry }: { chat: HoChat; peers: Peer[]; turn: number; r: HoReply; agents: HoAgent[] | null; group: boolean; onRetry?: () => void }) {
  const kind = stateKind(r.state);
  // 回复里只有编号；它已经删掉时，名字和头像用会话里记着的
  const who = peers.find((p) => samePeer(p, r)) ?? r;
  if (kind === "wait" && !group && chat.waiting.length > 0) return null; // 下面的卡片已经说了
  const face = (size: number, busy = false) => <PeerFace kind={who.kind} bot={faceOf(who, agents)} size={size} mood={busy ? "busy" : undefined} />;
  const where = group && tellApart(who, peers, agents);
  const request = chat.turns[turn];
  const direct = kind === "ok" && !group && !request.summary && !request.auto && !request.proactive &&
    request.replies.length === 1 && chat.peers.length === 1 && samePeer(chat.peers[0], r);
  const canSuggest = direct && r.text?.includes("aleph-specialist");
  const answer = <Bubbles text={r.text} turn={request.at} group={group} allowSkill={direct}
    question={direct ? { id: chat.message_ids?.[r.request], text: request.text } : undefined} />;
  const asked = r.asked?.map((id) => peerName({ host: r.host, kind: r.kind, profile: id }, agents)).join(t("、"));
  return (
    <div className={group ? "reply reply-named" : "reply"} data-mark={`t${turn}`}>
      {group && (
        <p className="reply-who" data-nofind>
          {face(28, kind === "run")}
          <strong>{peerName(who, agents)}</strong>
          {where && <small>{where}</small>}
        </p>
      )}
      {asked && kind !== "run" && (
        <p className="steps-line" data-nofind>
          {t("问了 {name}", { name: asked })}
        </p>
      )}
      {kind === "wait" && <p className="reply-note">{t("等你批准")}</p>}
      {kind === "run" && group && (
        <p className="reply-note">
          {t("正在回答…")}
          {r.since !== undefined && <Ticker since={r.since} />}
        </p>
      )}
      {kind === "run" && !group && (
        <Live face={face(30, true)} since={r.since}>
          {t("正在回答…")}
        </Live>
      )}
      {kind === "ok" && (r.text
        ? canSuggest ? <SpecialistReply question={request.text} text={r.text}>{answer}</SpecialistReply> : answer
        : <p className="bub bub-end">{t("做完了，没有回复内容。")}</p>)}
      {(kind === "calm" || kind === "bad") && <Fail calm={kind === "calm"} text={stateText(r.state)} out={r.text} onRetry={onRetry} />}
      {r.files.length > 0 && <Files chat={chat.id} turn={turn} r={r} from={hostName(who, agents)} />}
      {r.switch && !isOpen(r.state) && (
        <p className="reply-swap" data-nofind>
          <Shuffle size={13} aria-hidden />
          <span>{t(swapKey(r.switch, kind === "ok"), { from: r.switch.from, model: r.switch.model })}</span>
        </p>
      )}
      {kind === "ok" && r.text && !isOpen(r.state) && <Under text={r.text} took={r.elapsed} />}
    </div>
  );
}

// Said 是你说的话；到点自己发的定时工作不是你说的，画成中间一小段。
function Said({ turn, at }: { turn: HoTurn; at: number }) {
  if (turn.proactive) return <ProactiveStamp at={Date.parse(turn.at) / 1000} />;
  if (turn.auto)
    return (
      <div className="said-auto" data-mark={`t${at}`}>
        <span>
          <CalendarClock size={13} aria-hidden />
          {t("定时工作")} · {stampOf(Date.parse(turn.at) / 1000)}
        </span>
        <p>{turn.text}</p>
      </div>
    );
  return (
    <div className="ho-said" data-mark={`t${at}`}>
      <UserMsg text={turn.summary ? t("把上面的回复汇总成一份。") : turn.text} />
      {turn.write && (
        <p className="ho-used">
          <PencilLine size={12} aria-hidden />
          {t("可改文件")}
        </p>
      )}
    </div>
  );
}

const clock = (at: string) => new Intl.DateTimeFormat(document.documentElement.lang || undefined, { timeStyle: "short" }).format(new Date(at));

// WaitCard 在等批准时出现。Aleph 不能批准，只给一个去 Hostower 的链接；批准以后这里自己接着显示。
function WaitCard({ chat, peers, agents }: { chat: HoChat; peers: Peer[]; agents: HoAgent[] | null }) {
  const replies = chat.turns.at(-1)?.replies ?? [];
  const who = (id: string): Peer | undefined => {
    const r = replies.find((r) => r.request === id);
    return r && (peers.find((p) => samePeer(p, r)) ?? r);
  };
  return (
    <div className="approval" role="group" aria-label={t("在等你批准")} data-nofind>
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
                {p && <strong>{[peerName(p, agents), tellApart(p, peers, agents) || hostName(p, agents)].join(" · ")}</strong>}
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

// onRetry 把没做成的那条再发一次；群聊里只再问那一个。children 是正在发的和排着的，接在说过的后面。
export function HostowerThread({ hs, books, onRetry, children }: { hs: Hostower; books?: BookLine[]; onRetry?: (turn: HoTurn, r: HoReply) => void; children?: ReactNode }) {
  const { chat, peers, agents } = hs; // peers 是这个会话里的助手，带着主机的别名
  const group = !!chat && peers.length > 1;
  const turns = useMemo(
    () =>
      chat?.turns.map((x, i) => {
        const sec = Date.parse(x.at) / 1000;
        const last = i === chat.turns.length - 1 && !isBusy(chat) && !moving(chat) && !x.summary && !x.proactive; // 下一条马上就发的先不放“再试一次”，不然冒出来一下又收回去，下面的跟着跳
        return (
          <div key={i} className="turn">
            {!x.auto && !x.proactive && (i === 0 || sec - Date.parse(chat.turns[i - 1].at) / 1000 > 3600) && <time className="stamp">{stampOf(sec)}</time>}
            <Said turn={x} at={i} />
            {x.replies.map((r) => (
              <Reply key={peerKey(r)} chat={chat} peers={peers} turn={i} r={r} agents={agents} group={group} onRetry={last && onRetry ? () => onRetry(x, r) : undefined} />
            ))}
            <DownloadSlot turn={x.at} />
          </div>
        );
      }),
    [chat, peers, agents, group, onRetry],
  );
  return (
    <>
      {withBooks(turns, books)}
      {children}
      {chat && chat.waiting.length > 0 && <WaitCard chat={chat} peers={peers} agents={agents} />}
      {chat && hs.running && !chat.mine && (
        <p className="ho-elsewhere" data-nofind>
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
