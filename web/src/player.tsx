import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode, RefObject } from "react";
import { useNavigate } from "react-router-dom";
import { LoaderCircle, Pause, Play, TriangleAlert, X } from "lucide-react";
import { get, send } from "./api";
import type { Part, Tweak } from "./api";
import { wholeDuration } from "./compatibility";
import { SeekBar, SkipButton } from "./components/SeekControls";
import { clock } from "./gestures";
import { findSaved } from "./offline";
import { filePosition, saveFilePosition } from "./filePosition";
import { conversionStatus, PlaySource, streamQuery } from "./playSource";
import type { Conversion } from "./playSource";
import { t } from "./i18n";
import { netBack, netDown, suspect } from "./net";
import { usePlaybackPrivacy } from "./usePlaybackPrivacy";
import { haptic } from "./haptics";
import { decodeText, mediaFile } from "./files";
import { parseSubtitle, pickSubtitle } from "./subs";
import type { Cue, SubInfo } from "./subs";
import { readSubtitles } from "./subtitleReader";
import { HOLD_RATE, NO_TWEAK, loadCue, loadRate, saveCue, saveRate } from "./playback";
import { beside, mains } from "./episodes";
import type { Sleep } from "./playback";
import { ctl } from "./companion/ctl";
import { setCues } from "./companion/scene";

// 全局只有一个 <video>，由 PlayerProvider 持有。播放页和迷你播放器各有一个“槽”，
// 视频元素在槽之间搬来搬去（appendChild 会把节点移过去，不会重新加载，也不会停），
// 所以从播放页回到别的页面时，视频在右下角（手机上是页签栏上面）接着放。

export interface Now {
  kind: "video" | "file";
  playback_key?: string;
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
  remux: Conversion | null;
  adapt: () => void;
  convert: () => void;
  retry: () => void;
  seek: (time: number) => void;
  skip: (seconds: number) => void;
  restore: () => void;
  subs: SubInfo[]; // 这一集旁边的外挂字幕，后面跟着视频里自带的
  subsRead: boolean; // 两种都列完了：这时还是空的才是没有字幕
  sub: string; // 正在显示的字幕（文件名，内嵌的是“embed:N”），空字符串表示关着
  subFailed: boolean; // 选中的字幕读不出来
  subLoading: boolean; // 正在取选中的字幕
  subProgress: number | null; // 只有退回整轨提取时才有进度（0 到 1）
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

export const watchPath = (n: Pick<Now, "kind" | "dir" | "name" | "part" | "playback_key">) =>
  `/play/${n.kind}/${encodeURIComponent(n.name)}?dir=${encodeURIComponent(n.dir)}&part=${encodeURIComponent(n.part)}` +
  (n.playback_key ? `&playback_key=${encodeURIComponent(n.playback_key)}` : "");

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

// 删除源文件后不再从本机补报它的进度。手动下载到磁盘的副本不受影响。
export function forgetFileProgress(full: string, playbackKey?: string) {
  saveFilePosition(playbackKey,0,1);
  const kept = late();
  for (const [key,p] of Object.entries(kept)) {
    if (typeof p?.dir !== "string" || typeof p.name !== "string") continue;
    const file=mediaFile(p.dir,p.name,typeof p.part === "string"?p.part:"");
    if (file===full || file.startsWith(full+"/")) delete kept[key];
  }
  setLate(kept);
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

function recordPosition(n: Now, video: HTMLVideoElement, outro: number, job: Conversion | null) {
  if (!video.readyState || (job && !job.live && job.state !== "done")) return;
  const currentTime = video.currentTime + (job?.start ?? 0);
  const duration = wholeDuration(video.duration, job);
  if (!duration || !Number.isFinite(duration)) return;
  if (n.kind === "file") return saveFilePosition(n.playback_key, currentTime, duration);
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

const same = (a: Now | null, b: Now) => !!a && a.kind === b.kind && a.dir === b.dir && a.name === b.name && a.part === b.part && a.playback_key === b.playback_key;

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
  const [remux, setRemux] = useState<Conversion | null>(null);
  const nowRef = useRef<Now | null>(null);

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
  const syncSub = useRef<(() => void) | null>(null);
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
  const [source] = useState(() => new PlaySource(video, setRemux, setFailed, (error) => say(t("转换失败：{error}", { error }))));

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
      if (source.preparing || holding.current || r === video.defaultPlaybackRate || r < 0.25 || r > 4) return;
      video.defaultPlaybackRate = r;
      setRateState(r);
      saveRate(r);
    };
    video.addEventListener("ratechange", onRate);
    return () => video.removeEventListener("ratechange", onRate);
  }, [video, source]);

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
        source.setPlaying(false);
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
  }, [video, source, sleep, setSleep]);

  // putCues 把字幕按偏移放进字幕轨。
  const putCues = useCallback(
    (list: Cue[]) => {
      cues.current = list;
      while (track.cues && track.cues.length) track.removeCue(track.cues[0]);
      // 字幕文件的时间是全片时间，视频元素以当前分片的第一帧为零。
      const d = tweakRef.current.sub - (source.job?.start ?? 0);
      const moved = d ? list.map((c) => ({ ...c, start: Math.max(0, c.start + d), end: c.end + d })).filter((c) => c.end > 0) : list;
      setCues(moved); // 小葵看得到的字幕跟着换
      for (const c of moved) track.addCue(new VTTCue(c.start, c.end, cueText(c.text)));
    },
    [track, source],
  );
  const offset = remux?.start ?? 0;
  useEffect(() => {
    if (cues.current.length) putCues(cues.current);
  }, [offset, putCues]);
  useEffect(() => {
    syncSub.current?.();
  }, [offset, remux?.live, remux?.state, tweak.sub]);

  const setTweak = useCallback(
    async (tw: Tweak) => {
      const n = nowRef.current;
      if (!n) return;
      const old = tweakRef.current;
      applyTweak(tw);
      if (tw.sub !== old.sub && cues.current.length) putCues(cues.current);
      if (n.kind === "file") return; // 文件不写媒体库设置，偏移只跟随当前播放。
      try {
        await send("PUT", "/tweaks", { dir: n.dir, name: n.name, ...tw });
      } catch (e) {
        if (nowRef.current === n && tweakRef.current === tw) {
          applyTweak(old);
          if (tw.sub !== old.sub && cues.current.length) putCues(cues.current);
        }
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
      const embedded = id.startsWith("embed:");
      const format = embedded ? "vtt" : id.slice(id.lastIndexOf(".") + 1).toLowerCase();
      const url = `/api/v1/subtitle?${streamQuery(n)}&sub=${encodeURIComponent(id)}`;
      const update = readSubtitles({
        signal, embedded,
        load: (at, signal, quick) => fetch(at === null ? url : `${url}&at=${at}${quick ? "&quick=1" : ""}`, { credentials: "same-origin", signal }),
        parse: (data) => parseSubtitle(format, decodeText(data)),
        show: putCues,
        status: (loading, failed, progress) => {
          setSubLoading(loading);
          setSubFailed(failed);
          setSubProgress(progress);
        },
      });
      if (!embedded) return;
      // 切换原片和转换片段、续播定位期间，video.currentTime 可能短暂归零。等目标位置就绪再取。
      const sync = () => {
        // 同一任务切换读取位置时，目标已经确定。小步快进保留仍能覆盖它的在途字幕。
        const locating = source.preparing && source.job?.state === "running" && !!source.job.ready;
        if (!locating && (!video.readyState || video.seeking || video.error || source.preparing)) return update(null);
        update({
          time: source.position,
          duration: wholeDuration(video.duration, source.job),
          shift: tweakRef.current.sub,
          playing: !locating && !video.paused && !video.ended,
          rate: video.playbackRate,
        });
      };
      syncSub.current = sync;
      signal.addEventListener("abort", () => { syncSub.current = null; }, { once: true });
      for (const event of ["loadedmetadata", "emptied", "seeking", "seeked", "timeupdate", "play", "ratechange", "error"]) {
        video.addEventListener(event, sync, { signal });
      }
      sync();
    },
    [track, putCues, source, video],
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
      // 文件页的播放授权只包括这个文件，不查同目录的外挂字幕。
      const outside = n.kind === "file" ? Promise.resolve<SubInfo[]>([]) : list("");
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

  // 切换页面只移动视频，关闭小窗、换集或退出登录才释放原片和转换。
  const release = useCallback(() => {
    nowRef.current = null;
    listing.current?.abort();
    reading.current?.abort();
    putCues([]);
    track.mode = "disabled";
    source.stop();
  }, [source, putCues, track]);
  useEffect(() => {
    const leaving = (e: PageTransitionEvent) => {
      if (e.persisted) return;
      if (nowRef.current) recordPosition(nowRef.current, video, tweakRef.current.outro, source.job);
      release();
    };
    window.addEventListener("pagehide", leaving);
    return () => {
      window.removeEventListener("pagehide", leaving);
      release();
    };
  }, [release, source, video]);

  const start = useCallback(
    (n: Now, resume: number) => {
      if (nowRef.current?.kind === "file") recordPosition(nowRef.current, video, 0, source.job);
      if (nowRef.current?.kind === n.kind && nowRef.current.dir === n.dir && nowRef.current.name === n.name) still(video);
      nowRef.current = n;
      setNow(n);
      const saved = n.kind === "video" && findSaved(n.kind, n.dir, n.name)?.state === "done";
      source.start(n, n.kind === "file" ? filePosition(n.playback_key) : resume, canConvert, saved, series(n) ? tweakRef.current.intro : 0);
      loadSubs(n);
    },
    [video, loadSubs, source, canConvert],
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
      if (!n || !video.readyState || source.preparing) return;
      if (!force && Math.abs(source.position - last) < 10) return;
      last = source.position;
      recordPosition(n, video, tweakRef.current.outro, source.job);
    };
    const many = () => series(nowRef.current);
    const onMeta = () => {
      const { time, skipped } = source.takePosition(many() ? tweakRef.current.intro : 0);
      if (time) video.currentTime = time;
      if (skipped) say(t("已跳过片头"));
      before = source.position;
    };
    const onTime = () => {
      report(false);
      // 放到片尾就算放完。只在正常放着、刚好越过那一点时才算：自己拖到片尾里去看的不打断。
      const at = source.position;
      const outro = many() ? tweakRef.current.outro : 0;
      const duration = wholeDuration(video.duration, source.job);
      const edge = duration - outro;
      if (outro > 0 && !video.seeking && edge > duration / 2 && before < edge && at >= edge && at - before < 3 * video.playbackRate) onEnded();
      before = at;
    };
    const onPause = () => report(true);
    const onEnded = () => {
      const n = nowRef.current;
      if (!n || source.job && source.job.state !== "done") return; // 尚未完成时不要把当前片段的末尾算成整集结束
      if (source.recoverEarlyEnd()) return;
      const last = whole(n);
      const stop = sleepRef.current === "end";
      if (last && !stop && !video.ended) return; // 最后一集的片尾照常放完
      const duration = wholeDuration(video.duration, source.job);
      if (!duration) return;
      if (n.kind === "video") saveProgress("video", n.dir, n.name, n.part, duration, duration, n.title, whole(n));
      else saveFilePosition(n.playback_key, duration, duration);
      if (stop) {
        video.pause();
        setSleep(null);
      } else if (!last) step(1);
    };
    const onError = source.error;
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
  }, [video, say, setSleep, step, source]);

  // 系统的媒体控制（锁屏、耳机按键、通知栏）：上一集、下一集、快进快退、拖进度。
  useEffect(() => {
    if (!now || !("mediaSession" in navigator)) return;
    const ms = navigator.mediaSession;
    const one = !series(now); // 只有一个文件时按钮是快进快退，有好几集时是上一集下一集（苹果的锁屏上两种只显示一种）
    const acts: [MediaSessionAction, MediaSessionActionHandler | null][] = [
      ["play", () => source.setPlaying(true)],
      ["pause", () => source.setPlaying(false)],
      ["seekto", (d) => d.seekTime !== undefined && source.seek(d.seekTime)],
      ["seekbackward", one ? (d) => source.skip(-(d.seekOffset || 10)) : null],
      ["seekforward", one ? (d) => source.skip(d.seekOffset || 10) : null],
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
      if (source.preparing) return;
      const duration = wholeDuration(video.duration, source.job);
      if (!duration || !Number.isFinite(duration) || duration <= 0) return;
      try {
        ms.setPositionState?.({ duration, playbackRate: video.playbackRate, position: Math.min(duration, source.position) });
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
  }, [video, now, step, source, remux?.live]);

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
      adapt: source.adapt,
      convert: source.force,
      seek: source.seek,
      skip: source.skip,
      retry: source.retry,
      restore: source.restore,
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
        setSubs([]);
        setSub("");
        setSubLoading(false);
        setSubProgress(null);
        setSubFailed(false);
      },
      attach,
      detach,
    }),
    [video, now, failed, canConvert, remux, source, subs, subsRead, sub, subFailed, subLoading, subProgress, pickSub, rate, setRate, hold, sleep, setSleep, cue, setCue, tweak, setTweak, applyTweak, note, say, start, release, attach, detach],
  );

  usePlaybackPrivacy(now, video, value.close);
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

// usePlaying 报告视频是不是在放，以及当前片段内的播放秒数。
function usePlaying(video: HTMLVideoElement) {
  const [state, setState] = useState({ playing: !video.paused, time: 0 });
  useEffect(() => {
    const update = () => setState({ playing: !video.paused, time: video.currentTime });
    const events = ["play", "pause", "timeupdate", "seeking", "seeked", "loadedmetadata", "durationchange", "emptied"];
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
      if (!e.isPrimary) return;
      dx = 0;
      // 原生监听先于 React 收到事件。起点在滑条上时，整个手势都交给滑条。
      if (e.pointerType === "mouse" || (e.target as Element).closest('[role="slider"]')) return;
      start = { x: e.clientX, y: e.clientY, id: e.pointerId };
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
    const up = (e: PointerEvent) => {
      if (!start || e.pointerId !== start.id) return;
      start = null;
      if (!dragging) return;
      dragging = false;
      el.classList.remove("dragging");
      if (e.type === "pointerup" && Math.abs(dx) > 90) {
        set(0);
        away.current();
      } else set(0);
    };
    el.addEventListener("pointerdown", down);
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
    el.addEventListener("pointercancel", up);
    // 划动之后松手不要再触发点击（不然会顺手打开播放页）
    const click = (e: MouseEvent) => e.detail > 0 && Math.abs(dx) > 12 && (e.stopPropagation(), e.preventDefault());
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
  const { video, now, remux, tweak, close, seek, skip, failed, retry } = usePlayer();
  const navigate = useNavigate();
  const slot = useSlot(!!now);
  const box = useRef<HTMLDivElement>(null);
  const { playing, time } = usePlaying(video);
  const dismiss = () => {
    // 关闭会立即清空片源，不能等异步的暂停事件再记最后几秒。
    if (now && !video.paused && video.currentTime > 0) recordPosition(now, video, tweak.outro, remux);
    close();
  };
  useSwipeAway(box, !!now, () => {
    haptic("done");
    dismiss();
  });
  if (!now) return null;
  const part = now.parts.length > 1 ? now.parts.find((p) => p.id === now.part) : undefined;
  const converting = !remux?.live && (remux?.state === "waiting" || remux?.state === "running");
  const blocked = remux?.state === "failed" && !video.hasAttribute("src");
  const duration = blocked || failed ? 0 : wholeDuration(video.duration, remux);
  const at = converting ? remux.resume ?? 0 : (remux?.start ?? 0) + time;
  const status = remux && (remux.state !== "failed" || blocked) ? conversionStatus(remux) : null;
  const open = () => navigate(watchPath(now));
  const step = (direction: -1 | 1, seconds: number) => {
    haptic("seek");
    skip(direction * seconds);
  };
  const toggle = () => {
    haptic("tap");
    if (video.paused) video.play().catch(() => null);
    else video.pause();
  };
  return (
    <div className="mini" ref={box} role="region" aria-label={t("正在播放")}>
      <div className="mini-video" onClick={open}>
        <div className="mini-slot" aria-hidden={converting} ref={slot} />
      </div>
      <SeekBar key={now.part} mini at={at} duration={duration} onSeek={seek} />
      <button type="button" className="mini-text" onClick={open}>
        <strong>{now.title}</strong>
        <span>{status ?? part?.title ?? (duration ? `${clock(at)} / ${clock(duration)}` : t("正在播放"))}</span>
      </button>
      <SkipButton mini direction={-1} onSkip={step} disabled={!duration} />
      {remux?.opening === "gesture" ? (
        <button type="button" className="ib" onClick={retry} aria-label={t("播放")} title={t("播放")}>
          <Play size={22} fill="currentColor" strokeWidth={0} aria-hidden />
        </button>
      ) : status && !remux?.live ? (
        <button type="button" className="ib" onClick={open} aria-label={status} title={status}>
          {converting ? <LoaderCircle size={22} className="spin" aria-hidden /> : <TriangleAlert size={22} aria-hidden />}
        </button>
      ) : (
        <button type="button" className="ib" onClick={toggle} aria-label={playing ? t("暂停") : t("播放")} title={playing ? t("暂停") : t("播放")}>
          {playing ? <Pause size={22} fill="currentColor" strokeWidth={0} aria-hidden /> : <Play size={22} fill="currentColor" strokeWidth={0} aria-hidden />}
        </button>
      )}
      <SkipButton mini direction={1} onSkip={step} disabled={!duration} />
      <button type="button" className="ib" onClick={() => (haptic("tap"), dismiss())} aria-label={t("关闭")} title={t("关闭")}>
        <X size={22} strokeWidth={1.8} aria-hidden />
      </button>
    </div>
  );
}
