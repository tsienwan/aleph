import { ArrowUp, Brain, Check, ChevronDown, ChevronRight, CircleHelp, FilePenLine, FileText, LoaderCircle, Send, ShieldAlert, TriangleAlert, Wrench } from "lucide-react";
import { createContext, useContext, useState } from "react";
import { Link } from "react-router-dom";
import { send } from "../../api";
import type { Attachment, ChatMessage, Made, RunView, ToolUse } from "../../api";
import { BotFace } from "../../components/BotFace";
import { BrandMark } from "../../components/BrandMark";
import { CopyButton, Markdown } from "../../components/Markdown";
import { parseDraft, platformName } from "../../draft";
import type { Platform } from "../../draft";
import { haptic } from "../../haptics";
import { k, t } from "../../i18n";
import { MadeFiles } from "./Made";

export const MAX_FILE = 20 << 20;
export const MAX_FILES = 10;
export const fileURL = (id: string) => `/api/v1/chats/files/${encodeURIComponent(id)}`;
export const isImage = (type: string) => /^image\/(png|jpeg|gif|webp)$/.test(type);

export function size(n: number): string {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} B`;
}

// 思考强度：值是各家 Agent 认的写法，空的表示用默认。
export const EFFORTS: Record<string, string> = { "": k("默认思考"), none: k("不思考"), minimal: k("略想一下"), low: k("少想"), medium: k("适中"), high: k("多想"), xhigh: k("深入思考"), max: k("尽力思考"), ultra: k("极限思考") };

// tidy 整理工具的输出：统一换行、去掉首尾空行、连着的空行只留一行。
function tidy(s: string | undefined): string {
  return (s ?? "").replace(/\r\n?/g, "\n").replace(/[ \t]+\n/g, "\n").replace(/\n{3,}/g, "\n\n").trim();
}

function ToolLine({ tool }: { tool: ToolUse }) {
  const [open, setOpen] = useState(false);
  const preview = tidy(tool.preview);
  const result = tidy(tool.result);
  const detail = preview || result;
  const summary = preview.split("\n", 1)[0];
  const icon = !tool.done ? <LoaderCircle size={14} className="spin" aria-hidden /> : tool.error ? <TriangleAlert size={14} aria-hidden /> : <Check size={14} aria-hidden />;
  return (
    <li className={`tool ${tool.error ? "tool-bad" : ""}`}>
      <button type="button" className="tool-head" aria-expanded={open} disabled={!detail} onClick={() => setOpen(!open)}>
        <Wrench size={14} aria-hidden />
        <span className="tool-title">
          <span className="tool-name">{tool.tool || t("工具")}</span>
          {summary && <span className="tool-sum ellipsis">{summary}</span>}
        </span>
        {tool.done && tool.duration ? <span className="tool-time">{t("{s} 秒", { s: tool.duration.toFixed(1) })}</span> : null}
        <span className="tool-state">{icon}</span>
      </button>
      {open && detail && (
        <div className="tool-body">
          {preview && <pre className="tool-cmd">{preview}</pre>}
          {result && result !== preview && <pre className="tool-out">{result}</pre>}
        </div>
      )}
    </li>
  );
}

// ToolGroup 把一轮里调用的工具收成一行：默认收起，只写调用了几次、有没有出错，点开才逐条列出。
function ToolGroup({ tools }: { tools: ToolUse[] }) {
  const [open, setOpen] = useState(false);
  const running = tools.find((x) => !x.done);
  const failed = tools.filter((x) => x.error).length;
  return (
    <div className={`tools-group ${open ? "tools-open" : ""}`}>
      <button type="button" className="tools-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        {running ? <LoaderCircle size={15} className="spin" aria-hidden /> : <Wrench size={15} aria-hidden />}
        <span className="tools-count">{running ? t("正在调用工具") : tools.length === 1 ? t("调用了 1 次工具") : t("调用了 {n} 次工具", { n: tools.length })}</span>
        {failed > 0 && (
          <span className="tools-bad">
            <TriangleAlert size={13} aria-hidden />
            {t("{n} 次出错", { n: failed })}
          </span>
        )}
        <ChevronDown size={16} className="tools-chev" aria-hidden />
      </button>
      {open && (
        <ul className="tools" aria-label={t("工具")}>
          {tools.map((x, i) => (
            <ToolLine key={x.id || i} tool={x} />
          ))}
        </ul>
      )}
    </div>
  );
}

// Thinking 是模型的思考过程：默认收起，正在想的时候标题会动。
function Thinking({ text, live }: { text: string; live: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <div className={`think ${open ? "think-open" : ""}`}>
      <button type="button" className="think-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Brain size={15} aria-hidden />
        <span className={live ? "think-live" : ""}>{live ? t("正在思考…") : t("思考过程")}</span>
        <ChevronRight size={15} className="think-chev" aria-hidden />
      </button>
      {open && <div className="think-body">{text}</div>}
    </div>
  );
}

// BotSlot 是正在和哪个智能体聊：回答前面放它的头像，不是智能体就放 Aleph 的标志。
export const BotSlot = createContext<{ face?: string } | undefined>(undefined);

// 还在写的回答里，交文件的记号（MEDIA:路径）先不显示；写完以后后端会去掉它，换成下面的文件
const marks = /^[ \t\-*•>`"'_]*MEDIA:.*$\n?/gim;

export function Answer({ m, live, waiting }: { m: { text: string; made?: Made[]; at?: number; think?: string; tools?: ToolUse[]; error?: string; state?: string }; live?: boolean; waiting?: boolean }) {
  const text = live ? m.text.replace(marks, "") : m.text;
  const thinking = !!live && !m.text && !m.tools?.some((x) => !x.done);
  const bot = useContext(BotSlot);
  return (
    <div className="msg msg-agent">
      <span className={bot ? "msg-avatar bot-avatar" : "msg-avatar"} aria-hidden>
        {bot ? <BotFace face={bot.face} size={26} live={!!live} mood={live ? "busy" : "idle"} /> : <BrandMark size={24} live={!!live} />}
      </span>
      <div className="msg-body">
        {m.think ? <Thinking text={m.think} live={thinking} /> : null}
        {!!m.tools?.length && <ToolGroup tools={m.tools} />}
        {text ? (
          <Markdown text={text} />
        ) : live && !waiting && !m.think ? (
          <p className="typing" aria-label={t("正在回答…")}>
            <span />
            <span />
            <span />
          </p>
        ) : null}
        {!!m.made?.length && <MadeFiles made={m.made} at={m.at ?? 0} />}
        {m.state === "cancelled" && <p className="msg-note">{t("已停止")}</p>}
        {m.error && (
          <p className="msg-error" role="alert">
            {m.error}
          </p>
        )}
        {!live && m.text && (
          <div className="msg-actions">
            <CopyButton text={m.text} label={t("复制回答")} bare />
          </div>
        )}
      </div>
    </div>
  );
}

function Files({ files }: { files: Attachment[] }) {
  return (
    <div className="msg-files">
      {files.map((f) =>
        isImage(f.type) ? (
          <a key={f.id} className="msg-img" href={fileURL(f.id)} target="_blank" rel="noopener noreferrer" title={f.name}>
            <img src={fileURL(f.id)} alt={f.name} loading="lazy" />
          </a>
        ) : (
          <a key={f.id} className="file-chip" href={fileURL(f.id)} download={f.name} title={f.name}>
            <FileText size={18} aria-hidden />
            <span className="file-chip-text">
              <span className="ellipsis">{f.name}</span>
              <small>{size(f.size)}</small>
            </span>
          </a>
        ),
      )}
    </div>
  );
}

// 确认发布草稿时 Aleph 代你发的那条：整块草稿太长，显示成一张小卡片，点开是那份草稿。
const confirmRe = /^我确认发布这份草稿（编号 (d_[0-9a-f]+)）/;

function ConfirmedMsg({ id, text }: { id: string; text: string }) {
  const fence = /(?:```|~~~)draft\n([\s\S]*?)\n(?:```|~~~)\s*$/.exec(text);
  const d = fence ? parseDraft(fence[1]) : null;
  return (
    <div className="msg msg-user">
      <Link to={`/drafts/${encodeURIComponent(id)}`} className="msg-confirm">
        <span className="msg-confirm-icon">
          <Send size={16} aria-hidden />
        </span>
        <span className="msg-confirm-text">
          <strong>{d ? t("确认发布到{p}", { p: platformName(d.platform) }) : t("确认发布草稿")}</strong>
          <small className="ellipsis">{d?.title || d?.body.split("\n")[0] || id}</small>
        </span>
        <ChevronRight size={18} aria-hidden />
      </Link>
    </div>
  );
}

export function UserMsg({ text, files, sending, draft }: { text: string; files?: Attachment[]; sending?: boolean; draft?: Platform }) {
  const confirmed = confirmRe.exec(text);
  if (confirmed) return <ConfirmedMsg id={confirmed[1]} text={text} />;
  return (
    <div className={`msg msg-user ${sending ? "msg-sending" : ""}`}>
      {!!files?.length && <Files files={files} />}
      {text && <p className="msg-bubble">{text}</p>}
      {draft && (
        <span className="msg-draft">
          <FilePenLine size={13} aria-hidden /> {t("写成{p}草稿", { p: platformName(draft) })}
        </span>
      )}
    </div>
  );
}

export function Bubble({ m }: { m: ChatMessage }) {
  if (m.role === "user") return <UserMsg text={m.text} files={m.files} draft={m.draft} />;
  return <Answer m={m} />;
}

// 最常见的两种：Hermes 给的说明是一大段英文，换成一句话。
function scriptNote(command = ""): string {
  if (/^browser_exec\b/.test(command)) return t("它要在 Hermes 那台机器上运行一段脚本来操作浏览器。");
  if (/^execute_code\b/.test(command)) return t("它要在 Hermes 那台机器上运行一段 Python 脚本。");
  return "";
}

export function ApprovalCard({ run, onError }: { run: RunView; onError: (e: string | null) => void }) {
  const [busy, setBusy] = useState(false);
  const a = run.approval;
  if (!a) return null;
  const note = scriptNote(a.command) || a.description;
  const answer = async (choice: "once" | "session" | "deny") => {
    haptic("tap");
    setBusy(true);
    onError(null);
    try {
      await send("POST", `/chats/runs/${encodeURIComponent(run.id)}/approval`, { choice, id: a.id ?? "" });
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="approval" role="group" aria-label={t("Agent 在等你批准")}>
      <div className="approval-head">
        <span className="approval-icon" aria-hidden>
          <ShieldAlert size={18} />
        </span>
        <strong>{t("Agent 想做一件需要你同意的事")}</strong>
      </div>
      {note && <p className="approval-text">{note}</p>}
      {a.command && <pre className="approval-cmd">{a.command}</pre>}
      {a.detail && <pre className="approval-cmd">{a.detail}</pre>}
      <div className="approval-actions">
        {a.session && (
          <button type="button" className="btn btn-soft approval-all" disabled={busy} onClick={() => answer("session")} title={t("这个会话里，同一类操作不再问你")}>
            {t("这次对话都允许")}
          </button>
        )}
        <button type="button" className="btn btn-soft" disabled={busy} onClick={() => answer("deny")}>
          {t("拒绝")}
        </button>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={() => answer("once")}>
          {t("允许这一次")}
        </button>
      </div>
    </div>
  );
}

// QuestionCard 是 Agent 做到一半来问你：点一个选项就回答；能选几个的先勾好再交；都不合适就自己写。
export function QuestionCard({ run, onError }: { run: RunView; onError: (e: string | null) => void }) {
  const [busy, setBusy] = useState(false);
  const [text, setText] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const q = run.question;
  if (!q) return null;
  const answer = async (v: string) => {
    haptic("tap");
    setBusy(true);
    onError(null);
    try {
      await send("POST", `/chats/runs/${encodeURIComponent(run.id)}/answer`, { id: q.id, answer: v });
    } catch (e) {
      onError((e as Error).message);
      setBusy(false);
    }
  };
  const own = text.trim();
  const flip = (c: string) => setPicked((l) => (l.includes(c) ? l.filter((x) => x !== c) : [...l, c]));
  // 勾选的按原来的顺序排；自己写的接在后面一起交
  const all = [...q.choices.filter((c) => picked.includes(c)), ...(own ? [own] : [])];
  return (
    <div className="approval question" role="group" aria-label={t("Agent 在等你回答")}>
      <div className="approval-head">
        <span className="approval-icon" aria-hidden>
          <CircleHelp size={18} />
        </span>
        <strong>{t("Agent 想问你")}</strong>
      </div>
      <p className="approval-text question-text">{q.text}</p>
      {q.choices.length > 0 && (
        <div className="question-list">
          {q.choices.map((c) => (
            <button key={c} type="button" className="question-opt" disabled={busy} role={q.multi ? "checkbox" : undefined} aria-checked={q.multi ? picked.includes(c) : undefined} onClick={() => (q.multi ? flip(c) : answer(c))}>
              {q.multi && <span className="question-box">{picked.includes(c) && <Check size={14} strokeWidth={3} aria-hidden />}</span>}
              <span>{c}</span>
              {!q.multi && <ChevronRight size={17} strokeWidth={2} aria-hidden />}
            </button>
          ))}
        </div>
      )}
      <form
        className="question-own"
        onSubmit={(e) => {
          e.preventDefault();
          if (all.length && !busy) answer(q.multi ? all.join(", ") : own);
        }}
      >
        <input value={text} onChange={(e) => setText(e.target.value)} maxLength={1000} enterKeyHint="send" autoComplete="off" disabled={busy} placeholder={q.choices.length ? t("都不合适，自己写") : t("写下你的回答")} aria-label={t("你的回答")} />
        <button type="submit" className="btn btn-primary" disabled={busy || (q.multi ? all.length === 0 : !own)} aria-label={t("回答")} title={t("回答")}>
          <ArrowUp size={18} strokeWidth={2.4} aria-hidden />
        </button>
      </form>
    </div>
  );
}
