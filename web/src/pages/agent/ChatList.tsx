import { LoaderCircle, PencilLine, Plus } from "lucide-react";
import { useRef, useState } from "react";
import { send } from "../../api";
import type { Chat, ChatSummary } from "../../api";
import { ago, t } from "../../i18n";
import { AGENT_NAMES } from "./Composer";

export function ChatList({ list, current, onPick }: { list: ChatSummary[] | null; current: string | null; onPick: (id: string) => void }) {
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
            <li key={c.id}>
              <button type="button" className={`chats-item ${c.id === current ? "chats-on" : ""}`} aria-current={c.id === current ? "page" : undefined} onClick={() => onPick(c.id)}>
                <span className="ellipsis">{c.title || t("新对话")}</span>
                {c.agent && c.agent !== "hermes" && <span className="chats-agent">{AGENT_NAMES[c.agent]}</span>}
                <span className="chats-when">{c.running ? <LoaderCircle size={13} className="spin" aria-label={t("正在回答…")} /> : ago(c.updated)}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </nav>
  );
}

// ChatTitle 是对话顶上的标题：点一下就能改，回车或点别处保存，Esc 不改。改过的标题不会再被自动起的标题盖掉。
export function ChatTitle({ chat, onSaved, onError }: { chat: Chat | null; onSaved: (title: string) => void; onError: (e: string) => void }) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState("");
  const busy = useRef(false);
  const title = chat?.title || t("新对话");
  if (!chat || !editing)
    return (
      <h2 className="chat-title">
        {chat ? (
          <button
            type="button"
            className="chat-title-btn"
            title={t("改标题")}
            onClick={() => {
              setValue(chat.title);
              setEditing(true);
            }}
          >
            <span className="ellipsis">{title}</span>
            <PencilLine size={15} aria-hidden className="chat-title-pen" />
            <span className="sr-only">{t("改标题")}</span>
          </button>
        ) : (
          <span className="ellipsis">{title}</span>
        )}
      </h2>
    );
  const save = async () => {
    if (busy.current) return;
    const next = value.trim().replace(/\s+/g, " ");
    if (!next || next === chat.title) {
      setEditing(false);
      return;
    }
    busy.current = true;
    try {
      const r = await send<{ title: string }>("PUT", `/chats/${encodeURIComponent(chat.id)}/title`, { title: next });
      onSaved(r.title);
      setEditing(false);
    } catch (e) {
      onError((e as Error).message);
    } finally {
      busy.current = false;
    }
  };
  return (
    <form
      className="chat-title-form"
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <input
        className="chat-title-input"
        aria-label={t("对话标题")}
        autoFocus
        maxLength={80}
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onFocus={(e) => e.target.select()}
        onBlur={save}
        onKeyDown={(e) => {
          if (e.key === "Escape") setEditing(false);
        }}
      />
    </form>
  );
}
