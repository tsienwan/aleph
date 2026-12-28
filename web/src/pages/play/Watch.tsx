import { ChevronDown, Download, Info, LoaderCircle, Play, RefreshCw, SlidersHorizontal, Timer, TriangleAlert, X } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import type { ItemData } from "../../api";
import { useCoverColor, useTint } from "../../color";
import { detailPath } from "../../components/Cover";
import { provideScene, subtitlesBefore } from "../../companion/scene";
import { Controls } from "../../components/VideoControls";
import { downloadURL, join } from "../../files";
import { beside, mains, numberOf } from "../../episodes";
import { clock } from "../../gestures";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { rateText } from "../../playback";
import type { Sleep } from "../../playback";
import { usePlayer, useSlot } from "../../player";
import { conversionStatus, type Conversion } from "../../playSource";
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
  const page = useRef<HTMLDivElement>(null);
  useTint(page, useCoverColor(data.cover));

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
  const blocked = mine && (player.failed || (job !== null && job.state !== "done" && !job.live));
  const forcing = job?.forced && job.state !== "failed" && !player.failed;
  const silent = useSilent(player.video, mine && player.canConvert && !job);
  // 告诉小葵在看哪一集、放到哪；字幕只给已经放过的，而且你同意以后才给
  const about = useRef({ title: "", part: "", dir: "", name: "", file: "" });
  about.current = { dir: data.dir, name: data.name, file: part, title: data.title, part: count > 1 ? `${numberOf(parts, part) + 1} ${parts[index]?.title ?? ""}` : "" };
  useEffect(
    () =>
      loose ? undefined : provideScene((withText) => {
        const now = player.video.currentTime;
        return { kind: "video", ...about.current, pos: now, clock: clock(now), excerpt: withText ? subtitlesBefore(now) : "" };
      }),
    [player.video, loose],
  );
  const [sheet, setSheet] = useState<"set" | "keys" | null>(null);
  const [held, setHeld] = useState(false);
  const lastSub = useRef(""); // 快捷键 C 关掉的那一条，再按一次打开它
  const prev = beside(parts, part, -1);
  const file = part ? join(join(data.dir, data.name), part) : join(data.dir, data.name); // 原来的文件：转换过的也是下载原来的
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

  return (
    <div className={multi ? "watch" : "watch watch-single"} ref={page}>
      {/* 环境光铺满整个页面宽度，四周渐渐淡掉，不在播放器那一栏的边上切出硬边 */}
      <div className="watch-glow" aria-hidden>
        <Ambient video={player.video} cover={data.cover} />
      </div>
      <div className="watch-main">
        <div className="watch-stage" ref={stage}>
          <div className="watch-slot" ref={slot} />
          {/* 尚不能播放时卸下控件及其手势和快捷键，避免在提示下面继续响应播放。 */}
          {blocked ? (
            <PlaybackStatus job={job} canConvert={player.canConvert} restore={player.restore} />
          ) : (
            <>
              <Controls
                video={player.video}
                stage={stage}
                keys="page"
                auto
                liveDuration={job?.live ? job.duration ?? 0 : undefined}
                rate={player.rate}
                onRate={setRate}
                onHold={(on) => {
                  player.hold(on);
                  setHeld(on);
                }}
                subs={loose ? undefined : {
                  value: hasSubs ? player.sub : "",
                  options: hasSubs ? player.subs.map((s, i) => ({ value: s.id, label: names[i] })) : [],
                  note: mine && player.subsRead ? t("没有字幕") : t("正在读取…"),
                  onPick: player.pickSub,
                }}
                onSubs={loose ? undefined : flipSubs}
                onNext={next ? () => pick(next.id) : null}
                onPrev={prev ? () => pick(prev.id) : null}
                onHelp={() => setSheet("keys")}
              />
              {mine && !held && player.note && (
                <div className="watch-note" role="status">
                  {player.note}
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
            </>
          )}
        </div>
        <div className="watch-info">
          <WatchTitle key={part} title={multi ? parts[index]?.title ?? data.title : data.title} />
          {job && !blocked && (
            <div className="watch-format watch-sub">
              <span>
                {!job.live
                  ? t("已转换为 MP4")
                  : job.duration
                    ? t("边转边播 · 已转换 {pct}%，完成后可任意跳转", { pct: Math.round(job.progress * 100) })
                    : t("边转边播 · 完成后可任意跳转")}
              </span>
              <button type="button" onClick={player.restore}>{t("播放原片")}</button>
            </div>
          )}
          {multi && <p className="watch-sub">{count > 1 ? t("{title} · 第 {n} 集，共 {m} 集", { title: data.title, n: numberOf(parts, part) + 1, m: count }) : data.title}</p>}
          <div className="watch-acts">
            {mine && player.canConvert && (
              <button type="button" className={silent ? "pill-btn pill-main" : "pill-btn pill-soft"} onClick={player.convert} disabled={forcing} title={silent ? t("没有声音？转换后播放") : t("没有声音或画面不对时，转成 mp4 再放")}>
                <RefreshCw size={18} strokeWidth={1.8} aria-hidden />
                {t("强制转码")}
              </button>
            )}
            <button type="button" className={player.sleep ? "pill-btn pill-soft pill-on" : "pill-btn pill-soft"} onClick={() => setSheet("set")} aria-haspopup="dialog">
              {player.sleep ? <Timer size={18} strokeWidth={1.8} aria-hidden /> : <SlidersHorizontal size={18} strokeWidth={1.8} aria-hidden />}
              {player.sleep === "end" ? t("放完这集停") : player.sleep ? t("{n} 分钟后停", { n: sleepLeft }) : t("播放设置")}
            </button>
            {!loose && <Link to={detailPath({ kind: "video", id: data.name, dir: data.dir })} className="pill-btn pill-soft">
              <Info size={18} strokeWidth={1.8} aria-hidden />
              {t("详情")}
            </Link>}
            <a className="pill-btn pill-soft" href={downloadURL(file)} download={file.slice(file.lastIndexOf("/") + 1)}>
              <Download size={18} strokeWidth={1.8} aria-hidden />
              {t("下载")}
            </a>
          </div>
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

// 按实际行数决定是否折叠，避免长文件名把操作挤到屏幕之外。
function WatchTitle({ title }: { title: string }) {
  const id = useId();
  const line = useRef<HTMLHeadingElement>(null);
  const [open, setOpen] = useState(false);
  const [more, setMore] = useState(false);
  useEffect(() => {
    const el = line.current;
    if (!el || open) return;
    const observer = new ResizeObserver(() => setMore(el.scrollHeight > el.clientHeight + 1));
    observer.observe(el);
    return () => observer.disconnect();
  }, [title, open]);
  return (
    <div className="watch-title">
      <h1 ref={line} id={id} className={open ? "" : "watch-clamp"}>{title}</h1>
      {more && (
        <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)} aria-label={open ? t("收起") : t("展开")}>
          <ChevronDown size={18} aria-hidden />
        </button>
      )}
    </div>
  );
}

function PlaybackStatus({ job, canConvert, restore }: { job: Conversion | null; canConvert: boolean; restore: () => void }) {
  const busy = job?.state === "waiting" || job?.state === "running";
  const pct = Math.round((job?.progress ?? 0) * 100);
  const resume = job?.resume ?? 0;
  const message = (job && conversionStatus(job)) ??
    (canConvert ? t("浏览器放不了这个视频。") : t("浏览器放不了这个视频。mp4 和 webm 一般都能放；mkv、avi 这类格式要服务器上装了 ffmpeg 才能转换。"));
  return (
    <div className="watch-status">
      <div role={busy ? "status" : "alert"} className="watch-status-body">
        {busy ? <LoaderCircle size={24} strokeWidth={1.8} className="spin" aria-hidden /> : <TriangleAlert size={24} strokeWidth={1.8} aria-hidden />}
        <span>{message}</span>
        {job?.state === "running" && job.mode && !!job.duration && (
          <progress
            value={job.progress}
            max={1}
            aria-label={job.mode === "encode" ? t("正在重新编码成浏览器能放的格式（比较慢）… {pct}%", { pct }) : t("正在转换成浏览器能放的格式… {pct}%", { pct })}
          />
        )}
        {busy && resume > 0.75 && <small>{t("将从 {time} 继续播放。部分设备需等转换完成。", { time: clock(resume) })}</small>}
      </div>
      {job && (
        <button type="button" className="watch-status-action" onClick={restore}>
          {busy ? <X size={16} strokeWidth={2} aria-hidden /> : <Play size={15} fill="currentColor" aria-hidden />}
          {busy ? t("取消转换") : t("播放原片")}
        </button>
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
