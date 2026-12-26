import { useState } from "react";
import { FileUp, FolderOpen } from "lucide-react";
import { get, send, type DirsData } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { FilePick } from "../../components/FilePick";
import { toast } from "../../components/Sheet";
import { t } from "../../i18n";
import type { Action } from "../../shortcuts";
import { uploadOne } from "../files/upload";
import { taskNames } from "./tasks";

export function Archive({ id, text }: { id: Action; text: string }) {
  const invoice = id === "invoice";
  const fromDisk = invoice || id === "files";
  const [dir, setDir] = useState("");
  const [pick, setPick] = useState(false);
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [month, setMonth] = useState(() => new Date().toLocaleDateString("sv-SE").slice(0, 7));
  const [status, setStatus] = useState("");
  const validMonth = /^\d{4}-(0[1-9]|1[0-2])$/.test(month);
  const save = async () => {
    if (busy || !dir) return;
    setBusy(true);
    setStatus("");
    let dest = dir;
    try {
      if (invoice) {
        if (!validMonth) return;
        const res = await get<DirsData>("/lumibox/dirs?path=" + encodeURIComponent(dir));
        if (!res.dirs.includes(month)) await send("POST", "/files/mkdir", { path: dir, name: month });
        dest = (dir === "/" ? "" : dir) + "/" + month;
      }
      const name = t(taskNames[id]) + "-" + new Date().toISOString().replace(/[:.]/g, "-") + ".txt";
      const jobs = fromDisk ? files : [new File([text], name, { type: "text/plain" })];
      for (const f of jobs) {
        setStatus(f.name);
        await uploadOne(dest, f, (v) => setStatus(f.name + " · " + Math.round(100 * v) + "%"));
        if (fromDisk) setFiles((old) => old.filter((item) => item !== f));
      }
      setStatus(t("已保存") + " · " + dest);
    } catch (e) { setStatus(""); toast.error((e as Error).message); }
    finally { setBusy(false); }
  };
  return <fieldset className="sc-box" disabled={busy}>
    {fromDisk && <FilePick label={t("选择文件")} className="btn btn-soft" onPick={(e) => {
      setFiles(Array.from(e.currentTarget.files ?? []));
      e.currentTarget.value = "";
      setStatus("");
    }}><FileUp size={17} />{t("选择文件")}</FilePick>}
    {files.length > 0 && <p className="sc-muted">{files.map((x) => x.name).join(" · ")}</p>}
    {invoice && <label className="field"><span>{t("归档月份")}</span><input type="month" value={month} onChange={(e) => setMonth(e.target.value)} /></label>}
    <button type="button" className="sc-choice" onClick={() => setPick(true)}><FolderOpen size={18} /><span>{dir ? dir + (invoice ? (dir === "/" ? "" : "/") + month : "") : t("选择目录")}</span></button>
    <button type="button" className="btn btn-primary" disabled={!dir || (invoice && !validMonth) || (fromDisk ? !files.length : !text.trim())} onClick={save}>{t("存到 Lumibox")}</button>
    {status && <small className="sc-muted" role="status">{status}</small>}
    {pick && <DirPicker title={t("选择目录")} initial={dir} onPick={(path) => { setDir(path); setPick(false); setStatus(""); }} onClose={() => setPick(false)} />}
  </fieldset>;
}
