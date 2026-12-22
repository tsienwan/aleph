import { Check, CloudDownload, Copy } from "lucide-react";
import { createContext, useContext, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { t } from "../i18n";

// Markdown 把 Agent 的回答画成 React 元素。回答来自模型，也可能转述了网页、命令输出这些远端内容，
// 所以只认一小套写法（段落、标题、列表、引用、表格、代码块、行内代码、粗体、斜体、链接），一律生成元素、
// 不拼 HTML；链接只认 http 和 https，在新标签页打开、不带来源。

// copyText 把文字放进剪贴板。不是安全连接时浏览器不给 clipboard 接口，退回到选中再复制。
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const el = document.createElement("textarea");
    el.value = text;
    el.setAttribute("readonly", "");
    el.className = "copy-scratch";
    document.body.appendChild(el);
    el.focus();
    el.select();
    const ok = document.execCommand("copy");
    el.remove();
    return ok;
  }
}

// CopyButton 点一下复制，按钮上短暂显示“已复制”。
export function CopyButton({ text, label, className = "", bare = false }: { text: string; label?: string; className?: string; bare?: boolean }) {
  const [done, setDone] = useState(false);
  const name = label ?? t("复制");
  return (
    <button
      type="button"
      className={`copy-btn ${className}`}
      aria-label={name}
      title={name}
      onClick={async () => {
        if (await copyText(text)) {
          setDone(true);
          window.setTimeout(() => setDone(false), 1600);
        }
      }}
    >
      {done ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
      {!bare && <span>{done ? t("已复制") : t("复制")}</span>}
    </button>
  );
}

// DraftSlot 让外面接管 draft 代码块的画法（Agent 页把它画成草稿卡片）；没有接管时照普通代码块画。
export const DraftSlot = createContext<((text: string) => ReactNode) | null>(null);

function CodeBlock({ lang, text }: { lang: string; text: string }) {
  return (
    <figure className="md-code">
      <figcaption className="md-code-head">
        <span>{lang || t("代码")}</span>
        <CopyButton text={text} label={t("复制代码")} />
      </figcaption>
      <pre>
        <code>{text}</code>
      </pre>
    </figure>
  );
}

type Block =
  | { kind: "p"; text: string }
  | { kind: "h"; level: number; text: string }
  | { kind: "code"; lang: string; text: string }
  | { kind: "quote"; text: string }
  | { kind: "list"; ordered: boolean; items: string[] }
  | { kind: "table"; head: string[]; rows: string[][] }
  | { kind: "hr" };

const rowRe = /^\s*\|.*\|\s*$/;
const ruleRe = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

function cells(line: string): string[] {
  return line
    .trim()
    .replace(/^\|/, "")
    .replace(/\|$/, "")
    .split("|")
    .map((c) => c.trim());
}

function blocks(src: string): Block[] {
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ kind: "p", text: para.join("\n") });
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const fence = /^\s*(```|~~~)\s*([\w+#.-]*)/.exec(line);
    if (fence) {
      flush();
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trimStart().startsWith(fence[1])) body.push(lines[i++]);
      out.push({ kind: "code", lang: fence[2], text: body.join("\n") });
      continue;
    }
    if (!line.trim()) {
      flush();
      continue;
    }
    // 表格：| a | b | 下面跟一行 | --- | --- |
    if (rowRe.test(line) && i + 1 < lines.length && ruleRe.test(lines[i + 1])) {
      flush();
      const head = cells(line);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length && rowRe.test(lines[i])) rows.push(cells(lines[i++]));
      i--;
      out.push({ kind: "table", head, rows });
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(line);
    if (h) {
      flush();
      out.push({ kind: "h", level: h[1].length, text: h[2] });
      continue;
    }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
      flush();
      out.push({ kind: "hr" });
      continue;
    }
    if (/^\s*>/.test(line)) {
      flush();
      const body: string[] = [];
      while (i < lines.length && /^\s*>/.test(lines[i])) body.push(lines[i++].replace(/^\s*>\s?/, ""));
      i--;
      out.push({ kind: "quote", text: body.join("\n") });
      continue;
    }
    const item = /^\s*([-*+]|\d+[.)])\s+(.*)$/.exec(line);
    if (item) {
      flush();
      const ordered = /\d/.test(item[1]);
      const items: string[] = [item[2]];
      i++;
      while (i < lines.length) {
        const m = /^\s*([-*+]|\d+[.)])\s+(.*)$/.exec(lines[i]);
        if (m && /\d/.test(m[1]) === ordered) items.push(m[2]);
        else if (lines[i].trim() && /^\s{2,}/.test(lines[i])) items[items.length - 1] += "\n" + lines[i].trim();
        else break;
        i++;
      }
      i--;
      out.push({ kind: "list", ordered, items });
      continue;
    }
    para.push(line);
  }
  flush();
  return out;
}

function safeHref(url: string): string | null {
  try {
    const u = new URL(url);
    return u.protocol === "https:" || u.protocol === "http:" ? u.href : null;
  } catch {
    return null;
  }
}

// 行内：`代码`、**粗体**、*斜体*、[文字](链接)、裸露的 http(s) 链接、磁力链。
const inlineRe = /(`+)([\s\S]*?)\1|\*\*([\s\S]+?)\*\*|(?<![\w*])\*(?!\s)([^*\n]+?)\*(?!\w)|\[([^\]\n]+)\]\(([^)\s]+)\)|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"，。；：！？])|(magnet:\?[^\s<>()"'`，。；]+)/g;

// 看起来是能下载的东西：磁力链，或者以视频、压缩包、电子书这类扩展名结尾的网址。
const fileExt = /\.(torrent|mkv|mp4|m4v|avi|webm|mov|ts|flv|wmv|zip|rar|7z|tar|gz|cbz|cbr|cb7|epub|mobi|azw3|pdf|txt|mp3|flac|m4a|iso)$/i;
function downloadable(url: string): boolean {
  if (/^magnet:\?xt=urn:btih:[a-z0-9]{32,40}/i.test(url)) return true;
  try {
    const u = new URL(url);
    return (u.protocol === "https:" || u.protocol === "http:") && fileExt.test(decodeURIComponent(u.pathname));
  } catch {
    return false;
  }
}

// SaveLink 跟在能下载的链接后面：点了去搜索页，那里会认出链接、选好目录让 Lumibox 离线下载。
function SaveLink({ url }: { url: string }) {
  return (
    <Link to={`/search?q=${encodeURIComponent(url)}`} className="md-dl" title={t("让 Lumibox 下载")}>
      <CloudDownload size={14} strokeWidth={2} aria-hidden />
      {t("存到 Lumibox")}
    </Link>
  );
}

function inline(text: string, key = "i"): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  let n = 0;
  for (const m of text.matchAll(inlineRe)) {
    const at = m.index ?? 0;
    if (at > last) out.push(text.slice(last, at));
    const k = `${key}-${n++}`;
    if (m[1]) {
      out.push(<code key={k}>{m[2]}</code>);
      if (downloadable(m[2].trim())) out.push(<SaveLink key={`${k}-dl`} url={m[2].trim()} />);
    }
    else if (m[3] !== undefined) out.push(<strong key={k}>{inline(m[3], k)}</strong>);
    else if (m[4] !== undefined) out.push(<em key={k}>{inline(m[4], k)}</em>);
    else if (m[5] !== undefined) {
      const href = safeHref(m[6]);
      out.push(
        href ? (
          <a key={k} href={href} target="_blank" rel="noopener noreferrer">
            {inline(m[5], k)}
          </a>
        ) : (
          m[0]
        ),
      );
      if (downloadable(m[6])) out.push(<SaveLink key={`${k}-dl`} url={m[6]} />);
    } else if (m[7]) {
      const href = safeHref(m[7]);
      out.push(
        href ? (
          <a key={k} href={href} target="_blank" rel="noopener noreferrer">
            {m[7]}
          </a>
        ) : (
          m[7]
        ),
      );
      if (downloadable(m[7])) out.push(<SaveLink key={`${k}-dl`} url={m[7]} />);
    } else if (m[8]) {
      // 磁力链浏览器打不开，只显示成文字，后面跟一个“存到 Lumibox”
      out.push(
        <span key={k} className="md-magnet">
          {m[8]}
        </span>,
      );
      if (downloadable(m[8])) out.push(<SaveLink key={`${k}-dl`} url={m[8]} />);
    }
    last = at + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

// 段落里的单个换行保留成换行。
function lines(text: string, key: string): ReactNode[] {
  return text.split("\n").flatMap((l, i) => (i === 0 ? inline(l, `${key}-${i}`) : [<br key={`${key}-br${i}`} />, ...inline(l, `${key}-${i}`)]));
}

export function Markdown({ text }: { text: string }) {
  const draft = useContext(DraftSlot);
  return (
    <div className="md">
      {blocks(text).map((b, i) => {
        const k = `b${i}`;
        switch (b.kind) {
          case "p":
            return <p key={k}>{lines(b.text, k)}</p>;
          case "h": {
            const Tag = (b.level <= 2 ? "h3" : "h4") as "h3" | "h4";
            return <Tag key={k}>{inline(b.text, k)}</Tag>;
          }
          case "code": {
            const card = b.lang === "draft" && draft ? draft(b.text) : null;
            return card ? <div key={k}>{card}</div> : <CodeBlock key={k} lang={b.lang} text={b.text} />;
          }
          case "table":
            return (
              <div key={k} className="md-table">
                <table>
                  <thead>
                    <tr>
                      {b.head.map((c, j) => (
                        <th key={j}>{inline(c, `${k}-h${j}`)}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {b.rows.map((r, j) => (
                      <tr key={j}>
                        {r.map((c, n) => (
                          <td key={n}>{inline(c, `${k}-${j}-${n}`)}</td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          case "quote":
            return <blockquote key={k}>{lines(b.text, k)}</blockquote>;
          case "list": {
            const Tag = b.ordered ? "ol" : "ul";
            return (
              <Tag key={k}>
                {b.items.map((it, j) => (
                  <li key={j}>{lines(it, `${k}-${j}`)}</li>
                ))}
              </Tag>
            );
          }
          case "hr":
            return <hr key={k} />;
        }
      })}
    </div>
  );
}
