import { downloadURL, join, previewKind, rawURL } from "../files";
import { Viewer } from "./Viewer";

export interface PreviewFile {
  name: string;
  size: number;
}

// Preview 显示 Lumibox 里的一个文件。同一目录里的图片可以左右切换。
export function Preview({ dir, file, images, onOpen, onClose }: { dir: string; file: PreviewFile; images: PreviewFile[]; onOpen: (name: string) => void; onClose: () => void }) {
  const kind = previewKind(file.name);
  const path = join(dir, file.name);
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
