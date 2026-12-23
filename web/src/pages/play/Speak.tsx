import { useCallback, useEffect, useRef, useState } from "react";
import { Pause, Play, Settings2, SkipBack, SkipForward, X } from "lucide-react";
import { Sheet, toast } from "../../components/Sheet";
import { Segments } from "../../components/ui";
import { t } from "../../i18n";
import { SLEEPS, rateText } from "../../playback";
import { usePlayer } from "../../player";
import { SPEEDS, canSpeak, loadSpeed, savedVoice, saveSpeed, saveVoice, sentences, useVoices } from "../../speech";
import { mark, paraEl, rangeOf, reveal } from "./find";

interface Spot {
  n: number; // 第几块
  p: number; // 块里第几段
  s: number; // 段里第几句
}

// 一个文件读完、换到下一个文件时，新的那一页接着从头读。
let carry = false;

// 从屏幕上这条线（顶栏下面一行）开始的那一句读起。顶栏的高度跟着刘海变，所以现量
const topOf = () => (document.querySelector(".play-bar")?.getBoundingClientRect().bottom ?? 56) + 24;

// useSpeak 一句一句地朗读 pages（按块、按段排好的正文）。读到哪一句就标出哪一句，跟着往下翻；
// 你自己翻到别处去看时不把你拉回来。
export function useSpeak(pages: string[][] | null, lang: string, onNext: (() => void) | null) {
  const { video } = usePlayer();
  const [state, setState] = useState<"off" | "on" | "paused">("off");
  const [speed, setSpeedState] = useState(loadSpeed);
  const [voice, setVoiceState] = useState(() => savedVoice(lang));
  const [stopAt, setStopAt] = useState(0); // 定时停止的时刻，0 是不停
  const at = useRef<Spot>({ n: 0, p: 0, s: 0 });
  const turn = useRef(0); // 每说一句加一，旧的那句的事件不理
  const saying = useRef<SpeechSynthesisUtterance | null>(null); // 留着引用，不然有的浏览器会把它回收掉，结束的事件就不来了
  const now = useRef({ speed, voice, stopAt, onNext });
  now.current = { speed, voice, stopAt, onNext };

  const hush = useCallback(() => {
    turn.current++;
    saying.current = null;
    if (canSpeak() && (speechSynthesis.speaking || speechSynthesis.pending)) speechSynthesis.cancel();
  }, []);

  const stop = useCallback(() => {
    hush();
    mark("speak", null);
    setState("off");
    setStopAt(0);
  }, [hush]);

  const pause = useCallback(() => {
    hush();
    setState("paused");
  }, [hush]);

  // seek 从 from 往后（往前）找到能读的一句。
  const seek = useCallback(
    (from: Spot, dir: 1 | -1): { spot: Spot; text: string; range: [number, number] } | null => {
      if (!pages) return null;
      let { n, p, s } = from;
      while (n >= 0 && n < pages.length) {
        const text = pages[n][p];
        if (text !== undefined) {
          const list = sentences(text, lang);
          const i = s === Infinity ? list.length - 1 : s;
          if (i >= 0 && i < list.length) return { spot: { n, p, s: i }, text: text.slice(...list[i]), range: list[i] };
        }
        if (dir > 0) {
          s = 0;
          if (++p >= pages[n].length) [n, p] = [n + 1, 0];
        } else {
          s = Infinity;
          if (--p < 0) p = --n >= 0 ? pages[n].length - 1 : 0;
        }
      }
      return null;
    },
    [pages, lang],
  );

  // say 从 from 这一句开始读，读完接着下一句。follow 为真时一定把它翻到眼前。
  const say = useCallback(
    (from: Spot, dir: 1 | -1 = 1, follow = false) => {
      const again = !!saying.current; // 正说着就换一句：先停住，隔一下再说，不然有的浏览器会把新的这句也丢掉
      hush();
      const hit = seek(from, dir) ?? (dir < 0 ? seek({ n: 0, p: 0, s: 0 }, 1) : null);
      if (!hit) {
        const { onNext } = now.current;
        carry = !!onNext;
        stop();
        onNext?.();
        return;
      }
      at.current = hit.spot;
      setState("on");
      const el = paraEl(hit.spot.n, hit.spot.p);
      const range = el && rangeOf(el, ...hit.range);
      if (range) reveal(range, follow);
      mark("speak", range);
      const id = turn.current;
      const u = new SpeechSynthesisUtterance(hit.text.trim());
      u.lang = lang;
      u.rate = now.current.speed;
      const v = speechSynthesis.getVoices().find((x) => x.voiceURI === now.current.voice);
      if (v) u.voice = v;
      const fail = () => {
        if (id !== turn.current) return;
        stop();
        toast.error(t("这台设备读不出来：系统里没有能用的朗读声音，或者浏览器不让用。可以在系统设置里装一个语音包再试。"));
      };
      const wait = window.setTimeout(fail, 10000); // 有的设备没有声音时什么事件都不来
      u.onstart = () => window.clearTimeout(wait);
      u.onend = () => {
        window.clearTimeout(wait);
        if (id !== turn.current) return;
        const { stopAt } = now.current;
        const next = { ...hit.spot, s: hit.spot.s + 1 };
        if (stopAt && Date.now() >= stopAt) {
          at.current = next;
          setStopAt(0);
          pause();
        } else say(next);
      };
      u.onerror = () => {
        window.clearTimeout(wait);
        fail();
      };
      saying.current = u;
      if (again) window.setTimeout(() => id === turn.current && speechSynthesis.speak(u), 80);
      else speechSynthesis.speak(u);
    },
    [hush, lang, pause, seek, stop],
  );

  // start 从屏幕上看得见的第一句读起。
  const start = useCallback(() => {
    if (!pages) return;
    if (!canSpeak()) return toast.error(t("这个浏览器不能朗读。"));
    video.pause();
    mark("found", null);
    const topLine = topOf();
    for (const el of document.querySelectorAll<HTMLElement>(".novel-block")) {
      if (el.getBoundingClientRect().bottom <= topLine) continue;
      el.classList.add("novel-block-open");
      const list = [...el.querySelectorAll<HTMLElement>(".novel-p")];
      const p = list.findIndex((x) => x.getBoundingClientRect().bottom > topLine);
      if (p < 0) continue;
      const n = Number(el.dataset.n);
      const s = sentences(pages[n][p], lang).findIndex((r) => (rangeOf(list[p], ...r)?.getBoundingClientRect().bottom ?? 0) > topLine);
      return say({ n, p, s: Math.max(0, s) });
    }
  }, [pages, lang, say, video]);

  // 上一个文件读完翻过来的，从头接着读
  useEffect(() => {
    if (!pages || !carry) return;
    carry = false;
    say({ n: 0, p: 0, s: 0 }, 1, true);
  }, [pages]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(
    () => () => {
      hush();
      mark("speak", null);
    },
    [hush],
  );

  // 读着的时候不让屏幕自己熄灭：手机锁屏以后网页的声音会停
  const on = state === "on";
  useEffect(() => {
    if (!on || !("wakeLock" in navigator)) return;
    let lock: WakeLockSentinel | null = null;
    let gone = false;
    const take = () => {
      if (document.visibilityState !== "visible") return;
      navigator.wakeLock.request("screen").then(
        (l) => (gone ? void l.release() : (lock = l)),
        () => null,
      );
    };
    take();
    document.addEventListener("visibilitychange", take);
    return () => {
      gone = true;
      document.removeEventListener("visibilitychange", take);
      lock?.release().catch(() => null);
    };
  }, [on]);

  const redo = () => on && say(at.current); // 换了快慢、声音，从这一句重读
  return {
    state,
    start,
    stop,
    toggle: () => (on ? pause() : say(at.current, 1, true)),
    step: (d: 1 | -1) => say({ ...at.current, s: at.current.s + d }, d, true),
    speed,
    setSpeed: (v: number) => {
      now.current.speed = v;
      setSpeedState(v);
      saveSpeed(v);
      redo();
    },
    voice,
    setVoice: (uri: string) => {
      now.current.voice = uri;
      setVoiceState(uri);
      saveVoice(lang, uri);
      redo();
    },
    stopAt,
    setStopAt,
    lang,
  };
}

type Speaker = ReturnType<typeof useSpeak>;

// SpeakBar 是朗读时屏幕底部的一条：上一句、暂停、下一句、设置、停止。
export function SpeakBar({ sp }: { sp: Speaker }) {
  const [open, setOpen] = useState(false);
  if (sp.state === "off") return null;
  const on = sp.state === "on";
  return (
    <>
      <div className="speak-bar" role="group" aria-label={t("朗读")}>
        <button type="button" className="icon-btn" onClick={() => sp.step(-1)} aria-label={t("上一句")} title={t("上一句")}>
          <SkipBack size={19} fill="currentColor" strokeWidth={1.8} aria-hidden />
        </button>
        <button type="button" className="icon-btn speak-main" onClick={sp.toggle} aria-label={on ? t("暂停朗读") : t("接着读")} title={on ? t("暂停朗读") : t("接着读")}>
          {on ? <Pause size={20} fill="currentColor" strokeWidth={0} aria-hidden /> : <Play size={20} fill="currentColor" strokeWidth={0} aria-hidden />}
        </button>
        <button type="button" className="icon-btn" onClick={() => sp.step(1)} aria-label={t("下一句")} title={t("下一句")}>
          <SkipForward size={19} fill="currentColor" strokeWidth={1.8} aria-hidden />
        </button>
        <button type="button" className="icon-btn" onClick={() => setOpen(true)} aria-haspopup="dialog" aria-label={t("朗读设置")} title={t("朗读设置")}>
          <Settings2 size={20} strokeWidth={1.8} aria-hidden />
        </button>
        <button type="button" className="icon-btn" onClick={sp.stop} aria-label={t("停止朗读")} title={t("停止朗读")}>
          <X size={20} strokeWidth={1.9} aria-hidden />
        </button>
      </div>
      {open && <SpeakSheet sp={sp} onClose={() => setOpen(false)} />}
    </>
  );
}

function SpeakSheet({ sp, onClose }: { sp: Speaker; onClose: () => void }) {
  const voices = useVoices(sp.lang);
  const [picked, setPicked] = useState(sp.stopAt ? "" : "0");
  const left = sp.stopAt ? Math.max(1, Math.ceil((sp.stopAt - Date.now()) / 60000)) : 0;
  const cur = voices.some((v) => v.voiceURI === sp.voice) ? sp.voice : "";
  return (
    <Sheet title={t("朗读设置")} onClose={onClose}>
      <div className="reader-field">
        <h4>{t("快慢")}</h4>
        <Segments<string> value={String(sp.speed)} options={SPEEDS.map((n) => ({ key: String(n), label: rateText(n) }))} onChange={(v) => sp.setSpeed(Number(v))} />
      </div>
      <div className="reader-field">
        <h4>{t("定时停止")}</h4>
        <Segments<string>
          value={sp.stopAt ? picked : "0"}
          options={[{ key: "0", label: t("不停") }, ...SLEEPS.map((n) => ({ key: String(n), label: t("{n} 分钟", { n }) }))]}
          onChange={(v) => {
            setPicked(v);
            sp.setStopAt(Number(v) ? Date.now() + Number(v) * 60000 : 0);
          }}
        />
        {left > 0 && <p className="form-hint">{t("还有 {n} 分钟，到时候读完那一句就停。", { n: left })}</p>}
      </div>
      <div className="reader-field">
        <h4>{t("声音")}</h4>
        {voices.length === 0 ? (
          <p className="form-hint">{t("这台设备没有列出能读这本书的声音，会用系统默认的。")}</p>
        ) : (
          <Segments<string> value={cur} options={[{ key: "", label: t("系统默认") }, ...voices.map((v) => ({ key: v.voiceURI, label: voiceName(v) }))]} onChange={sp.setVoice} />
        )}
        <p className="form-hint">{t("声音是这台设备自带的，书里的文字不会发给别人。手机锁屏以后会停，读的时候屏幕会一直亮着。")}</p>
      </div>
    </Sheet>
  );
}

// voiceName 去掉名字里的厂商和语言，只留认得出的那一段。
function voiceName(v: SpeechSynthesisVoice): string {
  const s = v.name
    .replace(/^(Microsoft|Google|Apple)\s+/i, "")
    .replace(/\s+-\s+.*$/, "")
    .replace(/\s*\((?!enhanced|premium)[^)]*\)\s*/gi, " ")
    .trim();
  return s || v.name;
}
