import { useState } from "react";
import { iconOf } from "../../files";

// Thumb 是图标或缩略图；缩略图加载失败时退回图标。
export function Thumb({ entry, size }: { entry: { name: string; is_dir: boolean; thumb?: string }; size: number }) {
  const Icon = iconOf(entry.name, entry.is_dir);
  const [ok, setOk] = useState(true);
  return entry.thumb && ok ? <img src={entry.thumb} alt="" loading="lazy" decoding="async" onError={() => setOk(false)} /> : <Icon size={size} strokeWidth={1.6} aria-hidden />;
}
