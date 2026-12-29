import { File as FileIcon, FileArchive, FileText, Film, Folder, Image, Music } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { day } from "./i18n";

// 文件页、搜索页、预览共用的小工具。

// 能在 Aleph 里直接预览的类型。
export type PreviewKind = "image" | "video" | "audio" | "text" | "pdf";

const kinds: [RegExp, PreviewKind][] = [
  [/\.(jpe?g|png|webp|gif|avif|bmp)$/i, "image"],
  [/\.(mp4|webm|m4v|mov|mkv|avi|flv|wmv)$/i, "video"],
  [/\.(mp3|flac|m4a|aac|ogg|oga|wav|opus)$/i, "audio"],
  [/\.(txt|md|log|csv|json|ya?ml|toml|ini|conf|srt|ass|vtt|xml|sh|py|go|js|ts|css|nfo)$/i, "text"],
  [/\.pdf$/i, "pdf"],
];

export const previewKind = (name: string): PreviewKind | null => kinds.find(([re]) => re.test(name))?.[1] ?? null;

const icons: [RegExp, LucideIcon][] = [
  [/\.(mp4|mkv|webm|mov|m4v|avi|ts|flv|wmv)$/i, Film],
  [/\.(jpe?g|png|webp|gif|avif|bmp|svg|heic)$/i, Image],
  [/\.(mp3|flac|m4a|aac|ogg|wav|opus)$/i, Music],
  [/\.(zip|rar|7z|tar|gz|bz2|xz|cbz|cbr)$/i, FileArchive],
  [/\.(txt|md|pdf|epub|azw3|mobi|docx?|xlsx?|pptx?|csv|json)$/i, FileText],
];

export function iconOf(name: string, isDir: boolean): LucideIcon {
  if (isDir) return Folder;
  return icons.find(([re]) => re.test(name))?.[1] ?? FileIcon;
}

export function humanSize(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${i === 0 ? n : n.toFixed(1)} ${units[i]}`;
}

// Lumibox 的修改时间有的是秒、有的是毫秒。
export const dateOf = (mtime: number) => day(mtime < 1e11 ? mtime : mtime / 1000);

export const join = (dir: string, name: string) => (dir === "/" ? `/${name}` : `${dir}/${name}`);
// 和系列文件夹并排的文件用 ^ 标识，季目录里的文件保留相对路径。
export function mediaFile(dir: string, name: string, part: string): string {
  if (part.startsWith("^")) return join(dir, part.slice(1));
  const base = join(dir, name);
  return part ? join(base, part) : base;
}

export const filesLink = (p: string, open?: string) => `/files?path=${encodeURIComponent(p)}${open ? `&open=${encodeURIComponent(open)}` : ""}`;
export const downloadURL = (p: string) => `/api/v1/files/download?path=${encodeURIComponent(p)}`;
export const rawURL = (p: string) => `/api/v1/files/raw?path=${encodeURIComponent(p)}`;

// decodeText 认出文本的编码：带 BOM 的按 BOM，其余先当 UTF-8，不是的话当 GB18030（简体中文的旧文本大多是它）。
export function decodeText(buf: ArrayBuffer): string {
  const b = new Uint8Array(buf);
  if (b[0] === 0xff && b[1] === 0xfe)
    return new TextDecoder("utf-16le").decode(buf);
  if (b[0] === 0xfe && b[1] === 0xff)
    return new TextDecoder("utf-16be").decode(buf);
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(buf);
  } catch {
    return new TextDecoder("gb18030").decode(buf);
  }
}

// pageURL 给出一个网页文件在框里运行的地址（internal/server/page.go）；tab 是在新标签页里看。
export const pageURL = (url: string, net: boolean, tab = false) => `${url}${url.includes("?") ? "&" : "?"}page=${tab ? "tab" : 1}${net ? "&net=1" : ""}`;
