import { Ellipsis, LoaderCircle, PencilLine, Plus, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { get } from "../../api";
import type { Chat, ChatHit, ChatSummary } from "../../api";
import { ago, t } from "../../i18n";
import { ChatSheet } from "./ChatSheet";
import { AGENT_NAMES } from "./Composer";

interface ListProps {
  list: ChatSummary[] | null;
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

export function ChatList({ list, current, onPick, onRenamed, onRemoved }: ListProps) {
  const [more, setMore] = useState<ChatSummary | null>(null);
  const [q, setQ] = useState("");
  const word = q.trim();
  const hits = useFind(word);
  const rows: (ChatSummary & Partial<ChatHit>)[] | null = word ? hits : list;
  return (
    <nav className="chats" aria-label={t("会话")}>
      <button type="button" className="chats-new" onClick={() => onPick("new")}>
        <Plus size={18} aria-hidden />
        {t("新对话")}
      </button>
      {list && list.length >= searchFrom && (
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
      {rows === null ? (
        <p className="dim chats-hint">{t("正在读取…")}</p>
      ) : rows.length === 0 ? (
        <p className="dim chats-hint">{word ? t("没有聊过“{q}”。", { q: word }) : t("还没有对话。")}</p>
      ) : (
        <ul>
          {rows.map((c) => (
            <li key={c.id} className={c.id === current ? "chats-row chats-on" : "chats-row"}>
              <button type="button" className="chats-item" aria-current={c.id === current ? "page" : undefined} onClick={() => onPick(c.id)}>
                <span className="chats-name ellipsis">{word ? <Mark text={c.title || t("新对话")} q={word} /> : c.title || t("新对话")}</span>
                {word && c.snippet && (
                  <span className="chats-snip">
                    {c.role === "user" && `${t("我")}${t("：")}`}
                    <Mark text={c.snippet} q={word} />
                  </span>
                )}
                <span className="chats-sub ellipsis">
                  {c.running && <LoaderCircle size={12} className="spin" aria-hidden />}
                  {[AGENT_NAMES[c.agent ?? "hermes"], c.running ? t("正在回答…") : ago(word && c.at ? c.at : c.updated), word && (c.n ?? 0) > 1 && t("{n} 处", { n: c.n! })].filter(Boolean).join(" · ")}
                </span>
              </button>
              <button type="button" className="icon-btn chats-more" onClick={() => setMore(c)} aria-label={t("“{name}”的更多操作", { name: c.title || t("新对话") })} title={t("更多")} aria-haspopup="dialog">
                <Ellipsis size={18} strokeWidth={2} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      {more && <ChatSheet chat={more} onRenamed={(title) => onRenamed(more.id, title)} onRemoved={() => onRemoved(more.id)} onClose={() => setMore(null)} />}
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
