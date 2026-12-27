import { Check, ChevronDown, ChevronRight, FolderOpen, FolderSearch, Folders } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useGet, type SettingsData } from "../api";
import { k, t } from "../i18n";
import { libraries } from "../pages/settings/parts";
import { destinationTypes, folderChoices, folderGroups, maxDirs, toggleFolder, type PreferredDirs } from "../resourceAccess";
import { DirPicker } from "./DirPicker";
import { Sheet } from "./Sheet";

type Picker = { selected: string[]; onPick: (dirs: string[]) => void; onClose: () => void };

export function FolderName({ path }: { path: string }) {
  const at = path.lastIndexOf("/");
  return <span className="folder-path" title={path}>
    <strong><bdi>{path.slice(at + 1) || "/"}</bdi></strong>
    {path !== "/" && <small><bdi>{path.slice(0, at) || "/"}</bdi></small>}
  </span>;
}

// 勾选只改草稿。浏览自定义文件夹后回到多选页，取消时不改变原授权。
export function SaveFolders(props: Picker) {
  const { data, error } = useGet<SettingsData>("/settings");
  const [selected, setSelected] = useState(props.selected);
  const [extra, setExtra] = useState(selected);
  const [browse, setBrowse] = useState(false);
  const full = selected.length >= maxDirs;
  const groups = folderGroups(data?.lumibox.libraries ?? {}, extra);
  const sections = [...libraries, { key: "other" as const, label: k("其他目录"), icon: Folders }];
  if (browse) {
    return <DirPicker title={t("浏览文件夹")} initial="/" onClose={() => setBrowse(false)} onPick={(dir) => {
      if (!extra.includes(dir)) setExtra([...extra, dir]);
      if (!selected.includes(dir)) setSelected(toggleFolder(selected, dir));
      setBrowse(false);
    }} />;
  }
  return <Sheet title={t("授权目录")} cover keep quiet onClose={props.onClose}>
    <div className="folder-choices">
      <p className="folder-explain">{t("每条资源可单独选目录，助手只能使用你勾选的目录。")}</p>
      {!data && !error && <p role="status" className="folder-explain">{t("正在读取…")}</p>}
      {error && <p role="alert" className="form-error">{error}</p>}
      {sections.map(({ key, label, icon: Icon }) => {
        const rows = groups[key];
        if (!rows.length) return null;
        const name = t(label);
        return <section key={key} aria-label={name}>
          <h3><Icon size={16} aria-hidden />{name}</h3>
          {rows.map((dir) => {
            const checked = selected.includes(dir);
            return <button key={dir} className="folder-choice" type="button" disabled={full && !checked}
              role="checkbox" aria-checked={checked} aria-label={dir} onClick={() => setSelected(toggleFolder(selected, dir))}>
              <FolderName path={dir} />
              <span className="folder-tick">{checked && <Check size={14} strokeWidth={3} aria-hidden />}</span>
            </button>;
          })}
        </section>;
      })}
      <button type="button" className="folder-browse" disabled={full} onClick={() => setBrowse(true)}>
        <FolderSearch size={18} aria-hidden />{t("浏览文件夹")}<ChevronRight size={16} aria-hidden />
      </button>
    </div>
    <div className="sheet-actions folder-actions">
      <span role="status">{full ? t("已达到目录上限") : t("已选 {n} / {max}", { n: selected.length, max: maxDirs })}</span>
      <button type="button" className="btn btn-primary" disabled={!selected.length} onClick={() => props.onPick(selected)}>
        {t("使用所选目录")}
      </button>
    </div>
  </Sheet>;
}

export function FolderSummary({ dirs, onClick }: { dirs: string[]; onClick: () => void }) {
  return <button type="button" className="grant-folders" aria-haspopup="dialog" onClick={onClick}>
    <FolderOpen size={20} aria-hidden />
    <span>
      <strong>{dirs.length ? t("允许保存到") : t("选择目录")}</strong>
      <small>{dirs.length ? dirs.map((dir) => {
        const leaf = dir.split("/").at(-1);
        return leaf && dirs.filter((x) => x.split("/").at(-1) === leaf).length === 1 ? leaf : dir;
      }).join(t("、")) : t("从媒体库选择")}</small>
    </span>
    <ChevronRight size={17} aria-hidden />
  </button>;
}

const labels = { movie: k("电影"), series: k("剧集"), anime: k("动漫"), comic: k("漫画"), novel: k("小说") };
export function FolderRules({ dirs, preferred, onChange }: {
  dirs: string[];
  preferred: PreferredDirs;
  onChange: (value: PreferredDirs) => void;
}) {
  return <details className="folder-rules" onToggle={(e) => {
    if (e.currentTarget.open) e.currentTarget.scrollIntoView({ block: "nearest" });
  }}>
    <summary>{t("按类型推荐目录")}<ChevronDown size={16} aria-hidden /></summary>
    {destinationTypes.map((type) => <label key={type}>
      <span>{t(labels[type])}</span>
      <select value={preferred[type] || ""} onChange={(e) => onChange({ ...preferred, [type]: e.currentTarget.value })}>
        <option value="">{t("自动推荐")}</option>
        {dirs.map((dir) => <option key={dir} value={dir}>{dir}</option>)}
      </select>
      <ChevronDown size={15} aria-hidden />
    </label>)}
  </details>;
}

// 推荐只影响排序，不改变用户选中的路径。审批没有浏览入口，连同名目录也必须逐字匹配。
export function DestinationRow({ current, dirs, recommended, onChange, disabled, browsing = false, floating = false }: {
  current: string;
  dirs: string[];
  recommended?: string;
  onChange: (path: string) => void;
  disabled?: boolean;
  browsing?: boolean;
  floating?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [picking, setPicking] = useState(false);
  const toggle = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    if (!floating) {
      // 部分浏览器会返回 Promise，不能让 React 把它当作清理函数。
      list.current?.scrollIntoView({ block: "nearest" });
      return;
    }
    if (picking) return;
    // 普通下载的目录列表浮在预览上。点到外面，或用 Tab 移走焦点时收起。
    const leave = (e: Event) => {
      if (e.target instanceof Node && !toggle.current?.parentElement?.contains(e.target)) setOpen(false);
    };
    document.addEventListener("pointerdown", leave);
    document.addEventListener("focusin", leave);
    return () => {
      document.removeEventListener("pointerdown", leave);
      document.removeEventListener("focusin", leave);
    };
  }, [open, floating, picking]);
  const { paths, top } = folderChoices(dirs, recommended);
  const choose = (path: string) => {
    setOpen(false);
    setPicking(false);
    toggle.current?.focus({ preventScroll: true });
    if (browsing || path !== current) onChange(path);
  };
  const star = <span className="folder-recommended">{t("推荐")}</span>;
  return <>
    <div className="destination" onKeyDown={(e) => {
      if (open && e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
        toggle.current?.focus();
      }
    }}>
      <button ref={toggle} type="button" className="review-change" disabled={disabled || (!current && !paths.length)} aria-expanded={open}
        onClick={() => setOpen(!open)}>
        <FolderOpen size={19} aria-hidden />
        {current ? <FolderName path={current} /> : <span className="folder-path">{paths.length ? t("选择保存目录") : t("正在读取…")}</span>}
        {!open && top === current && !!top && star}
        <ChevronDown size={18} aria-hidden />
      </button>
      {open && <div ref={list} className="destination-list" role="group" aria-label={t("选择保存目录")}>
        {paths.map((dir) => <button type="button" key={dir} className="folder-choice" aria-pressed={current === dir}
          disabled={disabled} onClick={() => choose(dir)}>
          <FolderName path={dir} />
          {top === dir && star}
          <span className="folder-mark">{current === dir && <Check size={17} strokeWidth={2.5} aria-hidden />}</span>
        </button>)}
        {browsing && <button type="button" className="folder-browse" disabled={disabled} onClick={() => setPicking(true)}>
          <FolderSearch size={18} aria-hidden />{t("浏览文件夹")}<ChevronRight size={16} aria-hidden />
        </button>}
      </div>}
    </div>
    {picking && browsing && <DirPicker title={t("下载到哪个目录")} initial={current} onPick={choose} onClose={() => setPicking(false)} />}
  </>;
}
