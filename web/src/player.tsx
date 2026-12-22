import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode, RefObject } from "react";
import { useNavigate } from "react-router-dom";
import { Pause, Play, X } from "lucide-react";
import { get, send } from "./api";
import type { Boot, Part, RemuxJob } from "./api";
import { useCoverColor, useTint } from "./color";
import { t } from "./i18n";
import { haptic } from "./haptics";
import { decodeText } from "./files";
import { parseSubtitle, pickSubtitle } from "./subs";
import type { SubInfo } from "./subs";
import { ctl } from "./companion/ctl";
import { setCues } from "./companion/scene";

// 全局只有一个 <video>，由 PlayerProvider 持有。播放页和迷你播放器各有一个“槽”，
// 视频元素在槽之间搬来搬去（appendChild 会把节点移过去，不会重新加载，也不会停），
// 所以从播放页回到别的页面时，视频在右下角（手机上是页签栏上面）接着放。

export interface Now {
  kind: "video";
  dir: string;
  name: string;
  title: string;
  cover: string;
  parts: Part[];
  part: string;
}

interface PlayerCtx {
  video: HTMLVideoElement;
  now: Now | null;
  failed: boolean;
  canConvert: boolean; // 服务器能把浏览器放不了的视频转成 mp4
  remux: RemuxJob | null; // 当前这一集的转换进度；正在放转好的文件时 state 是 done
  convert: () => void;
  subs: SubInfo[]; // 这一集旁边的外挂字幕，后面跟着视频里自带的
  sub: string; // 正在显示的字幕（文件名，内嵌的是“embed:N”），空字符串表示关着
  subFailed: boolean; // 选中的字幕读不出来
  subLoading: boolean; // 正在取选中的字幕
  subProgress: number | null; // 内嵌字幕第一次要从视频里取出来：取到多少了（0 到 1）
  pickSub: (id: string) => void;
  open: (now: Now, resume: number) => void;
  close: () => void;
  attach: (slot: HTMLElement, controls: boolean) => void;
  detach: (slot: HTMLElement) => void;
}

const Ctx = createContext<PlayerCtx | null>(null);

export function usePlayer(): PlayerCtx {
  const c = useContext(Ctx);
  if (!c) throw new Error("usePlayer 只能用在 PlayerProvider 里面");
  return c;
}

export const streamQuery = (n: Pick<Now, "dir" | "name" | "part">) =>
  `kind=video&dir=${encodeURIComponent(n.dir)}&name=${encodeURIComponent(n.name)}&part=${encodeURIComponent(n.part)}`;

// needsConvert 判断一个文件名看起来是不是浏览器多半放不了的格式（转换按钮只给这些显示）。
export const needsConvert = (file: string) => /\.(mkv|avi|ts|flv|wmv|mov|mpg|mpeg|rmvb|rm|3gp)$/i.test(file);

// remuxReady 让服务器把一集视频转成 mp4，等它转好，返回转好的文件地址。onProgress 报告进度。
export async function remuxReady(n: Pick<Now, "dir" | "name" | "part">, onProgress: (j: RemuxJob) => void, signal?: AbortSignal): Promise<string> {
  let j = await send<RemuxJob>("POST", "/remux", { kind: "video", dir: n.dir, name: n.name, part: n.part });
  while (j.state === "waiting" || j.state === "running") {
    onProgress(j);
    await new Promise((r) => setTimeout(r, 1000));
    if (signal?.aborted) throw new DOMException("取消了", "AbortError");
    j = await get<RemuxJob>(`/remux/${j.id}`);
  }
  onProgress(j);
  if (j.state !== "done") throw new Error(j.error || "转换失败");
  return `/api/v1/remux/${j.id}/file`;
}

export const watchPath = (n: Pick<Now, "dir" | "name" | "part">) =>
  `/play/video/${encodeURIComponent(n.name)}?dir=${encodeURIComponent(n.dir)}&part=${encodeURIComponent(n.part)}`;

// 进度随手记下，失败了也不打扰人；keepalive 让离开页面时的那一次也能发出去。
// 小葵在旁边陪着的时候一并告诉后端在看什么（title）、看完这一集算不算看完整部（whole），她会记得一起看过。
export function saveProgress(kind: string, dir: string, name: string, part: string, pos: number, total: number, title = "", whole = false) {
  const sunny = !!title && ctl.present;
  fetch("/api/v1/progress", {
    method: "PUT",
    credentials: "same-origin",
    keepalive: true,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ kind, dir, name, part, pos, total, ...(sunny && { sunny, title, whole }) }),
  }).catch(() => null);
}

// 只有一个文件，或者正在放最后一集
const whole = (n: Now) => n.parts.length <= 1 || n.parts[n.parts.length - 1].id === n.part;

// 关掉过字幕就记住，下一集、下次打开都先关着；选过字幕就恢复成自动打开。
const subsOffKey = "aleph.subs-off";

// cueText 把纯文字转成字幕文本：字幕文本里的 < 和 & 有特殊含义，要转义，才能原样显示。
const cueText = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

const same = (a: Now | null, b: Pick<Now, "dir" | "name" | "part">) => !!a && a.dir === b.dir && a.name === b.name && a.part === b.part;

export function PlayerProvider({ children }: { children: ReactNode }) {
  const [video] = useState(() => {
    const v = document.createElement("video");
    v.playsInline = true;
    v.preload = "metadata";
    v.className = "player-video";
    return v;
  });
  const holder = useRef<HTMLDivElement>(null);
  const [now, setNow] = useState<Now | null>(null);
  const [failed, setFailed] = useState(false);
  const [remux, setRemux] = useState<RemuxJob | null>(null);
  const [canConvert, setCanConvert] = useState(false);
  const nowRef = useRef<Now | null>(null);
  const resumeAt = useRef(0);
  const converting = useRef<AbortController | null>(null);

  // 外挂字幕：视频上挂一条字幕轨，一直用它，换字幕时清空重填（addTextTrack 加的轨删不掉）。
  // 不用 <track src>：编码要在浏览器里认（GB18030），格式要先转换。
  const [track] = useState(() => video.addTextTrack("subtitles", t("字幕")));
  const [subs, setSubs] = useState<SubInfo[]>([]);
  const [sub, setSub] = useState("");
  const [subFailed, setSubFailed] = useState(false);
  const [subLoading, setSubLoading] = useState(false);
  const [subProgress, setSubProgress] = useState<number | null>(null);
  const subToken = useRef(0);

  const showSub = useCallback(
    (n: Now, id: string) => {
      const token = ++subToken.current;
      track.mode = "hidden"; // 关着（disabled）时 cues 是 null，清不了
      while (track.cues && track.cues.length) track.removeCue(track.cues[0]);
      track.mode = id ? "showing" : "disabled";
      setSub(id);
      setSubFailed(false);
      setSubLoading(!!id);
      setSubProgress(null);
      setCues([]); // 小葵看得到的字幕跟着换
      if (!id) return;
      // 内嵌字幕还没取出来时服务器回 202 和进度，过两秒再要
      const load = async (): Promise<ArrayBuffer> => {
        for (;;) {
          const r = await fetch(`/api/v1/subtitle?${streamQuery(n)}&sub=${encodeURIComponent(id)}`, { credentials: "same-origin" });
          if (r.status !== 202) return r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status)));
          const j = (await r.json()) as { progress: number };
          if (token !== subToken.current) return Promise.reject(new Error("stale"));
          setSubProgress(j.progress);
          await new Promise((ok) => setTimeout(ok, 2000));
          if (token !== subToken.current) return Promise.reject(new Error("stale"));
        }
      };
      load()
        .then((buf) => {
          if (token !== subToken.current) return;
          const format = id.startsWith("embed:") ? "vtt" : id.slice(id.lastIndexOf(".") + 1).toLowerCase();
          const cues = parseSubtitle(format, decodeText(buf));
          if (!cues.length) throw new Error("empty");
          setCues(cues);
          for (const c of cues) track.addCue(new VTTCue(c.start, c.end, cueText(c.text)));
        })
        .catch(() => token === subToken.current && setSubFailed(true))
        .finally(() => {
          if (token !== subToken.current) return;
          setSubLoading(false);
          setSubProgress(null);
        });
    },
    [track],
  );

  // loadSubs 列出这一集的字幕；没关过字幕时按界面语言自动打开一个。
  // 外挂字幕列得快，先列；视频里自带的要服务器读一下文件头，随后补上。外挂的里面没有合适的，再从全部里挑。
  const loadSubs = useCallback(
    (n: Now) => {
      setSubs([]);
      showSub(n, "");
      const auto = (list: SubInfo[]) => {
        if (localStorage.getItem(subsOffKey) || subToken.current !== token) return;
        const pick = pickSubtitle(list, document.documentElement.lang);
        if (pick) showSub(n, pick.id);
      };
      const token = subToken.current;
      const outside = get<{ subtitles: SubInfo[] }>(`/subtitles?${streamQuery(n)}`).then((r) => r.subtitles, () => [] as SubInfo[]); // 没网（存到本机的视频）或者列不出来：就当没有字幕
      const inside = get<{ subtitles: SubInfo[] }>(`/subtitles?${streamQuery(n)}&embedded=1`).then((r) => r.subtitles, () => [] as SubInfo[]);
      outside.then((list) => {
        if (nowRef.current !== n) return;
        setSubs(list);
        auto(list);
      });
      Promise.all([outside, inside]).then(([a, b]) => {
        if (nowRef.current !== n || b.length === 0) return;
        setSubs([...a, ...b]);
        auto([...a, ...b]); // 前面已经打开了一个外挂字幕的话，subToken 变了，这里不再改
      });
    },
    [showSub],
  );

  const pickSub = useCallback(
    (id: string) => {
      const n = nowRef.current;
      if (!n) return;
      if (id) localStorage.removeItem(subsOffKey);
      else localStorage.setItem(subsOffKey, "1");
      showSub(n, id);
    },
    [showSub],
  );

  useEffect(() => {
    get<Boot>("/boot")
      .then((b) => setCanConvert(!!b.remux))
      .catch(() => null);
  }, []);

  // convert 让服务器把当前这一集转成 mp4，转好后从刚才的位置接着放。
  const convert = useCallback(() => {
    const n = nowRef.current;
    if (!n || converting.current) return;
    const ctl = new AbortController();
    converting.current = ctl;
    const at = video.currentTime > 1 ? video.currentTime : resumeAt.current;
    video.pause();
    setFailed(false);
    setRemux({ id: "", state: "waiting", progress: 0 });
    remuxReady(n, (j) => nowRef.current === n && setRemux(j), ctl.signal)
      .then((src) => {
        if (nowRef.current !== n) return;
        resumeAt.current = at;
        video.src = src;
        video.play().catch(() => null);
      })
      .catch((e: Error) => {
        if (nowRef.current === n && e.name !== "AbortError") setRemux({ id: "", state: "failed", progress: 0, error: e.message });
      })
      .finally(() => {
        if (converting.current === ctl) converting.current = null;
      });
  }, [video]);
  const convertRef = useRef(convert);
  convertRef.current = convert;
  const canConvertRef = useRef(false);
  canConvertRef.current = canConvert;

  const start = useCallback(
    (n: Now, resume: number) => {
      nowRef.current = n;
      resumeAt.current = resume;
      setNow(n);
      setFailed(false);
      setRemux(null);
      converting.current?.abort();
      converting.current = null;
      video.src = `/api/v1/stream?${streamQuery(n)}`;
      video.play().catch(() => null); // 浏览器不让自动播放时，留给人去点
      loadSubs(n);
    },
    [video, loadSubs],
  );

  // 记进度、放完接着放下一集。这些监听只挂一次，当前在放什么从 nowRef 里读。
  useEffect(() => {
    let last = 0;
    const report = (force: boolean) => {
      const n = nowRef.current;
      if (!n || !video.duration || (!force && Math.abs(video.currentTime - last) < 10)) return;
      last = video.currentTime;
      saveProgress("video", n.dir, n.name, n.part, video.currentTime, video.duration, n.title, whole(n));
    };
    const onMeta = () => {
      const r = resumeAt.current;
      if (r > 5 && r < video.duration - 10) video.currentTime = r;
      resumeAt.current = 0;
    };
    const onTime = () => report(false);
    const onPause = () => report(true);
    const onEnded = () => {
      const n = nowRef.current;
      if (!n) return;
      saveProgress("video", n.dir, n.name, n.part, video.duration, video.duration, n.title, whole(n));
      const i = n.parts.findIndex((p) => p.id === n.part);
      if (i >= 0 && i < n.parts.length - 1) start({ ...n, part: n.parts[i + 1].id }, 0);
    };
    // 放不了时：服务器能转换就自动转（已经在放转好的文件了就不再转），否则说明放不了。
    const onError = () => {
      const src = video.getAttribute("src");
      if (!src) return;
      if (canConvertRef.current && src.startsWith("/api/v1/stream")) convertRef.current();
      else setFailed(true);
    };
    const onHide = () => document.visibilityState === "hidden" && report(true);
    video.addEventListener("loadedmetadata", onMeta);
    video.addEventListener("timeupdate", onTime);
    video.addEventListener("pause", onPause);
    video.addEventListener("ended", onEnded);
    video.addEventListener("error", onError);
    document.addEventListener("visibilitychange", onHide);
    return () => {
      video.removeEventListener("loadedmetadata", onMeta);
      video.removeEventListener("timeupdate", onTime);
      video.removeEventListener("pause", onPause);
      video.removeEventListener("ended", onEnded);
      video.removeEventListener("error", onError);
      document.removeEventListener("visibilitychange", onHide);
    };
  }, [video, start]);

  // 系统的媒体控制（锁屏、耳机按键、通知栏）上显示标题和封面。
  useEffect(() => {
    if (!now || !("mediaSession" in navigator)) return;
    const part = now.parts.find((p) => p.id === now.part);
    navigator.mediaSession.metadata = new MediaMetadata({
      title: now.parts.length > 1 && part ? part.title : now.title,
      artist: now.parts.length > 1 ? now.title : "Aleph",
      artwork: now.cover ? [{ src: now.cover }] : [],
    });
  }, [now]);

  // attach、detach 不随播放状态变，槽才不会在每次状态变化时把视频搬走再搬回来。
  const attach = useCallback(
    (slot: HTMLElement, controls: boolean) => {
      video.controls = controls;
      if (video.parentElement !== slot) slot.appendChild(video);
    },
    [video],
  );
  const detach = useCallback(
    (slot: HTMLElement) => {
      if (video.parentElement === slot && holder.current) holder.current.appendChild(video);
    },
    [video],
  );

  const value = useMemo<PlayerCtx>(
    () => ({
      video,
      now,
      failed,
      canConvert,
      remux,
      convert,
      subs,
      sub,
      subFailed,
      subLoading,
      subProgress,
      pickSub,
      open: (n, resume) => {
        if (!same(nowRef.current, n)) start(n, resume);
      },
      close: () => {
        video.pause();
        video.removeAttribute("src");
        video.load();
        nowRef.current = null;
        converting.current?.abort();
        converting.current = null;
        setNow(null);
        setFailed(false);
        setRemux(null);
        subToken.current++;
        setCues([]);
        track.mode = "disabled";
        setSubs([]);
        setSub("");
      },
      attach,
      detach,
    }),
    [video, now, failed, canConvert, remux, convert, subs, sub, subFailed, subLoading, subProgress, pickSub, track, start, attach, detach],
  );

  return (
    <Ctx.Provider value={value}>
      {children}
      {/* 视频暂时不在任何槽里时放在这里，仍在文档里，所以不会停 */}
      <div ref={holder} className="player-holder" hidden />
    </Ctx.Provider>
  );
}

// useSlot 把视频放进一个元素里，卸载时还回去。
export function useSlot(controls: boolean, active: boolean) {
  const { attach, detach } = usePlayer();
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !active) return;
    attach(el, controls);
    return () => detach(el);
  }, [attach, detach, controls, active]);
  return ref;
}

// usePlaying 报告视频是不是在放，以及放到哪了（0 到 1）。
function usePlaying(video: HTMLVideoElement) {
  const [state, setState] = useState({ playing: !video.paused, frac: 0 });
  useEffect(() => {
    const update = () => setState({ playing: !video.paused, frac: video.duration ? video.currentTime / video.duration : 0 });
    const events = ["play", "pause", "timeupdate", "loadedmetadata", "emptied"];
    events.forEach((e) => video.addEventListener(e, update));
    update();
    return () => events.forEach((e) => video.removeEventListener(e, update));
  }, [video]);
  return state;
}

// useSwipeAway：手指把小窗往左或往右划出去就关掉；没划够就弹回来。拖动时的位移用 CSSOM 写（不用内联 style 属性）。
function useSwipeAway(ref: RefObject<HTMLElement | null>, active: boolean, onAway: () => void) {
  const away = useRef(onAway);
  away.current = onAway;
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    let start: { x: number; y: number; id: number } | null = null;
    let dx = 0;
    let dragging = false;
    const set = (x: number) => {
      el.style.setProperty("transform", x ? `translateX(${x}px)` : "");
      el.style.setProperty("opacity", x ? String(Math.max(0.2, 1 - Math.abs(x) / 240)) : "");
    };
    const down = (e: PointerEvent) => {
      if (e.pointerType === "mouse") return;
      start = { x: e.clientX, y: e.clientY, id: e.pointerId };
      dx = 0;
      dragging = false;
    };
    const move = (e: PointerEvent) => {
      if (!start || e.pointerId !== start.id) return;
      dx = e.clientX - start.x;
      if (!dragging && Math.abs(dx) > 12 && Math.abs(dx) > Math.abs(e.clientY - start.y) * 1.5) {
        dragging = true;
        el.classList.add("dragging");
      }
      if (dragging) set(dx);
    };
    const up = () => {
      if (!start) return;
      start = null;
      if (!dragging) return;
      dragging = false;
      el.classList.remove("dragging");
      if (Math.abs(dx) > 90) {
        set(0);
        away.current();
      } else set(0);
    };
    el.addEventListener("pointerdown", down);
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
    el.addEventListener("pointercancel", up);
    // 划动之后松手不要再触发点击（不然会顺手打开播放页）
    const click = (e: MouseEvent) => Math.abs(dx) > 12 && (e.stopPropagation(), e.preventDefault());
    el.addEventListener("click", click, true);
    return () => {
      el.removeEventListener("pointerdown", down);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", up);
      el.removeEventListener("pointercancel", up);
      el.removeEventListener("click", click, true);
    };
  }, [ref, active]); // 播放状态每秒变好几次，监听不能跟着重挂，不然拖到一半会丢
}

// MiniPlayer：离开播放页后接着放的小窗。点画面或标题回到播放页；手机上在页签栏上面，电脑上在右下角。
export function MiniPlayer() {
  const { video, now, close } = usePlayer();
  const navigate = useNavigate();
  const slot = useSlot(false, !!now);
  const box = useRef<HTMLDivElement>(null);
  useTint(box, useCoverColor(now?.cover));
  const { playing, frac } = usePlaying(video);
  useSwipeAway(box, !!now, () => {
    haptic("done");
    close();
  });
  if (!now) return null;
  const part = now.parts.length > 1 ? now.parts.find((p) => p.id === now.part) : undefined;
  const open = () => navigate(watchPath(now));
  const toggle = () => {
    haptic("tap");
    if (video.paused) video.play().catch(() => null);
    else video.pause();
  };
  return (
    <div className="mini" ref={box} role="region" aria-label={t("正在播放")}>
      <div className="mini-video" ref={slot} onClick={open} />
      <button type="button" className="mini-text" onClick={open}>
        <strong>{now.title}</strong>
        <span>{part ? part.title : t("正在播放")}</span>
      </button>
      <button type="button" className="ib" onClick={toggle} aria-label={playing ? t("暂停") : t("播放")} title={playing ? t("暂停") : t("播放")}>
        {playing ? <Pause size={22} fill="currentColor" strokeWidth={0} aria-hidden /> : <Play size={22} fill="currentColor" strokeWidth={0} aria-hidden />}
      </button>
      <button type="button" className="ib" onClick={() => (haptic("tap"), close())} aria-label={t("关闭")} title={t("关闭")}>
        <X size={22} strokeWidth={1.8} aria-hidden />
      </button>
      <progress className="mini-progress" value={frac} max={1} aria-hidden />
    </div>
  );
}
