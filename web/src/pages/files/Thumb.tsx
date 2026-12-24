import { useState } from "react";
import { FileArt } from "../../components/FileArt";

// Thumb 是一项前面的图：图片显示缩略图，别的画成文件夹或一张纸；缩略图加载失败时也画成纸。
export function Thumb({ entry, big }: { entry: { name: string; is_dir: boolean; thumb?: string }; big?: boolean }) {
  const [ok, setOk] = useState(true);
  return entry.thumb && ok ? <img src={entry.thumb} alt="" loading="lazy" decoding="async" onError={() => setOk(false)} /> : <FileArt name={entry.name} isDir={entry.is_dir} big={big} />;
}
