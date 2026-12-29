import { join } from "../../files";
import type { CreatorDrive, PublishAsset } from "../../publication";

const types = new Map([
  ["jpeg", "image/jpeg"],
  ["jpg", "image/jpeg"],
  ["png", "image/png"],
  ["webp", "image/webp"],
  ["mp4", "video/mp4"],
  ["mov", "video/quicktime"],
]);
export const supported = [...new Set(types.values())];
export const video = (a: PublishAsset) => a.type.startsWith("video/");
export function valid(items: PublishAsset[]) {
  return (
    items.length <= 9 &&
    !items.some((a) => a.size <= 0 || !supported.includes(a.type) || (video(a) ? items.length !== 1 || a.size > 512 * 2 ** 20 : a.size > 20 * 2 ** 20))
  );
}

export interface DriveEntry {
  name: string;
  size: number;
  mtime: number;
  is_dir: boolean;
  thumb?: string;
}
export interface DriveListing {
  items: DriveEntry[];
  path: string;
  state: string;
  write: boolean;
}
export const listPath = (drive: CreatorDrive, path: string) => "/files?" + new URLSearchParams({ path, drive: drive.id });
export function fromDrive(drive: CreatorDrive, dir: string, e: DriveEntry): PublishAsset {
  const ext = e.name.split(".").at(-1)?.toLowerCase() ?? "";
  return {
    id: "",
    name: e.name,
    size: e.size,
    type: types.get(ext) ?? "",
    thumb: e.thumb ? e.thumb + "&" + new URLSearchParams({ drive: drive.id }) : undefined,
    cloud: { drive: drive.id, path: join(dir, e.name), mtime: e.mtime },
  };
}
export function fromDevice(file: File): PublishAsset {
  const generic = !file.type || file.type === "application/octet-stream" || file.type === "binary/octet-stream";
  const type = generic ? types.get(file.name.split(".").at(-1)?.toLowerCase() ?? "") || file.type : file.type;
  // 有些系统文件选择器只提供扩展名。预览和最终上传必须使用同一个类型。
  const source = file.type === type ? file : new File([file], file.name, { type, lastModified: file.lastModified });
  return { id: "", name: file.name, size: file.size, type, file: source };
}
