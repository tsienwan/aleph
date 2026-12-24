import { Captions, CaptionsOff, ChevronDown, ChevronsLeft, ChevronsRight, FastForward, Gauge, Info, LoaderCircle, PictureInPicture2, RefreshCw, SkipForward, SlidersHorizontal, Timer, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import type { ItemData } from "../../api";
import { useCoverColor, useTint } from "../../color";
import { detailPath } from "../../components/Cover";
import { provideScene, subtitlesBefore } from "../../companion/scene";
import { useMedia } from "../../components/ui";
import { clock, useVideoGestures } from "../../gestures";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { HOLD_RATE, RATES, canPip, nextRate, rateText, togglePip } from "../../playback";
import type { Sleep } from "../../playback";
import { needsConvert, usePlayer, useSlot } from "../../player";
import { EpisodeList } from "./Episodes";
import { KeysSheet, PlaySheet } from "./PlaySheet";
import { Ambient, Desc, Menu, subName } from "./parts";

// Watch 是视频的播放页：左边（手机上是上面）是播放器、标题、操作和简介，右边（手机上是下面）是剧集列表。
// 视频交给全局播放器放，离开这一页会在小窗里接着放。
export function Watch({ data, urlPart }: { data: ItemData; urlPart: string | null }) {
  const player = usePlayer();
  const navigate = useNavigate();
  const parts = data.parts;
  const saved = data.progress && !data.finished && parts.some((p) => p.id === data.progress!.part) ? data.progress : null;
  const mine = player.now !== null && player.now.dir === data.dir && player.now.name === data.name;
  const wanted = urlPart !== null && parts.some((p) => p.id === urlPart) ? urlPart : null;
  const part = mine ? player.now!.part : (wanted ?? saved?.part ?? parts[0].id);
  const index = parts.findIndex((p) => p.id === part);
  const slot = useSlot(true, true);
  const page = useRef<HTMLDivElement>(null);
  useTint(page, useCoverColor(data.cover));

  const play = (id: string) =>
    player.open({ kind: "video", dir: data.dir, name: data.name, title: data.title, cover: data.cover, parts, part: id }, id === saved?.part ? saved.pos : 0, mine ? undefined : data.tweak);

  // 进来时：正在放的就是这一部（从小窗点回来）就接着放；否则从地址里指定的那一集、或上次看到的地方开始。
  useEffect(() => {
    if (!mine || (wanted !== null && wanted !== player.now!.part)) play(wanted ?? saved?.part ?? parts[0].id);
  }, [data]); // eslint-disable-line react-hooks/exhaustive-deps

  const pick = (id: string) => {
    haptic("tap");
    play(id);
    navigate(`?dir=${encodeURIComponent(data.dir)}&part=${encodeURIComponent(id)}`, { replace: true });
    if (window.matchMedia("(max-width: 899px)").matches) window.scrollTo({ top: 0, behavior: "smooth" });
  };
  const multi = parts.length > 1;
  const hasSubs = mine && player.subs.length > 0;
  const narrow = useMedia("(max-width: 899px)");
  const savedIndex = saved ? parts.findIndex((p) => p.id === saved.part) : -1;
  const next = index >= 0 && index < parts.length - 1 ? parts[index + 1] : null;
  const stage = useRef<HTMLDivElement>(null);
  const silent = useSilent(player.video, mine && player.canConvert && needsConvert(part || data.name) && !player.remux);
  // 告诉小葵在看哪一集、放到哪；字幕只给已经放过的，而且你同意以后才给
  const about = useRef({ title: "", part: "", dir: "", name: "", file: "" });
  about.current = { dir: data.dir, name: data.name, file: part, title: data.title, part: multi ? `${index + 1} ${parts[index]?.title ?? ""}` : "" };
  useEffect(
    () =>
      provideScene((withText) => {
        const now = player.video.currentTime;
        return { kind: "video", ...about.current, pos: now, clock: clock(now), excerpt: withText ? subtitlesBefore(now) : "" };
      }),
    [player.video],
  );
  const [sheet, setSheet] = useState<"set" | "keys" | null>(null);
  const [held, setHeld] = useState(false);
  const lastSub = useRef(""); // 快捷键 C 关掉的那一条，再按一次打开它
  const prev = index > 0 ? parts[index - 1] : null;
  const pip = canPip(player.video);
  const setRate = (r: number) => {
    player.setRate(r);
    player.say(rateText(r));
  };
  const { ripple, scrub } = useVideoGestures(stage, player.video, {
    next: next ? () => pick(next.id) : null,
    prev: prev ? () => pick(prev.id) : null,
    rate: (d) => setRate(nextRate(player.rate, d)),
    subs: () => {
      if (!player.subs.length) return player.say(player.subsRead ? t("没有字幕") : t("正在读取…"));
      if (player.sub) lastSub.current = player.sub;
      const id = player.sub ? "" : player.subs.some((s) => s.id === lastSub.current) ? lastSub.current : player.subs[0].id;
      player.pickSub(id);
      player.say(id ? t("打开字幕") : t("关闭字幕"));
    },
    pip: () => pip && togglePip(player.video),
    help: () => setSheet("keys"),
    hold: (on) => {
      player.hold(on);
      setHeld(on);
    },
  });
  const sleepLeft = useSleepLeft(player.sleep);

  return (
    <div className={multi ? "watch" : "watch watch-single"} ref={page}>
      {/* 环境光铺满整个页面宽度，四周渐渐淡掉，不在播放器那一栏的边上切出硬边 */}
      <div className="watch-glow" aria-hidden>
        <Ambient video={player.video} cover={data.cover} />
      </div>
      <div className="watch-main">
        <div className="watch-stage" ref={stage}>
          <div className="watch-slot" ref={slot} />
          {ripple && (
            <div key={ripple.key} className={`seek-ripple seek-${ripple.side}`} aria-live="polite">
              {ripple.side === "back" ? <ChevronsLeft size={26} strokeWidth={2} aria-hidden /> : <ChevronsRight size={26} strokeWidth={2} aria-hidden />}
              <span>{ripple.side === "back" ? t("快退 {n} 秒", { n: ripple.secs }) : t("快进 {n} 秒", { n: ripple.secs })}</span>
            </div>
          )}
          {scrub && (
            <div className="seek-scrub" aria-live="polite">
              <strong>
                {scrub.delta >= 0 ? "+" : "−"}
                {clock(Math.abs(scrub.delta))}
              </strong>
              <span>
                {clock(scrub.target)} / {clock(player.video.duration || 0)}
              </span>
            </div>
          )}
          {held && (
            <div className="watch-note watch-fast" role="status">
              <FastForward size={15} fill="currentColor" strokeWidth={0} aria-hidden /> {t("{n} 倍速", { n: HOLD_RATE })}
            </div>
          )}
          {mine && !held && player.note && (
            <div className="watch-note" role="status">
              {player.note}
            </div>
          )}
          {mine && player.remux && player.remux.state !== "done" && (
            <div className={player.remux.state === "failed" ? "watch-failed" : "watch-failed watch-converting"} role={player.remux.state === "failed" ? "alert" : "status"}>
              {player.remux.state === "failed" ? <TriangleAlert size={22} strokeWidth={1.8} aria-hidden /> : <LoaderCircle size={22} strokeWidth={1.8} className="spin" aria-hidden />}
              <span>
                {player.remux.state === "failed"
                  ? t("转换失败：{error}", { error: player.remux.error ?? "" })
                  : player.remux.state === "waiting"
                    ? t("浏览器放不了这个格式，正在排队转换成 mp4…")
                    : player.remux.mode === "encode"
                      ? t("正在重新编码成浏览器能放的格式（比较慢）… {pct}%", { pct: Math.round(player.remux.progress * 100) })
                      : t("正在转换成浏览器能放的格式… {pct}%", { pct: Math.round(player.remux.progress * 100) })}
              </span>
              {player.remux.state !== "failed" && <progress value={player.remux.progress} max={1} aria-hidden />}
            </div>
          )}
          {mine && player.sub && player.subProgress !== null && (
            <div className="watch-note" role="status">
              {t("正在从视频里取出字幕（第一次要把整个文件读一遍）… {pct}%", { pct: Math.round(player.subProgress * 100) })}
            </div>
          )}
          {mine && player.sub && player.subFailed && (
            <div className="watch-note" role="status">
              {t("这个字幕读不出来，换一个试试。")}
            </div>
          )}
          {mine && player.failed && (
            <div className="watch-failed" role="alert">
              <TriangleAlert size={22} strokeWidth={1.8} aria-hidden />
              <span>{player.canConvert ? t("浏览器放不了这个视频。") : t("浏览器放不了这个视频。mp4 和 webm 一般都能放；mkv、avi 这类格式要服务器上装了 ffmpeg 才能转换。")}</span>
            </div>
          )}
        </div>
        <div className="watch-info">
          <h1>{multi ? parts[index]?.title : data.title}</h1>
          {multi && <p className="watch-sub">{t("{title} · 第 {n} 集，共 {m} 集", { title: data.title, n: index + 1, m: parts.length })}</p>}
          <div className="watch-acts">
            {next && (
              <button type="button" className="pill-btn pill-soft" onClick={() => pick(next.id)}>
                <SkipForward size={18} strokeWidth={1.8} aria-hidden />
                {t("下一集")}
              </button>
            )}
            {mine && player.canConvert && needsConvert(part || data.name) && !player.remux && (
              <button type="button" className={silent ? "pill-btn pill-main" : "pill-btn pill-soft"} onClick={player.convert} title={t("没有声音或画面不对时，转成 mp4 再放")}>
                <RefreshCw size={18} strokeWidth={1.8} aria-hidden />
                {silent ? t("没有声音？转换后播放") : t("转换后播放")}
              </button>
            )}
            <Menu
              label={t("倍速")}
              className={player.rate !== 1 ? "pill-btn pill-soft pill-on" : "pill-btn pill-soft"}
              trigger={
                <>
                  <Gauge size={18} strokeWidth={1.8} aria-hidden />
                  {rateText(player.rate)}
                </>
              }
              value={String(player.rate)}
              options={[...new Set([...RATES, player.rate])].sort((a, b) => a - b).map((r) => ({ value: String(r), label: rateText(r) }))}
              onPick={(v) => setRate(Number(v))}
            />
            {pip && (
              <button type="button" className="pill-btn pill-soft pill-icon" onClick={() => togglePip(player.video)} aria-label={t("画中画")} title={t("画中画")}>
                <PictureInPicture2 size={18} strokeWidth={1.8} aria-hidden />
              </button>
            )}
            <button type="button" className={player.sleep ? "pill-btn pill-soft pill-on" : "pill-btn pill-soft"} onClick={() => setSheet("set")} aria-haspopup="dialog">
              {player.sleep ? <Timer size={18} strokeWidth={1.8} aria-hidden /> : <SlidersHorizontal size={18} strokeWidth={1.8} aria-hidden />}
              {player.sleep === "end" ? t("放完这集停") : player.sleep ? t("{n} 分钟后停", { n: sleepLeft }) : t("播放设置")}
            </button>
            <Link to={detailPath({ kind: "video", id: data.name, dir: data.dir })} className="pill-btn pill-soft">
              <Info size={18} strokeWidth={1.8} aria-hidden />
              {t("详情")}
            </Link>
            {/* 字幕比别的晚一拍才列得出来，每换一集还要重列：按钮一直在、排最后，没有时点不了。这样换成字幕的名字也推不动别的按钮；
                手机上只写“字幕”：换成名字会变宽，多折出一行，把下面的都推下去 */}
            <Menu
              label={hasSubs ? t("字幕") : mine && player.subsRead ? t("没有字幕") : t("正在读取…")}
              className={hasSubs && player.sub ? "pill-btn pill-soft pill-on" : "pill-btn pill-soft"}
              disabled={!hasSubs}
              trigger={
                <>
                  {hasSubs && player.sub ? <Captions size={18} strokeWidth={1.8} aria-hidden /> : <CaptionsOff size={18} strokeWidth={1.8} aria-hidden />}
                  <span className="ellipsis pill-menu-text">{hasSubs && player.sub && !narrow ? subName(player.subs.find((s) => s.id === player.sub) ?? player.subs[0]) : t("字幕")}</span>
                  <ChevronDown size={15} strokeWidth={2} aria-hidden />
                </>
              }
              value={player.sub}
              options={[{ value: "", label: t("关闭字幕") }, ...player.subs.map((s) => ({ value: s.id, label: subName(s) }))]}
              onPick={player.pickSub}
            />
          </div>
          {data.description && <Desc text={data.description} />}
        </div>
      </div>
      {multi && (
        <aside className="watch-side" aria-label={t("剧集")}>
          <div className="watch-side-head">
            <h2>{t("剧集")}</h2>
            <span>{t("共 {n} 集", { n: parts.length })}</span>
          </div>
          <EpisodeList parts={parts} current={part} savedIndex={savedIndex} onPick={pick} />
        </aside>
      )}
      {sheet === "set" && <PlaySheet multi={multi} onKeys={() => setSheet("keys")} onClose={() => setSheet(null)} />}
      {sheet === "keys" && <KeysSheet onClose={() => setSheet(null)} />}
    </div>
  );
}

// useSleepLeft 是定时停止还剩几分钟，隔一会儿重算一次。
function useSleepLeft(sleep: Sleep): number {
  const [, tick] = useState(0);
  const timed = !!sleep && sleep !== "end";
  useEffect(() => {
    if (!timed) return;
    const id = window.setInterval(() => tick((n) => n + 1), 5000);
    return () => window.clearInterval(id);
  }, [timed]);
  return timed ? Math.max(1, Math.ceil((sleep.at - Date.now()) / 60000)) : 0;
}

// useSilent 报告视频放了几秒还一点声音都没解出来（mkv 里的 AC3、DTS 音轨浏览器解不了，会默默地没声音）。
// 只有 Chrome 系的浏览器有 webkitAudioDecodedByteCount，别的浏览器一直是 false。
function useSilent(video: HTMLVideoElement, active: boolean): boolean {
  const [silent, setSilent] = useState(false);
  useEffect(() => {
    setSilent(false);
    if (!active) return;
    const id = window.setInterval(() => {
      const decoded = (video as HTMLVideoElement & { webkitAudioDecodedByteCount?: number }).webkitAudioDecodedByteCount;
      if (decoded === 0 && !video.paused && video.currentTime > 3) setSilent(true);
    }, 1000);
    return () => window.clearInterval(id);
  }, [video, active, video.src]);
  return silent;
}
