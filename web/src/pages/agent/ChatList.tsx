import { Ellipsis, LoaderCircle, PencilLine, Plus } from "lucide-react";
import { useState } from "react";
import type { Chat, ChatSummary } from "../../api";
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

export function ChatList({ list, current, onPick, onRenamed, onRemoved }: ListProps) {
  const [more, setMore] = useState<ChatSummary | null>(null);
  return (
    <nav className="chats" aria-label={t("会话")}>
      <button type="button" className="chats-new" onClick={() => onPick("new")}>
        <Plus size={18} aria-hidden />
        {t("新对话")}
      </button>
      {list === null ? (
        <p className="dim chats-hint">{t("正在读取…")}</p>
      ) : list.length === 0 ? (
        <p className="dim chats-hint">{t("还没有对话。")}</p>
      ) : (
        <ul>
          {list.map((c) => (
            <li key={c.id} className={c.id === current ? "chats-row chats-on" : "chats-row"}>
              <button type="button" className="chats-item" aria-current={c.id === current ? "page" : undefined} onClick={() => onPick(c.id)}>
                <span className="chats-name ellipsis">{c.title || t("新对话")}</span>
                <span className="chats-sub ellipsis">
                  {c.running && <LoaderCircle size={12} className="spin" aria-hidden />}
                  {[AGENT_NAMES[c.agent ?? "hermes"], c.running ? t("正在回答…") : ago(c.updated)].join(" · ")}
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
