import { get, send } from "../../api";
import type { CreatorAccount } from "../../creatorSites";
import { platformName, videoPlatform, type Draft } from "../../draft";
import { join } from "../../files";
import { t } from "../../i18n";
import type { CreatorDrive, PublishAsset } from "../../publication";
import { uploadOne } from "../files/upload";
import { accountFolder, existingName, nameKey, nextName, resourceKind, safePart } from "./archiveNames";
import { listPath, type DriveEntry, type DriveListing } from "./creatorMedia";

export function versionStamp(date: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    date.getFullYear() +
    "-" +
    pad(date.getMonth() + 1) +
    "-" +
    pad(date.getDate()) +
    " " +
    [date.getHours(), date.getMinutes(), date.getSeconds()].map(pad).join("-")
  );
}

export function planArchive(
  draft: Draft,
  target: CreatorAccount | undefined,
  caption: string,
  project: string,
  stamp: string,
  publish: PublishAsset[],
  extra: PublishAsset[],
  shared: boolean,
) {
  const kind = { image: t("图片"), video: t("视频"), audio: t("音频"), document: t("文档"), other: t("其他") };
  const common = "01 " + t("共用素材");
  const version = [
    "02 " + t("平台版本"),
    safePart(platformName(draft.platform)) || draft.platform.split(":")[0],
    target && accountFolder(target.alias, target.id),
    stamp,
  ]
    .filter(Boolean)
    .join("/");
  const assets = [...publish, ...extra].map((asset, i) => {
    const folder = kind[resourceKind(asset.type, asset.name)];
    return { asset, dir: join(shared || i >= publish.length ? common : version, folder), used: i < publish.length };
  });
  const docs = [{ name: t("发布文案") + ".txt", text: [draft.title.trim(), caption.trim()].filter(Boolean).join("\n\n") }];
  if (videoPlatform(draft.platform) && draft.body.trim()) docs.push({ name: t("视频脚本") + ".txt", text: draft.body });
  return { project: safePart(project), version, assets, docs: docs.filter((d) => d.text), common };
}
type Plan = ReturnType<typeof planArchive>;
export type ArchiveAttempt = {
  drive?: string;
  completed: Map<PublishAsset, string>;
  version?: { key: string; path: string; assets: PublishAsset[]; docs: Map<string, string> };
};

// 只在本次归档内记住已经写好的文件。网络中断后重试不会覆盖同名素材。
// 最后写入清单，按发布顺序保留相对位置，不把本机路径、网盘源路径或登录信息写入文档。
export async function saveArchive(
  drive: CreatorDrive,
  draft: Draft,
  root: string,
  plan: Plan,
  attempt: ArchiveAttempt,
  signal: AbortSignal,
  progress: (name: string, at: number, total: number) => void,
) {
  if (!root || !plan.project) throw new Error(t("请选择归档目录并填写作品名称。"));
  if (plan.assets.some(({ asset }) => asset.cloud && asset.cloud.drive !== drive.id)) throw new Error(t("网盘、目录或素材有变化，请重新选择。"));
  if (attempt.drive !== drive.id) {
    attempt.completed.clear();
    attempt.version = undefined;
    attempt.drive = drive.id;
  }
  const entries = new Map<string, Map<string, Pick<DriveEntry, "is_dir" | "size" | "mtime">>>();
  const query = "?" + new URLSearchParams({ drive: drive.id });
  const changed = () => {
    // 回执丢失时不能仅凭同名或大小认领文档。下次另建版本，保留旧内容供核对。
    attempt.version = undefined;
    return new Error(t("网盘、目录或素材有变化，请重新选择。"));
  };
  const read = async (dir: string) => {
    const listing = await get<DriveListing>(listPath(drive, dir), signal);
    if (listing.state !== "ok" || listing.path !== dir || !listing.write) throw changed();
    const contents = new Map(listing.items.map((i) => [i.name, i]));
    entries.set(dir, contents);
    return contents;
  };
  const ensure = async (parent: string, sub: string, reserve = false) => {
    for (const requested of sub.split("/")) {
      const contents = entries.get(parent) ?? (await read(parent));
      const match = reserve ? undefined : existingName(requested, contents.keys());
      if (match === null) throw changed();
      const part = reserve ? nextName(requested, new Set([...contents.keys()].map(nameKey))) : (match ?? requested);
      const child = join(parent, part);
      if (match === undefined) {
        await send("POST", "/files/mkdir" + query, { path: parent, name: part }, signal);
        contents.set(part, { is_dir: true, size: 0, mtime: 0 });
        entries.set(child, new Map());
      } else if (!contents.get(part)?.is_dir) throw changed();
      parent = child;
    }
    return parent;
  };
  const names = new Map<string, Set<string>>();
  const total = plan.assets.length + plan.docs.length + Number(!!plan.assets.length);
  let done = 0;
  progress(plan.project, 0, total);
  const base = await ensure(root, plan.project);
  const split = plan.version.lastIndexOf("/");
  const parent = await ensure(base, plan.version.slice(0, split));
  const key = JSON.stringify([drive.id, draft.id, draft.ver, parent, plan.version, plan.docs, plan.assets.map((a) => [a.dir, a.used])]);
  const previous = attempt.version;
  // 仅本弹窗为同一份内容成功创建过的版本目录可续传。其他同名目录一律另取编号。
  const canResume = async () => {
    if (!previous || previous.key !== key || plan.assets.some(({ asset }, i) => asset !== previous.assets[i])) return false;
    const oldName = previous.path.slice(parent.length + 1);
    if (!(entries.get(parent) ?? (await read(parent))).get(oldName)?.is_dir) return false;
    const folder = await read(previous.path);
    const documents = plan.docs.map((d) => d.name);
    if (plan.assets.length) documents.push(t("素材清单") + ".txt");
    return documents.every((name) => {
      const existing = existingName(name, folder.keys());
      if (existing === undefined) return true;
      const content = previous.docs.get(name);
      const entry = folder.get(name);
      return existing === name && content !== undefined && entry && !entry.is_dir && entry.size === new Blob([content + "\n"]).size;
    });
  };
  if (!(await canResume())) {
    const path = await ensure(parent, plan.version.slice(split + 1), true);
    attempt.version = { key, path, assets: plan.assets.map((a) => a.asset), docs: new Map() };
  }
  const { path: version, docs: written } = attempt.version!;
  const completed = attempt.completed;
  const included: string[] = [];
  const other: string[] = [];
  for (const { asset, dir, used } of plan.assets) {
    signal.throwIfAborted();
    progress(asset.name, done, total);
    const dst = dir.startsWith(plan.version + "/") ? await ensure(version, dir.slice(plan.version.length + 1)) : await ensure(base, dir);
    const actual = dst.slice(base.length + 1);
    const saved = completed.get(asset);
    const existing = entries.get(dst) ?? (await read(dst));
    let relative = "";
    const previous = saved && saved.slice(0, saved.lastIndexOf("/")) === dst ? existing.get(saved.slice(saved.lastIndexOf("/") + 1)) : undefined;
    if (saved && previous && !previous.is_dir && previous.size === asset.size) {
      relative = saved.slice(base.length + 1);
    } else if (asset.cloud?.path === join(dst, asset.name)) {
      const src = existing.get(asset.name);
      if (!src || src.is_dir || src.size !== asset.size || src.mtime !== asset.cloud.mtime) throw changed();
      relative = join(actual, asset.name);
    } else {
      const taken = names.get(dst) ?? new Set([...existing.keys()].map(nameKey));
      names.set(dst, taken);
      const name = nextName(asset.name, taken);
      if (asset.file) {
        const file = name === asset.file.name ? asset.file : new File([asset.file], name, { type: asset.type });
        await uploadOne(dst, file, (f) => progress(name, done + Math.min(0.99, f), total), drive.id, signal);
      } else {
        await send(
          "POST",
          "/drafts/" + encodeURIComponent(draft.id) + "/archive",
          {
            confirm: true,
            ver: draft.ver,
            drive: drive.id,
            dir: dst,
            name,
            source: asset.id,
            cloud: asset.cloud,
            size: asset.size,
            type: asset.type,
          },
          signal,
        );
      }
      existing.set(name, { is_dir: false, size: asset.size, mtime: 0 });
      completed.set(asset, join(dst, name));
      relative = join(actual, name);
    }
    (used ? included : other).push(relative);
    done++;
  }
  const docs = [...plan.docs];
  if (plan.assets.length) {
    const list = [
      included.length ? [t("发布素材"), ...included.map((name, i) => i + 1 + ". " + name)].join("\n") : "",
      other.length ? [t("参考资料"), ...other].join("\n") : "",
    ];
    docs.push({ name: t("素材清单") + ".txt", text: list.filter(Boolean).join("\n\n") });
  }
  const folder = entries.get(version) ?? (await read(version));
  for (const { name, text } of docs) {
    progress(name, done, total);
    const file = new File([text + "\n"], name, { type: "text/plain" });
    const existing = existingName(name, folder.keys());
    if (existing === undefined) {
      await uploadOne(version, file, () => {}, drive.id, signal);
      written.set(name, text);
    } else if (existing !== name || written.get(name) !== text || folder.get(name)?.is_dir || folder.get(name)?.size !== file.size) throw changed();
    done++;
  }
  return base;
}
