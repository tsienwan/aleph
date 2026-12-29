import { BotMessageSquare, ChevronDown, FilePenLine, Plus, Search, TriangleAlert, Users, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { get } from "../../api";
import type { AgentKind, ChatHit, HoHit } from "../../api";
import { At } from "../../components/At";
import { t } from "../../i18n";
import { useHunch } from "../../keep";
import { Drop } from "../../components/Drop";
import type { DropItem } from "../../components/Drop";
import { botKey, hoKey, isGroup, keyOf, plainLine } from "./hochat";
import { PersonFace } from "./PersonFace";
import { goneText, intro, shortTime, whereOf } from "./people";
import type { Person, Topic } from "./people";
import type { HoList } from "./useHostower";

// 左边一列：搜索、新建，下面一人一行。

const FOLD = 8; // 比这多时，没聊过的收起来

// Hit 是在聊过的内容里找到的一处；mark 是它在对话里的位置（data-mark）。
export interface Hit {
  id: string;
  key: string; // 是和谁聊的
  title: string;
  text: string;
  at: number;
  n: number;
  mark?: string;
}

// useHits 在聊过的内容里找，两边一起找：停下来一小会儿才去问，没问到之前先留着上一次的。
function useHits(q: string, ho: HoList, own: AgentKind[]): Hit[] | null {
  const [hits, setHits] = useState<{ mine: Hit[] | null; far: Hit[] }>({ mine: null, far: [] });
  const { on, agents } = ho;
  const kinds = own.join();
  useEffect(() => {
    if (!q) return setHits({ mine: null, far: [] });
    const ctl = new AbortController();
    const path = `search?q=${encodeURIComponent(q)}`;
    const timer = window.setTimeout(() => {
      get<{ chats: ChatHit[] }>(`/chats/${path}`, ctl.signal).then(
        (d) =>
          setHits((x) => ({
            ...x,
            mine: d.chats.map((c) => ({ id: c.id, key: c.bot ? botKey(c.bot.profile) : (c.agent ?? "hermes"), title: c.title, text: c.snippet ? `${c.role === "user" ? `${t("我")}${t("：")}` : ""}${c.snippet}` : c.title, at: c.at || c.updated, n: c.n ?? 0, mark: c.at ? `a${c.at}` : undefined })),
          })),
        () => !ctl.signal.aborted && setHits((x) => ({ ...x, mine: x.mine ?? [] })),
      );
      if (on)
        get<{ chats: HoHit[] }>(`/hostower/chats/${path}`, ctl.signal).then(
          (d) =>
            setHits((x) => ({
              ...x,
              far: d.chats.map((c) => ({ id: hoKey(c.id), key: keyOf(c.peers, agents, kinds.split(",") as AgentKind[]), title: c.title, text: c.turn < 0 ? c.title : `${c.who ? "" : `${t("我")}${t("：")}`}${plainLine(c.text)}`, at: Date.parse(c.at) / 1000 || 0, n: c.n, mark: c.turn < 0 ? undefined : `t${c.turn}` })),
            })),
          () => null, // 旧的 Hostower 没有这个接口，只找自己的
        );
    }, 220);
    return () => {
      window.clearTimeout(timer);
      ctl.abort();
    };
  }, [q, on, agents, kinds]);
  return useMemo(() => (q && hits.mine ? [...hits.mine, ...hits.far].sort((a, b) => b.at - a.at) : null), [q, hits]);
}

// Mark 把命中的字标出来。
export function Mark({ text, q }: { text: string; q: string }) {
  const i = q ? text.toLowerCase().indexOf(q.toLowerCase()) : -1;
  if (i < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  );
}

const Dots = () => (
  <span className="p-dots" aria-hidden>
    <i />
    <i />
    <i />
  </span>
);

function Row({ p, on, where, unread, onOpen }: { p: Person; on: boolean; where: string; unread: (x: Topic) => boolean; onOpen: (p: Person) => void }) {
  const last = p.topics[0];
  const wait = p.topics.find((x) => x.wait);
  const busy = p.topics.some((x) => x.busy);
  const fresh = p.topics.some(unread);
  return (
    <button type="button" className={on ? "p-row bf-hover on" : "p-row bf-hover"} title={isGroup(p.key) ? (p.members ?? p.name) : undefined} aria-current={on ? "page" : undefined} onClick={() => onOpen(p)}>
      <PersonFace p={p} size={42} mood={busy && !wait ? "busy" : undefined} />
      <span className="p-text">
        <span className="p-top">
          <b>{p.name}</b>
          {where && <i>{where}</i>}
          {last && <time>{shortTime(last.at)}</time>}
        </span>
        <span className="p-sub">
          {wait ? (
            <span className="p-wait">
              {t("等你批准")} · {wait.title}
            </span>
          ) : busy ? (
            <span className="p-live">
              {t("正在回答")}
              <Dots />
            </span>
          ) : (
            <span className="ellipsis">
              {last?.bad && <TriangleAlert size={13} className="p-bad" role="img" aria-label={t("没有做成")} />}
              {p.gone && `${goneText(p)} · `}
              {last ? <At text={last.last || last.title} /> : p.online ? intro(p) || t("还没聊过，打个招呼吧") : [t("不在线"), intro(p)].filter(Boolean).join(" · ")}
            </span>
          )}
          {fresh && <i className="p-dot" role="img" aria-label={t("有新回复")} title={t("有新回复")} />}
        </span>
      </span>
    </button>
  );
}

export function PeopleList({ people, now, ready, ho, own, unread, onOpen, onHit, onBot, onGroup }: { people: Person[]; now: string; ready: boolean; ho: HoList; own: AgentKind[]; unread: (x: Topic) => boolean; onOpen: (p: Person) => void; onHit: (h: Hit, word: string) => void; onBot?: () => void; onGroup?: () => void }) {
  const [q, setQ] = useState("");
  const [all, setAll] = useState(false);
  const word = q.trim();
  const low = word.toLowerCase();
  const hits = useHits(word, ho, own);
  const found = word ? people.filter((p) => `${p.name} ${p.members ?? ""} ${p.duty}`.toLowerCase().includes(low)) : people.filter((p) => !p.bare || p.key === now);
  // 没聊过的助手多的时候收起来；智能体和直接连着的一直在
  const quiet = !word && found.length > FOLD && !all ? found.filter((p) => !p.topics.length && !p.lead && !p.agent && !p.peers[0]?.profile && p.key !== now) : [];
  const shown = quiet.length > 1 ? found.filter((p) => !quiet.includes(p)) : found;
  const make: DropItem[] = [
    ...(onBot ? [{ icon: BotMessageSquare, label: t("新建智能体"), act: onBot }] : []),
    ...(onGroup ? [{ icon: Users, label: t("新建群聊"), act: onGroup }] : []),
  ];
  // 能新建什么要读到名单才知道。没读到时按钮先占着位置，免得它晚一步冒出来、把搜索框挤窄；上次就什么都建不了的不先画
  const some = useHunch("aleph.hunch.new", ready && !ho.trouble ? make.length > 0 : undefined, true);
  const add = !make.length && !ready && some ? [{ label: t("正在读取…") }] : make;
  return (
    <nav className="folks" aria-label={t("会话")}>
      <div className="folks-top">
        <div className="search folks-find" role="search">
          <Search size={17} strokeWidth={1.8} aria-hidden />
          <input type="search" enterKeyHint="search" autoComplete="off" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setQ("")} placeholder={t("搜索聊天")} aria-label={t("搜索聊天")} />
          {q && (
            <button type="button" className="folks-clear" onClick={() => setQ("")} aria-label={t("清掉")}>
              <X size={16} strokeWidth={2} aria-hidden />
            </button>
          )}
        </div>
        <Link to="/drafts" className="round" aria-label={t("创作中心")} title={t("创作中心")}>
          <FilePenLine size={18} strokeWidth={1.8} aria-hidden />
        </Link>
        {add.length > 0 && (
          <Drop className="round" label={t("新建")} items={add}>
            <Plus size={20} strokeWidth={2} aria-hidden />
          </Drop>
        )}
      </div>
      {ho.on && ho.trouble && (
        <p className="chats-trouble" role="status">
          <TriangleAlert size={15} aria-hidden />
          <span>
            {t("Hostower 的会话没读到。")}
            {ho.trouble} <Link to="/settings/hostower">{t("去设置")}</Link>
          </span>
        </p>
      )}
      {shown.map((p) => (
        <Row key={p.key} p={p} on={p.key === now} where={whereOf(p, people, ho.agents)} unread={unread} onOpen={onOpen} />
      ))}
      {quiet.length > 1 && (
        <button type="button" className="folks-more" onClick={() => setAll(true)}>
          {t("还有 {n} 个没聊过的", { n: quiet.length })}
          <ChevronDown size={15} aria-hidden />
        </button>
      )}
      {!people.length && <p className="folks-none">{ready ? t("还没有能聊的助手。") : t("正在读取…")}</p>}
      {word && (
        <>
          {!!hits?.length && <p className="folks-cap">{t("聊天内容")}</p>}
          {hits?.map((h) => {
            const p = people.find((x) => x.key === h.key);
            return (
              <button key={h.id} type="button" className="p-row" onClick={() => onHit(h, word)}>
                {p && <PersonFace p={p} size={42} />}
                <span className="p-text">
                  <span className="p-top">
                    <b>{h.title || t("新对话")}</b>
                    <time>{shortTime(h.at)}</time>
                  </span>
                  <span className="p-hit">
                    <Mark text={h.text} q={word} />
                  </span>
                </span>
              </button>
            );
          })}
          {!found.length && <p className="folks-none">{hits ? !hits.length && t("没有聊过“{q}”。", { q: word }) : t("正在读取…")}</p>}
        </>
      )}
    </nav>
  );
}
