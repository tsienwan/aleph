import { Suspense, lazy, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { ChevronLeft, ChevronRight, Download, ExternalLink, X } from "lucide-react";
import { decodeText, humanSize, pageURL } from "../files";
import { t } from "../i18n";
import { AudioClip } from "./AudioClip";
import { openDialog } from "./dialog";
import { useInkMiddle } from "./ink";
import { Clip } from "./VideoControls";

// Viewer 占满屏幕显示一个文件：Files 页里 Lumibox 的文件和聊天里 Agent 交来的文件都用它。
// 内容来自远端：图片放进 <img>；PDF 用 pdf.js 画成图片；Office 文档、表格、文本和电子书读成纯数据再画成元素；网页放在隔离的框里运行（PageView）。

export type ViewKind = "image" | "picture" | "video" | "audio" | "text" | "pdf" | "markdown" | "csv" | "tsv" | "docx" | "xlsx" | "pptx" | "html" | "epub" | "zip";

export interface ViewFile {
  name: string;
  size: number;
  kind: ViewKind | null;
  url: string; // 取内容的地址
  download: string; // 下载的地址
  type?: string; // picture 用：浏览器不直接收的图片（SVG、BMP）换成 data: 地址时的类型
}

const PdfPreview = lazy(() => import("./PdfPreview"));
const Office = lazy(() => import("./Office"));
const PageView = lazy(() => import("./PageView"));

const textLimit = 1 << 20; // 文本只读开头 1 MB，够看清是什么

function TextView({ url, size }: { url: string; size: number }) {
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    fetch(url, { headers: { Range: `bytes=0-${textLimit - 1}` }, signal: ctl.signal })
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(t("请求失败（{status}）", { status: r.status })))))
      .then((b) => setText(decodeText(b)))
      .catch((e: Error) => e.name !== "AbortError" && setError(e.message));
    return () => ctl.abort();
  }, [url]);
  if (error) return <p className="preview-note">{error}</p>;
  if (text === null) return <p className="preview-note">{t("正在读取…")}</p>;
  return (
    <div className="preview-text">
      <pre>{text}</pre>
      {size > textLimit && <p className="preview-note">{t("文件较大，只显示了开头 1 MB。完整内容请下载。")}</p>}
    </div>
  );
}

// 同一组图片可以左右切换（按钮、方向键、左右滑）：prev、next 有值时才能往那边走，at 和 total 显示第几张。
export function Viewer({ file, prev, next, at, total, onPrev, onNext, onClose, children }: { file: ViewFile; children?: ReactNode; prev?: string | true; next?: string | true; at?: number; total?: number; onPrev?: () => void; onNext?: () => void; onClose: () => void }) {
  const { kind, url } = file;
  const touch = useRef<number | null>(null);
  const [bad, setBad] = useState(""); // 放不了的音频、视频
  const [net, setNet] = useState(false); // 网页：让不让它加载别的网站上的东西
  const box = useRef<HTMLDialogElement>(null);
  const name = useRef<HTMLSpanElement>(null);
  useInkMiddle(name, file.name);
  const tab = kind === "pdf" || kind === "html"; // 能在新标签页里打开
  const save = [t("下载"), file.size > 0 && humanSize(file.size)].filter(Boolean).join(" · ");

  // 模态对话框：焦点进到预览里、Tab 不会走到背后的页面，关掉后回到原来的地方。
  // 用 useLayoutEffect：要在元素从页面上拿掉之前 close，浏览器才会把焦点还回去
  useLayoutEffect(() => {
    const el = box.current;
    openDialog(el);
    return () => el?.close();
  }, []);

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "ArrowLeft" && prev) onPrev?.();
      else if (e.key === "ArrowRight" && next) onNext?.();
    };
    window.addEventListener("keydown", key);
    document.body.classList.add("no-scroll");
    return () => {
      window.removeEventListener("keydown", key);
      document.body.classList.remove("no-scroll");
    };
  }, [prev, next, onPrev, onNext]);

  // 预先把左右两张拿过来，切换时不用等。
  useEffect(() => {
    for (const u of [prev, next]) if (typeof u === "string" && u) new Image().src = u;
  }, [prev, next]);

  return (
    <dialog
      ref={box}
      className="preview"
      aria-label={file.name}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <header className="preview-bar" style={{ "--acts": tab ? 2 : 1 } as CSSProperties}>
        <div className="preview-part">
          <button type="button" className="icon-btn" onClick={onClose} aria-label={t("关闭")} title={t("关闭")}>
            <X size={21} strokeWidth={1.8} aria-hidden />
          </button>
        </div>
        <strong className="preview-part preview-name">
          <span ref={name}>{file.name}</span>
        </strong>
        <div className="preview-part">
          {tab && (
            <a className="icon-btn" href={kind === "html" ? pageURL(url, net, true) : url} target="_blank" rel="noopener noreferrer" aria-label={t("在新标签页里打开")} title={t("在新标签页里打开")}>
              <ExternalLink size={19} strokeWidth={1.8} aria-hidden />
            </a>
          )}
          {file.download && <a className="icon-btn" href={file.download} download={file.name} aria-label={save} title={save}>
            <Download size={20} strokeWidth={1.8} aria-hidden />
          </a>}
        </div>
      </header>
      <div
        className="preview-stage"
        onTouchStart={(e) => {
          touch.current = e.touches.length === 1 && !(e.target instanceof Element && e.target.closest("[data-zoomed]")) ? e.touches[0].clientX : null;
        }}
        onTouchEnd={(e) => {
          if (touch.current === null) return;
          const dx = e.changedTouches[0].clientX - touch.current;
          touch.current = null;
          if (dx > 60 && prev) onPrev?.();
          else if (dx < -60 && next) onNext?.();
        }}
      >
        {children}
        {kind === "image" && <img key={url} className="preview-image" src={url} alt={file.name} decoding="async" />}
        {bad && bad === url && <p className="preview-note">{t("这个浏览器放不了这种格式，可以下载以后用别的软件打开。")}</p>}
        {kind === "video" && bad !== url && <Clip key={url} className="preview-media" src={url} autoPlay keys="dialog" onError={() => setBad(url)} />}
        {kind === "audio" && bad !== url && (
          <div className="preview-audio glass">
            <strong className="ellipsis">{file.name.replace(/\.[^.]+$/, "")}</strong>
            <AudioClip key={url} src={url} big autoPlay onError={() => setBad(url)} />
          </div>
        )}
        {kind === "text" && <TextView key={url} url={url} size={file.size} />}
        {kind === "pdf" && (
          <Suspense fallback={<p className="preview-note">{t("正在读取…")}</p>}>
            <PdfPreview key={url} url={url} />
          </Suspense>
        )}
        {kind === "html" && (
          <Suspense fallback={<p className="preview-note">{t("正在读取…")}</p>}>
            <PageView key={url} url={url} name={file.name} net={net} onNet={() => setNet(true)} />
          </Suspense>
        )}
        {(kind === "docx" || kind === "xlsx" || kind === "pptx" || kind === "markdown" || kind === "csv" || kind === "tsv" || kind === "picture" || kind === "epub" || kind === "zip") && (
          <Suspense fallback={<p className="preview-note">{t("正在读取…")}</p>}>
            <Office key={url} file={file} kind={kind} />
          </Suspense>
        )}
        {!!total && total > 1 && (
          <div className="play-pill preview-count" aria-live="polite">
            {(at ?? 0) + 1} / {total}
          </div>
        )}
        {prev && (
          <button type="button" className="preview-nav preview-prev glass" onClick={onPrev} aria-label={t("上一张")}>
            <ChevronLeft size={22} strokeWidth={2} aria-hidden />
          </button>
        )}
        {next && (
          <button type="button" className="preview-nav preview-next glass" onClick={onNext} aria-label={t("下一张")}>
            <ChevronRight size={22} strokeWidth={2} aria-hidden />
          </button>
        )}
      </div>
    </dialog>
  );
}
