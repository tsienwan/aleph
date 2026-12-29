import { Bookmark, Clapperboard, BookOpen, BookText, CloudDownload, Dices, FilePenLine, Folder, Footprints as FootIcon, House, MessageSquare, Moon, Plus, Search, Server, Settings as SettingsIcon, Sun } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { useNavigate } from "react-router-dom";
import { get } from "../api";
import type { ChatSummary, Host, Item } from "../api";
import { ago, t } from "../i18n";
import { hostLabel, useHosts, useHostsAllowed } from "../hosts";
import { shownSections } from "../pages/settings/sections";
import { setTheme } from "../theme";
import { Cover, detailPath, sub } from "./Cover";
import { kindName } from "./Footprints";
import type { IconType } from "./Logos";
import { openRandom } from "./RandomPick";

// 快速打开：边打字边列出对得上的作品、会话、主机、页面和设置项，点一下（或上下键加回车）直接过去。
// 电脑上接在顶栏的搜索框下面，手机上在搜索页的输入框下面。

export interface QuickEntry {
  key: string;
  label: string;
  sub?: string;
  whole?: boolean; // 名字长了折行写全，不省略
  icon: IconType;
  item?: Item; // 作品：前面显示封面
  run: () => void;
}

export interface QuickGroup {
  title: string;
  entries: QuickEntry[];
}

interface Jump {
  items: Item[];
  chats: ChatSummary[];
  hosts: Pick<Host, "name" | "alias">[];
}

const NONE: Jump = { items: [], chats: [], hosts: [] };

// score 给名字打分，越小越靠前；对不上是 9。和后端的 rank 一个意思。
function score(name: string, q: string): number {
  const i = name.toLowerCase().indexOf(q);
  return i < 0 ? 9 : i === 0 ? 0 : 1;
}

// useQuick 给出 q 对得上的分组；q 为空时只列常去的几个地方。
export function useQuick(q: string, on = true): QuickGroup[] {
  const navigate = useNavigate();
  const [hit, setHit] = useState<{ q: string; data: Jump }>({ q: "", data: NONE });
  const low = q.trim().toLowerCase();

  // 停下来一小会儿才去问后端；没问到之前先留着上一次的结果，列表不会一闪一闪
  useEffect(() => {
    if (!on || !low) return setHit({ q: "", data: NONE });
    const ctl = new AbortController();
    const timer = window.setTimeout(() => {
      get<Jump>(`/jump?q=${encodeURIComponent(low)}`, ctl.signal).then(
        (data) => setHit({ q: low, data }),
        () => null,
      );
    }, 180);
    return () => {
      window.clearTimeout(timer);
      ctl.abort();
    };
  }, [low, on]);

  const shown = useHosts();
  const allowed = useHostsAllowed();
  const [flips, setFlips] = useState(0); // 在这里换过外观：那一行的字要跟着换
  return useMemo(() => {
    const go = (to: string) => () => navigate(to);
    const light = document.documentElement.dataset.theme === "light";
    const page = (key: string, label: string, icon: IconType, to: string): QuickEntry => ({ key, label, icon, run: go(to) });
    const common: QuickEntry[] = [
      page("new", t("新对话"), Plus, "/agent?c=new"),
      { key: "random", label: t("随便挑一部"), icon: Dices, run: () => openRandom() },
      page("history", t("足迹"), FootIcon, "/history"),
      page("downloads", t("下载任务"), CloudDownload, "/downloads"),
      page("favorite", t("收藏"), Bookmark, "/media?kind=video&f=favorite"),
      page("settings", t("设置"), SettingsIcon, "/settings"),
    ];
    if (!low) return [{ title: t("去哪里"), entries: common }];
    const places: (QuickEntry & { hint?: string; has?: string[] })[] = [
      ...common,
      page("home", t("首页"), House, "/"),
      page("video", t("视频"), Clapperboard, "/media?kind=video"),
      page("comic", t("漫画"), BookOpen, "/media?kind=comic"),
      page("novel", t("小说"), BookText, "/media?kind=novel"),
      page("files", t("文件"), Folder, "/files"),
      page("agent", "Agent", MessageSquare, "/agent"),
      ...(shown ? [page("hosts", t("主机"), Server, "/hosts")] : []),
      page("drafts", t("创作中心"), FilePenLine, "/drafts"),
      { key: "theme", label: light ? t("换成深色外观") : t("换成浅色外观"), icon: light ? Moon : Sun, run: () => (setTheme(light ? "dark" : "light"), setFlips((n) => n + 1)) },
      ...shownSections(shown).map((s) => ({ key: `set-${s.id}`, label: s.label(), sub: [t("设置"), s.group(shown)].filter(Boolean).join(" · "), hint: s.lead?.(), has: s.has?.(allowed), icon: s.icon, run: go(`/settings/${s.id}`) })),
    ];
    // 名字对上的在前；里面有这一样的（比如搜“动态码”）其次，写出是哪一样；说明里提到的再往后
    const found = places
      .map((p) => {
        const n = score(p.label, low);
        const inside = n === 9 ? p.has?.find((x) => score(x, low) < 9) : undefined;
        if (inside) return { p: { ...p, sub: `${t("设置")} · ${inside}` }, n: 2 };
        return { p, n: Math.min(n, p.hint?.toLowerCase().includes(low) ? 3 : 9) };
      })
      .filter((x) => x.n < 9)
      .sort((a, b) => a.n - b.n)
      .slice(0, 6)
      .map((x) => x.p);
    const { items, chats, hosts } = hit.data;
    return [
      // 这一组是本机马上算出来的，排在最前：下面几组晚一拍才到，往下接，不会把正要点的那一行、上下键选中的那一行挤走
      { title: t("页面和设置"), entries: found },
      { title: t("作品"), entries: items.map((it) => ({ key: `i-${it.kind}-${it.dir}-${it.id}`, label: it.title, sub: [t(kindName[it.kind]), sub(it)].filter(Boolean).join(" · "), icon: Clapperboard, item: it, run: go(detailPath(it)) })) },
      { title: t("会话"), entries: chats.map((c) => ({ key: `c-${c.id}`, label: c.title || t("新对话"), sub: ago(c.updated), icon: MessageSquare, run: go(`/agent?c=${encodeURIComponent(c.id)}`) })) },
      { title: t("主机"), entries: hosts.map((h) => ({ key: `h-${h.name}`, label: hostLabel(h), whole: true, icon: Server, run: go("/hosts") })) },
    ].filter((g) => g.entries.length > 0);
  }, [low, hit, navigate, flips, shown, allowed]);
}

export function QuickIcon({ e }: { e: QuickEntry }) {
  if (e.item)
    return (
      <span className="quick-cover" aria-hidden>
        <Cover item={{ ...e.item, progress: 0 }} />
      </span>
    );
  return (
    <span className="quick-icon" aria-hidden>
      <e.icon size={18} strokeWidth={1.8} />
    </span>
  );
}

export function QuickRow({ icon, label, sub: line, whole, tail }: { icon: ReactNode; label: string; sub?: string; whole?: boolean; tail?: ReactNode }) {
  return (
    <>
      {icon}
      <span className="quick-text">
        <strong className={whole ? undefined : "ellipsis"}>{label}</strong>
        {line && <span className="ellipsis">{line}</span>}
      </span>
      {tail}
    </>
  );
}

// QuickList 是手机搜索页上的样子：分组的列表，点一行就过去。最上面一行是照着输入的去搜文件。
export function QuickList({ q, onSearch }: { q: string; onSearch: () => void }) {
  const groups = useQuick(q);
  return (
    <div className="quick-page">
      <button type="button" className="quick-row quick-go" onClick={onSearch}>
        <QuickRow
          icon={
            <span className="quick-icon" aria-hidden>
              <Search size={18} strokeWidth={1.8} />
            </span>
          }
          label={t("搜索“{q}”", { q: q.trim() })}
          sub={t("在 Lumibox 的文件里找，也能去网上找")}
        />
      </button>
      {groups.map((g) => (
        <section key={g.title}>
          <h2 className="quick-title">{g.title}</h2>
          {g.entries.map((e) => (
            <button key={e.key} type="button" className="quick-row" onClick={e.run}>
              <QuickRow icon={<QuickIcon e={e} />} label={e.label} sub={e.sub} whole={e.whole} />
            </button>
          ))}
        </section>
      ))}
    </div>
  );
}
