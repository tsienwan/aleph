import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link, NavLink, useLocation, useNavigate } from "react-router-dom";
import { Bell, BookOpen, BookText, Bot, ChevronLeft, Clapperboard, Download, Folder, House, Library, Menu, Search, Server, Settings as SettingsIcon } from "lucide-react";
import { send, useGet } from "../api";
import type { DownloadsData, InboxData, InboxItem } from "../api";
import { ago, k, t } from "../i18n";
import { NetBar } from "./NetBar";
import { TopSearch } from "./TopSearch";
import { BrandMark } from "./BrandMark";
import { MiniPlayer, usePlayer } from "../player";
import { haptic } from "../haptics";
import { useHosts } from "../hosts";

const tabs = [
  { to: "/", label: k("首页"), icon: House, end: true },
  { to: "/media", label: k("媒体"), icon: Library, end: false },
  { to: "/files", label: k("文件"), icon: Folder, end: false },
  { to: "/agent", label: "Agent", icon: Bot, end: false },
  { to: "/hosts", label: k("主机"), icon: Server, end: false },
];

// useTabs 是现在要显示的页签：主机收起来时没有它。
const useTabs = () => {
  const hosts = useHosts();
  return tabs.filter((x) => hosts || x.to !== "/hosts");
};

const mediaKinds = [
  { key: "video", label: k("视频"), icon: Clapperboard },
  { key: "comic", label: k("漫画"), icon: BookOpen },
  { key: "novel", label: k("小说"), icon: BookText },
];

// useHideOnScroll：手机上往下滑时把顶栏收起来，往上滑一点就放出来（和 YouTube 一样），内容不再被顶栏挡住。
// 结果写在 <html data-topbar> 上，页面里吸顶的筛选标签据此决定贴在哪。
function useHideOnScroll() {
  const { pathname } = useLocation();
  useEffect(() => {
    const root = document.documentElement;
    let last = window.scrollY;
    let hidden = false;
    let ticking = false;
    const set = (v: boolean) => {
      if (v !== hidden) {
        hidden = v;
        root.dataset.topbar = v ? "hidden" : "shown";
      }
    };
    const onScroll = () => {
      if (ticking) return;
      ticking = true;
      requestAnimationFrame(() => {
        ticking = false;
        const y = window.scrollY;
        if (y < 56) set(false);
        else if (y > last + 6) set(true);
        else if (y < last - 6) set(false);
        last = y;
      });
    };
    set(false);
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, [pathname]);
}

// DownloadButton：有下载任务在跑时才出现在顶栏，外面一圈是总进度，角上是任务数；点开是下载任务页。平时从电脑侧栏或文件页进去。
// 只有有任务在跑时才每 5 秒刷新一次，页面在后台时不刷新；换页面时也会重新读一次。
function DownloadButton() {
  const { pathname } = useLocation();
  const [rev, setRev] = useState(0);
  const { data } = useGet<DownloadsData>("/offline", rev);
  const live = data?.tasks.filter((x) => x.state === "waiting" || x.state === "running") ?? [];
  const total = live.reduce((n, x) => n + x.total_bytes, 0);
  const done = live.reduce((n, x) => n + x.done_bytes, 0);
  const frac = total > 0 ? done / total : 0;
  useEffect(() => setRev((n) => n + 1), [pathname]);
  useEffect(() => {
    if (live.length === 0) return;
    const id = window.setInterval(() => document.visibilityState === "visible" && setRev((n) => n + 1), 5000);
    return () => window.clearInterval(id);
  }, [live.length]);
  if (live.length === 0) return null;
  const label = t("下载任务：{n} 个进行中", { n: live.length });
  return (
    <Link to="/downloads" className="ib" aria-label={label} title={label}>
      {/* 进度环用 SVG 属性画，不用内联样式（内容安全策略不允许） */}
      <svg className="ring" viewBox="0 0 36 36" aria-hidden>
        <circle cx="18" cy="18" r="16" pathLength="100" className="ring-track" />
        <circle cx="18" cy="18" r="16" pathLength="100" className="ring-value" strokeDasharray={`${Math.max(2, Math.round(frac * 100))} 100`} />
      </svg>
      <Download size={20} strokeWidth={1.8} aria-hidden />
      <span className="badge">{live.length}</span>
    </Link>
  );
}

// BellButton：等你处理的事（Hostower 上待批准的命令、Agent 等你确认的操作、失败的下载），下面是看过就好的新消息
// （追的有更新、下载完成）。角上的数字只数等你处理的；只有新消息时是一个小点。
// 点开是一个小面板，点外面或按 Esc 收起；每一条点进去就是能处理它的地方。
// 打开页面、点开面板、页面在前台时每两分钟各取一次（后端会缓存，不会每次都去问 Hostower）。
const sourceName: Record<string, string> = { hostower: "Hostower", lumibox: "Lumibox" };

// hostLine 是主机告警的那一句。
function hostLine(it: InboxItem): string {
  if (it.what === "offline") return t("连不上了");
  if (it.what === "disk") return t("磁盘用了 {n}%", { n: it.value ?? 0 });
  if (it.what === "mem") return t("内存一直占着 {n}%", { n: it.value ?? 0 });
  return t("流量用了 {n}%", { n: it.value ?? 0 });
}

function inboxLine(it: InboxItem): string {
  const parts: string[] = [];
  if (it.kind === "approval") {
    parts.push(t("Hostower 上等你批准"));
    if (it.detail) parts.push(it.detail);
  } else if (it.kind === "agent") {
    parts.push(it.detail ? t("Agent 等你确认：{what}", { what: it.detail }) : t("Agent 等你确认"));
  } else if (it.kind === "update") {
    const last = it.detail ?? "";
    parts.push((it.count ?? 1) > 1 ? t("多了 {n} 个，最新是 {last}", { n: it.count!, last }) : t("有新的：{last}", { last }));
  } else if (it.kind === "download_done") {
    parts.push(t("下载完成，存到 Lumibox 了"));
  } else if (it.kind === "host") {
    parts.push(hostLine(it));
  } else if (it.kind === "login") {
    parts.push(it.what === "failed" ? t("有人连着输错了 {n} 次密码或动态码", { n: it.count ?? 0 }) : t("在一台新设备上登录了"));
    if (it.detail) parts.push(it.detail);
  } else if (it.kind === "backup") {
    parts.push(it.detail ? t("备份没能传到 Lumibox：{why}", { why: it.detail }) : t("备份没能传到 Lumibox"));
  } else {
    parts.push(it.detail ? t("下载失败：{why}", { why: it.detail }) : t("下载失败"));
  }
  const when = ago(it.at);
  if (when) parts.push(when);
  return parts.join(" · ");
}

// 这几种看过了也不会自己消失（主机还没好、下载还是失败的），给一个“知道了”：收起来，下次再出事才又提醒。
const canDismiss = (it: InboxItem) => it.kind === "host" || it.kind === "download" || it.kind === "backup";

function InboxRow({ it, onGo, onSeen }: { it: InboxItem; onGo: () => void; onSeen?: () => void }) {
  const body = (
    <>
      <span className={`dot dot-${it.kind}`} aria-hidden />
      <span className="popover-text">
        <strong>
          {it.level && <span className="tag">{t("{level} 待批准", { level: it.level })}</span>}
          {it.title || (it.kind === "agent" ? t("Agent 对话") : it.kind === "login" ? t("未知设备") : "")}
        </strong>
        <span>{inboxLine(it)}</span>
      </span>
    </>
  );
  if (!it.link) return <div className="popover-row">{body}</div>;
  if (it.external)
    return (
      <a className="popover-row popover-link" href={it.link} target="_blank" rel="noopener noreferrer" onClick={onGo} title={t("在 Hostower 上打开")}>
        {body}
      </a>
    );
  const link = (
    <Link className="popover-row popover-link" to={it.link} onClick={onGo}>
      {body}
    </Link>
  );
  if (!onSeen) return link;
  return (
    <div className="popover-with">
      {link}
      <button type="button" className="btn btn-soft btn-sm" onClick={onSeen}>
        {t("知道了")}
      </button>
    </div>
  );
}

function BellButton() {
  const hosts = useHosts();
  const [open, setOpen] = useState(false);
  const { pathname } = useLocation();
  const [rev, setRev] = useState(0);
  const { data } = useGet<InboxData>("/inbox", rev);
  const box = useRef<HTMLDivElement>(null);
  const news = data?.inbox.filter((x) => x.kind === "update" || x.kind === "download_done" || x.kind === "login") ?? [];
  const todo = data?.inbox.filter((x) => !news.includes(x)) ?? [];
  const n = todo.length;
  const down = data?.unreachable ?? [];
  // 装到桌面以后，图标角上的数字和铃铛一样只数等你处理的；有服务连不上时数不准，不动它
  useEffect(() => {
    if (!data || data.unreachable?.length || !("setAppBadge" in navigator)) return;
    (n > 0 ? navigator.setAppBadge(n) : navigator.clearAppBadge()).catch(() => null);
  }, [data, n]);
  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    const id = window.setInterval(() => document.visibilityState === "visible" && setRev((x) => x + 1), 120_000);
    return () => window.clearInterval(id);
  }, []);
  useEffect(() => {
    if (!open) return;
    setRev((x) => x + 1);
    const onDown = (e: PointerEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);
  const label = [n > 0 && t("等你处理：{n} 件", { n }), news.length > 0 && t("新消息：{n} 条", { n: news.length })].filter(Boolean).join(" · ") || t("消息");
  const read = (body: { what: string; id?: string }) => send("POST", "/inbox/read", body).then(() => setRev((x) => x + 1), () => null);
  return (
    <div className="bell" ref={box}>
      <button type="button" className="ib" aria-label={label} title={label} aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <Bell size={20} strokeWidth={1.8} aria-hidden />
        {n > 0 ? <span className="badge">{n}</span> : news.length > 0 && <span className="badge badge-dot" />}
      </button>
      {open && (
        <div className="popover" role="dialog" aria-label={t("消息")}>
          {(n > 0 || news.length === 0) && <div className="popover-head">{t("等你处理")}</div>}
          {n === 0 && news.length === 0 ? (
            <p className="popover-empty">{hosts
                ? t("没有等你处理的事。Hostower 上待批准的命令、Agent 等你确认的操作、失败的下载和主机告警会出现在这里，追的作品有更新、下载完成、有新设备登录也会告诉你。")
                : t("没有等你处理的事。Agent 等你确认的操作和失败的下载会出现在这里，追的作品有更新、下载完成、有新设备登录也会告诉你。")}</p>
          ) : (
            todo.map((it) => <InboxRow key={it.id} it={it} onGo={() => setOpen(false)} onSeen={canDismiss(it) ? () => read({ what: "one", id: it.id }) : undefined} />)
          )}
          {news.length > 0 && (
            <>
              <div className={n > 0 ? "popover-head popover-head-next" : "popover-head"}>
                {t("新消息")}
                <button type="button" className="set-text-btn" onClick={() => read({ what: "all" })}>
                  {t("都看过了")}
                </button>
              </div>
              {news.map((it) => (
                <InboxRow key={it.id} it={it} onGo={() => setOpen(false)} />
              ))}
            </>
          )}
          {down.map((s) => (
            <p key={s} className="popover-note">
              {t("{name} 暂时连不上，它那边的事没算进来。", { name: sourceName[s] ?? s })}
            </p>
          ))}
        </div>
      )}
    </div>
  );
}

// Guide 是电脑上的左侧栏；收起时只剩图标。
function Guide() {
  const { pathname, search } = useLocation();
  const kind = new URLSearchParams(search).get("kind") ?? "video";
  const inMedia = pathname === "/media";
  const shown = useTabs();
  return (
    <nav className="guide" aria-label={t("主导航")}>
      {shown.map(({ to, label, icon: Icon, end }) => (
        // 底色只给最具体的那一项：选中“视频”时，“媒体”只加粗
        <div key={to} className={to === "/media" && inMedia ? "gi-box gi-open" : "gi-box"}>
          <NavLink to={to} end={end} className="gi" title={t(label)}>
            <Icon size={20} strokeWidth={1.8} aria-hidden />
            <span>{t(label)}</span>
          </NavLink>
          {to === "/media" && (
            <div className="gi-subs">
              {mediaKinds.map((m) => (
                <Link key={m.key} to={`/media?kind=${m.key}`} aria-current={inMedia && kind === m.key ? "page" : undefined} className={`gi gi-sub${inMedia && kind === m.key ? " active" : ""}`}>
                  <m.icon size={18} strokeWidth={1.8} aria-hidden />
                  <span>{t(m.label)}</span>
                </Link>
              ))}
            </div>
          )}
        </div>
      ))}
      <div className="gsp" />
      <NavLink to="/downloads" className="gi" title={t("下载任务")}>
        <Download size={20} strokeWidth={1.8} aria-hidden />
        <span>{t("下载任务")}</span>
      </NavLink>
      <NavLink to="/settings" className="gi" title={t("设置")}>
        <SettingsIcon size={20} strokeWidth={1.8} aria-hidden />
        <span>{t("设置")}</span>
      </NavLink>
    </nav>
  );
}

// backKind 说这一页要不要返回键：不在页签里的页面要（"all"：手机和电脑都要；"mobile"：电脑的侧栏里本来就有入口，只在手机上要）。
function backKind(pathname: string): "all" | "mobile" | null {
  if (pathname.startsWith("/title/")) return "all";
  if (pathname === "/history") return "all";
  if (pathname === "/search" || pathname === "/downloads" || pathname === "/settings") return "mobile";
  return null;
}

// BackButton 回到上一页；直接打开这一页（没有上一页）时回首页。
function BackButton({ only }: { only: "all" | "mobile" }) {
  const navigate = useNavigate();
  const { key } = useLocation();
  return (
    <button
      type="button"
      className={`ib top-back${only === "mobile" ? " only-mobile" : ""}`}
      aria-label={t("返回")}
      title={t("返回")}
      onClick={() => {
        haptic("tap");
        if (key !== "default" && window.history.length > 1) navigate(-1);
        else navigate("/");
      }}
    >
      <ChevronLeft size={24} strokeWidth={1.8} aria-hidden />
    </button>
  );
}

// Shell 是带导航的那一层：手机上是顶栏 + 底部页签，电脑上是顶栏 + 左侧栏。
// 手机顶栏每一页只固定放铃铛和搜索，位置不变；不常用的设置只在首页有，下载只在有任务时出现，都排在它们左边。
// 电脑上搜索是中间的搜索框，设置和下载任务在侧栏底部。
export function Shell({ children }: { children: ReactNode }) {
  useHideOnScroll();
  const { pathname } = useLocation();
  const back = backKind(pathname);
  const { now } = usePlayer();
  const shown = useTabs();
  const [mini, setMini] = useState(() => localStorage.getItem("aleph.guide") === "mini");
  const toggle = () =>
    setMini((v) => {
      localStorage.setItem("aleph.guide", v ? "full" : "mini");
      return !v;
    });
  return (
    <div className={`shell${mini ? " guide-mini" : ""}${now ? " has-mini" : ""}`}>
      <header className="topbar">
        <button type="button" className="ib only-desk" aria-label={t("收起或展开侧栏")} title={t("收起或展开侧栏")} onClick={toggle}>
          <Menu size={20} strokeWidth={1.8} aria-hidden />
        </button>
        {back && <BackButton only={back} />}
        <Link to="/" className={`brand${back === "all" ? " brand-back" : back ? " brand-back-mobile" : ""}`} aria-label="Aleph">
          <BrandMark size={26} />
          <span>Aleph</span>
        </Link>
        <div className="top-search only-desk">
          <TopSearch />
        </div>
        <span className="top-sp" />
        <DownloadButton />
        {pathname === "/" && (
          <Link to="/settings" className="ib only-mobile" aria-label={t("设置")} title={t("设置")}>
            <SettingsIcon size={20} strokeWidth={1.8} aria-hidden />
          </Link>
        )}
        <BellButton />
        <Link to="/search" className="ib only-mobile" aria-label={t("搜索")} title={t("搜索")}>
          <Search size={20} strokeWidth={1.8} aria-hidden />
        </Link>
      </header>
      <Guide />
      <main className="main">{children}</main>
      <MiniPlayer />
      <NetBar />
      <nav className="tabbar" aria-label={t("主导航")}>
        {shown.map(({ to, label, icon: Icon, end }) => (
          <NavLink key={to} to={to} end={end} className="tab" onClick={() => haptic("tap")}>
            <Icon size={24} strokeWidth={1.7} aria-hidden />
            {/* 手机上只显示图标（参考 YouTube iOS 的浮动页签栏），文字留给读屏 */}
            <span className="tab-label">{t(label)}</span>
          </NavLink>
        ))}
      </nav>
    </div>
  );
}
