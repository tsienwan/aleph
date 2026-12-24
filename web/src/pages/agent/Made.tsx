import { BookOpen, Download, File as FileIcon, FileArchive, FileCode, FileSpreadsheet, FileText, Film, Globe, Image as ImageIcon, LoaderCircle, Music, Presentation, RotateCw, TriangleAlert } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { Suspense, createContext, lazy, useCallback, useContext, useEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { get, send } from "../../api";
import type { Chat, Made } from "../../api";
import { AudioClip } from "../../components/AudioClip";
import { Clip } from "../../components/VideoControls";
import { Viewer } from "../../components/Viewer";
import type { ViewFile, ViewKind } from "../../components/Viewer";
import { humanSize } from "../../files";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { fileURL, isImage } from "./Messages";

// Agent 在回答里交给你的文件：图片直接显示，音频和视频直接放，文档、表格、网页这些画出开头，点开在会话里看全部；看不了的是一张卡片，点了下载。
// 文件由 Aleph 的后端从 Hermes 取来存好（internal/server/made.go）；页面只能说“取这条回答里的这一个”。

const OFFICE = "application/vnd.openxmlformats-officedocument.";
const KINDS: Record<string, ViewKind> = {
  "image/svg+xml": "picture",
  "image/bmp": "picture",
  "image/x-icon": "picture",
  "image/avif": "picture",
  "application/pdf": "pdf",
  [`${OFFICE}wordprocessingml.document`]: "docx",
  [`${OFFICE}spreadsheetml.sheet`]: "xlsx",
  [`${OFFICE}presentationml.presentation`]: "pptx",
  "application/epub+zip": "epub",
  "application/zip": "zip",
  "text/html": "html",
  "text/markdown": "markdown",
  "text/csv": "csv",
  "text/tab-separated-values": "tsv",
  "text/plain": "text",
};

// kindOf 按后端认出的类型（看内容，不看扩展名）决定怎么显示；null 是看不了，只能下载。
const kindOf = (type: string): ViewKind | null => (isImage(type) ? "image" : type.startsWith("video/") ? "video" : type.startsWith("audio/") ? "audio" : (KINDS[type] ?? null));

const ICONS: [RegExp, LucideIcon][] = [
  [/\.(png|jpe?g|gif|webp|bmp|svg|avif|ico|tiff?|heic)$/i, ImageIcon],
  [/\.pptx?$/i, Presentation],
  [/\.(xlsx?|csv|tsv)$/i, FileSpreadsheet],
  [/\.(pdf|docx?|md|markdown|txt|rtf|log)$/i, FileText],
  [/\.html?$/i, Globe],
  [/\.epub$/i, BookOpen],
  [/\.(zip|rar|7z|tar|gz|tgz|bz2|xz)$/i, FileArchive],
  [/\.(mp3|wav|m4a|ogg|opus|flac|aac)$/i, Music],
  [/\.(mp4|m4v|webm|mov|mkv|avi)$/i, Film],
  [/\.(json|xml|ya?ml|toml|ini|js|ts|jsx|tsx|css|py|go|rs|java|c|cpp|h|sh|sql|ipynb)$/i, FileCode],
];

// MadeSlot 是 Agent 页给消息里的文件用的：点了“取来”去取，图片画好以后页面跟着滚。
export const MadeSlot = createContext<{ fetch: (at: number, path: string) => void; grow: () => void } | null>(null);

const srcOf = (m: Made) => m.url ?? fileURL(m.file!.id);

function view(m: Made): ViewFile {
  const f = m.file!;
  return { name: m.name, size: f.size, kind: kindOf(f.type), url: srcOf(m), download: srcOf(m), type: f.type };
}

// from 是从哪里取；onFetch 是自己去取（Hostower 的会话），取到了返回这个文件的类型，能看的接着就打开。
// when 只有资料库给：一样大的缩略图加卡片，每个后面写上什么时候交的。
export function MadeFiles({ made, at = 0, from = "Hermes", onFetch, when }: { made: Made[]; at?: number; from?: string; onFetch?: (path: string) => Promise<string | null>; when?: (path: string) => string }) {
  const slot = useContext(MadeSlot);
  const [open, setOpen] = useState<string | null>(null);
  const [broken, setBroken] = useState<Record<string, boolean>>({});
  const [ratios, setRatios] = useState<Record<string, number>>({}); // 每张图的宽高比，用来排得一样高
  const images = made.filter((m) => m.file && isImage(m.file.type) && !broken[m.path]);
  const rest = made.filter((m) => !images.includes(m));
  const rich = !when && rest.length <= maxFaces; // 文件一多就只排卡片
  const cur = made.find((m) => m.path === open && m.file);
  const i = cur ? images.indexOf(cur) : -1;
  const near = (d: number) => (i >= 0 ? images[i + d] : undefined);
  const show = (m: Made) => {
    haptic("tap");
    setOpen(m.path);
  };
  const fetchOne = async (path: string) => {
    if (!onFetch) return slot?.fetch(at, path);
    haptic("tap");
    const type = await onFetch(path);
    if (!type) return;
    setBroken((b) => ({ ...b, [path]: false }));
    if (kindOf(type)) setOpen(path);
  };
  return (
    <div className="made">
      {when && images.length > 0 && (
        <div className="shelf-pics">
          {images.map((m) => (
            <button key={m.path} type="button" className="shelf-pic" onClick={() => show(m)} aria-label={t("打开 {name}", { name: m.name })} title={m.name}>
              <img src={srcOf(m)} alt="" loading="lazy" decoding="async" onError={() => setBroken((b) => ({ ...b, [m.path]: true }))} />
              <strong>{m.name}</strong>
              <small>{when(m.path)}</small>
            </button>
          ))}
        </div>
      )}
      {!when && images.length > 0 && (
        <div className={images.length === 1 ? "made-images made-one" : "made-images"}>
          {images.map((m) => (
            <button key={m.path} type="button" className="made-image" style={{ "--r": ratios[m.path] ?? 4 / 3 } as CSSProperties} onClick={() => show(m)} aria-label={t("打开 {name}", { name: m.name })} title={m.name}>
              <img
                src={srcOf(m)}
                alt={m.name}
                decoding="async"
                onLoad={(e) => {
                  const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
                  if (w && h) setRatios((r) => ({ ...r, [m.path]: Math.min(4, Math.max(0.4, w / h)) })); // 特别长的图不让它占满一行
                  requestAnimationFrame(() => slot?.grow());
                }}
                onError={() => setBroken((b) => ({ ...b, [m.path]: true }))}
              />
            </button>
          ))}
        </div>
      )}
      {rest.length > 0 && (
        <ul className={rest.length > 1 && rich ? "made-files made-many" : "made-files"}>
          {rest.map((m) => (
            <li key={m.path}>
              <Card key={m.file?.id ?? m.url} m={m} rich={rich} broken={!!broken[m.path]} when={when?.(m.path)} onOpen={() => show(m)} from={from} onFetch={() => fetchOne(m.path)} />
            </li>
          ))}
        </ul>
      )}
      {cur && (
        <Viewer
          file={view(cur)}
          prev={near(-1) && srcOf(near(-1)!)}
          next={near(1) && srcOf(near(1)!)}
          at={i}
          total={images.length > 1 && i >= 0 ? images.length : undefined}
          onPrev={() => near(-1) && setOpen(near(-1)!.path)}
          onNext={() => near(1) && setOpen(near(1)!.path)}
          onClose={() => setOpen(null)}
        />
      )}
    </div>
  );
}

function note(m: Made, from: string): string {
  if (m.state === "loading") return t("正在从 {from} 取来…", { from });
  if (m.state === "gone") return t("文件已经不在 {from} 那边了", { from });
  if (m.state === "big") return t("超过 20 MB，取不过来");
  if (m.state === "failed") return t("没取到，点一下再试");
  if (m.state === "denied") return t("放系统文件或密钥的地方，不取过来");
  return t("点一下取来看");
}

const maxFaces = 4;
const PEEK = 6 << 20; // 要整个读进来才画得出开头的几种，再大就不画，点开再看

const Thumb = lazy(() => import("../../components/Office").then((m) => ({ default: m.Thumb })));
const PdfThumb = lazy(() => import("../../components/PdfPreview").then((m) => ({ default: m.PdfThumb })));

// Face 是卡片上面的那一块：音频、视频直接放，别的画出开头。滚到附近才去读。
function Face({ m, kind, onOpen, onFail }: { m: Made; kind: ViewKind; onOpen: () => void; onFail: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(false);
  const slot = useContext(MadeSlot);
  useEffect(() => slot?.grow(), []); // eslint-disable-line react-hooks/exhaustive-deps -- 多出这一块卡片就变高了，本来在底部的跟着往下滚
  useEffect(() => {
    const seen = new IntersectionObserver((l) => l.some((e) => e.isIntersecting) && setNear(true), { rootMargin: "300px" });
    if (box.current) seen.observe(box.current);
    return () => seen.disconnect();
  }, []);
  const src = srcOf(m);
  if (kind === "video") return <Clip className="made-video" src={src} onError={onFail} />;
  if (kind === "audio")
    return (
      <div className="made-audio">
        <AudioClip src={src} onError={onFail} />
      </div>
    );
  return (
    <div className="made-face" ref={box} onClick={onOpen} aria-hidden>
      {near && <Suspense fallback={null}>{kind === "pdf" ? <PdfThumb url={src} onFail={onFail} /> : <Thumb file={view(m)} kind={kind} onFail={onFail} />}</Suspense>}
    </div>
  );
}

function Card({ m, broken, rich, from, when, onOpen, onFetch }: { m: Made; broken: boolean; rich: boolean; from: string; when?: string; onOpen: () => void; onFetch: () => void }) {
  const Icon = ICONS.find(([re]) => re.test(m.name))?.[1] ?? FileIcon;
  const kind = m.name.includes(".") ? m.name.split(".").pop()!.toUpperCase() : "";
  const [plain, setPlain] = useState(false); // 画不出来的只留卡片
  const file = broken ? undefined : m.file;
  const body = (small: string, icon = <Icon size={20} strokeWidth={1.8} aria-hidden />) => (
    <>
      <span className="made-icon">{icon}</span>
      <span className="made-text">
        <strong>{m.name}</strong>
        <small>{small}</small>
      </span>
    </>
  );
  if (!file) {
    const busy = m.state === "loading";
    const stuck = m.state === "big" || m.state === "denied"; // 再点也取不来
    const bad = stuck || m.state === "gone" || m.state === "failed";
    return (
      <div className="made-card">
        <button type="button" className="made-open" disabled={busy || stuck} onClick={onFetch}>
          {body(when && !busy && !bad && !broken ? [kind, when].filter(Boolean).join(" · ") : note(m, from), busy ? <LoaderCircle size={20} className="spin" aria-hidden /> : bad ? <TriangleAlert size={20} strokeWidth={1.8} aria-hidden /> : undefined)}
          {!busy && !stuck && <span className="made-side">{bad ? <RotateCw size={17} strokeWidth={1.9} aria-hidden /> : <Download size={18} strokeWidth={1.9} aria-hidden />}</span>}
        </button>
      </div>
    );
  }
  const info = [kind, file.size > 0 && humanSize(file.size), when].filter(Boolean).join(" · ");
  const as = kindOf(file.type);
  // 看不了的类型，整张卡片就是下载
  if (!as)
    return (
      <a className="made-card made-open" href={srcOf(m)} download={m.name}>
        {body(info)}
        <span className="made-side">
          <Download size={18} strokeWidth={1.9} aria-hidden />
        </span>
      </a>
    );
  const whole = as === "docx" || as === "xlsx" || as === "pptx" || as === "html" || as === "epub";
  const face: ReactNode = rich && !plain && as !== "zip" && !(whole && file.size > PEEK) && <Face m={m} kind={as} onOpen={onOpen} onFail={() => setPlain(true)} />;
  return (
    <div className={face ? "made-card made-rich" : "made-card"}>
      {face}
      <div className="made-row">
        <button type="button" className="made-open" onClick={onOpen} aria-label={t("打开 {name}", { name: m.name })}>
          {body(info)}
        </button>
        <a className="made-side made-down" href={srcOf(m)} download={m.name} aria-label={t("下载")} title={t("下载")}>
          <Download size={18} strokeWidth={1.9} aria-hidden />
        </a>
      </div>
    </div>
  );
}

const waiting = (c: Chat | null) => !!c?.messages.some((m) => m.made?.some((x) => x.state === "loading"));

// useMade 在有文件正在取的时候隔一会儿问一次，取来了就换上；返回“去取这一个”。
export function useMade(chat: Chat | null, setChat: (fn: (c: Chat | null) => Chat | null) => void, onError: (e: string) => void) {
  const id = chat?.id;
  const busy = waiting(chat);
  const put = useCallback(
    (id: string, at: number, change: (m: Made[]) => Made[]) => setChat((c) => (c?.id === id ? { ...c, messages: c.messages.map((m) => (m.made && m.at === at && m.role === "assistant" ? { ...m, made: change(m.made) } : m)) } : c)),
    [setChat],
  );
  useEffect(() => {
    if (!busy || !id) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState !== "visible") return;
      get<{ messages: { at: number; made: Made[] }[] }>(`/chats/made?chat=${encodeURIComponent(id)}`).then(
        (d) => d.messages.forEach((x) => put(id, x.at, () => x.made)),
        () => null, // 断网时下一次再问
      );
    }, 1500);
    return () => window.clearInterval(timer);
  }, [busy, id, put]);
  return useCallback(
    (at: number, path: string) => {
      if (!id) return;
      haptic("tap");
      const mark = (state: string) => put(id, at, (l) => l.map((x) => (x.path === path ? { ...x, file: undefined, state } : x)));
      mark("loading");
      send("POST", "/chats/made", { chat: id, at, path }).catch((e: Error) => {
        mark("failed");
        onError(e.message);
      });
    },
    [id, put, onError],
  );
}
