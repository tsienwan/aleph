import { useCallback, useEffect, useRef, useState } from "react";
import type { ChangeEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { ChevronRight, CloudDownload, Download, Ellipsis, Folder, FolderPlus, LayoutGrid, List, TriangleAlert, Upload, X } from "lucide-react";
import { noBox, send, useBoot, useGet } from "../api";
import { FilePick } from "../components/FilePick";
import { Preview } from "../components/Preview";
import { Empty, Page } from "../components/ui";
import { dateOf, downloadURL, filesLink, humanSize, join, previewKind } from "../files";
import { askText, toast } from "../components/Sheet";
import { t, tError } from "../i18n";
import { useHunch, useKept } from "../keep";
import { ItemSheet } from "./files/ItemSheet";
import { Thumb } from "./files/Thumb";

interface Entry {
  name: string;
  size: number;
  mtime: number;
  is_dir: boolean;
  thumb?: string;
}

interface FilesData {
  state: "ok" | "disconnected";
  path: string;
  root: string;
  write: boolean;
  items: Entry[];
}

// 一个正在上传（或已经传完、失败）的文件。
interface Job {
  id: number;
  name: string;
  done: number; // 0 到 1
  error?: string;
}

type View = "auto" | "grid" | "list";
const viewKey = "aleph.files.view";

// uploadOne 上传一个文件。用 XMLHttpRequest 是因为它能报告进度。
function uploadOne(dir: string, file: File, onProgress: (f: number) => void): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("PUT", `/api/v1/files/upload?dir=${encodeURIComponent(dir)}&name=${encodeURIComponent(file.name)}`);
    xhr.setRequestHeader("Content-Type", "application/octet-stream");
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) return resolve();
      let err: { code?: string; message?: string } | undefined;
      try {
        err = JSON.parse(xhr.responseText).error;
      } catch {
        // 不是 JSON 就用下面的通用说明
      }
      reject(new Error(tError(err?.code ?? "", err?.message ?? t("请求失败（{status}）", { status: xhr.status }))));
    };
    xhr.onerror = () => reject(new Error(t("上传中断了，检查一下网络。")));
    xhr.send(file);
  });
}

// Item 是一项：文件夹点进去；能预览的打开预览；其余直接下载。
function Item({ dir, entry, grid, onOpen }: { dir: string; entry: Entry; grid: boolean; onOpen: (name: string) => void }) {
  const full = join(dir, entry.name);
  const cls = grid ? "tile" : "file-row";
  const body = grid ? (
    <>
      <span className={entry.is_dir ? "tile-art tile-dir" : entry.thumb ? "tile-art tile-photo" : "tile-art"}>
        <Thumb entry={entry} size={30} />
      </span>
      <span className="tile-name ellipsis">{entry.name}</span>
    </>
  ) : (
    <>
      <span className={entry.is_dir ? "file-icon file-icon-dir" : "file-icon"}>
        <Thumb entry={entry} size={20} />
      </span>
      <span className="file-text">
        <strong className="ellipsis">{entry.name}</strong>
        <span>
          {entry.is_dir ? t("文件夹") : humanSize(entry.size)}
          {entry.mtime > 0 && ` · ${dateOf(entry.mtime)}`}
        </span>
      </span>
    </>
  );
  if (entry.is_dir) {
    return (
      <Link to={filesLink(full)} className={cls}>
        {body}
        {!grid && <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />}
      </Link>
    );
  }
  if (previewKind(entry.name)) {
    return (
      <button type="button" className={cls} onClick={() => onOpen(entry.name)} title={entry.name}>
        {body}
      </button>
    );
  }
  return (
    <a href={downloadURL(full)} download={entry.name} className={cls} title={t("下载 {name}", { name: entry.name })}>
      {body}
      {!grid && <Download className="file-tail" size={18} strokeWidth={1.8} aria-hidden />}
    </a>
  );
}

// Row 是一项加上右边的“更多”按钮（能写的时候才有）。
function Row({ onMore, ...p }: Parameters<typeof Item>[0] & { onMore?: () => void }) {
  if (!onMore) return <Item {...p} />;
  const label = t("“{name}”的更多操作", { name: p.entry.name });
  return (
    <div className={p.grid ? "tile-item" : "file-item"}>
      <Item {...p} />
      <button type="button" className="icon-btn item-more" onClick={onMore} aria-label={label} title={t("更多")} aria-haspopup="dialog">
        <Ellipsis size={18} strokeWidth={2} aria-hidden />
      </button>
    </div>
  );
}

export default function Files() {
  const [params, setParams] = useSearchParams();
  const asked = params.get("path") ?? "";
  const open = params.get("open");
  const [rev, setRev] = useState(0);
  const { boot } = useBoot();
  const { data, error } = useGet<FilesData>(asked ? `/files?path=${encodeURIComponent(asked)}` : "/files", rev);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [view, setView] = useState<View>(() => (localStorage.getItem(viewKey) as View) || "auto");
  const [more, setMore] = useState<Entry | null>(null);
  const uploading = jobs.some((j) => !j.error && j.done < 1);
  const failed = jobs.filter((j) => j.error).length;
  const nextId = useRef(1);

  const dir = data?.path ?? asked ?? "/";
  // 面包屑从令牌限定的目录开始，上面的目录本来也进不去。
  const [was, setRoot] = useKept<string | null>("files.root", null);
  const root = data?.root ?? was ?? "/";
  const placed = !!data || !!error || was !== null; // 知道从哪个目录开始了，再写面包屑
  useEffect(() => {
    if (data?.root) setRoot(data.root);
  }, [data, setRoot]);
  const write = useHunch("aleph.hunch.write", data?.state === "ok" ? data.write : undefined, true); // 换一个文件夹时先照上一个的，按钮不会一闪一闪
  const rest = dir.startsWith(root) ? dir.slice(root.length).split("/").filter(Boolean) : [];
  const crumbs = rest.map((name, i) => ({ name, path: join(root === "/" ? "" : root, rest.slice(0, i + 1).join("/")).replace(/^\/\//, "/") }));

  const items = data?.items ?? [];
  const files = items.filter((e) => !e.is_dir);
  const images = files.filter((e) => previewKind(e.name) === "image");
  // 自动：一半以上是图片的目录（比如相册）用网格，其余用列表。
  const grid = view === "grid" || (view === "auto" && images.length >= 4 && images.length * 2 >= files.length);
  const opened = open ? files.find((e) => e.name === open) : undefined;

  // 预览的状态放在地址里：手机上按返回键就是关掉预览。已经在预览时换一张用 replace，不在历史里堆一长串。
  const openFile = useCallback(
    (name: string) => {
      const n = new URLSearchParams(params);
      const already = n.has("open");
      n.set("open", name);
      setParams(n, { replace: already });
    },
    [params, setParams],
  );
  const closeFile = useCallback(() => {
    const n = new URLSearchParams(params);
    n.delete("open");
    setParams(n, { replace: true });
  }, [params, setParams]);

  const toggleView = () => {
    const v: View = grid ? "list" : "grid";
    localStorage.setItem(viewKey, v);
    setView(v);
  };

  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const chosen = Array.from(e.target.files ?? []);
    e.target.value = "";
    const batch = chosen.map((f) => ({ id: nextId.current++, name: f.name, done: 0 }));
    setJobs((j) => [...batch, ...j.filter((x) => x.done < 1 || x.error)]);
    const patch = (id: number, p: Partial<Job>) => setJobs((j) => j.map((x) => (x.id === id ? { ...x, ...p } : x)));
    // 一个一个传：手机上同时传几个大文件反而更慢，也更容易断。
    for (const [i, f] of chosen.entries()) {
      try {
        await uploadOne(dir, f, (done) => patch(batch[i].id, { done: Math.min(done, 0.99) }));
        patch(batch[i].id, { done: 1 });
      } catch (err) {
        patch(batch[i].id, { error: (err as Error).message });
      }
    }
    setRev((n) => n + 1);
  };

  const mkdir = async () => {
    const name = await askText(t("新文件夹的名字"), t("新建"));
    if (!name) return;
    try {
      await send("POST", "/files/mkdir", { path: dir, name });
      setRev((n) => n + 1);
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  if (!data && !error && !boot) return <Page title={t("文件")}>{null}</Page>; // 连没连还不知道，先不画按钮
  if (data ? data.state === "disconnected" : boot?.demo || noBox(boot)) {
    return (
      <Page title={t("文件")}>
        <Empty icon={Folder} title={t("还没有连接 Lumibox")} hint={t("在设置里填上 Lumibox 的地址和一个 API 令牌，就能在这里浏览、上传和下载文件。")} />
      </Page>
    );
  }
  const ViewIcon = grid ? List : LayoutGrid;
  const viewLabel = grid ? t("列表显示") : t("网格显示");
  return (
    <Page
      title={t("文件")}
      action={
        write && (
          <FilePick className="pill-btn pill-main" label={t("上传")} onPick={pick}>
            <Upload size={17} strokeWidth={2.2} aria-hidden />
            {t("上传")}
          </FilePick>
        )
      }
    >
      <div className="files-bar">
        <nav className="crumbs" aria-label={t("所在的目录")}>
          {placed && <Link to={filesLink(root)}>{root === "/" ? t("全部文件") : root.split("/").pop()}</Link>}
          {placed && crumbs.map((c) => (
            <span key={c.path} className="crumb">
              <ChevronRight size={14} strokeWidth={1.8} aria-hidden />
              <Link to={filesLink(c.path)}>{c.name}</Link>
            </span>
          ))}
        </nav>
        <div className="tool-set">
          <button type="button" className="ib" onClick={toggleView} aria-label={viewLabel} title={viewLabel}>
            <ViewIcon size={20} strokeWidth={1.8} aria-hidden />
          </button>
          <Link to="/downloads" className="ib" aria-label={t("下载任务")} title={t("下载任务")}>
            <CloudDownload size={20} strokeWidth={1.8} aria-hidden />
          </Link>
          {write && (
            <button type="button" className="ib" onClick={mkdir} aria-label={t("新建文件夹")} title={t("新建文件夹")}>
              <FolderPlus size={20} strokeWidth={1.8} aria-hidden />
            </button>
          )}
        </div>
      </div>

      {error && (
        <div className="card card-note card-note-icon alert" role="alert">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>{error}</span>
        </div>
      )}

      {data && items.length === 0 && <div className="card card-note">{data.write ? t("这个文件夹是空的。点右上角的上传按钮放点东西进来。") : t("这个文件夹是空的。")}</div>}
      {data && items.length > 0 && grid && (
        <div className="tile-grid">
          {items.map((e) => (
            <Row key={e.name} dir={dir} entry={e} grid onOpen={openFile} onMore={data.write ? () => setMore(e) : undefined} />
          ))}
        </div>
      )}
      {data && items.length > 0 && !grid && (
        <div className="card list">
          {items.map((e) => (
            <Row key={e.name} dir={dir} entry={e} grid={false} onOpen={openFile} onMore={data.write ? () => setMore(e) : undefined} />
          ))}
        </div>
      )}
      {data && !data.write && <p className="note">{t("现在的令牌是只读的，所以不能上传、改名和删除。要的话，在 Lumibox 里换一个能写的令牌。")}</p>}

      {jobs.length > 0 && (
        <div className="card list uploads-dock">
          <div className="uploads-head">
            <strong>{uploading ? t("正在上传") : failed ? t("{n} 个没有传上去", { n: failed }) : t("上传完了")}</strong>
            {!uploading && (
              <button type="button" className="icon-btn" onClick={() => setJobs([])} aria-label={t("关闭")} title={t("关闭")}>
                <X size={18} aria-hidden />
              </button>
            )}
          </div>
          {jobs.map((j) => (
            <div key={j.id} className="upload-row">
              <span className="file-text">
                <strong className="ellipsis">{j.name}</strong>
                <span className={j.error ? "upload-error" : undefined}>{j.error ?? (j.done >= 1 ? t("已上传") : t("正在上传 {percent}%", { percent: Math.round(j.done * 100) }))}</span>
              </span>
              {!j.error && j.done < 1 && <progress value={j.done} max={1} aria-label={t("上传进度")} />}
            </div>
          ))}
        </div>
      )}
      {more && (
        <ItemSheet
          dir={dir}
          entry={more}
          onClose={() => setMore(null)}
          onDone={() => {
            setMore(null);
            setRev((n) => n + 1);
          }}
        />
      )}
      {opened && <Preview dir={dir} file={opened} images={images} onOpen={openFile} onClose={closeFile} />}
    </Page>
  );
}
