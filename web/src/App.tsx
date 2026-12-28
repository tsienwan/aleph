import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { lazy, Suspense, useEffect, useState } from "react";
import { authChanged, useBoot } from "./api";
import { Broken } from "./components/Broken";
import { Loading } from "./components/Loading";
import { HostsShown, useHosts } from "./hosts";
import { useLang } from "./i18n";
import { Shell } from "./components/Shell";
import { CodePrompt } from "./components/CodePrompt";
import { Dialogs } from "./components/Sheet";
import { RandomPick } from "./components/RandomPick";
import { Login, Setup } from "./pages/Auth";
import Home from "./pages/Home";
import { SunnyLayer } from "./companion/SunnyLayer";
import { PlayerProvider } from "./player";
import { renew } from "./push";

// 首页和登录页随主包一起加载；其余页面各自单独打包，打开时才下载，首屏要解析的脚本少一些。
// 每个页面的加载函数留着，登录后空闲时全部预先取一遍：这样 service worker 能把它们都存下，
// 装到桌面的 Aleph 没网时照样能打开播放页、详情页和下载任务页。
const loaders = {
  handoff: () => import("./pages/settings/BookHandoff"),
  media: () => import("./pages/Media"),
  files: () => import("./pages/Files"),
  agent: () => import("./pages/Agent"),
  hosts: () => import("./pages/Hosts"),
  settings: () => import("./pages/Settings"),
  play: () => import("./pages/Play"),
  search: () => import("./pages/Search"),
  downloads: () => import("./pages/Downloads"),
  title: () => import("./pages/Title"),
  drafts: () => import("./pages/Drafts"),
  history: () => import("./pages/History"),
};
const BookHandoff = lazy(loaders.handoff);
const Media = lazy(loaders.media);
const Files = lazy(loaders.files);
const Agent = lazy(loaders.agent);
const Hosts = lazy(loaders.hosts);
const Settings = lazy(loaders.settings);
const Play = lazy(loaders.play);
const SearchPage = lazy(loaders.search);
const Downloads = lazy(loaders.downloads);
const Title = lazy(loaders.title);
const Drafts = lazy(loaders.drafts);
const History = lazy(loaders.history);

// usePrefetch 在页面空闲时把各个页面的脚本取一遍。有 service worker 时等它接管之后再取，取到的才会被它存下。
function usePrefetch() {
  useEffect(() => {
    let cancelled = false;
    let started = false;
    const run = async () => {
      if (cancelled || started) return;
      started = true;
      // 按顺序预取，避免同时加载十几个分包挤占首屏、播放和切页请求。
      for (const load of Object.values(loaders)) {
        if (cancelled) return;
        await load().catch(() => null);
      }
    };
    const idle = () => {
      // Safari 没有 requestIdleCallback
      if (typeof window.requestIdleCallback === "function") window.requestIdleCallback(run, { timeout: 5000 });
      else setTimeout(run, 2000);
    };
    if ("serviceWorker" in navigator && window.isSecureContext) {
      navigator.serviceWorker.ready.then(idle, idle);
      // 注册失败时 ready 永远不会完成：过一阵照样取，页面切换时不用再等下载
      const fallback = window.setTimeout(idle, 10000);
      return () => {
        cancelled = true;
        window.clearTimeout(fallback);
      };
    }
    idle();
    return () => {
      cancelled = true;
    };
  }, []);
}

export default function App() {
  // 语言变了就整个重新挂载，所有文案一起换。
  const lang = useLang();
  // 登录状态变了（登录、退出、会话过期）就重新读一次启动信息。
  const [rev, setRev] = useState(0);
  const { boot } = useBoot(rev);
  const [handoff, setHandoff] = useState("");
  useEffect(() => {
    const read = () => {
      if (!/^#aleph-(?:book|file)=/.test(location.hash)) return;
      setHandoff(location.hash.slice(0, 8193));
      history.replaceState(history.state, "", location.pathname + location.search);
    };
    read();
    window.addEventListener("hashchange", read);
    return () => window.removeEventListener("hashchange", read);
  }, []);
  useEffect(() => {
    const again = () => { setHandoff(""); setRev((n) => n + 1); };
    window.addEventListener(authChanged, again);
    return () => window.removeEventListener(authChanged, again);
  }, []);
  const refresh = () => setRev((n) => n + 1);

  if (!boot) return null;
  if (boot.needs_setup) return <Setup key={lang} onDone={refresh} />;
  if (!boot.authed) return <Login key={lang} passkey={boot.passkey} onDone={refresh} />;
  return (
    // 播放器在路由外面：换页面时视频不断，离开播放页就在小窗里接着放。
    <HostsShown value={boot.no_hosts ? "never" : boot.hosts ? "on" : "off"} key={lang}>
      <PlayerProvider canConvert={!!boot.remux}>
        <Prefetch />
        <CodePrompt />
        <Dialogs />
        {handoff && <Suspense fallback={null}>
          <BookHandoff key={handoff} hash={handoff} onClose={() => setHandoff("")}/>
        </Suspense>}
        <RandomPick />
        <Broken quiet>
          <SunnyLayer chat={!!boot.services?.sunny} eye={!!boot.services?.sunny_eye} />
        </Broken>
        <Routes>
          <Route
            path="/play/:kind/:name"
            element={<PlayPage />}
          />
          <Route path="*" element={<Pages />} />
        </Routes>
      </PlayerProvider>
    </HostsShown>
  );
}

// Prefetch 只在登录之后挂上，没登录时不去取各个页面，也不去说这台设备在收通知。
function Prefetch() {
  usePrefetch();
  useEffect(() => {
    renew().catch(() => null);
  }, []);
  return null;
}

// PlayPage 是播放和阅读：占满整个屏幕，没有导航。
function PlayPage() {
  const { pathname } = useLocation();
  return (
    <Broken at={pathname}>
      <Suspense fallback={<Loading />}>
        <Play />
      </Suspense>
    </Broken>
  );
}

// Pages 是带导航的那些页面；播放和阅读的页面不在里面，它们占满整个屏幕。
// 页面脚本还没下载完时导航栏照常显示，内容区先转圈。Suspense 按页面分 key：不分的话 React 会一直留着旧页面，
// 等新页面的脚本下完才换，网慢的时候看起来就像点了没反应。
function Pages() {
  const { pathname, search } = useLocation();
  const hosts = useHosts();
  return (
    <Shell>
      <Broken at={pathname}>
        <Suspense key={pathname.split("/")[1]} fallback={<Loading />}>
          <Routes>
            <Route path="/" element={<Home />} />
            <Route path="/media" element={<Media />} />
            <Route path="/files" element={<Files />} />
            <Route path="/agent" element={<Agent />} />
            <Route path="/hosts" element={hosts ? <Hosts /> : <Navigate to="/" replace />} />
            <Route path="/settings" element={<Settings />} />
            <Route path="/settings/:section" element={<Settings />} />
            <Route path="/search" element={<SearchPage />} />
            <Route path="/downloads" element={<Downloads />} />
            <Route path="/drafts" element={<Drafts />} />
            <Route path="/drafts/:id" element={<Drafts />} />
            <Route path="/history" element={<History />} />
            <Route path="/title/:kind/:name" element={<Title key={pathname + search} />} />
            <Route path="*" element={<Home />} />
          </Routes>
        </Suspense>
      </Broken>
    </Shell>
  );
}
