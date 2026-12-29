import { useCallback, useEffect, useRef, useState } from "react";
import type { ChangeEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import {
  ChevronRight,
  CloudDownload,
  Download,
  Eye,
  EyeOff,
  Folder,
  FolderPlus,
  LockKeyhole,
  LayoutGrid,
  List,
  PencilLine,
  Trash2,
  TriangleAlert,
  Upload,
  X,
} from "lucide-react";
import { noBox, send, useBoot, useGet } from "../api";
import { DropMenu } from "../components/Drop";
import { FileArt } from "../components/FileArt";
import { FilePick } from "../components/FilePick";
import { Preview } from "../components/Preview";
import { Empty, Page } from "../components/ui";
import { dateOf, downloadURL, filesLink, humanSize, join, mediaFile, previewKind } from "../files";
import { askText, toast } from "../components/Sheet";
import { t } from "../i18n";
import { uploadOne } from "./files/upload";
import { forget, useHunch, useKept } from "../keep";
import { announceFolderChange } from "../net";
import { ItemSheet } from "./files/ItemSheet";
import { FolderVerification, HiddenFolders, PrivateGate, usePrivateIdle } from "./files/FolderPrivacy";
import type { FolderProof } from "./files/FolderPrivacy";
import { forgetFileProgress, usePlayer } from "../player";
import { FileEntries } from "./files/FileEntries";
import { Thumb } from "./files/Thumb";

interface Entry {
  name: string;
  size: number;
  mtime: number;
  is_dir: boolean;
  hidden?: boolean;
  thumb?: string;
  playback_key?: string;
}

interface FilesData {
  state: "ok" | "disconnected";
  path: string;
  root: string;
  write: boolean;
  read_only: boolean; // 令牌本身是只读的；不是的话，只是这一个目录不能写
  private_seconds?: number;
  private_ms?: number;
  hidden_ms?: number;
  hidden_seconds?: number;
  hidden?: boolean;
  vault?: boolean;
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

// Item 是一项：文件夹点进去；能预览的打开预览；其余直接下载。
// 列表里电脑上时间和大小各占一栏，手机上写在名字下面。
function Item({
  dir,
  entry,
  grid,
  index,
  on,
  onOpen,
}: {
  dir: string;
  entry: Entry;
  grid: boolean;
  index: number;
  on: boolean;
  onOpen: (name: string) => void;
}) {
  const full = join(dir, entry.name);
  const attrs = {
    className: grid ? "tile" : "file-row",
    "data-file-index": index,
    "aria-haspopup": "menu" as const,
    "aria-expanded": on,
    "aria-keyshortcuts": "Shift+F10",
  };
  const size = entry.is_dir ? "" : humanSize(entry.size);
  const when = entry.mtime > 0 ? dateOf(entry.mtime) : "";
  const badge = entry.hidden && (
    <span className="file-hidden-badge" role="img" aria-label={t("已隐藏的文件夹")}>
      <EyeOff size={14} strokeWidth={2} aria-hidden />
    </span>
  );
  const body = grid ? (
    <>
      <span className="tile-art">
        <Thumb entry={entry} big />
        {badge}
      </span>
      <span className="tile-name">{entry.name}</span>
      {size && <span className="tile-size">{size}</span>}
    </>
  ) : (
    <>
      <span className="file-art">
        <Thumb entry={entry} />
        {badge}
      </span>
      <span className="file-text">
        <strong className="ellipsis">{entry.name}</strong>
        <span className="file-sub">{[size || t("文件夹"), when].filter(Boolean).join(" · ")}</span>
      </span>
      <span className="file-col file-when">{when}</span>
      <span className="file-col file-size">{size}</span>
    </>
  );
  if (entry.is_dir) {
    return (
      <Link to={filesLink(full)} {...attrs} title={entry.name}>
        {body}
        {!grid && <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />}
      </Link>
    );
  }
  if (previewKind(entry.name)) {
    return (
      <button type="button" {...attrs} onClick={() => onOpen(entry.name)} title={entry.name}>
        {body}
      </button>
    );
  }
  return (
    <a href={downloadURL(full)} download={entry.name} {...attrs} title={t("下载 {name}", { name: entry.name })}>
      {body}
      {!grid && <Download className="file-tail" size={18} strokeWidth={1.8} aria-hidden />}
    </a>
  );
}

export default function Files() {
  const [params, setParams] = useSearchParams();
  const asked = params.get("path") ?? "";
  const open = params.get("open");
  const [rev, setRev] = useState(0);
  const { boot } = useBoot();
  const player = usePlayer();
  const [proof, setProof] = useState<FolderProof | null>(null);
  const [manager, setManager] = useState<string | null>(null); // 空字符串打开列表，有路径直接确认恢复
  const [localLock, setLocalLock] = useState<{ path: string; vault: boolean } | null>(null);
  const hold = localLock?.path === asked;
  const [recheck, setRecheck] = useState<string | null>(null);
  const passive = recheck === asked;
  const { data: listing, error, errorCode } = useGet<FilesData>(hold ? null : `/files?view=browser&path=${encodeURIComponent(asked)}${passive ? "&passive=1" : ""}`, rev);
  const vaultLocked = hold ? localLock.vault : errorCode === "vault_locked";
  const gated = hold || vaultLocked || errorCode === "hidden_folder";
  const data = gated || error ? null : listing;
  const [jobs, setJobs] = useState<Job[]>([]);
  const [view, setView] = useState<View>(() => (localStorage.getItem(viewKey) as View) || "auto");
  const [more, setMore] = useState<{ entry: Entry; at: HTMLElement; point?: { x: number; y: number } } | null>(null); // 开着谁的菜单
  const [act, setAct] = useState<{ entry: Entry; what: "rename" | "remove" } | null>(null);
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
  const top = !asked || asked === root;
  // 换一个文件夹时先照上一个的，按钮不会一闪一闪。最外层常常只放着各个存储、不能写，单独记
  const write = useHunch(top ? "aleph.hunch.write.top" : "aleph.hunch.write", data?.state === "ok" ? data.write : undefined, true);
  const rest = dir.startsWith(root) ? dir.slice(root.length).split("/").filter(Boolean) : [];
  const crumbs = rest.map((name, i) => ({ name, path: join(root === "/" ? "" : root, rest.slice(0, i + 1).join("/")).replace(/^\/\//, "/") }));

  const refresh = () => {
    setRecheck(null);
    setRev((n) => n + 1);
  };
  const stopUnder = (folder: string) => {
    const n = player.now;
    if (!n) return;
    const file = mediaFile(n.dir, n.name, n.part);
    if (folder === "/" || file === folder || file.startsWith(folder + "/")) player.close();
  };
  const lock = (hiddenOnly = false, expired = false) => {
    forget();
    setManager(null);
    setProof(null);
    setMore(null);
    setAct(null);
    const reload = () => {
      setLocalLock(null);
      setRecheck(asked);
      setRev((n) => n + 1);
    };
    // 计时结束只清屏并询问服务端。其他标签页可能刚续期，复查本身不能续期。
    if (expired) return reload();
    if (!hiddenOnly || data?.hidden) {
      setLocalLock({ path: asked, vault: !!data?.vault && !data.hidden });
      setJobs([]);
      stopUnder(dir);
    }
    void send("POST", "/files/privacy/lock", { path: hiddenOnly ? "" : dir, hidden: hiddenOnly || !!data?.hidden })
      .then(() => {
        announceFolderChange();
        reload();
      })
      .catch((e: Error) => toast.error(e.message));
  };
  usePrivateIdle(data?.private_seconds ?? 0, dir, () => lock(false, true), data?.private_ms);
  // 在普通目录里展示隐藏项时也要计时。到点只收起隐藏项，不锁住外层加密库。
  usePrivateIdle(data?.hidden_ms && !data.hidden ? (data.hidden_seconds ?? 0) : 0, "", () => lock(true, true), data?.hidden_ms);
  useEffect(() => {
    if (!hold) setLocalLock(null);
    if (!passive) setRecheck(null);
  }, [asked, hold, passive]);
  const gateProof: FolderProof = vaultLocked ? { action: "vault", path: dir } : { action: "hidden", path: "" };
  useEffect(() => {
    if (errorCode !== "vault_locked" && errorCode !== "hidden_folder") return;
    setJobs([]);
    setMore(null);
    setAct(null);
    setManager(null);
    if (!passive) setProof({ action: errorCode === "vault_locked" ? "vault" : "hidden", path: errorCode === "vault_locked" ? dir : "" });
  }, [errorCode, dir, passive]);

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

  const showMenu = useCallback(
    (index: number, at: HTMLElement, point?: { x: number; y: number }) => {
      const entry = items[index];
      if (entry) setMore({ entry, at, point });
    },
    [items],
  );

  const toggleView = () => {
    const v: View = grid ? "list" : "grid";
    localStorage.setItem(viewKey, v);
    setView(v);
    if (items.length && window.matchMedia("(any-pointer: coarse)").matches && !localStorage.getItem("aleph.files.holdHint")) {
      toast.ok(t("长按文件或文件夹可查看更多操作"));
      localStorage.setItem("aleph.files.holdHint", "1");
    }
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
    refresh();
  };

  const mkdir = async () => {
    const name = await askText(t("新文件夹的名字"), t("新建"));
    if (!name) return;
    try {
      await send("POST", "/files/mkdir", { path: dir, name });
      refresh();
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
  const locked = data?.read_only && t("现在的令牌是只读的，不能上传、改名和删除。要的话，在 Lumibox 里把这个令牌改成能写的。");
  return (
    <Page
      title={t("文件")}
      action={
        !gated &&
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
          {placed && (
            <Link to={filesLink(root)} aria-current={crumbs.length ? undefined : "page"}>
              {root === "/" ? t("全部文件") : root.split("/").pop()}
            </Link>
          )}
          {data &&
            placed &&
            crumbs.map((c, i) => (
              <span key={c.path} className="crumb">
                <ChevronRight size={14} strokeWidth={1.8} aria-hidden />
                <Link to={filesLink(c.path)} aria-current={i === crumbs.length - 1 ? "page" : undefined}>
                  {c.name}
                </Link>
              </span>
            ))}
          {data && items.length > 0 && <span className="crumbs-n">{t("{n} 项", { n: items.length })}</span>}
        </nav>
        <div className="tool-set">
          {!!data?.private_seconds && (
            <button type="button" className="ib" onClick={() => lock()} aria-label={t("立即锁定")} title={t("立即锁定")}>
              <LockKeyhole size={19} aria-hidden />
            </button>
          )}
          {!gated && (
            <button
              type="button"
              className="ib files-hidden"
              onClick={() => setManager("")}
              aria-pressed={!!data?.hidden_ms}
              aria-label={t("已隐藏的文件夹")}
              title={t("已隐藏的文件夹")}
            >
              {data?.hidden_ms ? <Eye size={19} aria-hidden /> : <EyeOff size={19} aria-hidden />}
            </button>
          )}
          <button type="button" className="ib" onClick={toggleView} aria-label={viewLabel} title={viewLabel}>
            <ViewIcon size={20} strokeWidth={1.8} aria-hidden />
          </button>
          <Link to="/downloads" className="ib" aria-label={t("下载任务")} title={t("下载任务")}>
            <CloudDownload size={20} strokeWidth={1.8} aria-hidden />
          </Link>
          {!gated && write && (
            <button type="button" className="ib" onClick={mkdir} aria-label={t("新建文件夹")} title={t("新建文件夹")}>
              <FolderPlus size={20} strokeWidth={1.8} aria-hidden />
            </button>
          )}
        </div>
      </div>

      {gated && !proof && <PrivateGate vault={vaultLocked} open={() => setProof(gateProof)} />}
      {!gated && error && (
        <div className="card card-note card-note-icon alert" role="alert">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>{error}</span>
        </div>
      )}

      {data && items.length === 0 && (
        <div className="empty files-empty">
          <FileArt name="" isDir />
          <strong>{t("这个文件夹是空的")}</strong>
          {data.write ? <p>{t("点右上角的“上传”，放点东西进来。")}</p> : locked && <p>{locked}</p>}
        </div>
      )}
      {data && items.length > 0 && (
        <FileEntries key={dir} grid={grid} onMenu={showMenu}>
          {items.map((e, i) => (
            <Item key={e.name} dir={dir} entry={e} index={i} grid={grid} on={more?.entry === e} onOpen={openFile} />
          ))}
        </FileEntries>
      )}
      {data && !data.write && items.length > 0 && (
        <p className="note">
          {locked ||
            (dir === "/" && files.length === 0
              ? t("最外层不能直接放文件。点进一个文件夹，再上传、新建和改名。")
              : t("这个目录在 Lumibox 里只能看，不能上传、改名和删除。"))}
        </p>
      )}

      {data && jobs.length > 0 && (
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
                <span className={j.error ? "upload-error" : undefined}>
                  {j.error ?? (j.done >= 1 ? t("已上传") : t("正在上传 {percent}%", { percent: Math.round(j.done * 100) }))}
                </span>
              </span>
              {!j.error && j.done < 1 && <progress value={j.done} max={1} aria-label={t("上传进度")} />}
            </div>
          ))}
        </div>
      )}
      {data && more && items.includes(more.entry) && (
        <DropMenu
          anchor={more.at}
          point={more.point}
          side="left"
          label={t("“{name}”的更多操作", { name: more.entry.name })}
          title={more.entry.name}
          sub={more.entry.is_dir ? t("文件夹") : [humanSize(more.entry.size), more.entry.mtime > 0 && dateOf(more.entry.mtime)].filter(Boolean).join(" · ")}
          icon={<Thumb entry={more.entry} />}
          items={[
            ...(more.entry.is_dir || previewKind(more.entry.name)
              ? [{ icon: more.entry.is_dir ? Folder : Eye, label: t("打开"), act: () => more.at.click() }]
              : []),
            ...(more.entry.is_dir
              ? []
              : [{ icon: Download, label: t("下载"), download: { url: downloadURL(join(dir, more.entry.name)), name: more.entry.name } }]),
            ...(more.entry.hidden
              ? [{ icon: Eye, label: t("恢复显示"), act: () => setManager(join(dir, more.entry.name)) }]
              : more.entry.is_dir
                ? [{ icon: EyeOff, label: t("隐藏文件夹"), act: () => setProof({ action: "hide", path: join(dir, more.entry.name) }) }]
                : []),
            ...(data.write && !more.entry.hidden
              ? [
                  { icon: PencilLine, label: t("改名"), act: () => setAct({ entry: more.entry, what: "rename" }) },
                  { icon: Trash2, label: t("删除"), danger: true, line: true, act: () => setAct({ entry: more.entry, what: "remove" }) },
                ]
              : []),
          ]}
          onClose={() => setMore(null)}
        />
      )}
      {proof && (
        <FolderVerification
          proof={proof}
          passkey={!!boot?.passkey}
          onClose={() => setProof(null)}
          onDone={() => {
            setProof(null);
            setLocalLock(null);
            setRecheck(null);
            if (proof.action !== "vault") announceFolderChange();
            if (proof.action === "hide") {
              stopUnder(proof.path);
              toast.ok(t("已隐藏文件夹"));
            }
            if (proof.action === "hidden" && !gated) setManager("");
            refresh();
          }}
        />
      )}
      {manager !== null && !gated && (!manager || items.some((e) => e.hidden && join(dir, e.name) === manager)) && (
        <HiddenFolders
          restorePath={manager}
          onClose={() => setManager(null)}
          onChanged={() => {
            if (manager) setManager(null);
            announceFolderChange();
            refresh();
          }}
          onLock={(expired) => lock(true, expired)}
          onVerify={() => {
            setManager(null);
            setProof({ action: "hidden", path: "" });
          }}
        />
      )}
      {act && data && items.includes(act.entry) && (
        <ItemSheet
          dir={dir}
          entry={act.entry}
          what={act.what}
          onClose={() => setAct(null)}
          onDone={() => {
            if (act.what === "remove") {
              const full = join(dir, act.entry.name);
              stopUnder(full);
              forgetFileProgress(full, act.entry.playback_key);
            }
            setAct(null);
            refresh();
          }}
        />
      )}
      {opened && <Preview dir={dir} file={opened} images={images} onOpen={openFile} onClose={closeFile} />}
    </Page>
  );
}
