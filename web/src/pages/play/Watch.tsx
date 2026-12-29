import { ChevronDown, ChevronRight, CirclePlay, Download, LoaderCircle, MonitorPlay, RefreshCw, SlidersHorizontal, Timer, TriangleAlert, X } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import type { ItemData } from "../../api";
import { detailPath } from "../../components/Cover";
import { Drop } from "../../components/Drop";
import { useMedia } from "../../components/ui";
import { provideScene, subtitlesBefore } from "../../companion/scene";
import { Controls, Timeline } from "../../components/VideoControls";
import { conversionStatus, convertedUntil } from "../../conversionStatus";
import { downloadURL, mediaFile } from "../../files";
import { beside, mains, numberOf } from "../../episodes";
import { clock, usePendingSeekKeys } from "../../gestures";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { rateText } from "../../playback";
import type { Sleep } from "../../playback";
import { usePlayer, useSlot } from "../../player";
import type { Conversion } from "../../playSource";
import { EpisodeList } from "./Episodes";
import { KeysSheet, PlaySheet } from "./PlaySheet";
import { Ambient, Desc, subNames } from "./parts";

// Watch 是视频的播放页：左边（手机上是上面）是播放器、标题、操作和简介，右边（手机上是下面）是剧集列表。
// 视频交给全局播放器放，离开这一页会在小窗里接着放。
type WatchData = Pick<ItemData, "dir" | "name" | "title" | "cover" | "parts" | "tweak"> &
  Partial<Pick<ItemData, "description" | "info" | "progress" | "finished">> & { playback_key?: string };

export function Watch({ data, urlPart, loose = false }: { data: WatchData; urlPart: string | null; loose?: boolean }) {
  const player = usePlayer();
  const navigate = useNavigate();
  const parts = data.parts;
  const saved = data.progress && !data.finished && parts.some((p) => p.id === data.progress!.part) ? data.progress : null;
  const kind = loose ? "file" : "video";
  const mine = player.now?.kind === kind && player.now.dir === data.dir && player.now.name === data.name && player.now.playback_key === data.playback_key;
  const wanted = urlPart !== null && parts.some((p) => p.id === urlPart) ? urlPart : null;
  const part = mine ? player.now!.part : (wanted ?? saved?.part ?? parts[0].id);
  const index = parts.findIndex((p) => p.id === part);
  const count = mains(parts).length;
  const slot = useSlot(true);
  const ambient = useMedia("(min-width: 900px) and (prefers-reduced-motion: no-preference)");

  const play = (id: string) =>
    player.open({ kind, dir: data.dir, name: data.name, title: data.title, cover: data.cover, parts, part: id, playback_key: data.playback_key }, id === saved?.part ? saved.pos : 0, mine ? undefined : data.tweak);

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
  const multi = parts.length > 1; // 有得选：不止一集，或者同一部有别的版本
  const hasSubs = mine && player.subs.length > 0;
  const names = subNames(player.subs);
  const savedIndex = saved ? parts.findIndex((p) => p.id === saved.part) : -1;
  const next = beside(parts, part, 1);
  const stage = useRef<HTMLDivElement>(null);
  const job = mine ? player.remux : null;
  const start = job?.start ?? 0;
  const blocked = mine && (player.failed || (job !== null && job.state !== "done" && !job.live));
  const silent = useSilent(player.video, mine && player.canConvert && !job);
  // 告诉小葵在看哪一集、放到哪；字幕只给已经放过的，而且你同意以后才给
  const about = useRef({ title: "", part: "", dir: "", name: "", file: "" });
  about.current = { dir: data.dir, name: data.name, file: part, title: data.title, part: count > 1 ? `${numberOf(parts, part) + 1} ${parts[index]?.title ?? ""}` : "" };
  useEffect(
    () =>
      loose ? undefined : provideScene((withText) => {
        const local = player.video.currentTime;
        const now = local + start;
        return { kind: "video", ...about.current, pos: now, clock: clock(now), excerpt: withText ? subtitlesBefore(local) : "" };
      }),
    [player.video, loose, start],
  );
  const [sheet, setSheet] = useState<"set" | "keys" | null>(null);
  const [held, setHeld] = useState(false);
  const lastSub = useRef(""); // 快捷键 C 关掉的那一条，再按一次打开它
  const prev = beside(parts, part, -1);
  const file = mediaFile(data.dir, data.name, part); // 原来的文件：转换过的也是下载原来的
  const setRate = (r: number) => {
    player.setRate(r);
    player.say(rateText(r));
  };
  const flipSubs = () => {
    if (!player.subs.length) return player.say(player.subsRead ? t("没有字幕") : t("正在读取…"));
    if (player.sub) lastSub.current = player.sub;
    const id = player.sub ? "" : player.subs.some((s) => s.id === lastSub.current) ? lastSub.current : player.subs[0].id;
    player.pickSub(id);
    player.say(id ? t("打开字幕") : t("关闭字幕"));
  };
  const sleepLeft = useSleepLeft(player.sleep);
  const timer = player.sleep === "end" ? t("放完这集停") : player.sleep ? t("{n} 分钟后停", { n: sleepLeft }) : "";
  const settings = timer ? `${t("播放设置")} · ${timer}` : t("播放设置");

  return (
    <div className={multi ? "watch" : "watch watch-single"}>
      {/* 环境光铺满整页。窄屏或减少动态效果时只用封面色，无需从视频取帧。 */}
      <div className="watch-glow" aria-hidden>
        {ambient && <Ambient video={player.video} cover={data.cover} />}
      </div>
      <div className="watch-main">
        <div className="watch-stage" ref={stage}>
          <div className="watch-slot" ref={slot} />
          {/* 尚不能播放时卸下控件及其手势和快捷键，避免在提示下面继续响应播放。 */}
          {blocked ? (
            <PlaybackStatus job={job} failed={player.failed} canConvert={player.canConvert} restore={player.restore} retry={player.retry} seek={player.seek} />
          ) : (
            <>
              <Controls
                video={player.video}
                stage={stage}
                keys="page"
                auto
                totalDuration={job?.duration || (job?.live ? 0 : undefined)}
                start={start}
                onSeek={job ? player.seek : undefined}
                rate={player.rate}
                onRate={setRate}
                onHold={(on) => {
                  player.hold(on);
                  setHeld(on);
                }}
                subs={loose && !hasSubs ? undefined : {
                  value: hasSubs ? player.sub : "",
                  options: hasSubs ? player.subs.map((s, i) => ({ value: s.id, label: names[i] })) : [],
                  note: mine && player.subsRead ? t("没有字幕") : t("正在读取…"),
                  onPick: player.pickSub,
                }}
                onSubs={flipSubs}
                onNext={next ? () => pick(next.id) : null}
                onPrev={prev ? () => pick(prev.id) : null}
                onHelp={() => setSheet("keys")}
              />
              {mine && !held && player.note && (
                <div className="watch-note" role="status">
                  {player.note}
                </div>
              )}
              {mine && !held && !player.note && player.sub && player.subProgress !== null && (
                <div className="watch-note" role="status">
                  {t("正在提取字幕… {pct}%", { pct: Math.round(player.subProgress * 100) })}
                </div>
              )}
              {mine && !held && !player.note && player.sub && player.subFailed && (
                <div className="watch-note" role="status">
                  {t("这个字幕读不出来，换一个试试。")}
                </div>
              )}
            </>
          )}
        </div>
        <div className="watch-info">
          <div className="watch-heading">
            <div className="watch-summary">
              <WatchTitle key={part} title={multi ? parts[index]?.title ?? data.title : data.title} to={loose ? undefined : detailPath({ kind: "video", id: data.name, dir: data.dir })} />
              {multi && <p className="watch-sub">{count > 1 ? t("{title} · 第 {n} 集，共 {m} 集", { title: data.title, n: numberOf(parts, part) + 1, m: count }) : data.title}</p>}
            </div>
            <div className="tool-set watch-tools">
              <button type="button" className="ib" onClick={() => setSheet("set")} title={settings} aria-label={settings} aria-haspopup="dialog">
                {player.sleep ? <Timer size={19} strokeWidth={1.8} aria-hidden /> : <SlidersHorizontal size={19} strokeWidth={1.8} aria-hidden />}
              </button>
              <a className="ib" href={downloadURL(file)} download={file.slice(file.lastIndexOf("/") + 1)} title={t("下载")} aria-label={t("下载")}>
                <Download size={19} strokeWidth={1.8} aria-hidden />
              </a>
            </div>
          </div>
          {mine && <PlaybackMode job={job} blocked={blocked} silent={silent} timer={timer} />}
          {data.description && <Desc text={data.description} />}
        </div>
      </div>
      {multi && (
        <aside className="watch-side" aria-label={count > 1 ? t("分集") : t("版本")}>
          <div className="watch-side-head">
            <h2>{count > 1 ? t("分集") : t("版本")}</h2>
            {count > 1 && <span>{t("共 {n} 集", { n: count })}</span>}
          </div>
          <EpisodeList parts={parts} episodes={data.info?.episodes} current={part} savedIndex={savedIndex} onPick={pick} />
        </aside>
      )}
      {sheet === "set" && <PlaySheet multi={count > 1} onKeys={() => setSheet("keys")} onClose={() => setSheet(null)} />}
      {sheet === "keys" && <KeysSheet onClose={() => setSheet(null)} />}
    </div>
  );
}

// 播放方式和当前状态放在一起。下载始终取原片，与这里的切换无关。
function PlaybackMode({ job, blocked, silent, timer }: {
  job: Conversion | null; blocked: boolean; silent: boolean; timer: string;
}) {
  const player = usePlayer();
  if (!player.canConvert && !timer) return null;
  const mode = !job ? t("原片") : job.mode === "copy" ? t("保留原画") : job.mode === "encode" || job.forced ? t("兼容播放") : t("自动适配");
  const label = t("播放方式");
  const end = job && job.state === "running" && (job.live || job.opening) ? convertedUntil(job) : 0;
  const resume = !end && blocked && job?.resume && job.resume > 0.75 && job.state !== "failed" ? job.resume : 0;
  const forcing = !!job?.forced && job.state !== "failed" && !player.failed;
  const adaptive = job && !job.forced && job.state !== "failed" && !player.failed;
  return (
    <div className="watch-mode">
      {player.canConvert && (
        <Drop className="watch-picker" label={`${label} · ${mode}`} title={label} side="left"
          tip={silent ? t("没有声音？转换后播放") : t("没有声音或画面不对时，转成 mp4 再放")}
          items={[
            ...(job ? [{ label: t("自动适配"), icon: MonitorPlay, on: !!adaptive, act: adaptive ? undefined : player.adapt }] : []),
            { label: t("播放原片"), icon: CirclePlay, on: !job, act: job ? player.restore : undefined },
            { label: t("强制转码"), icon: RefreshCw, on: forcing, act: forcing ? undefined : player.convert },
          ]}>
          <MonitorPlay size={16} strokeWidth={1.8} aria-hidden />
          {mode}
          <ChevronDown size={14} strokeWidth={2} aria-hidden />
        </Drop>
      )}
      {silent && !blocked && <button type="button" className="watch-silent" onClick={player.convert}>{t("没有声音？转换后播放")}</button>}
      {end > 0 && <span>{t("已处理至 {time}", { time: clock(Math.floor(end)) })}</span>}
      {resume > 0 && <span>{t("将从 {time} 继续播放", { time: clock(resume) })}</span>}
      {timer && <span>{timer}</span>}
    </div>
  );
}

// 按实际行数决定是否折叠，避免长文件名把操作挤到屏幕之外。
function WatchTitle({ title, to }: { title: string; to?: string }) {
  const id = useId();
  const line = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);
  const [more, setMore] = useState(false);
  useEffect(() => {
    const el = line.current;
    if (!el || open) return;
    const observer = new ResizeObserver(() => setMore(el.scrollHeight > el.clientHeight + 1));
    observer.observe(el);
    return () => observer.disconnect();
  }, [title, open]);
  const text = <span ref={line} className={open ? "" : "watch-clamp"}>{title}</span>;
  return (
    <div className="watch-title">
      <h1 id={id}>
        {to ? <Link to={to} title={t("详情")} aria-label={`${title} · ${t("详情")}`}>{text}<ChevronRight size={17} aria-hidden /></Link> : text}
      </h1>
      {more && (
        <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)} aria-label={open ? t("收起") : t("展开")}>
          <ChevronDown size={18} aria-hidden />
        </button>
      )}
    </div>
  );
}

function PlaybackStatus({ job, failed, canConvert, restore, retry, seek }: {
  job: Conversion | null;
  failed: boolean;
  canConvert: boolean;
  restore: () => void;
  retry: () => void;
  seek: (time: number) => void;
}) {
  // 浏览器已报解码失败时，后台转换可能仍在运行，优先提供重试。
  const busy = !failed && (job?.state === "waiting" || job?.state === "running");
  const tap = busy && job?.opening === "gesture";
  const resume = job?.resume ?? 0;
  usePendingSeekKeys(busy, resume, job?.duration ?? 0, seek);
  const message = (job && (busy || job.state === "failed") ? conversionStatus(job) : null) ??
    (canConvert ? t("浏览器放不了这个视频。") : t("浏览器放不了这个视频。mp4 和 webm 一般都能放；mkv、avi 这类格式要服务器上装了 ffmpeg 才能转换。"));
  return (
    <div className="watch-status">
      <div role={busy ? "status" : "alert"} className="watch-status-body">
        {!tap && (busy ? <LoaderCircle size={24} strokeWidth={1.8} className="spin" aria-hidden /> : <TriangleAlert size={24} strokeWidth={1.8} aria-hidden />)}
        <span>{message}</span>
      </div>
      {busy && !!job?.duration && (
        <div className="watch-status-timeline">
          <Timeline at={resume} ahead={convertedUntil(job)} duration={job.duration} onSeek={seek} />
        </div>
      )}
      {(job || canConvert) && (
        <div className="watch-status-actions">
          {tap && (
            <button type="button" className="watch-status-action watch-status-play" onClick={retry}>
              <CirclePlay size={16} aria-hidden />
              {t("播放")}
            </button>
          )}
          {!busy && canConvert && (
            <button type="button" className="watch-status-action" onClick={retry}>
              <RefreshCw size={16} strokeWidth={2} aria-hidden />
              {t("重试")}
            </button>
          )}
          {job && (
            <button type="button" className="watch-status-action" onClick={restore}>
              {busy ? <X size={16} aria-hidden /> : <CirclePlay size={16} aria-hidden />}
              {busy ? t("取消转换") : t("播放原片")}
            </button>
          )}
        </div>
      )}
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
