import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { BookCopy, BookOpen, BookText, Clapperboard } from "lucide-react";
import type { Item, MediaKind } from "../api";
import { ago, k, t } from "../i18n";

export const kindIcon: Record<MediaKind, typeof BookOpen> = { video: Clapperboard, comic: BookOpen, novel: BookText };

// 占位封面的色调：按标题算出固定的一种，同一个标题每次都一样。
export function tone(title: string): number {
  let h = 0;
  for (const ch of title) h = (h * 31 + ch.codePointAt(0)!) >>> 0;
  return h % 8;
}

type Shape = "loading" | "wide" | "tall" | "failed";

// 宽高比超过这些的图片不硬裁：竖封面上放横图（漫画的标题页、视频截的一帧），横卡片上放特别扁的横幅，
// 都把同一张图放大、模糊当底，图完整地放在中间。
const tallCardFit = 0.9;
const wideCardFit = 2.2;

// useImage 记住一张图的加载结果，以及它是横的还是竖的；地址变了就重新开始。
function useImage(src: string) {
  const [state, setState] = useState<{ src: string; shape: Shape; ratio: number }>({ src, shape: "loading", ratio: 0 });
  const shape: Shape = state.src === src ? state.shape : "loading";
  const ratio = state.src === src ? state.ratio : 0;
  const onLoad = (e: React.SyntheticEvent<HTMLImageElement>) => {
    const img = e.currentTarget;
    setState({ src, shape: img.naturalWidth >= img.naturalHeight ? "wide" : "tall", ratio: img.naturalWidth / Math.max(1, img.naturalHeight) });
  };
  const onError = () => setState({ src, shape: "failed", ratio: 0 });
  return { shape, ratio, onLoad, onError };
}

function Progress({ value }: { value: number }) {
  return value > 0 ? <progress className="cover-progress" value={value} max={1} aria-label={t("进度")} /> : null;
}

// Cover 显示一张竖的封面（横图不裁，见 tallCardFit）。占位封面（按标题生成，上面写着标题）总是在下面；
// 有图片时图片懒加载，加载好了才盖上去，加载失败就一直显示占位封面。
export function Cover({ item }: { item: Item }) {
  const Icon = kindIcon[item.kind];
  const { shape, ratio, onLoad, onError } = useImage(item.cover);
  const fit = ratio > tallCardFit;
  return (
    <div className={`cover tone-${tone(item.title)}${fit ? " cover-fit" : ""}`}>
      <div className="cover-fallback" aria-hidden>
        <Icon size={18} strokeWidth={1.8} />
        <span>{item.title}</span>
      </div>
      {item.cover && shape !== "failed" && (
        <>
          {fit && <img src={item.cover} alt="" className="cover-blur loaded" aria-hidden />}
          <img src={item.cover} alt="" loading="lazy" decoding="async" className={shape !== "loading" ? "cover-img loaded" : "cover-img"} onLoad={onLoad} onError={onError} />
        </>
      )}
      {item.shelfCount && item.shelfCount > 1 && (
        <span className="volume-count" role="img" aria-label={t("{n} 个文件", { n: item.shelfCount })}>
          <BookCopy size={13} strokeWidth={1.9} aria-hidden />{item.shelfCount}
        </span>
      )}
      <Progress value={item.progress} />
    </div>
  );
}

// 老影片的剧照可能还在后台补查。先让封面接替，稍后只重试一次。
// 调用方用横图地址做 key，换片或更新资料时清掉上次的加载状态。
export function VideoScene({ src, className, onReady, onMiss, priority }: {
  src: string;
  className: string;
  onReady: () => void;
  onMiss?: () => void;
  priority?: "high" | "auto";
}) {
  const [attempt, setAttempt] = useState<"first" | "waiting" | "retry" | "failed">("first");
  useEffect(() => {
    if (attempt !== "waiting") return;
    const timer = window.setTimeout(() => setAttempt("retry"), 4500);
    return () => window.clearTimeout(timer);
  }, [attempt]);
  if (attempt === "waiting" || attempt === "failed") return null;
  const miss = (retry: boolean) => {
    onMiss?.();
    setAttempt(retry && attempt === "first" ? "waiting" : "failed");
  };
  return <img className={className} src={src} alt="" decoding="async" fetchPriority={priority}
    onLoad={({ currentTarget }) => currentTarget.naturalWidth > currentTarget.naturalHeight ? onReady() : miss(false)}
    onError={() => miss(true)} />;
}

// 整个片库共用一个观察器，只在卡片接近屏幕时补查剧照。
const waitingScenes = new WeakMap<Element, () => void>();
let sceneObserver: IntersectionObserver | undefined;

function watchScene(frame: Element, show: () => void) {
  if (typeof IntersectionObserver === "undefined") return show();
  const observer = sceneObserver ??= new IntersectionObserver((entries) => {
    for (const entry of entries) {
      if (entry.isIntersecting) waitingScenes.get(entry.target)?.();
    }
  }, { rootMargin: "120px" });
  waitingScenes.set(frame, show);
  observer.observe(frame);
  return () => {
    observer.unobserve(frame);
    waitingScenes.delete(frame);
  };
}

export function WideCover({ item, eager = false }: { item: Item; eager?: boolean }) {
  const scene = item.kind === "video" ? item.backdrop ?? "" : "";
  return <WideArtwork key={scene} item={item} scene={scene} eager={eager} />;
}

function WideArtwork({ item, scene, eager }: { item: Item; scene: string; eager: boolean }) {
  const frame = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(eager);
  const [ready, setReady] = useState(false);
  const [fallback, setFallback] = useState(!scene);
  useEffect(() => {
    if (!scene || near || !frame.current) return;
    return watchScene(frame.current, () => setNear(true));
  }, [scene, near]);
  useEffect(() => {
    if (!near || ready || fallback) return;
    const timer = window.setTimeout(() => setFallback(true), 450);
    return () => window.clearTimeout(timer);
  }, [near, ready, fallback]);

  const Icon = kindIcon[item.kind];
  const cover = fallback && !ready ? item.cover : "";
  const { shape, ratio, onLoad, onError } = useImage(cover);
  const ok = ready || shape === "wide" || shape === "tall";
  const banner = ratio > wideCardFit;
  return (
    <div ref={frame} className={`wide tone-${tone(item.title)}${ok ? " wide-ok" : ""}${shape === "tall" ? " wide-tall" : ""}${banner ? " wide-fit" : ""}`}>
      <div className="cover-fallback" aria-hidden>
        <Icon size={18} strokeWidth={1.8} />
        <span>{item.title}</span>
      </div>
      {cover && shape !== "failed" && (
        <>
          {(shape === "tall" || banner) && <img src={cover} alt="" className="wide-blur loaded" aria-hidden />}
          <img src={cover} alt="" loading={eager ? "eager" : "lazy"} decoding="async" className={ok ? "wide-img loaded" : "wide-img"} onLoad={onLoad} onError={onError} />
        </>
      )}
      {near && scene && <VideoScene src={scene} className={ready ? "wide-scene loaded" : "wide-scene"}
        onReady={() => setReady(true)} onMiss={() => setFallback(true)} />}
      <Progress value={item.progress} />
    </div>
  );
}

// 单部电影也常和海报、简介一起放在文件夹里。视频只在确认有多集或多部时叠放。
function Stack({ item, children }: { item: Item; children: ReactNode }) {
  const on = item.kind === "video" ? item.multiple : item.folder;
  return on ? <div className="cover-stack">{children}</div> : <>{children}</>;
}

// sub 是卡片标题下面那一行：后端给了副标题（比如看到第几集）就用它，否则写什么时候加进来的。
// 格式、大小这类信息只在详情页里显示。
// 上一集看完了、接着该看下一集的，写明是下一集。
const nextLabel: Record<MediaKind, string> = { video: k("下一集：{part}"), comic: k("下一话：{part}"), novel: k("下一章：{part}") };
export const sub = (item: Item) => (item.next ? t(nextLabel[item.kind], { part: item.subtitle }) : item.subtitle ? t(item.subtitle) : ago(item.added));

// CoverCard 是封面墙里的一格：竖封面在上，标题和副标题在下，各占固定的一行，整面墙才对得齐。
export function CoverCard({ item, play = false }: { item: Item; play?: boolean }) {
  return (
    <Link to={play ? playPath(item) : detailPath(item)} className="cover-card" title={item.title}>
      <Stack item={item}>
        <Cover item={item} />
      </Stack>
      <span className="cover-title">{item.title}</span>
      <span className="cover-sub">{sub(item)}</span>
    </Link>
  );
}

// WideCard 是横图的一格：16:9 封面在上，下面左边是类型的小图标，右边是最多两行的标题和一行副标题。
export function WideCard({ item, play = false }: { item: Item; play?: boolean }) {
  const Icon = kindIcon[item.kind];
  return (
    <Link to={play ? playPath(item) : detailPath(item)} className="wide-card" title={item.title}>
      <Stack item={item}>
        <WideCover item={item} />
      </Stack>
      <span className="wide-meta">
        <span className="wide-kind" aria-hidden>
          <Icon size={16} strokeWidth={1.8} />
        </span>
        <span className="wide-text">
          <strong>{item.title}</strong>
          <span>{sub(item)}</span>
        </span>
      </span>
    </Link>
  );
}

// detailPath 是一项的详情页地址。
export const detailPath = (item: Pick<Item, "kind" | "id" | "dir">) => `/title/${item.kind}/${encodeURIComponent(item.id)}?dir=${encodeURIComponent(item.dir)}`;

// playPath 是打开一项去播放或阅读的地址。
export const playPath = (item: Item) => `/play/${item.kind}/${encodeURIComponent(item.id)}?dir=${encodeURIComponent(item.dir)}`;
