import { BookMarked, ChevronDown, ChevronLeft, CircleUserRound, Combine, Crown, Ellipsis, FileDown, MessageCircleMore, MessagesSquare, PencilLine, Search, SquarePen, Trash2 } from "lucide-react";
import { useRef } from "react";
import { toast } from "../../components/Sheet";
import { useMedia } from "../../components/ui";
import { t } from "../../i18n";
import { Drop } from "../../components/Drop";
import type { DropItem } from "../../components/Drop";
import { exportChat } from "./export";
import { hoID } from "./hochat";
import { AGENT_NAMES } from "./names";
import { PersonFace } from "./PersonFace";
import { goneText, intro, shortTime } from "./people";
import type { Person, Topic } from "./people";

// TalkHead 是对话的顶上：电脑上一行（头像、名字、介绍、话题、几个按钮），
// 手机上中间一个大头像稍微压着名字，点名字换话题；其余的事都在右上的“更多”里。

export interface TalkActs {
  back: () => void;
  open: (topic: string) => void;
  fresh: () => void;
  find: () => void;
  library: () => void;
  profile: () => void;
  proactive?: () => void;
  rename: () => void;
  remove: () => void;
  merge?: () => void; // 和 Hostower 里的同一个合并
}

export function TalkHead({ p, where, now, title, url, busy, files, unread, names, acts }: { p?: Person; where: string; now: string; title: string; url?: string; busy: boolean; files: number; unread: (x: Topic) => boolean; names: boolean; acts: TalkActs }) {
  const wide = useMedia("(min-width: 900px)");
  const hero = useRef<HTMLDivElement>(null); // 手机上点名字换话题；“更多”里的“话题”打开的是同一张单子
  const real = now !== "new"; // 开着一个聊过的话题
  const far = !!hoID(now); // 存在 Hostower 的话题：删除在那边；names 是能在这里改名（旧一点的 Hostower 也得去那边）
  const bot = p && (p.bot || p.peers[0]?.profile) && p.peers.length < 2 ? p.cards[0] : undefined;
  const topics = p?.topics ?? [];
  const canFresh = !!p && !p.gone && (topics.length > 0 || real);
  const other = topics.some((x) => x.id !== now && unread(x));

  const talks: DropItem[] = [
    ...(canFresh ? [{ key: "new", icon: SquarePen, label: t("新话题"), on: !real, act: acts.fresh }] : []),
    ...topics.map((x, i) => ({ key: x.id, label: x.title, side: x.wait ? t("等你批准") : shortTime(x.at), on: x.id === now, dot: unread(x), line: i === 0 && canFresh, act: () => acts.open(x.id) })),
  ];
  const more: DropItem[] = p
    ? [
        { icon: CircleUserRound, label: p.peers.length > 1 ? (names && !p.gone ? t("群名和成员") : t("群成员")) : t("查看资料"), act: acts.profile },
        ...(acts.proactive ? [{ icon: MessageCircleMore, label: t("主动沟通"), act: acts.proactive }] : []),
        ...(real && (!far || (names && url)) ? [{ icon: PencilLine, label: t("重命名话题"), act: acts.rename }] : []),
        ...(real && far && !names && url ? [{ icon: PencilLine, label: t("重命名话题"), side: "Hostower", href: url }] : []),
        ...(!wide && topics.length > 1 ? [{ icon: MessagesSquare, label: t("话题"), side: String(topics.length), act: () => hero.current?.querySelector("button")?.click() }] : []),
        ...(real ? [{ icon: Search, label: t("在聊天中查找"), act: acts.find }] : []),
        { icon: BookMarked, label: t("资料库"), side: files ? String(files) : undefined, act: acts.library },
        ...(real && !far ? [{ icon: FileDown, label: t("存成 Markdown"), act: () => void exportChat(now).catch((e: Error) => toast.error(e.message)) }] : []),
        ...(!wide && canFresh && real ? [{ icon: SquarePen, label: t("新话题"), line: true, act: acts.fresh }] : []),
        ...(acts.merge ? [{ icon: Combine, label: t("和 Hostower 里的合并"), line: true, act: acts.merge }] : []),
        ...(bot?.lead_url ? [{ icon: Crown, label: t("设为主 Agent"), side: "Hostower", line: true, href: bot.lead_url }] : []),
        ...(real && !far ? [{ icon: Trash2, label: t("删除话题"), danger: true, line: true, act: acts.remove }] : []),
        ...(real && far && url ? [{ icon: Trash2, label: t("删除话题"), side: "Hostower", danger: true, line: true, href: url }] : []),
        ...(bot?.url ? [{ icon: Trash2, label: t("删除智能体"), side: "Hostower", danger: true, line: !real, href: bot.url }] : []),
      ]
    : [];

  const moreBtn = more.length > 0 && (
    <Drop className="round" label={t("更多")} title={p?.name} items={more}>
      <Ellipsis size={20} aria-hidden />
    </Drop>
  );
  // 念给读屏听的：先是看得见的那几个字，再是点了会怎样
  const say = (s: string) => [s, t("换个话题"), other && t("别的话题有新回复")].filter(Boolean).join(" · ");
  const mood = !p || p.gone ? undefined : busy ? "busy" : p.online ? "idle" : "sleep";
  if (!wide)
    return (
      <header className="talk-head">
        <span className="talk-veil" aria-hidden>
          <i />
          <i />
          <i />
        </span>
        <button type="button" className="round" aria-label={t("返回")} onClick={acts.back}>
          <ChevronLeft size={22} aria-hidden />
        </button>
        {p && (
          <div className="talk-hero" ref={hero}>
            <PersonFace p={p} size={76} mood={mood} />
            {talks.length > 1 ? (
              <Drop className="talk-name" label={say(p.name)} tip={t("换个话题")} title={t("话题")} items={talks}>
                <b>{p.name}</b>
                {other && <i className="p-dot" />}
              </Drop>
            ) : (
              <h2 className="talk-name">
                <b>{p.name}</b>
              </h2>
            )}
          </div>
        )}
        {moreBtn || <span className="round round-none" />}
      </header>
    );
  const sub = p && [where, p.gone ? goneText(p) : p.online ? intro(p) : t("不在线")].filter(Boolean).join(" · ");
  return (
    <header className="talk-head">
      {p && <PersonFace p={p} size={38} mood={busy ? "busy" : undefined} />}
      <div className="talk-who">
        <h2 className="ellipsis">{p?.name}</h2>
        {sub && <p className="ellipsis">{sub}</p>}
      </div>
      {talks.length > 1 && (
        <Drop className="talk-topic" label={say(real ? title : t("新话题"))} tip={t("换个话题")} title={t("话题")} items={talks}>
          <span className="ellipsis">{real ? title : t("新话题")}</span>
          {other && <i className="p-dot" />}
          <ChevronDown size={15} strokeWidth={2} aria-hidden />
        </Drop>
      )}
      {canFresh && real && (
        <button type="button" className="round" title={t("新话题")} aria-label={t("新话题")} onClick={acts.fresh}>
          <SquarePen size={18} aria-hidden />
        </button>
      )}
      {/* 聊过就一直在：等读到有没有文件再画，会晚一拍插进来，把旁边的“新话题”推开。空的时候弹窗里有说明 */}
      {p && (topics.length > 0 || real) && (
        <button type="button" className="round" title={t("资料库")} aria-label={t("资料库")} onClick={acts.library}>
          <BookMarked size={18} aria-hidden />
        </button>
      )}
      {moreBtn}
    </header>
  );
}

// mergeName 是合并成功后说的那一句。
export const merged = (kind: string) => t("合并好了。要分开，到“设置 → {name}”里关掉。", { name: AGENT_NAMES[kind as keyof typeof AGENT_NAMES] ?? kind });
