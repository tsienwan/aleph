import { Suspense, lazy, useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Download, ExternalLink, X } from "lucide-react";
import { decodeText, downloadURL, humanSize, join, previewKind, rawURL } from "../files";
import { t } from "../i18n";

export interface PreviewFile {
  name: string;
  size: number;
}

const PdfPreview = lazy(() => import("./PdfPreview"));

const textLimit = 1 << 20; // 文本只读开头 1 MB，够看清是什么

function TextView({ path, size }: { path: string; size: number }) {
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    fetch(rawURL(path), { headers: { Range: `bytes=0-${textLimit - 1}` }, signal: ctl.signal })
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(t("请求失败（{status}）", { status: r.status })))))
      .then((b) => setText(decodeText(b)))
      .catch((e: Error) => e.name !== "AbortError" && setError(e.message));
    return () => ctl.abort();
  }, [path]);
  if (error) return <p className="preview-note">{error}</p>;
  if (text === null) return <p className="preview-note">{t("正在读取…")}</p>;
  return (
    <div className="preview-text">
      <pre>{text}</pre>
      {size > textLimit && <p className="preview-note">{t("文件较大，只显示了开头 1 MB。完整内容请下载。")}</p>}
    </div>
  );
}

// Preview 占满屏幕显示一个文件。同一目录里的图片可以左右切换（按钮、方向键、左右滑）。
export function Preview({ dir, file, images, onOpen, onClose }: { dir: string; file: PreviewFile; images: PreviewFile[]; onOpen: (name: string) => void; onClose: () => void }) {
  const kind = previewKind(file.name);
  const path = join(dir, file.name);
  const at = kind === "image" ? images.findIndex((x) => x.name === file.name) : -1;
  const prev = at > 0 ? images[at - 1] : null;
  const next = at >= 0 && at < images.length - 1 ? images[at + 1] : null;
  const touch = useRef<number | null>(null);
  const box = useRef<HTMLDialogElement>(null);

  // 模态对话框：焦点进到预览里、Tab 不会走到背后的页面，关掉后回到原来的地方
  useEffect(() => {
    const el = box.current;
    el?.showModal();
    return () => el?.close();
  }, []);

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "ArrowLeft" && prev) onOpen(prev.name);
      else if (e.key === "ArrowRight" && next) onOpen(next.name);
    };
    window.addEventListener("keydown", key);
    document.body.classList.add("no-scroll");
    return () => {
      window.removeEventListener("keydown", key);
      document.body.classList.remove("no-scroll");
    };
  }, [prev, next, onOpen, onClose]);

  // 预先把左右两张拿过来，切换时不用等。
  useEffect(() => {
    for (const f of [prev, next]) if (f) new Image().src = rawURL(join(dir, f.name));
  }, [dir, prev, next]);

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
      <header className="preview-bar glass">
        <button type="button" className="icon-btn" onClick={onClose} aria-label={t("关闭")} title={t("关闭")}>
          <X size={20} strokeWidth={1.9} aria-hidden />
        </button>
        <div className="preview-title">
          <strong className="ellipsis">{file.name}</strong>
          <span>
            {humanSize(file.size)}
            {at >= 0 && ` · ${at + 1} / ${images.length}`}
          </span>
        </div>
        {kind === "pdf" && (
          <a className="icon-btn" href={rawURL(path)} target="_blank" rel="noopener noreferrer" aria-label={t("在新标签页里打开")} title={t("在新标签页里打开")}>
            <ExternalLink size={18} strokeWidth={1.9} aria-hidden />
          </a>
        )}
        <a className="icon-btn" href={downloadURL(path)} download={file.name} aria-label={t("下载")} title={t("下载")}>
          <Download size={19} strokeWidth={1.9} aria-hidden />
        </a>
      </header>
      <div
        className="preview-stage"
        onTouchStart={(e) => (touch.current = e.touches[0].clientX)}
        onTouchEnd={(e) => {
          if (touch.current === null) return;
          const dx = e.changedTouches[0].clientX - touch.current;
          touch.current = null;
          if (dx > 60 && prev) onOpen(prev.name);
          else if (dx < -60 && next) onOpen(next.name);
        }}
      >
        {kind === "image" && <img key={path} className="preview-image" src={rawURL(path)} alt={file.name} decoding="async" />}
        {kind === "video" && <video key={path} className="preview-media" src={rawURL(path)} controls autoPlay playsInline preload="metadata" />}
        {kind === "audio" && (
          <div className="preview-audio glass">
            <strong className="ellipsis">{file.name.replace(/\.[^.]+$/, "")}</strong>
            <audio key={path} src={rawURL(path)} controls autoPlay preload="metadata" />
          </div>
        )}
        {kind === "text" && <TextView key={path} path={path} size={file.size} />}
        {kind === "pdf" && (
          <Suspense fallback={<p className="preview-note">{t("正在读取…")}</p>}>
            <PdfPreview key={path} url={rawURL(path)} />
          </Suspense>
        )}
        {prev && (
          <button type="button" className="preview-nav preview-prev glass" onClick={() => onOpen(prev.name)} aria-label={t("上一张")}>
            <ChevronLeft size={22} strokeWidth={2} aria-hidden />
          </button>
        )}
        {next && (
          <button type="button" className="preview-nav preview-next glass" onClick={() => onOpen(next.name)} aria-label={t("下一张")}>
            <ChevronRight size={22} strokeWidth={2} aria-hidden />
          </button>
        )}
      </div>
    </dialog>
  );
}
