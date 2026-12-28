import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode, RefObject } from "react";
import { useNavigate } from "react-router-dom";
import { LoaderCircle, Pause, Play, TriangleAlert, X } from "lucide-react";
import { get, send } from "./api";
import type { Part, RemuxJob, Tweak } from "./api";
import { useCoverColor, useTint } from "./color";
import { t } from "./i18n";
import { netBack, netDown, suspect } from "./net";
import { haptic } from "./haptics";
import { decodeText } from "./files";
import { parseSubtitle, pickSubtitle } from "./subs";
import type { Cue, SubInfo } from "./subs";
import { HOLD_RATE, NO_TWEAK, loadCue, loadRate, saveCue, saveRate } from "./playback";
import { beside, mains } from "./episodes";
import type { Sleep } from "./playback";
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
  subsRead: boolean; // 两种都列完了：这时还是空的才是没有字幕
  sub: string; // 正在显示的字幕（文件名，内嵌的是“embed:N”），空字符串表示关着
  subFailed: boolean; // 选中的字幕读不出来
  subLoading: boolean; // 正在取选中的字幕
  subProgress: number | null; // 内嵌字幕第一次要从视频里取出来：取到多少了（0 到 1）
  pickSub: (id: string) => void;
  rate: number; // 倍速，记在这台设备上
  setRate: (r: number) => void;
  hold: (on: boolean) => void; // 按住画面时临时快放
  sleep: Sleep; // 定时停止
  setSleep: (s: Sleep) => void;
  cue: number; // 字幕大小，第几档
  setCue: (n: number) => void;
  tweak: Tweak; // 这部剧的片头片尾和字幕偏移
  setTweak: (t: Tweak) => Promise<void>;
  note: string; // 画面上一闪而过的一句话，比如“已跳过片头”
  say: (text: string) => void;
  open: (now: Now, resume: number, tweak?: Tweak) => void;
  close: () => void;
  attach: (slot: HTMLElement) => void;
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
  let j = await send<RemuxJob>("POST", "/remux", { kind: "video", dir: n.dir, name: n.name, part: n.part }, signal);
  signal?.throwIfAborted();
  while (j.state === "waiting" || j.state === "running") {
    onProgress(j);
    await new Promise((r) => setTimeout(r, 1000));
    signal?.throwIfAborted();
    j = await get<RemuxJob>(`/remux/${j.id}`, signal);
    signal?.throwIfAborted();
  }
  onProgress(j);
  if (j.state !== "done") throw new Error(j.error || "转换失败");
  return `/api/v1/remux/${j.id}/file`;
}

export const watchPath = (n: Pick<Now, "dir" | "name" | "part">) =>
  `/play/video/${encodeURIComponent(n.name)}?dir=${encodeURIComponent(n.dir)}&part=${encodeURIComponent(n.part)}`;

// today 是看的人这边的日期（2026-05-20 这样），足迹按它归到哪一天。
export const today = (d = new Date()) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

// 进度先记在本机，后端说收到了才删；每部作品只留最后一次。没网、Aleph 没起来或者页面先关了，下次打开或又连上时补报。
// at 是当时的时间，后端拿它和别的设备上报的比，不会用旧的盖掉新的。
const lateKey = "aleph.progress.late";
type Report = Record<string, unknown>;
type Late = Record<string, Report>;

function late(): Late {
  try {
    return (JSON.parse(localStorage.getItem(lateKey) ?? "{}") as Late) || {};
  } catch {
    return {};
  }
}

function setLate(next: Late) {
  try {
    if (Object.keys(next).length) localStorage.setItem(lateKey, JSON.stringify(next));
    else localStorage.removeItem(lateKey);
  } catch {
    // 本机存不下就算了
  }
}

// deliver 报一次进度，收到了就把本机记的那一份删掉（期间又记了新的就留着新的）。
// 要设超时：网络突然没了时浏览器可能还以为旧连接连着，请求会一直等着、不报错。
async function deliver(key: string, kept: Report, body: Report): Promise<boolean> {
  const res = await fetch("/api/v1/progress", {
    method: "PUT",
    credentials: "same-origin",
    keepalive: true,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(10_000),
  }).catch(() => null);
  if (!res || (res.status >= 502 && res.status <= 504)) suspect(); // 前面有反向代理时，Aleph 没起来是 502 到 504
  if (res?.status === 401) return false; // 登录过期：留着，登录以后再报
  if (!res || res.status >= 500) {
    again();
    return false;
  }
  wait = firstWait;
  const left = late();
  if (JSON.stringify(left[key]) === JSON.stringify(kept)) {
    delete left[key];
    setLate(left);
  }
  return true;
}

// again 过一会儿再报一次，越等越久。断得很短、页面还没发现就又通了的时候靠它；真断了就等 netBack。
const firstWait = 8000;
let wait = firstWait;
let retry = 0;
function again() {
  window.clearTimeout(retry);
  retry = window.setTimeout(() => !netDown() && void flushLate(), wait);
  wait = Math.min(wait * 2, 300_000);
}

async function flushLate() {
  for (const [key, kept] of Object.entries(late())) if (!(await deliver(key, kept, kept))) return;
}

// 进度随手记下，失败了也不打扰人；keepalive 让离开页面时的那一次也能发出去。
// whole 是看完这一集算不算看完整部；小葵在旁边陪着的时候一并告诉后端在看什么（title），她会记得一起看过。
export function saveProgress(kind: string, dir: string, name: string, part: string, pos: number, total: number, title = "", whole = false) {
  const sunny = !!title && ctl.present;
  const body = { kind, dir, name, part, pos, total, whole, day: today(), ...(sunny && { sunny, title }) };
  const key = `${kind}\x00${dir}\x00${name}`;
  const kept = { ...body, at: Math.floor(Date.now() / 1000) };
  setLate({ ...late(), [key]: kept });
  void deliver(key, kept, body);
}

// 只有一个文件，或者正在放最后一集
const whole = (n: Now) => !beside(n.parts, n.part, 1);

// 不止一集；同一部电影的两个版本不算
const series = (n: Now | null) => !!n && mains(n.parts).length > 1;

function recordPosition(n: Now, video: HTMLVideoElement, outro: number) {
  const { currentTime, duration } = video;
  if (!duration || !Number.isFinite(duration)) return;
  // 放到设定的片尾里就算看完。
  const pos = outro > 0 && series(n) && currentTime >= duration - outro ? duration : currentTime;
  saveProgress("video", n.dir, n.name, n.part, pos, duration, n.title, whole(n));
}

// 关掉过字幕就记住，下一集、下次打开都先关着；选过字幕就恢复成自动打开。
const subsOffKey = "aleph.subs-off";

// cueText 把纯文字转成字幕文本：字幕文本里的 < 和 & 有特殊含义，要转义，才能原样显示。
const cueText = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

// fadeSecs 是定时停止前用多少秒慢慢降低音量。苹果的手机不让网页改音量，到点直接停。
const fadeSecs = 12;

const same = (a: Now | null, b: Pick<Now, "dir" | "name" | "part">) => !!a && a.dir === b.dir && a.name === b.name && a.part === b.part;

// still 把现在这一帧垫在画面底下，等新的画面出来再撤：不然换一集时会黑一下，网络慢就黑得更久。
function still(video: HTMLVideoElement) {
  if (video.readyState < 2 || !video.videoWidth) return;
  const c = document.createElement("canvas");
  c.width = Math.min(960, video.videoWidth);
  c.height = Math.round((c.width / video.videoWidth) * video.videoHeight);
  try {
    c.getContext("2d")?.drawImage(video, 0, 0, c.width, c.height);
    video.poster = c.toDataURL("image/jpeg", 0.8);
  } catch {
    return; // 取不到画面就照旧
  }
  const off = () => {
    video.removeAttribute("poster");
    video.removeEventListener("loadeddata", off);
    video.removeEventListener("error", off);
  };
  video.addEventListener("loadeddata", off);
  video.addEventListener("error", off);
}

export function PlayerProvider({ children, canConvert }: { children: ReactNode; canConvert: boolean }) {
  useEffect(() => {
    void flushLate();
    window.addEventListener(netBack, flushLate);
    return () => window.removeEventListener(netBack, flushLate);
  }, []);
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
  const nowRef = useRef<Now | null>(null);
  const resumeAt = useRef(0);
  const converting = useRef<AbortController | null>(null);

  // 外挂字幕：视频上挂一条字幕轨，一直用它，换字幕时清空重填（addTextTrack 加的轨删不掉）。
  // 不用 <track src>：编码要在浏览器里认（GB18030），格式要先转换。
  const [track] = useState(() => video.addTextTrack("subtitles", t("字幕")));
  const [subs, setSubs] = useState<SubInfo[]>([]);
  const [subsRead, setSubsRead] = useState(false);
  const [sub, setSub] = useState("");
  const [subFailed, setSubFailed] = useState(false);
  const [subLoading, setSubLoading] = useState(false);
  const [subProgress, setSubProgress] = useState<number | null>(null);
  const listing = useRef<AbortController | null>(null);
  const reading = useRef<AbortController | null>(null);
  const cues = useRef<Cue[]>([]); // 正在用的字幕原来的时间，挪动时从这里重新算

  const [tweak, setTweakState] = useState<Tweak>(NO_TWEAK);
  const tweakRef = useRef(tweak);
  const applyTweak = useCallback((tw: Tweak) => {
    tweakRef.current = tw;
    setTweakState(tw);
  }, []);

  const [note, setNote] = useState("");
  const noteTimer = useRef(0);
  const say = useCallback((text: string) => {
    window.clearTimeout(noteTimer.current);
    setNote(text);
    noteTimer.current = window.setTimeout(() => setNote(""), 1800);
  }, []);

  // 倍速：系统的播放界面（iPhone 的全屏、画中画）也能改，改了同样记住；换视频时浏览器会把它变回 defaultPlaybackRate，所以两个一起设。
  const [rate, setRateState] = useState(loadRate);
  const holding = useRef(false);
  const setRate = useCallback(
    (r: number) => {
      video.defaultPlaybackRate = r;
      video.playbackRate = r;
      setRateState(r);
      saveRate(r);
    },
    [video],
  );
  const hold = useCallback(
    (on: boolean) => {
      if (on === holding.current) return;
      holding.current = on;
      video.playbackRate = on ? HOLD_RATE : video.defaultPlaybackRate;
    },
    [video],
  );
  useEffect(() => {
    video.defaultPlaybackRate = loadRate();
    video.playbackRate = video.defaultPlaybackRate;
    const onRate = () => {
      const r = video.playbackRate;
      if (holding.current || r === video.defaultPlaybackRate || r < 0.25 || r > 4) return;
      video.defaultPlaybackRate = r;
      setRateState(r);
      saveRate(r);
    };
    video.addEventListener("ratechange", onRate);
    return () => video.removeEventListener("ratechange", onRate);
  }, [video]);

  const [cue, setCueState] = useState(loadCue);
  const setCue = useCallback((n: number) => {
    setCueState(n);
    saveCue(n);
  }, []);
  useEffect(() => {
    video.className = `player-video cue-${cue}`;
  }, [video, cue]);

  const [sleep, setSleepState] = useState<Sleep>(null);
  const sleepRef = useRef<Sleep>(null);
  const setSleep = useCallback((s: Sleep) => {
    sleepRef.current = s;
    setSleepState(s);
  }, []);
  useEffect(() => {
    if (!sleep || sleep === "end") return;
    const full = video.volume;
    const tick = () => {
      const left = (sleep.at - Date.now()) / 1000;
      if (left <= 0) {
        video.pause();
        setSleep(null);
      } else if (left < fadeSecs && !video.paused) video.volume = full * (left / fadeSecs);
    };
    // 切到后台时定时器会变慢，放着的时候 timeupdate 照常来，两个都看
    const id = window.setInterval(tick, 500);
    video.addEventListener("timeupdate", tick);
    return () => {
      window.clearInterval(id);
      video.removeEventListener("timeupdate", tick);
      video.volume = full;
    };
  }, [video, sleep, setSleep]);

  // putCues 把字幕按偏移放进字幕轨。
  const putCues = useCallback(
    (list: Cue[]) => {
      cues.current = list;
      while (track.cues && track.cues.length) track.removeCue(track.cues[0]);
      const d = tweakRef.current.sub;
      const moved = d ? list.map((c) => ({ ...c, start: Math.max(0, c.start + d), end: c.end + d })).filter((c) => c.end > 0) : list;
      setCues(moved); // 小葵看得到的字幕跟着换
      for (const c of moved) track.addCue(new VTTCue(c.start, c.end, cueText(c.text)));
    },
    [track],
  );

  const setTweak = useCallback(
    async (tw: Tweak) => {
      const n = nowRef.current;
      if (!n) return;
      const old = tweakRef.current;
      applyTweak(tw);
      if (tw.sub !== old.sub && cues.current.length) putCues(cues.current);
      try {
        await send("PUT", "/tweaks", { dir: n.dir, name: n.name, ...tw });
      } catch (e) {
        applyTweak(old);
        if (tw.sub !== old.sub && cues.current.length) putCues(cues.current);
        throw e;
      }
    },
    [putCues, applyTweak],
  );

  const showSub = useCallback(
    (n: Now, id: string) => {
      reading.current?.abort();
      reading.current = new AbortController();
      const { signal } = reading.current;
      track.mode = "hidden"; // 关着（disabled）时 cues 是 null，清不了
      putCues([]);
      track.mode = id ? "showing" : "disabled";
      setSub(id);
      setSubFailed(false);
      setSubLoading(!!id);
      setSubProgress(null);
      if (!id) return;
      // 内嵌字幕还没取出来时服务器回 202 和进度，过两秒再要
      const load = async (): Promise<ArrayBuffer> => {
        for (;;) {
          const r = await fetch(`/api/v1/subtitle?${streamQuery(n)}&sub=${encodeURIComponent(id)}`, { credentials: "same-origin", signal });
          if (r.status !== 202) return r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status)));
          const j = (await r.json()) as { progress: number };
          signal.throwIfAborted();
          setSubProgress(j.progress);
          await new Promise((ok) => setTimeout(ok, 2000));
          signal.throwIfAborted();
        }
      };
      load()
        .then((buf) => {
          if (signal.aborted) return;
          const format = id.startsWith("embed:") ? "vtt" : id.slice(id.lastIndexOf(".") + 1).toLowerCase();
          const list = parseSubtitle(format, decodeText(buf));
          if (!list.length) throw new Error("empty");
          putCues(list);
        })
        .catch(() => !signal.aborted && setSubFailed(true))
        .finally(() => {
          if (signal.aborted) return;
          setSubLoading(false);
          setSubProgress(null);
        });
    },
    [track, putCues],
  );

  // loadSubs 列出这一集的字幕；没关过字幕时按界面语言自动打开一个。
  // 外挂字幕列得快，先列；视频里自带的要服务器读一下文件头，随后补上。外挂的里面没有合适的，再从全部里挑。
  const loadSubs = useCallback(
    (n: Now) => {
      listing.current?.abort();
      listing.current = new AbortController();
      const { signal } = listing.current;
      setSubs([]);
      setSubsRead(false);
      showSub(n, "");
      const initial = reading.current;
      const auto = (list: SubInfo[]) => {
        if (localStorage.getItem(subsOffKey) || reading.current !== initial) return;
        const pick = pickSubtitle(list, document.documentElement.lang);
        if (pick) showSub(n, pick.id);
      };
      // 没网（存到本机的视频）或者列不出来：就当没有字幕。
      const list = (extra: string) => get<{ subtitles: SubInfo[] }>(`/subtitles?${streamQuery(n)}${extra}`, signal).then((r) => r.subtitles, () => [] as SubInfo[]);
      const outside = list("");
      outside.then((list) => {
        if (signal.aborted) return;
        setSubs(list);
        auto(list);
      });
      // 先让播放器读到文件头，避免同时起 ffprobe 争用网盘。直接播放失败时等转换后的
      // 视频就绪，转换会顺便提取字幕，不用为了自动选字幕抢先再读一遍整个视频。
      video.addEventListener("loadedmetadata", async () => {
        const [a, b] = await Promise.all([outside, list("&embedded=1")]);
        if (signal.aborted) return;
        setSubsRead(true);
        if (b.length === 0) return;
        setSubs([...a, ...b]);
        auto([...a, ...b]);
      }, { once: true, signal });
    },
    [showSub, video],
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

  // WebKit 有时在换源后仍会继续读旧视频。每次打开原片用独立编号，换集、转换、
  // 关窗时通知服务端释放它的所有分段，不能影响另一标签页或同一文件的离线保存。
  const playing = useRef("");
  const stopOriginal = useCallback(() => {
    const id = playing.current;
    if (!id) return;
    playing.current = "";
    void fetch(`/api/v1/stream/stop?play=${id}`, {
      method: "POST", mode: "same-origin", keepalive: true,
    }).catch(() => {});
  }, []);
  const openOriginal = useCallback((n: Now) => {
    stopOriginal();
    const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
    playing.current = id;
    video.src = `/api/v1/stream?${streamQuery(n)}&play=${id}`;
  }, [stopOriginal, video]);

  const dropStream = useCallback(() => {
    stopOriginal();
    video.pause();
    video.removeAttribute("src");
    video.load();
  }, [video, stopOriginal]);
  // 只有关闭小窗、退出登录等才销毁播放。切换页面只移动视频，不中断播放和转换。
  const release = useCallback(() => {
    nowRef.current = null;
    converting.current?.abort();
    converting.current = null;
    listing.current?.abort();
    reading.current?.abort();
    dropStream();
  }, [dropStream]);
  useEffect(() => {
    // 进入前进后退缓存时保留原地址，恢复页面后还能继续播放。
    const leaving = (e: PageTransitionEvent) => { if (!e.persisted) stopOriginal(); };
    window.addEventListener("pagehide", leaving);
    return () => {
      window.removeEventListener("pagehide", leaving);
      release();
    };
  }, [release, stopOriginal]);

  // convert 让服务器把当前这一集转成 mp4，转好后从刚才的位置接着放。
  const convert = useCallback(() => {
    const n = nowRef.current;
    if (!n || converting.current) return;
    const ctl = new AbortController();
    converting.current = ctl;
    const at = video.currentTime > 1 ? video.currentTime : resumeAt.current;
    const fallback = !video.error && video.readyState >= video.HAVE_METADATA ? video.getAttribute("src") : null;
    dropStream();
    setFailed(false);
    setRemux({ id: "", state: "waiting", progress: 0 });
    remuxReady(n, (j) => nowRef.current === n && setRemux(j), ctl.signal)
      .then((src) => {
        if (ctl.signal.aborted) return;
        resumeAt.current = at;
        video.src = src;
        video.play().catch(() => null);
      })
      .catch((e: Error) => {
        if (ctl.signal.aborted || e.name === "AbortError") return;
        setRemux({ id: "", state: "failed", progress: 0, error: e.message });
        if (fallback) {
          // 原来能放、手动要求转换的，失败后仍可从原位置继续播放。
          resumeAt.current = at;
          if (fallback.startsWith("/api/v1/stream?")) openOriginal(n);
          else video.src = fallback;
        }
      })
      .finally(() => {
        if (converting.current === ctl) converting.current = null;
      });
  }, [video, dropStream, openOriginal]);
  const convertRef = useRef(convert);
  convertRef.current = convert;
  const canConvertRef = useRef(false);
  canConvertRef.current = canConvert;

  const start = useCallback(
    (n: Now, resume: number) => {
      if (nowRef.current?.dir === n.dir && nowRef.current.name === n.name) still(video);
      nowRef.current = n;
      resumeAt.current = resume;
      setNow(n);
      setFailed(false);
      setRemux(null);
      converting.current?.abort();
      converting.current = null;
      openOriginal(n);
      video.play().catch(() => null); // 浏览器不让自动播放时，留给人去点
      loadSubs(n);
    },
    [video, loadSubs, openOriginal],
  );

  // step 换到前面或后面一集。
  const step = useCallback(
    (d: 1 | -1) => {
      const n = nowRef.current;
      const to = n && beside(n.parts, n.part, d);
      if (n && to) start({ ...n, part: to.id }, 0);
    },
    [start],
  );

  // 记进度、放完接着放下一集。这些监听只挂一次，当前在放什么从 nowRef 里读。
  useEffect(() => {
    let last = 0;
    let before = 0; // 上一次 timeupdate 时放到哪
    const report = (force: boolean) => {
      const n = nowRef.current;
      if (!n || !video.duration || (!force && Math.abs(video.currentTime - last) < 10)) return;
      last = video.currentTime;
      recordPosition(n, video, tweakRef.current.outro);
    };
    const many = () => series(nowRef.current);
    const onMeta = () => {
      const r = resumeAt.current;
      const intro = many() ? tweakRef.current.intro : 0;
      if (r > 5 && r < video.duration - 10) video.currentTime = r;
      else if (intro > 0 && intro < video.duration - 30) {
        video.currentTime = intro;
        say(t("已跳过片头"));
      }
      resumeAt.current = 0;
      before = video.currentTime;
    };
    const onTime = () => {
      report(false);
      // 放到片尾就算放完。只在正常放着、刚好越过那一点时才算：自己拖到片尾里去看的不打断。
      const at = video.currentTime;
      const outro = many() ? tweakRef.current.outro : 0;
      const edge = video.duration - outro;
      if (outro > 0 && !video.seeking && edge > video.duration / 2 && before < edge && at >= edge && at - before < 3 * video.playbackRate) onEnded();
      before = at;
    };
    const onPause = () => report(true);
    const onEnded = () => {
      const n = nowRef.current;
      if (!n) return;
      const last = whole(n);
      const stop = sleepRef.current === "end";
      if (last && !stop && !video.ended) return; // 最后一集的片尾照常放完
      saveProgress("video", n.dir, n.name, n.part, video.duration, video.duration, n.title, whole(n));
      if (stop) {
        video.pause();
        setSleep(null);
      } else if (!last) step(1);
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
  }, [video, say, setSleep, step]);

  // 系统的媒体控制（锁屏、耳机按键、通知栏）：上一集、下一集、快进快退、拖进度。
  useEffect(() => {
    if (!now || !("mediaSession" in navigator)) return;
    const ms = navigator.mediaSession;
    const seek = (d: number) => video.duration && (video.currentTime = Math.min(video.duration - 0.5, Math.max(0, video.currentTime + d)));
    const one = !series(now); // 只有一个文件时按钮是快进快退，有好几集时是上一集下一集（苹果的锁屏上两种只显示一种）
    const acts: [MediaSessionAction, MediaSessionActionHandler | null][] = [
      ["play", () => void video.play().catch(() => null)],
      ["pause", () => video.pause()],
      ["seekto", (d) => d.seekTime !== undefined && void (video.currentTime = d.seekTime)],
      ["seekbackward", one ? (d) => void seek(-(d.seekOffset || 10)) : null],
      ["seekforward", one ? (d) => void seek(d.seekOffset || 10) : null],
      ["previoustrack", beside(now.parts, now.part, -1) ? () => step(-1) : null],
      ["nexttrack", beside(now.parts, now.part, 1) ? () => step(1) : null],
    ];
    const set = (a: MediaSessionAction, h: MediaSessionActionHandler | null) => {
      try {
        ms.setActionHandler(a, h);
      } catch {
        // 这个浏览器没有这个按钮
      }
    };
    acts.forEach(([a, h]) => set(a, h));
    const where = () => {
      if (!Number.isFinite(video.duration) || video.duration <= 0) return;
      try {
        ms.setPositionState?.({ duration: video.duration, playbackRate: video.playbackRate, position: Math.min(video.duration, video.currentTime) });
      } catch {
        // 倍速是 0 这类不接受的值
      }
    };
    const events = ["loadedmetadata", "seeked", "ratechange", "play"];
    events.forEach((e) => video.addEventListener(e, where));
    where();
    return () => {
      events.forEach((e) => video.removeEventListener(e, where));
      acts.forEach(([a]) => set(a, null));
    };
  }, [video, now, step]);

  // 系统的媒体控制上显示标题和封面。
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
    (slot: HTMLElement) => {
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
      subsRead,
      sub,
      subFailed,
      subLoading,
      subProgress,
      pickSub,
      rate,
      setRate,
      hold,
      sleep,
      setSleep,
      cue,
      setCue,
      tweak,
      setTweak,
      note,
      say,
      open: (n, resume, tw) => {
        if (tw) applyTweak(tw);
        if (!same(nowRef.current, n)) start(n, resume);
      },
      close: () => {
        release();
        setSleep(null);
        setNow(null);
        setFailed(false);
        setRemux(null);
        putCues([]);
        track.mode = "disabled";
        setSubs([]);
        setSub("");
      },
      attach,
      detach,
    }),
    [video, now, failed, canConvert, remux, convert, subs, subsRead, sub, subFailed, subLoading, subProgress, pickSub, rate, setRate, hold, sleep, setSleep, cue, setCue, tweak, setTweak, applyTweak, putCues, note, say, track, start, release, attach, detach],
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
export function useSlot(active: boolean) {
  const { attach, detach } = usePlayer();
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !active) return;
    attach(el);
    return () => detach(el);
  }, [attach, detach, active]);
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
  const { video, now, remux, tweak, close } = usePlayer();
  const navigate = useNavigate();
  const slot = useSlot(!!now);
  const box = useRef<HTMLDivElement>(null);
  useTint(box, useCoverColor(now?.cover));
  const { playing, frac } = usePlaying(video);
  const dismiss = () => {
    // 关闭会立即清空片源，不能等异步的暂停事件再记最后几秒。
    if (now && !video.paused && video.currentTime > 0) recordPosition(now, video, tweak.outro);
    close();
  };
  useSwipeAway(box, !!now, () => {
    haptic("done");
    dismiss();
  });
  if (!now) return null;
  const part = now.parts.length > 1 ? now.parts.find((p) => p.id === now.part) : undefined;
  const converting = remux?.state === "waiting" || remux?.state === "running";
  const blocked = remux?.state === "failed" && !video.hasAttribute("src");
  const status = remux?.state === "waiting"
    ? t("排队中")
    : remux?.state === "running"
      ? t("转换中 {pct}%", { pct: Math.round(remux.progress * 100) })
      : blocked ? t("转换失败：{error}", { error: remux.error ?? "" }) : null;
  const open = () => navigate(watchPath(now));
  const toggle = () => {
    haptic("tap");
    if (video.paused) video.play().catch(() => null);
    else video.pause();
  };
  return (
    <div className="mini" ref={box} role="region" aria-label={t("正在播放")}>
      <div className="mini-video" onClick={open}>
        <div className="mini-slot" ref={slot} />
        <progress className="mini-progress" value={converting ? remux.progress : frac} max={1} aria-hidden />
      </div>
      <button type="button" className="mini-text" onClick={open}>
        <strong>{now.title}</strong>
        <span>{status ?? part?.title ?? t("正在播放")}</span>
      </button>
      {status ? (
        <button type="button" className="ib" onClick={open} aria-label={status} title={status}>
          {converting ? <LoaderCircle size={22} className="spin" aria-hidden /> : <TriangleAlert size={22} aria-hidden />}
        </button>
      ) : (
        <button type="button" className="ib" onClick={toggle} aria-label={playing ? t("暂停") : t("播放")} title={playing ? t("暂停") : t("播放")}>
          {playing ? <Pause size={22} fill="currentColor" strokeWidth={0} aria-hidden /> : <Play size={22} fill="currentColor" strokeWidth={0} aria-hidden />}
        </button>
      )}
      <button type="button" className="ib" onClick={() => (haptic("tap"), dismiss())} aria-label={t("关闭")} title={t("关闭")}>
        <X size={22} strokeWidth={1.8} aria-hidden />
      </button>
    </div>
  );
}
