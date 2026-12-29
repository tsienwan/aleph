import { parseBookReply } from "../../bookIntent";
import { BookProposal, bookPrompt } from "./BookProposal";
import { ArrowUp, Brain, Check, ChevronDown, ChevronRight, CircleHelp, CircleSlash, FilePenLine, FileText, LoaderCircle, MessagesSquare, RotateCcw, Send, ShieldAlert, TriangleAlert, Wrench } from "lucide-react";
import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { send } from "../../api";
import type { Attachment, Bot, ChatMessage, Made, RunView, ToolUse } from "../../api";
import { At } from "../../components/At";
import { CopyButton, Markdown } from "../../components/Markdown";
import { parseDraft, platformName } from "../../draft";
import type { Platform } from "../../draft";
import { haptic } from "../../haptics";
import { useHosts } from "../../hosts";
import { k, t } from "../../i18n";
import { visibleServices } from "../../skillCredentials";
import { parseSkillProposal } from "../../skillProposal";
import { askOf, bubbles, draftIn, isDraft, length } from "./hochat";
import { MadeFiles } from "./Made";
import { renderResourceTable } from "./ResourceTable";
import { PeerFace } from "./PersonFace";
import { questionOf } from "./proposal";
import { creatorPrompt } from "./SkillCreator";
import { contentQuestion, contentTitle, skillLabel } from "./skillText";
import { SkillProposal } from "./SkillProposal";
import { Ticker, span } from "./Ticker";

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

// Speaker 是正在和谁聊：它在干活时，底下放的是它的头像；mate 说出它问过的队友叫什么。
export const Speaker = createContext<{ kind: string; bot?: Pick<Bot, "face">; mate: (profile: string) => string }>({ kind: "hermes", mate: (x) => x });

function ToolLine({ tool }: { tool: ToolUse }) {
  const [open, setOpen] = useState(false);
  const { mate } = useContext(Speaker);
  const asked = askOf(tool.preview);
  const preview = asked ? asked.text : tidy(tool.preview);
  const result = tidy(tool.result);
  const detail = preview || result;
  const summary = preview.split("\n", 1)[0];
  const icon = !tool.done ? <LoaderCircle size={14} className="spin" aria-hidden /> : tool.error ? <TriangleAlert size={14} aria-hidden /> : <Check size={14} aria-hidden />;
  const Icon = asked ? MessagesSquare : Wrench;
  return (
    <li className={`tool ${tool.error ? "tool-bad" : ""}`}>
      <button type="button" className="tool-head" aria-expanded={open} disabled={!detail} onClick={() => setOpen(!open)}>
        <Icon size={14} aria-hidden />
        <span className="tool-title">
          <span className={asked ? "tool-name tool-ask" : "tool-name"}>{asked ? t("问了 {name}", { name: mate(asked.profile) }) : tool.tool || t("工具")}</span>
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

// Steps 是这一次怎么做的：思考过程、问过哪些队友、用过的工具。平时收成一行小字，点开才看得到细的。
// 正在做的那一样写在底下（Live），这里只数做完的。
// thought 是想了多少毫秒，答完了才有；以前的回答没记，只写“思考过程”。
function Steps({ think, thought, tools, live }: { think?: string; thought?: number; tools: ToolUse[]; live?: boolean }) {
  const [open, setOpen] = useState(false);
  const { mate } = useContext(Speaker);
  const done = live ? tools.filter((x) => x.done) : tools;
  const asks = done.map((x) => askOf(x.preview)).filter((x) => !!x);
  const mates = [...new Set(asks.map((x) => mate(x.profile)))];
  const used = done.length - asks.length;
  const bad = tools.filter((x) => x.error).length;
  const Icon = mates.length ? MessagesSquare : think ? Brain : Wrench;
  const long = live ? "" : span(thought);
  const label = [think && (long ? t("想了 {t}", { t: long }) : t("思考过程")), mates.length > 0 && t("问了 {name}", { name: mates.join(t("、")) }), used > 0 && (used === 1 ? t("用了 1 次工具") : t("用了 {n} 次工具", { n: used }))].filter(Boolean).join(" · ");
  if (!label) return null;
  return (
    <div className={open ? "steps open" : "steps"} data-nofind>
      <button type="button" className="steps-line" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Icon size={14} aria-hidden />
        <span>{label}</span>
        {bad > 0 && <span className="steps-bad">{t("{n} 次出错", { n: bad })}</span>}
        <ChevronDown size={14} className="steps-chev" aria-hidden />
      </button>
      {open && (
        <div className="steps-body">
          {think && <div className="think-body">{think}</div>}
          {tools.length > 0 && (
            <ul className="tools" aria-label={t("工具")}>
              {tools.map((x, i) => (
                <ToolLine key={x.id || i} tool={x} />
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}

// Live 是它正在干活：底下冒出会动的头像，旁边写着在做什么、已经多久了。since 见 Ticker，不知道就不写。
export function Live({ children, face, since }: { children: ReactNode; face?: ReactNode; since?: number }) {
  const { kind, bot } = useContext(Speaker);
  return (
    <p className="live-line" role="status" data-nofind>
      {face ?? <PeerFace kind={kind} bot={bot} size={30} mood="busy" />}
      <span className="live-text">{children}</span>
      {since !== undefined && <Ticker since={since} />}
    </p>
  );
}

function doing(m: { text: string; tools?: ToolUse[] }, mate: (x: string) => string): ReactNode {
  const now = m.tools?.findLast((x) => !x.done);
  if (!now) return m.text ? t("正在回答…") : t("正在思考…");
  const asked = askOf(now.preview);
  if (asked) return t("正在问 {name}", { name: mate(asked.profile) });
  return (
    <>
      {t("正在用工具")} <code>{tidy(now.preview).split("\n", 1)[0] || now.tool}</code>
    </>
  );
}

// Bubbles 是它说的话：一条回复按段落拆成几个气泡；发布草稿有自己的卡片，不再套一层底色。
export function Bubbles({ text, live, turn, group, allowSkill, question }: { question?: Pick<ChatMessage, "id" | "text">; text: string; live?: boolean; turn?: string; group?: boolean; allowSkill?: boolean }) {
  const hosts = useHosts();
  const draft = useMemo(() => {
    if (allowSkill && !live && !group && text.includes("```aleph-skill")) {
      return parseSkillProposal(text, visibleServices(hosts));
    }
  }, [allowSkill, live, group, text, hosts]);
  const book = allowSkill && !live && !group ? parseBookReply(text) : undefined;
  const parts = useMemo(() => draft || book ? [] : bubbles(text), [draft, book, text]);
  if (book) return <BookProposal key={question?.id || turn} book={book} question={question} />;
  if (draft) return <SkillProposal key={turn} draft={draft} />;
  return parts.map((x, i) => (
    <div key={i} className={`bub${isDraft(x) ? " bub-bare" : x.length > 400 || /^\s*(\||`{3}|~{3})/m.test(x) ? " bub-wide" : ""}`}>
      <Markdown text={x} renderBlock={(block, key, next) => renderResourceTable(block, key, next, live, turn, group)} />
    </div>
  ));
}

// Fail 是没做成的那一条：说清怎么了，最后一条还能再试一次。
// recheck 是确认发布没成时那份草稿的编号：照着旧稿再发会绕过确认，还可能发重，只能回草稿里再确认。
export function Fail({ text, calm, out, onRetry, recheck }: { text: string; calm?: boolean; out?: string; onRetry?: () => void; recheck?: string }) {
  const Icon = calm ? CircleSlash : TriangleAlert;
  return (
    <div className={calm ? "bub bub-end" : "bub bub-end bub-bad"} role={calm ? undefined : "alert"}>
      <p>
        <Icon size={15} strokeWidth={2} aria-hidden />
        <span>{text}</span>
      </p>
      {out && <pre className="ho-out">{out}</pre>}
      {onRetry && (
        <button type="button" className="btn btn-soft btn-sm" onClick={onRetry} data-nofind>
          <RotateCcw size={14} strokeWidth={2.2} aria-hidden />
          {t("再试一次")}
        </button>
      )}
      {recheck && (
        <Link className="btn btn-soft btn-sm" to={`/drafts/${encodeURIComponent(recheck)}`} data-nofind>
          <FilePenLine size={14} strokeWidth={2.2} aria-hidden />
          {t("去创作中心确认")}
        </Link>
      )}
    </div>
  );
}

// 气泡下面的小按钮和用时：平时不显，鼠标移过来、或者是最后一条时才有
export function Under({ text, took }: { text: string; took?: number }) {
  const long = span(took);
  return (
    <div className="reply-acts" data-nofind>
      <CopyButton text={text} label={t("复制回答")} bare />
      {long && <span className="reply-took">{t("用时 {t}", { t: long })}</span>}
    </div>
  );
}

// 还在写的回答里，交文件的记号（MEDIA:路径）先不显示；写完以后后端会去掉它，换成下面的文件
const marks = /^[ \t\-*•>`"'_]*MEDIA:.*$\n?/gim;

export function Answer({ m, live, waiting, onRetry, recheck, question }: { question?: Pick<ChatMessage, "id" | "text">; m: { text: string; run?: string; id?: string; made?: Made[]; at?: number; think?: string; thought?: number; took?: number; since?: number; tools?: ToolUse[]; error?: string; state?: string; proactive?: boolean }; live?: boolean; waiting?: boolean; onRetry?: () => void; recheck?: string }) {
  const { mate } = useContext(Speaker);
  const text = live ? m.text.replace(marks, "") : m.text;
  const stopped = m.state === "cancelled";
  const bad = !live && (!!m.error || m.state === "failed");
  const allowSkill = m.state === "completed" && !waiting && !m.proactive && !m.error && !m.tools?.some(tool => tool.error);
  return (
    <div className="reply" data-mark={m.at ? `a${m.at}` : undefined}>
      <Steps think={m.think} thought={m.thought} tools={m.tools ?? []} live={live} />
      {text.trim() && <Bubbles text={text} live={live} turn={m.run || m.id} allowSkill={allowSkill} question={question} />}
      {!!m.made?.length && <MadeFiles made={m.made} at={m.at ?? 0} />}
      {stopped && !m.error && <Fail calm text={t("已停止")} onRetry={onRetry} recheck={recheck} />}
      {bad && <Fail calm={stopped} text={m.error || t("没有做成")} onRetry={onRetry} recheck={recheck} />}
      {live && !waiting && <Live since={m.since}>{doing(m, mate)}</Live>}
      {!live && m.text && <Under text={m.text} took={m.took} />}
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

// 确认发布时 Aleph 代你发的那条：整块草稿太长，显示成一张小卡片，点开是那份草稿。
const confirmRe = /^我确认发布这份草稿（编号 (d_[0-9a-f]+)）/;
// confirmOf 是这条在确认发布哪份草稿；不是确认发布的就没有。
export const confirmOf = (text: string) => confirmRe.exec(text)?.[1];

function ConfirmedMsg({ id, text }: { id: string; text: string }) {
  const d = parseDraft(draftIn(text) ?? "");
  return (
    <div className="msg msg-user">
      <Link to={`/drafts/${encodeURIComponent(id)}`} className="msg-confirm">
        <span className="msg-confirm-icon">
          <Send size={16} aria-hidden />
        </span>
        <span className="msg-confirm-text">
          <strong>{d ? t("确认发布到{p}", { p: platformName(d.platform) }) : t("确认发布")}</strong>
          <small className="ellipsis">{d?.title || d?.body.split("\n")[0] || id}</small>
        </span>
        <ChevronRight size={18} aria-hidden />
      </Link>
    </div>
  );
}

// 只折叠当前语言和可见服务下逐字相符的固定模板。实际需求完整展示，改过模板则整条照常显示。
function skillQuestionOf(text: string, hosts: boolean) {
  if (text.startsWith(bookPrompt()) && text.slice(bookPrompt().length).trim()) {
    return { body: text.slice(bookPrompt().length), note: bookPrompt().trimEnd(), book: true };
  }
  if (!text.includes("```aleph-skill")) return;
  const prefix = creatorPrompt("", hosts);
  if (!text.startsWith(prefix)) return;
  const body = text.slice(prefix.length);
  if (!body || creatorPrompt(body, hosts) !== text) return;
  return { body, note: prefix.trimEnd() };
}

// sending 是正在交给后端，waiting 是排着队（见 Queue）；children 接在气泡下面。
export function UserMsg({ text, files, sending, waiting, draft, skill, at, children }: { text: string; files?: Attachment[]; sending?: boolean; waiting?: boolean; draft?: Platform; skill?: ChatMessage["skill"]; at?: number; children?: ReactNode }) {
  const hosts = useHosts();
  const content = !skill && !files?.length && !draft ? contentQuestion(text) : undefined;
  const confirmed = confirmOf(text);
  if (confirmed) return <ConfirmedMsg id={confirmed} text={text} />;
  const shortcut = !skill && !draft && !files?.length && (questionOf(text) ?? skillQuestionOf(text, hosts));
  return (
    <div className={`msg msg-user ${sending ? "msg-sending" : waiting ? "msg-wait" : ""}`} data-mark={at ? `a${at}` : undefined}>
      {!!files?.length && <Files files={files} />}
      {shortcut ? (
        <div className="msg-bubble">
          <At text={shortcut.body} />
          <details className="specialist-note">
            <summary><ChevronDown size={14} aria-hidden />{"task" in shortcut ? t("允许主智能体建议分工") : "book" in shortcut ? t("搜索图书") : t("制作技能")}</summary>
            <div>{shortcut.note}</div>
            <CopyButton text={text} />
          </details>
        </div>
      ) : text && (
        <p className="msg-bubble">
          <At text={content?.body ?? text} />
        </p>
      )}
      {skill && <span className="msg-draft"><FilePenLine size={13} aria-hidden /> {skillLabel(skill.id)}</span>}
      {content && <span className="msg-draft"><FilePenLine size={13} aria-hidden /> {contentTitle(content.platform)}</span>}
      {draft && (
        <span className="msg-draft">
          <FilePenLine size={13} aria-hidden /> {platformName(draft)} · {t("内容创作")}
        </span>
      )}
      {children}
    </div>
  );
}

export function Bubble({ m, onRetry, recheck, question }: { question?: Pick<ChatMessage, "id" | "text">; m: ChatMessage; onRetry?: () => void; recheck?: string }) {
  if (m.role === "user") return <UserMsg text={m.text} files={m.files} draft={m.draft} skill={m.skill} at={m.at} />;
  return <Answer m={m} question={question} onRetry={onRetry} recheck={recheck} />;
}

// 最常见的两种：Hermes 给的说明是一大段英文，换成一句话。
function scriptNote(command = ""): string {
  if (/^browser_exec\b/.test(command)) return t("它要在 Hermes 那台机器上运行一段脚本来操作浏览器。");
  if (/^execute_code\b/.test(command)) return t("它要在 Hermes 那台机器上运行一段 Python 脚本。");
  return "";
}

export function ApprovalCard({ run, onError, grow }: { run: RunView; onError: (e: string | null) => void; grow: () => void }) {
  const [busy, setBusy] = useState(false);
  const a = run.approval;
  const body = a?.command || a?.detail || "";
  // 框只有十来行高，放不下时在上面说一声还要往下翻：最要紧的那一句可能就藏在末尾
  const box = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState(false);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const look = () => setMore([...el.querySelectorAll(".approval-text, .approval-cmd")].some((x) => x.scrollHeight > x.clientHeight + 1));
    look();
    const seen = new ResizeObserver(look);
    seen.observe(el);
    return () => seen.disconnect();
  }, [body, a?.description]);
  useEffect(() => grow(), [more, grow]); // 多出这一行卡片就变高了，本来在底部的跟着往下滚，按钮才不会被输入框挡住
  if (!a) return null;
  const note = scriptNote(a.command) || a.description || "";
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
    <div ref={box} className="approval" role="group" aria-label={t("Agent 在等你批准")}>
      <div className="approval-head">
        <span className="approval-icon" aria-hidden>
          <ShieldAlert size={18} />
        </span>
        <strong>{t("Agent 想做一件需要你同意的事")}</strong>
      </div>
      {note && <p className="approval-text">{note}</p>}
      {more && !a.hidden && <p className="approval-more">{t("内容有 {n} 个字，往下翻看完再决定", { n: length(note + body) })}</p>}
      {body && <pre className="approval-cmd">{body}</pre>}
      {!!a.hidden && (
        <p className="approval-cut">
          <TriangleAlert size={16} aria-hidden />
          {t("还有 {n} 个字没显示，在这里只能拒绝", { n: a.hidden })}
        </p>
      )}
      <div className="approval-actions">
        {a.session && !a.hidden && (
          <button type="button" className="btn btn-soft approval-all" disabled={busy} onClick={() => answer("session")} title={t("这个会话里，同一类操作不再问你")}>
            {t("这次对话都允许")}
          </button>
        )}
        <button type="button" className="btn btn-soft" disabled={busy} onClick={() => answer("deny")}>
          {t("拒绝")}
        </button>
        {!a.hidden && (
          <button type="button" className="btn btn-primary" disabled={busy} onClick={() => answer("once")}>
            {t("允许这一次")}
          </button>
        )}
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
