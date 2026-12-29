import { useCallback, useEffect, useRef, useState } from "react";
import { Viewer } from "../../components/Viewer";
import { Clip } from "../../components/VideoControls";
import { t } from "../../i18n";
import { assetURL, type PublishAsset } from "../../publication";

// 只在用户打开预览时读取这一份原文件。换页后立即释放引用。
function AssetStage({ item, url }: { item: PublishAsset; url: string }) {
  const frame = useRef<HTMLDivElement>(null);
  const [native, setNative] = useState(false);
  const [retry, setRetry] = useState<"file" | "worker" | null>(null);
  const [local, setLocal] = useState("");
  const [failed, setFailed] = useState(false);
  // 部分浏览器的媒体请求不经过 Service Worker。只在本机换一种读取方式，最多一次。
  const localError = useCallback(() => {
    if (retry || !item.file) {
      setFailed(true);
      return;
    }
    setLocal("");
    setRetry(native ? "worker" : "file");
    setNative(false);
  }, [retry, item.file, native]);
  const [zoom, setZoom] = useState(false);
  const movie = item.type.startsWith("video/");
  useEffect(() => {
    const file = item.file;
    if (!file) return;
    if (!movie) {
      const r = new FileReader();
      r.onload = () => setLocal(String(r.result));
      r.onerror = () => setFailed(true);
      r.readAsDataURL(file);
      return () => {
        r.onload = null;
        r.onerror = null;
        r.abort();
      };
    }
    // 优先通过当前窗口按需提供分片。部分 WebKit 能接受 File，却一直没有视频元数据。
    const sw = navigator.serviceWorker;
    const probe = document.createElement("video");
    try {
      if ((retry === "file" || (!retry && !sw?.controller)) && Reflect.set(probe, "srcObject", file) && Object.is(probe.srcObject, file)) {
        probe.srcObject = null;
        setNative(true);
        return;
      }
    } catch {
      /* 该浏览器的 srcObject 只支持媒体流。 */
    }
    // 当前窗口临时应答自己发起的媒体请求，不使用持久离线缓存。
    if (retry === "file" || !sw || !window.isSecureContext) {
      setFailed(true);
      return;
    }
    const id = crypto.randomUUID();
    const answer = (e: MessageEvent) => {
      if (e.source === sw.controller && e.data?.type === "creator-preview" && e.data.id === id) e.ports[0]?.postMessage(file);
    };
    sw.addEventListener("message", answer);
    const ready = () => {
      if (sw.controller) setLocal("/api/v1/local-preview/" + id);
    };
    sw.addEventListener("controllerchange", ready);
    ready();
    const timer = window.setTimeout(() => {
      if (!sw.controller) setFailed(true);
    }, 5000);
    return () => {
      window.clearTimeout(timer);
      sw.removeEventListener("controllerchange", ready);
      sw.removeEventListener("message", answer);
    };
  }, [item.file, movie, retry]);
  const source = item.file ? local : url;
  if (failed)
    return (
      <p className="preview-note" role="alert">
        {t("无法预览此素材，请检查格式或在本机查看。")}
      </p>
    );
  if (native) return <Clip key="file" className="preview-media" localFile={item.file} keys="dialog" onError={localError} />;
  if (!source) return <p className="preview-note">{t("正在读取…")}</p>;
  if (movie) return <Clip key="url" className="preview-media" src={source} keys="dialog" onError={localError} />;
  return (
    <div className="creator-photo" ref={frame} data-zoomed={zoom || undefined}>
      <button
        type="button"
        aria-label={zoom ? t("缩小图片") : t("放大图片")}
        aria-pressed={zoom}
        onClick={(e) => {
          const box = frame.current;
          if (!box) return;
          const bounds = box.getBoundingClientRect();
          const x = e.detail ? e.clientX - bounds.left : bounds.width / 2;
          const y = e.detail ? e.clientY - bounds.top : bounds.height / 2;
          setZoom(!zoom);
          requestAnimationFrame(() => box.scrollTo(zoom ? 0 : x, zoom ? 0 : y));
        }}
      >
        <img draggable={false} src={source} alt={item.name} onError={() => setFailed(true)} />
      </button>
    </div>
  );
}

export function MediaPreview({ items, index, move, close }: { items: PublishAsset[]; index: number; move: (at: number) => void; close: () => void }) {
  const item = items[index];
  if (!item) return null;
  const url = assetURL(item);
  return (
    <Viewer
      file={{ name: item.name, size: item.size, kind: null, url, download: url }}
      at={index}
      total={items.length}
      prev={index > 0 ? true : undefined}
      next={index + 1 < items.length ? true : undefined}
      onPrev={() => move(index - 1)}
      onNext={() => move(index + 1)}
      onClose={close}
    >
      <AssetStage key={index} item={item} url={url} />
    </Viewer>
  );
}
