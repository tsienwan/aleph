import { useEffect, useState } from "react";
import { Navigate } from "react-router-dom";
import { downloadURL, join, previewKind, rawURL } from "../files";
import { isTransportStream } from "../compatibility";
import { t } from "../i18n";
import { watchPath } from "../player";
import { Sheet } from "./Sheet";
import { Viewer } from "./Viewer";

export interface PreviewFile {
  name: string;
  size: number;
  playback_key?: string;
}

// Preview 显示 Lumibox 里的一个文件。同一目录里的图片可以左右切换。
export function Preview({ dir, file, images, onOpen, onClose }: { dir: string; file: PreviewFile; images: PreviewFile[]; onOpen: (name: string) => void; onClose: () => void }) {
  const kind = previewKind(file.name);
  const path = join(dir, file.name);
  const ts = /\.ts$/i.test(file.name);
  const [transport, setTransport] = useState<{ path: string; video: boolean } | null>(null);
  useEffect(() => {
    if (!ts) return;
    const ctl = new AbortController();
    const { signal } = ctl;
    // .ts 也可能是 TypeScript 源码。只看开头；即使网盘忽略 Range 也不能把整部片读进内存。
    const check = async () => {
      const res = await fetch(rawURL(path), { signal, headers: { Range: "bytes=0-1023" } });
      if (!res.ok || !res.body) return false;
      const reader = res.body.getReader();
      const head = new Uint8Array(1024);
      let at = 0;
      try {
        while (at < head.length) {
          const { value, done } = await reader.read();
          if (done) break;
          head.set(value.subarray(0, head.length - at), at);
          at += value.length;
        }
        return isTransportStream(head.subarray(0, at));
      } finally {
        void reader.cancel().catch(() => {});
      }
    };
    check().catch(() => false).then((video) => {
      if (!signal.aborted) setTransport({ path, video });
    });
    return () => ctl.abort();
  }, [path, ts]);
  if (ts && transport?.path !== path) return (
    <Sheet title={file.name} onClose={onClose} quiet>
      <p className="dim" role="status">{t("正在读取…")}</p>
    </Sheet>
  );
  if (kind === "video" || (ts && transport?.video))
    return <Navigate replace to={watchPath({ kind: "file", dir, name: file.name, part: "", playback_key: file.playback_key })} />;
  const at = kind === "image" ? images.findIndex((x) => x.name === file.name) : -1;
  const prev = at > 0 ? images[at - 1] : null;
  const next = at >= 0 && at < images.length - 1 ? images[at + 1] : null;
  return (
    <Viewer
      file={{ name: file.name, size: file.size, kind, url: rawURL(path), download: downloadURL(path) }}
      prev={prev ? rawURL(join(dir, prev.name)) : undefined}
      next={next ? rawURL(join(dir, next.name)) : undefined}
      at={at}
      total={at >= 0 ? images.length : undefined}
      onPrev={() => prev && onOpen(prev.name)}
      onNext={() => next && onOpen(next.name)}
      onClose={onClose}
    />
  );
}
