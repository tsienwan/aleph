import { ChevronRight, CornerLeftUp, Folder, FolderOpen, Inbox, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { get, send, useGet } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { FileArt } from "../../components/FileArt";
import { Sheet } from "../../components/Sheet";
import { humanSize, join } from "../../files";
import { t } from "../../i18n";
import { ErrorLine } from "./parts";

export const bookImportPath = "/books/import";
export const extensions = ".pdf,.epub,.txt,.azw3,.mobi,.cbz,.cbr,.zip,.fb2,.djvu";

export interface DriveConfig {
  drive: string; root: string; comic: string[] | null; novel: string[] | null;
  inbox: string; readOnly: boolean; revision: string;
}
interface Entry { name: string; is_dir: boolean; size: number }
interface Listing { path: string; root: string; items: Entry[] }
interface Scan { items: { name: string; size: number; path: string }[] | null; pending: number }

export function DriveBooks({ initial, onPick, onClose }: { initial: string; onPick: (path: string) => void; onClose: () => void }) {
  const [path, setPath] = useState(initial);
  const { data, error } = useGet<Listing>("/files?path=" + encodeURIComponent(path));
  const rows = (data?.items ?? []).filter(x => x.is_dir || extensions.split(",").some(ext => x.name.toLowerCase().endsWith(ext)));
  return <Sheet title={t("从网盘选择")} quiet cover onClose={onClose}>
    <div className="dir">
      <bdi className="book-path">{path}</bdi>
      <div className="dir-list" key={path}>
        {error ? <ErrorLine error={error}/> : !data || data.path !== path ? <p role="status">{t("加载中…")}</p> : <>
          {path !== data.root && path !== "/" && <button className="dir-row" onClick={() => setPath(path.slice(0, path.lastIndexOf("/")) || "/")}>
            <CornerLeftUp size={18}/>{t("上一级")}</button>}
          {!rows.length && <p className="set-note">{t("没有可导入的文件")}</p>}
          {rows.map(x => <button key={x.name} className="dir-row" onClick={() => (x.is_dir ? setPath : onPick)(join(path, x.name))}>
            <FileArt name={x.name} isDir={x.is_dir}/><span className="dir-name">{x.name}</span>
            {x.is_dir ? <ChevronRight size={16}/> : <small>{humanSize(x.size)}</small>}
          </button>)}
        </>}
      </div>
    </div>
  </Sheet>;
}

export function BookInbox({ config, source, onPick, onChange, active = true }: {
  active?: boolean;
  config: DriveConfig; source: string; onPick: (path: string) => void; onChange: (path: string) => void;
}) {
  const [scan, setScan] = useState<Scan>();
  const [again, setAgain] = useState(0);
  const [choosing, setChoosing] = useState(false);
  const [dir, setDir] = useState(config.inbox);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const { drive, revision, inbox } = config;
  useEffect(() => {
    setScan(undefined);
    setError("");
    if (!active || !inbox || inbox !== dir) return;
    const ctl = new AbortController();
    let timer: number | undefined;
    async function refresh() {
      try {
        const list = await get<Scan>(bookImportPath + "/inbox?" + new URLSearchParams({ drive, source, revision }), ctl.signal);
        if (ctl.signal.aborted) return;
        setScan(list);
        timer = window.setTimeout(refresh, list.pending ? 4000 : 30000);
      } catch (e) {
        if (!ctl.signal.aborted) setError((e as Error).message);
      }
    }
    void refresh();
    return () => { ctl.abort(); window.clearTimeout(timer); };
  }, [active, drive, revision, source, inbox, dir, again]);

  async function change(value: string) {
    setSaving(true);
    setError("");
    try {
      await send("POST", bookImportPath + "/inbox", { drive, source, revision, dir: value });
      setDir(value);
      onChange(value);
    } catch (e) { setError((e as Error).message); }
    finally { setSaving(false); }
  }

  return <>
    <p className="set-note">{t("只检查所选文件夹，确认后才入库。原文件会保留。")}</p>
    <button type="button" disabled={saving} className="book-folder" onClick={() => setChoosing(true)}>
      {dir ? <FolderOpen size={19}/> : <Folder size={19}/>}<span>{dir || t("选择目录")}</span><ChevronRight size={16}/>
    </button>
    {error && <ErrorLine error={error}/>}
    {dir !== inbox ? <button type="button" disabled={saving} className="btn btn-primary" onClick={() => void change(dir)}>{t("开启自动检查")}</button> :
      inbox && <>
        <div className="book-inbox-actions">
          <button type="button" className="link" disabled={saving} onClick={() => setAgain(n => n + 1)}><RefreshCw size={15}/>{t("刷新")}</button>
          <button type="button" className="link" disabled={saving} onClick={() => void change("")}>{t("关闭自动检查")}</button>
        </div>
        {!!scan?.pending && <p className="set-note" role="status">{t("正在等待文件写完…")}</p>}
        {scan && !scan.items?.length && !scan.pending && <p className="set-note">{t("没有可导入的文件")}</p>}
        <div className="book-inbox-list">
          {scan?.items?.map(x => <button type="button" disabled={saving} key={x.path} className="book-folder" onClick={() => onPick(x.path)}>
            <Inbox size={18}/><span>{x.name}<small>{humanSize(x.size)}</small></span><ChevronRight size={16}/>
          </button>)}
        </div>
      </>}
    {choosing && <DirPicker requireFolder title={t("收件箱")} initial={dir || config.root} onClose={() => setChoosing(false)} onPick={p => { setDir(p); setChoosing(false); }}/>}
  </>;
}
