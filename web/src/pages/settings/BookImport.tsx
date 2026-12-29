import { BookOpen, Check, ChevronLeft, ChevronRight, FolderOpen, Inbox, LoaderCircle, Upload } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { authChanged, send, useGet } from "../../api";
import { comicNameParts } from "../../comicTitle";
import { DirPicker } from "../../components/DirPicker";
import { Sheet } from "../../components/Sheet";
import { SkillLogo } from "../../components/SkillLogo";
import { filesLink, humanSize } from "../../files";
import { k, t, tError } from "../../i18n";
import { trackUpload } from "../../shellUpdate";
import { importComicVolume } from "./bookEditions";
import { BookInbox, DriveBooks, bookImportPath, extensions, type DriveConfig } from "./BookIntake";
import { ErrorLine, RadioCards } from "./parts";

type Kind = "comic" | "novel";
interface Preview {
  id: string; title: string; volume: string; kind: Kind; name: string; format: string; size: number;
  path: string; duplicate: string; readable: boolean; unpack: boolean; chapters: number; pages: number;
}
interface Receipt { name: string; dir: string; path: string; kind: Kind; reused: boolean }
interface Props {
  onLeave?: () => void; onClose: () => void; onSaved?: () => void; source?: string; file?: File; kind?: Kind; inbox?: boolean;
  panel?: { active: boolean; onSaving: (saving: boolean) => void };
}

function upload(params: URLSearchParams, file: File, signal: AbortSignal, update: (n: number) => void): Promise<Preview> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    params.set("name", file.name);
    xhr.open("POST", "/api/v1" + bookImportPath + "/file?" + params);
    xhr.responseType = "json";
    xhr.setRequestHeader("Content-Type", "application/octet-stream");
    xhr.upload.onprogress = e => { if (e.lengthComputable) update(Math.floor(e.loaded * 100 / e.total)); };
    xhr.onload = () => {
      if (xhr.status === 401) window.dispatchEvent(new Event(authChanged));
      if (xhr.status === 200 && xhr.response?.id) return resolve(xhr.response);
      const err = xhr.response?.error;
      reject(new Error(tError(err?.code || "", err?.message || t("请求失败（{status}）", { status: xhr.status }))));
    };
    xhr.onerror = xhr.onabort = () => reject(new Error(t("上传中断，请重新选择文件。")));
    signal.addEventListener("abort", () => xhr.abort(), { once: true });
    trackUpload(xhr);
    xhr.send(file);
  });
}

function release(id: string) {
  if (id) void send("DELETE", bookImportPath + "/" + encodeURIComponent(id)).catch(() => {});
}

export function BookImport({ source = "", file, kind: preferred, inbox = false, onSaved, onClose, onLeave, panel }: Props) {
  const { data, error: loadError } = useGet<DriveConfig>(bookImportPath + "?source=" + encodeURIComponent(source));
  const [pending, setPending] = useState(file);
  const [folder, setFolder] = useState<string>();
  const [mode, setMode] = useState(inbox);
  const [pick, setPick] = useState<"file" | "dir">();
  const [work, setWork] = useState<Preview>();
  const [kind, setKind] = useState<Kind>(preferred || "comic");
  const [title, setTitle] = useState("");
  const [volume, setVolume] = useState("");
  const [name, setName] = useState<string>();
  const [dir, setDir] = useState("");
  const [done, setDone] = useState<Receipt>();
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<number>();
  const [error, setError] = useState("");
  const request = useRef<AbortController | null>(null);
  const ticket = useRef("");
  const config = data && { ...data, inbox: folder ?? data.inbox };
  useEffect(() => () => {
    request.current?.abort();
    release(ticket.current);
  }, []);

  function select(f?: File) {
    setError("");
    setPending(undefined);
    if (!f) return;
    if (f.size > 512 * 1024 * 1024) return setError(t("单个文件最多 512 MiB。"));
    if (!extensions.split(",").some(ext => f.name.toLowerCase().endsWith(ext))) return setError(t("不支持这种文件格式。"));
    setPending(f);
  }
  function reset() {
    release(ticket.current);
    ticket.current = "";
    setWork(undefined);
    setError("");
    setProgress(undefined);
    setName(undefined);
    setDone(undefined);
    setPending(undefined);
  }

  async function prepare(input: File | string) {
    setPick(undefined);
    if (!config || request.current) return;
    const ctl = new AbortController();
    request.current = ctl;
    setBusy(true);
    setError("");
    setProgress(typeof input === "string" ? undefined : 0);
    const scope = { drive: config.drive, source, revision: config.revision };
    try {
      const p = typeof input === "string" ? await send<Preview>("POST", bookImportPath + "/drive",
        { ...scope, path: input, inbox: mode }, ctl.signal) : await upload(new URLSearchParams(scope), input, ctl.signal, setProgress);
      if (ctl.signal.aborted) return release(p.id);
      ticket.current = p.id;
      const existing = p.path?.slice(0, p.path.lastIndexOf("/")) || "/";
      const category = p.kind || preferred || "comic";
      const local = !!p.path && config[category]?.includes(existing);
      setWork(p);
      setKind(category);
      const labels = category === "comic" ? comicNameParts(typeof input === "string" ? p.name : input.name) : null;
      setTitle(labels?.volume ? labels.title : category === "comic" ? comicNameParts(p.title).title : p.title);
      setVolume(labels ? importComicVolume(labels.volume, p.volume) : p.volume || "");
      setDir(local ? existing : config[category]?.[0] || "");
      setName(local ? p.path.split("/").pop() : undefined);
    } catch (e) {
      if (!ctl.signal.aborted) { setError((e as Error).message); setPending(undefined); }
    } finally {
      if (!ctl.signal.aborted) { setBusy(false); setProgress(undefined); }
      request.current = null;
    }
  }

  const readable = work?.readable && (work.kind === kind || work.format === "pdf");
  const filename = name ?? [title.trim(), volume.trim()].filter(Boolean).join(" ") + "." + work?.format;
  async function save() {
    if (!work || busy) return;
    panel?.onSaving(true);
    setBusy(true);
    setError("");
    try {
      const receipt = await send<Receipt>("POST", bookImportPath + "/save",
        { id: work.id, dir, kind, name: filename.trim(), title: title.trim(), volume: volume.trim() });
      ticket.current = "";
      setDone(receipt);
      onSaved?.();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); panel?.onSaving(false); }
  }
  const problem = error && <ErrorLine error={error}/>;
  const spin = <div className="book-importing" role="status"><LoaderCircle size={18} className="spin"/>
    {progress !== undefined && progress < 100 ? t("正在上传 {p}%", { p: progress }) : t("正在校验文件…")}</div>;

  const content = <div className="skill-form book-import">
      {loadError ? <ErrorLine error={loadError}/> : !config ? <p role="status">{t("正在读取…")}</p> :
        !config.root ? <p className="set-note">{t("请先连接 Lumibox 并选择书架目录。")}</p> :
          done && work ? <>
            <div className="book-summary" role="status"><strong>{done.reused ? t("已复用相同文件") : t("已保存")}</strong><bdi>{done.path}</bdi></div>
            {readable && config[done.kind]?.includes(done.dir) ?
              <Link className="btn btn-primary" to={"/play/" + done.kind + "/" + encodeURIComponent(done.name) + "?dir=" + encodeURIComponent(done.dir)} onClick={onLeave ?? onClose}><BookOpen size={17}/>{t("开始阅读")}</Link> :
              <Link className="btn btn-primary" to={filesLink(done.dir)} onClick={onLeave ?? onClose}><FolderOpen size={17}/>{t("打开文件夹")}</Link>}
            <button className="btn" onClick={reset}>{t("继续导入")}</button>
          </> : work ? <>
            <div className="book-summary">
              <strong>{work.name}</strong>
              <small>{[work.format.toUpperCase(), humanSize(work.size), work.pages > 0 && t("{n} 页", { n: work.pages }),
                work.chapters > 0 && t("{n} 章", { n: work.chapters })].filter(Boolean).join(" · ")}</small>
              <small>{work.unpack ? t("合集需先解压选书。") : readable ? t("可直接阅读，无需解压。") : t("可以保存原文件，Aleph 暂不支持直接阅读这种格式。")}</small>
              {work.duplicate && <span>{t("已找到相同内容")}<br/><bdi>{work.duplicate}</bdi></span>}
            </div>
            <div className="set-fields" inert={busy}>
              <RadioCards<Kind> label={t("分类")} className="segments book-mode" item="segment" value={kind}
                items={[{ key: "comic", label: k("漫画") }, { key: "novel", label: k("小说") }]}
                onPick={next => { setKind(next); setDir(config[next]?.[0] || ""); }}>{(_k, _on, label) => label}</RadioCards>
            </div>
            <div className="book-name-row">
              <label className="field"><span>{t("书名")}</span><input disabled={busy} maxLength={240} value={title} onChange={e => setTitle(e.target.value)}/></label>
              <label className="field"><span>{t("卷次")}</span><input disabled={busy} maxLength={80} value={volume} onChange={e => setVolume(e.target.value)}/></label>
            </div>
            <label className="field"><span>{t("文件名")}</span><input disabled={busy} value={filename} onChange={e => setName(e.target.value)}/></label>
            {name !== undefined && <button type="button" className="link" disabled={busy} onClick={() => setName(undefined)}>{t("按书名和卷次命名")}</button>}
            <button type="button" className="book-folder" disabled={busy} onClick={() => setPick("dir")}>
              <FolderOpen size={18}/><span>{dir || t("选择目录")}</span><ChevronRight size={16}/></button>
            {problem}
            <div className="book-import-actions">
              <button type="button" className="btn btn-soft" disabled={busy} onClick={reset}>{t("重新选择")}</button>
              <button type="button" className="btn btn-primary" disabled={!title.trim() || !filename.trim() || !dir || busy} onClick={() => void save()}>
                {busy ? <LoaderCircle className="spin" size={17}/> : <Check size={17}/>}{t("确认入库")}</button>
            </div>
          </> : busy ? spin : <>
            {panel && mode && <div className="bs-toolbar">
              <strong>{t("收件箱")}</strong>
              <button type="button" className="link" onClick={() => { setMode(false); setError(""); }}><ChevronLeft size={16}/>{t("选择文件")}</button>
            </div>}
            {!panel && !inbox && <RadioCards label={t("导入文件")} className="segments book-mode" item="segment" value={mode ? "inbox" : "pick"}
              items={[{ key: "pick", label: k("选择文件") }, { key: "inbox", label: k("收件箱") }]}
              onPick={v => { setMode(v === "inbox"); setError(""); }}>{(_k, _on, label) => label}</RadioCards>}
            {problem}
            {mode ? <BookInbox config={config} source={source} active={panel?.active} onPick={path => void prepare(path)} onChange={setFolder}/> : <>
              {!config.readOnly && <>
                <label className="book-drop" onDragOver={e => e.preventDefault()} onDrop={e => { e.preventDefault(); select(e.dataTransfer.files[0]); }}>
                  <input aria-label={t("选择文件")} type="file" accept={extensions} onChange={e => { select(e.target.files?.[0]); e.target.value = ""; }}/>
                  <Upload size={23}/><strong>{pending ? pending.name : t("选择或拖入一本书")}</strong>
                  <small>{pending ? humanSize(pending.size) : "AZW3 · EPUB · PDF · CBZ · MOBI · TXT · ZIP"}</small>
                </label>
                {pending && <button className="btn btn-primary" onClick={() => void prepare(pending)}>{t("上传并核对")}</button>}
              </>}
              <div className="bs-list">
                <button type="button" className="bs-row" onClick={() => setPick("file")}><FolderOpen size={19}/><span>{t("从网盘选择")}</span><ChevronRight size={16}/></button>
                {panel && <button type="button" className="bs-row" onClick={() => { setMode(true); setError(""); }}><Inbox size={19}/><span>{t("收件箱")}</span><ChevronRight size={16}/></button>}
              </div>
              <p className="set-note">{t("只检查所选文件夹，确认后才入库。原文件会保留。")}</p>
              <details className="book-assist"><summary>{t("从其他应用导入")}</summary>
                <p>{t("系统分享菜单里有 Aleph 时可直接分享文件。也可以先存到“文件”，再回这里选择。")}</p>
                <p>{t("电脑上可下载并解压扩展，在浏览器开发者模式加载文件夹。点击扩展核对书目后带回 Aleph。")}</p>
                <a href="/api/v1/books/extension" download className="link"><Inbox size={16}/>{t("下载书目扩展")}</a>
              </details>
            </>}
          </>}
      {config && pick === "file" && <DriveBooks initial={config.root} onClose={() => setPick(undefined)} onPick={p => void prepare(p)}/>}
      {config && pick === "dir" && <DirPicker title={t("选择目录")} initial={dir || config.root} onClose={() => setPick(undefined)}
        onPick={path => { setDir(path); setPick(undefined); }}/>}
    </div>;
  if (panel) return content;
  return <Sheet title={mode && !work ? t("收件箱") : t("导入文件")} icon={<SkillLogo id="ebook-library" />} quiet keep cover onClose={() => {
    if (!busy || !work) onClose();
  }}>{content}</Sheet>;
}
