import { Check, ChevronRight, ExternalLink, Pencil, Settings2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Link } from "react-router-dom";
import { get, send } from "../../api";
import type { ChatFile, HoFile, Made, Peer } from "../../api";
import { Loading } from "../../components/Loading";
import { Sheet, toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { hostName, linkKey, samePeer } from "./hochat";
import { FarFiles } from "./HostowerThread";
import { MadeFiles, MadeSlot } from "./Made";
import { AGENT_NAMES, kindName, peerName, tellApart } from "./names";
import { PeerFace, PersonFace, faceOf } from "./PersonFace";
import { dayTime, goneText } from "./people";
import type { Person } from "./people";

// “更多”里打开的几个弹窗：资料库、查看资料、新建群聊。

// ---------- 资料库 ----------

// Shelf 是一个话题里交出来的文件：直接连着的在 mine，经 Hostower 的在 far。
interface Shelf {
  key: string;
  title: string;
  at: number;
  mine: ChatFile[];
  far: HoFile[];
}

const atOf = (f: HoFile) => Date.parse(f.at) / 1000 || 0;

// useLibrary 读这个人在各个话题里交出来的文件。没聊过就不读；聊了新的再读一次。
export function useLibrary(p: Person | undefined, ho: boolean): Shelf[] | null {
  const [got, setGot] = useState<{ key: string; list: Shelf[] } | null>(null);
  const key = p?.key ?? "";
  const last = p?.topics[0]?.at ?? 0;
  const done = !p?.topics[0]?.busy;
  const far = p?.peers.map(linkKey).join("+") ?? ""; // 助手名单晚一步到时，也要去那边取
  const load = useCallback(async (signal: AbortSignal) => {
    if (!p) return;
    const none = <T,>(e: unknown): T[] => {
      if (signal.aborted) throw e;
      return [];
    };
    const [mine, far] = await Promise.all([
      p.agent ? get<{ files: ChatFile[] }>(`/chats/library?${new URLSearchParams({ agent: p.agent, bot: p.bot?.profile ?? "" })}`, signal).then((d) => d.files, none<ChatFile>) : [],
      ho && p.peers.length ? get<{ files: HoFile[] }>(`/hostower/library?${new URLSearchParams(p.peers.map((x) => ["key", linkKey(x)]))}`, signal).then((d) => d.files, none<HoFile>) : [],
    ]);
    const m = new Map<string, Shelf>();
    const shelf = (id: string, title: string, at: number) => {
      const s = m.get(id) ?? { key: id, title: title || t("新对话"), at, mine: [], far: [] };
      m.set(id, s);
      s.at = Math.max(s.at, at);
      return s;
    };
    for (const f of mine) shelf(f.chat, f.title, f.at).mine.push(f);
    for (const f of far) shelf(`h.${f.chat}`, f.title, atOf(f)).far.push(f);
    setGot({ key: p.key, list: [...m.values()].sort((a, b) => b.at - a.at) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, ho, last, far]);
  const none = got?.key !== key; // 还没取过这个人的：正在回答、等批准时也先取一次
  useEffect(() => {
    if (!last || (!done && !none)) return;
    const ctl = new AbortController();
    load(ctl.signal).catch(() => null);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [load, last, done]);
  return got && got.key === key ? got.list : null;
}

// Mine 是直接连着的那个 Agent 在一个话题里交的文件；还没取来的点了再取。
function Mine({ files }: { files: ChatFile[] }) {
  const [now, setNow] = useState<Record<string, Made>>({});
  const list = files.map((f) => now[f.made.path] ?? f.made);
  const chat = files[0].chat;
  const waiting = list.some((m) => m.state === "loading");
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState !== "visible") return;
      get<{ messages: { at: number; made: Made[] }[] }>(`/chats/made?chat=${encodeURIComponent(chat)}`).then(
        (d) => setNow((x) => ({ ...x, ...Object.fromEntries(d.messages.flatMap((m) => m.made.map((f) => [f.path, f]))) })),
        () => null,
      );
    }, 1500);
    return () => window.clearInterval(timer);
  }, [waiting, chat]);
  const slot = useMemo(
    () => ({
      grow: () => {},
      fetch: (_: number, path: string) => {
        const f = files.find((x) => x.made.path === path);
        if (!f) return;
        haptic("tap");
        const mark = (state: string) => setNow((x) => ({ ...x, [path]: { ...f.made, file: undefined, state } }));
        mark("loading");
        send("POST", "/chats/made", { chat: f.chat, at: f.at, path }).catch(() => mark("failed"));
      },
    }),
    [files],
  );
  return (
    <MadeSlot.Provider value={slot}>
      <MadeFiles made={list} when={(path) => dayTime(files.find((f) => f.made.path === path)?.at ?? 0)} />
    </MadeSlot.Provider>
  );
}

export function LibrarySheet({ p, list, onOpen, onClose }: { p: Person; list: Shelf[] | null; onOpen: (topic: string) => void; onClose: () => void }) {
  return (
    <Sheet wide title={t("{name} 的资料库", { name: p.name })} sub={list?.length ? t("聊天里交给你的图片和文件，标着交给你的时间。") : undefined} onClose={onClose}>
      <div className="library">
        {!list ? (
          <Loading />
        ) : list.length === 0 ? (
          <p className="library-none">{t("还没有。它做出来的图片、文档会收在这里。")}</p>
        ) : (
          list.map((s) => (
            <section key={s.key}>
              <button type="button" className="library-head" onClick={() => onOpen(s.key)} title={t("打开这个话题")}>
                <strong>{s.title}</strong>
                <ChevronRight size={16} strokeWidth={2.2} aria-hidden />
              </button>
              {s.mine.length > 0 && <Mine files={s.mine} />}
              {s.far.length > 0 && <FarFiles list={s.far} from={hostName(s.far[0], p.peers)} when={(i) => dayTime(atOf(s.far[i]))} />}
            </section>
          ))
        )}
      </div>
    </Sheet>
  );
}

// ---------- 查看资料 ----------

// onEdit 是在这里改智能体；没给的（旧一点的 Hostower）到那边的网页上改。
export function ProfileSheet({ p, onName, onEdit, onClose }: { p: Person; onName?: NameGroup; onEdit?: () => void; onClose: () => void }) {
  if (p.peers.length > 1) return <MembersSheet p={p} onName={p.gone ? undefined : onName} onClose={onClose} />;
  const card = p.cards[0];
  const bot = !!p.bot || !!p.peers[0]?.profile;
  const kind = p.agent && !p.bot ? AGENT_NAMES[p.agent] : bot ? t("智能体") : kindName(p.peers[0]?.kind ?? "");
  const facts: [string, string | undefined][] = [
    [t("种类"), p.lead ? `${kind} · ${t("主 Agent")}` : kind],
    [t("主机"), p.peers[0] && hostName(p.peers[0], p.cards)],
    [t("怎么连的"), p.agent ? t("直接连接") : t("经 Hostower")],
    [t("状态"), p.gone ? goneText(p) : p.online ? t("在线") : t("不在线")],
    [t("话题"), String(p.topics.length)],
  ];
  return (
    <Sheet narrow title={t("资料")} onClose={onClose}>
      <div className="profile">
        <PersonFace p={p} size={84} mood={p.gone ? undefined : p.online ? "idle" : "sleep"} follow />
        <h3>{p.name}</h3>
        {p.duty && <p>{p.duty}</p>}
        <dl>
          {facts
            .filter(([, v]) => v)
            .map(([name, v], i) => (
              <div key={i}>
                <dt>{name}</dt>
                <dd>{v}</dd>
              </div>
            ))}
        </dl>
        {bot && card?.profile && onEdit ? (
          <button type="button" className="btn btn-soft" onClick={onEdit}>
            <Pencil size={15} aria-hidden />
            {t("修改")}
          </button>
        ) : bot && card?.url ? (
          <a className="btn btn-soft" href={card.url} target="_blank" rel="noopener noreferrer" onClick={onClose}>
            {t("在 Hostower 里修改")}
            <ExternalLink size={15} strokeWidth={2} aria-hidden />
          </a>
        ) : (
          p.agent &&
          !p.bot && (
            <Link className="btn btn-soft" to={`/settings/${p.agent}`} onClick={onClose}>
              <Settings2 size={16} aria-hidden />
              {t("连接设置")}
            </Link>
          )
        )}
      </div>
    </Sheet>
  );
}

// ---------- 群 ----------

type NameGroup = (peers: Peer[], name: string) => Promise<void>;
const MAX_NAME = 40;

function GroupName({ value, members, onChange }: { value: string; members: string; onChange: (v: string) => void }) {
  return (
    <label className="field group-name">
      <span>
        {t("群名")} <small>{t("可以不填，不填就写成员的名字")}</small>
      </span>
      <input value={value} maxLength={MAX_NAME} placeholder={members || t("比如：周末去哪儿玩")} enterKeyHint="done" autoComplete="off" onChange={(e) => onChange(e.target.value)} />
    </label>
  );
}

// MembersSheet 是一个群的名字和成员。没给 onName 就只能看：里面有智能体删掉了，或者 Hostower 还不让这里改。
function MembersSheet({ p, onName, onClose }: { p: Person; onName?: NameGroup; onClose: () => void }) {
  const was = p.members ? p.name : "";
  const [name, setName] = useState(was);
  const [busy, setBusy] = useState(false);
  const rows = p.peers.map((x) => {
    const card = p.cards.find((c) => samePeer(c, x));
    return { x, name: peerName(x, p.cards), note: card ? [!card.online && t("不在线"), card.duty, tellApart(x, p.peers, p.cards) || hostName(x, p.cards)].filter(Boolean).join(" · ") : x.profile ? t("已删除") : hostName(x, p.cards) };
  });
  const save = async (e: FormEvent) => {
    e.preventDefault();
    const next = name.trim().replace(/\s+/g, " ");
    if (next === was || !onName) return onClose();
    setBusy(true);
    try {
      await onName(p.peers, next);
      haptic("done");
      onClose();
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(false);
    }
  };
  return (
    <Sheet narrow title={onName ? t("群名和成员") : t("群成员")} onClose={() => !busy && onClose()}>
      <form onSubmit={save}>
        {onName && <GroupName value={name} members={rows.map((r) => r.name).join(t("、"))} onChange={setName} />}
        <div className="group-list">
          {rows.map(({ x, name, note }) => (
            <div key={linkKey(x)} className="group-row still">
              <PeerFace kind={x.kind} bot={faceOf(x, p.cards)} size={38} />
              <span className="p-text">
                <b>{name}</b>
                <small>{note}</small>
              </span>
            </div>
          ))}
        </div>
        {onName && (
          <div className="sheet-actions">
            <button type="button" className="btn btn-soft" onClick={onClose} disabled={busy}>
              {t("取消")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={busy}>
              {t("保存")}
            </button>
          </div>
        )}
      </form>
    </Sheet>
  );
}

export function GroupSheet({ people, onName, onStart, onClose }: { people: Person[]; onName?: NameGroup; onStart: (list: Person[]) => void; onClose: () => void }) {
  const [picked, setPicked] = useState<string[]>([]);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const list = people.filter((p) => p.peers.length === 1 && !p.gone && p.online);
  const chosen = list.filter((p) => picked.includes(p.key));
  const all = list.map((p) => p.peers[0]);
  const cards = list.flatMap((p) => p.cards);
  const here = useRef(true); // 起名字的时候点了取消就不进去
  useEffect(() => {
    here.current = true;
    return () => {
      here.current = false;
    };
  }, []);
  const start = async () => {
    setBusy(true);
    try {
      if (onName && name.trim()) await onName(chosen.map((p) => p.peers[0]), name.trim());
      if (here.current) onStart(chosen);
    } catch (e) {
      if (!here.current) return;
      toast.error((e as Error).message);
      setBusy(false);
    }
  };
  const flip = (k: string) => {
    haptic("tap");
    setPicked((o) => (o.includes(k) ? o.filter((x) => x !== k) : [...o, k]));
  };
  return (
    <Sheet title={t("新建群聊")} sub={t("选两个以上。你说一句大家都回答，@ 谁就只有谁回答。")} onClose={onClose}>
      {onName && <GroupName value={name} members={chosen.map((p) => p.name).join(t("、"))} onChange={setName} />}
      <div className="group-list" role="group" aria-label={t("新建群聊")}>
        {list.map((p) => {
          const on = picked.includes(p.key);
          return (
            <button key={p.key} type="button" role="checkbox" aria-checked={on} className={on ? "group-row on" : "group-row"} onClick={() => flip(p.key)}>
              <PersonFace p={{ ...p, lead: false }} size={38} />
              <span className="p-text">
                <b>{p.name}</b>
                <small>{[tellApart(p.peers[0], all, cards), p.duty].filter(Boolean).join(" · ") || hostName(p.peers[0], cards)}</small>
              </span>
              <i className="group-tick" aria-hidden>
                {on && <Check size={14} strokeWidth={3} />}
              </i>
            </button>
          );
        })}
      </div>
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" onClick={onClose}>
          {t("取消")}
        </button>
        <button type="button" className="btn btn-primary" disabled={busy || picked.length < 2} onClick={start}>
          {t("开始聊")}
          {picked.length > 1 && <span className="btn-n">{picked.length}</span>}
        </button>
      </div>
    </Sheet>
  );
}
