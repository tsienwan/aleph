import { useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { Check, CircleCheck, Download, Ellipsis, FolderOpen, HardDriveDownload, ImageUp, LoaderCircle, PencilLine, Star, Trash2, X } from "lucide-react";
import type { ItemData } from "../api";
import { mains } from "../episodes";
import { downloadURL, filesLink, humanSize, mediaFile } from "../files";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { findSaved, offlineSupported, remove, save, useSaved } from "../offline";
import { Drop } from "./Drop";
import type { DropItem } from "./Drop";
import { ask, Sheet } from "./Sheet";

interface Props {
  data: ItemData;
  title: string;
  favorite: boolean;
  onFavorite: () => Promise<void>;
  onDone: () => Promise<void>;
  moving: boolean;
  onRename: () => void;
  onMeta: () => void;
  children: ReactNode;
}

// 文件交给浏览器下载。只在确实有多个文件时让人选，散图目录去文件页打开。
function Original({ data }: { data: ItemData }) {
  const [open, setOpen] = useState(false);
  const { dir, name, parts, is_dir } = data;
  const link = (id: string, row: boolean) => {
    const path = mediaFile(dir, name, id);
    const folder = is_dir && (!id || (data.kind === "comic" && !/\.(cbz|zip|azw3|mobi|pdf)$/i.test(id)));
    const label = folder ? t("打开文件夹") : t("下载原文件");
    const file = path.slice(path.lastIndexOf("/") + 1);
    const Icon = folder ? FolderOpen : Download;
    const body = <><Icon size={20} strokeWidth={1.8} aria-hidden /><span>{row ? id.replace(/^\^/, "") || name : label}</span></>;
    const props = { className: row ? "original-row" : "detail-tool", title: label, "aria-label": row ? label + " · " + file : label };
    return folder ? <Link key={id} to={filesLink(path)} {...props}>{body}</Link> :
      <a key={id} href={downloadURL(path)} download={file} {...props}>{body}</a>;
  };
  if (!is_dir || parts.length < 2) return link(parts[0]?.id ?? "", false);
  return (
    <>
      <button type="button" className="detail-tool" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Download size={20} strokeWidth={1.8} aria-hidden />
        <span>{t("下载原文件")}</span>
      </button>
      {open && <Sheet title={t("下载原文件")} sub={data.title} onClose={() => setOpen(false)}>
        <div className="card list original-list">{parts.map(p => link(p.id, true))}</div>
      </Sheet>}
    </>
  );
}

// 常用操作大小固定，整理资料和浏览器离线副本放在更多里。进度单独显示，数字增长时不挤动按钮。
export function TitleActions({ data, title, favorite, onFavorite, onDone, moving, onRename, onMeta, children }: Props) {
  const { kind, dir, name, parts, cover, finished } = data;
  useSaved();
  const s = findSaved(kind, dir, name);
  const [busy, setBusy] = useState<"fav" | "done" | null>(null);
  const run = async (which: "fav" | "done", act: () => Promise<void>) => {
    if (busy) return;
    setBusy(which);
    try { await act(); } finally { setBusy(null); }
  };
  const offline = kind === "video" ? t("离线观看") : t("离线阅读");
  const manage = async () => {
    if (s && s.state !== "failed") {
      const action = s.state === "saving" ? t("停止并删掉已存的部分") : t("从本机删掉");
      if (await ask(t("只移除此浏览器里的离线副本，原文件会保留。"), action, { danger: true })) await remove(s.key);
      return;
    }
    if (!await ask(t("将内容保存在此浏览器中，断网时可在 Aleph 打开。退出登录会清除离线副本。"), offline)) return;
    haptic("tap");
    void save({ kind, dir, name, title, cover, parts: mains(parts) });
  };
  const more: DropItem[] = [];
  if (parts.length && offlineSupported() && (!data.protected || s?.state === "done" || s?.state === "saving")) {
    if (s?.state === "done") more.push({ icon: Trash2, label: t("移除离线副本"), side: humanSize(s.bytes), act: manage });
    else if (s?.state === "saving") more.push({ icon: X, label: t("停止并删掉已存的部分"), act: manage });
    else more.push({ icon: HardDriveDownload, label: offline, act: manage });
  }
  if (!moving) more.push({ icon: PencilLine, label: kind === "comic" && data.title_revision ? t("修改书名") : t("改名"), line: more.length > 0, act: onRename });
  if (data.info) more.push({ icon: ImageUp, label: t("换封面和简介"), act: onMeta });
  return (
    <>
      <div className="detail-acts">
        {children}
        <div className="detail-tools">
          <button type="button" className="detail-tool detail-fav" aria-pressed={favorite} disabled={!!busy} onClick={() => run("fav", onFavorite)}>
            <Star size={20} strokeWidth={1.8} fill={favorite ? "currentColor" : "none"} aria-hidden />
            <span>{favorite ? t("已收藏") : t("收藏")}</span>
          </button>
          <Original data={data} />
          {parts.length > 0 && (
            <button type="button" className="detail-tool detail-done" aria-pressed={finished} disabled={!!busy} onClick={() => run("done", onDone)}>
              <CircleCheck size={20} strokeWidth={finished ? 2.5 : 1.8} aria-hidden />
              <span>{finished ? t("已看完") : t("标成看完")}</span>
            </button>
          )}
          {more.length > 0 && (
            <Drop label={t("更多")} className="detail-tool" items={more}>
              <Ellipsis size={20} strokeWidth={2.2} aria-hidden />
              <span>{t("更多")}</span>
            </Drop>
          )}
        </div>
      </div>
      {moving && <p className="detail-where" role="status">{t("正在改…")}</p>}
      {s && (
        <div className="detail-offline">
          {s.state === "saving" ? <>
            <LoaderCircle size={15} className="spin" aria-hidden />
            <span>{offline} · {kind === "comic" && s.total > 0 && t("{done} / {total} 页", { done: s.done, total: s.total }) + " · "}{humanSize(s.bytes)}</span>
            <button type="button" aria-label={t("停止并删掉已存的部分")} onClick={manage}><X size={16} aria-hidden /></button>
          </> : s.state === "failed" ? (
            <button type="button" onClick={manage}>{t("没存完，再试一次")}</button>
          ) : <><Check size={15} aria-hidden />{t("离线可用")} · {humanSize(s.bytes)}</>}
        </div>
      )}
    </>
  );
}
