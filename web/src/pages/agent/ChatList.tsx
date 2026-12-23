import { Ellipsis, LoaderCircle, PencilLine, Plus, Search, ShieldAlert, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { get } from "../../api";
import type { Chat, ChatHit, ChatSummary, HoBrief } from "../../api";
import { faceIcon } from "../../components/BotFace";
import { HostowerLogo } from "../../components/Logos";
import type { IconType } from "../../components/Logos";
import { ago, t } from "../../i18n";
import { ChatSheet } from "./ChatSheet";
import { HostowerSheet, isOwn, whoLine } from "./HostowerThread";
import { hoKey, mergeRows } from "./hochat";
import { AGENT_LOGOS, botNow, ownName, peerLogo } from "./names";
import type { Hostower } from "./useHostower";

interface ListProps {
  list: ChatSummary[] | null;
  hs: Hostower; // Hostower 那边的会话，和 Aleph 自己的按时间排在一起
  current: string | null;
  onPick: (id: string) => void;
  onRenamed: (id: string, title: string) => void;
  onRemoved: (id: string) => void;
}

const searchFrom = 4; // 会话不多时一眼就看得完，不放搜索框

// useFind 在聊过的内容里找：停下来一小会儿才去问，没问到之前先留着上一次的。q 为空时是 null。
function useFind(q: string): ChatHit[] | null {
  const [hits, setHits] = useState<ChatHit[] | null>(null);
  useEffect(() => {
    if (!q) return setHits(null);
    const ctl = new AbortController();
    const timer = window.setTimeout(() => {
      get<{ chats: ChatHit[] }>(`/chats/search?q=${encodeURIComponent(q)}`, ctl.signal).then((d) => setHits(d.chats), () => null);
    }, 220);
    return () => {
      window.clearTimeout(timer);
      ctl.abort();
    };
  }, [q]);
  return q ? hits : null;
}

// Mark 把命中的字标出来。
function Mark({ text, q }: { text: string; q: string }) {
  const i = text.toLowerCase().indexOf(q.toLowerCase());
  if (i < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  );
}

// Line 是列表里的一行：标题，下面是跟谁聊的、什么状态，右边是“更多”。
function Line({ id, title, on, q, logo: Logo, sub, snip, onPick, onMore }: { id: string; title: string; on: boolean; q: string; logo: IconType; sub: ReactNode; snip?: ReactNode; onPick: (id: string) => void; onMore: () => void }) {
  return (
    <li className={on ? "chats-row chats-on" : "chats-row"}>
      <button type="button" className="chats-item" aria-current={on ? "page" : undefined} onClick={() => onPick(id)}>
        <span className="chats-name ellipsis">{q ? <Mark text={title} q={q} /> : title}</span>
        {snip}
        <span className="chats-sub">
          <Logo size={14} aria-hidden />
          {sub}
        </span>
      </button>
      <button type="button" className="icon-btn chats-more" onClick={onMore} aria-label={t("“{name}”的更多操作", { name: title })} title={t("更多")} aria-haspopup="dialog">
        <Ellipsis size={18} strokeWidth={2} aria-hidden />
      </button>
    </li>
  );
}

const words = (...x: (string | false | undefined)[]) => <span className="ellipsis">{x.filter(Boolean).join(" · ")}</span>;

export function ChatList({ list, hs, current, onPick, onRenamed, onRemoved }: ListProps) {
  const [more, setMore] = useState<ChatSummary | null>(null);
  const [moreHo, setMoreHo] = useState<HoBrief | null>(null);
  const [q, setQ] = useState("");
  const word = q.trim();
  const hits = useFind(word);
  const own: (ChatSummary & Partial<ChatHit>)[] | null = word ? hits : list;
  const far = hs.list ?? [];
  // Hostower 那边没有按内容找的接口，只按标题找
  const rows = own && mergeRows(own, word ? far.filter((x) => x.title.toLowerCase().includes(word.toLowerCase())) : far);
  return (
    <nav className="chats" aria-label={t("会话")}>
      <button type="button" className="chats-new" onClick={() => onPick("new")}>
        <Plus size={18} aria-hidden />
        {t("新对话")}
      </button>
      {list && list.length + far.length >= searchFrom && (
        <div className="search chats-find" role="search">
          <Search size={17} strokeWidth={1.8} aria-hidden />
          <input type="search" enterKeyHint="search" autoComplete="off" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("在聊过的内容里找")} aria-label={t("在聊过的内容里找")} />
          {q && (
            <button type="button" className="chats-clear" onClick={() => setQ("")} aria-label={t("清掉")}>
              <X size={16} strokeWidth={2} aria-hidden />
            </button>
          )}
        </div>
      )}
      {hs.on && hs.trouble && (
        <p className="chats-trouble" role="status">
          <TriangleAlert size={15} aria-hidden />
          <span>
            {t("Hostower 的会话没读到。")}
            {hs.trouble} <Link to="/settings/hostower">{t("去设置")}</Link>
          </span>
        </p>
      )}
      {rows === null ? (
        <p className="dim chats-hint">{t("正在读取…")}</p>
      ) : rows.length === 0 ? (
        hs.on && !hs.list && !hs.trouble ? (
          <p className="dim chats-hint">{t("正在读取…")}</p>
        ) : (
          <p className="dim chats-hint">{word ? t("没有聊过“{q}”。", { q: word }) : t("还没有对话。")}</p>
        )
      ) : (
        <ul>
          {rows.map(({ own: c, ho }) => {
            if (ho) {
              const live = ho.open.length > 0;
              return (
                <Line
                  key={hoKey(ho.id)}
                  id={hoKey(ho.id)}
                  title={ho.title || t("新对话")}
                  on={hoKey(ho.id) === current}
                  q={word}
                  logo={isOwn(ho.peers, hs.agents) || (ho.peers.length === 1 && ho.peers[0].profile) ? peerLogo(ho.peers[0], hs.agents) : HostowerLogo}
                  sub={
                    <>
                      {ho.waiting ? <ShieldAlert size={13} className="chats-wait" aria-hidden /> : live ? <LoaderCircle size={12} className="spin" aria-hidden /> : ho.bad ? <TriangleAlert size={12} aria-hidden /> : null}
                      {/* 状态写在前面：主机名长时截掉的是后面的 */}
                      {ho.waiting ? words(t("等你批准"), whoLine(ho.peers, hs.agents)) : live ? words(t("正在回答…"), whoLine(ho.peers, hs.agents)) : words(ho.bad && t("没有做成"), whoLine(ho.peers, hs.agents), ago(Date.parse(ho.at) / 1000))}
                    </>
                  }
                  onPick={onPick}
                  onMore={() => setMoreHo(ho)}
                />
              );
            }
            const x: ChatSummary & Partial<ChatHit> = c;
            const agent = x.agent ?? "hermes";
            const bot = x.bot && botNow(x.bot, hs.agents);
            return (
              <Line
                key={x.id}
                id={x.id}
                title={x.title || t("新对话")}
                on={x.id === current}
                q={word}
                logo={bot ? faceIcon(bot.face) : AGENT_LOGOS[agent]}
                snip={
                  word && x.snippet ? (
                    <span className="chats-snip">
                      {x.role === "user" && `${t("我")}${t("：")}`}
                      <Mark text={x.snippet} q={word} />
                    </span>
                  ) : undefined
                }
                sub={
                  <>
                    {x.running && <LoaderCircle size={12} className="spin" aria-hidden />}
                    {words(bot ? bot.name : ownName(agent, hs.agents), x.running ? t("正在回答…") : ago(word && x.at ? x.at : x.updated), !!word && (x.n ?? 0) > 1 && t("{n} 处", { n: x.n! }))}
                  </>
                }
                onPick={onPick}
                onMore={() => setMore(x)}
              />
            );
          })}
        </ul>
      )}
      {more && <ChatSheet chat={more} onRenamed={(title) => onRenamed(more.id, title)} onRemoved={() => onRemoved(more.id)} onClose={() => setMore(null)} />}
      {moreHo && <HostowerSheet chat={moreHo} onClose={() => setMoreHo(null)} />}
    </nav>
  );
}

// ChatHead 是对话顶上那一行里的标题和“更多”：点标题直接改名，“更多”里有改名和删除。改过的标题不会再被自动起的标题盖掉。
export function ChatHead({ chat, onRenamed, onRemoved }: { chat: Chat | null; onRenamed: (id: string, title: string) => void; onRemoved: (id: string) => void }) {
  const [open, setOpen] = useState<"menu" | "rename" | null>(null);
  const title = chat?.title || t("新对话");
  if (!chat)
    return (
      <h2 className="chat-title">
        <span className="ellipsis">{title}</span>
      </h2>
    );
  return (
    <>
      <h2 className="chat-title">
        <button type="button" className="chat-title-btn" title={t("改标题")} onClick={() => setOpen("rename")} aria-haspopup="dialog">
          <span className="ellipsis">{title}</span>
          <PencilLine size={15} aria-hidden className="chat-title-pen" />
          <span className="sr-only">{t("改标题")}</span>
        </button>
      </h2>
      <button type="button" className="icon-btn" onClick={() => setOpen("menu")} aria-label={t("“{name}”的更多操作", { name: title })} title={t("更多")} aria-haspopup="dialog">
        <Ellipsis size={20} aria-hidden />
      </button>
      {open && <ChatSheet chat={chat} start={open} onRenamed={(x) => onRenamed(chat.id, x)} onRemoved={() => onRemoved(chat.id)} onClose={() => setOpen(null)} />}
    </>
  );
}
