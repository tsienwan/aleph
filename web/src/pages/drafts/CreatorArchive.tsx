import { Archive, Check, ChevronRight, CircleCheck, Cloud, FileText, Folder, LoaderCircle, Plus, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { get } from "../../api";
import { Sheet } from "../../components/Sheet";
import { Segments } from "../../components/ui";
import type { CreatorAccount } from "../../creatorSites";
import type { Draft } from "../../draft";
import { filesLink, humanSize } from "../../files";
import { t } from "../../i18n";
import type { CreatorDrive, PublishAsset } from "../../publication";
import { safePart } from "./archiveNames";
import { type ArchiveAttempt, planArchive, saveArchive, versionStamp } from "./archivePlan";
import { CreatorPicker } from "./CreatorPicker";
import { fromDevice, listPath, type DriveListing } from "./creatorMedia";

type Props = {
  drive: CreatorDrive;
  draft: Draft;
  target?: CreatorAccount;
  needsChoice: boolean;
  caption: string;
  assets: PublishAsset[];
  resources: PublishAsset[];
};

// 只在本次使用中复用归档位置。重新进入时须重新核实路径仍可见、可写；不在浏览器缓存里留私密目录。
let destination: { drive: string; root: string; projects: Map<string, string> } | undefined;

export function CreatorArchive(props: Props) {
  const [open, show] = useState(false);
  const [last, setLast] = useState("");
  return (
    <>
      <button type="button" className="creator-archive-btn" disabled={props.needsChoice} onClick={() => show(true)}>
        <Archive size={18} aria-hidden />
        <span className="row-text">
          <strong>{t("归档到 Lumibox")}</strong>
          {props.needsChoice && <span>{t("请先选择发布账号。")}</span>}
          {last && !props.needsChoice && (
            <span className="ellipsis">
              {t("已归档")} · {last}
            </span>
          )}
        </span>
        <ChevronRight size={16} aria-hidden />
      </button>
      {open && <ArchiveEditor {...props} close={() => show(false)} saved={setLast} />}
    </>
  );
}
function ArchiveEditor({ drive, draft, target, caption, assets, resources, close, saved }: Props & { close: () => void; saved: (path: string) => void }) {
  const [root, setRoot] = useState("");
  const [name, setName] = useState(safePart(draft.title || draft.body.split("\n")[0], 96));
  const [shared, setShared] = useState(true);
  const [extra, setExtra] = useState<PublishAsset[]>([]);
  const [pick, setPick] = useState<"folder" | "resource" | null>(null);
  const [stamp] = useState(() => versionStamp(new Date()));
  const [problem, warn] = useState("");
  const [progress, update] = useState<{ file: string; percent: number }>();
  const [done, finish] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const active = useRef<AbortController | null>(null);
  const attempt = useRef<ArchiveAttempt>({ completed: new Map() });
  const id = draft.group || draft.id;
  const touched = useRef(false);
  const manualRoot = useRef(false);
  useEffect(() => {
    const ctl = new AbortController();
    const previous = destination?.drive === drive.id ? destination : undefined;
    if (previous)
      void get<DriveListing>(listPath(drive, previous.root), ctl.signal)
        .then((list) => {
          if (!manualRoot.current && !ctl.signal.aborted && list.state === "ok" && list.write && list.path === previous.root) setRoot(list.path);
        })
        .catch(() => {});
    const project = previous?.projects.get(id);
    if (project) setName(project);
    else if (draft.group)
      void get<{ drafts: Draft[] }>("/drafts", ctl.signal)
        .then(({ drafts }) => {
          const first = drafts.filter((d) => d.group === id && d.title).sort((a, b) => a.created - b.created || a.id.localeCompare(b.id))[0];
          if (first && !touched.current && !ctl.signal.aborted) setName(safePart(first.title, 96));
        })
        .catch(() => {});
    return () => {
      ctl.abort();
      active.current?.abort();
    };
  }, [drive, id, draft.group]);
  const plan = planArchive(draft, target, caption, name, stamp, assets, extra, shared);
  const related = resources.filter((r) => !assets.some((a) => a.id === r.id) && r.size > 0 && r.size <= 512 * 2 ** 20);
  const add = (items: PublishAsset[]) => {
    if (items.length + extra.length > 50 || items.some((f) => !f.size || f.size > 512 * 2 ** 20)) {
      warn(t("最多添加 50 份参考资料，每份不超过 512 MiB。"));
      return;
    }
    warn("");
    setExtra([...extra, ...items]);
  };
  const remove = (n: number) => setExtra(extra.filter((_, i) => i !== n));
  const save = async () => {
    if (active.current || !root || !plan.project) return;
    const ctl = new AbortController();
    active.current = ctl;
    warn("");
    try {
      const location = await saveArchive(drive, draft, root, plan, attempt.current, ctl.signal, (file, at, total) =>
        update({ file, percent: Math.floor((100 * at) / total) }),
      );
      if (!destination || destination.drive !== drive.id || destination.root !== root) destination = { drive: drive.id, root, projects: new Map() };
      destination.projects.set(id, plan.project);
      finish(location);
      saved(location);
    } catch (e) {
      warn([!ctl.signal.aborted && (e as Error).message, t("归档未完成，已写入的文件会保留。")].filter(Boolean).join(" "));
    } finally {
      active.current = null;
      update(undefined);
    }
  };
  return (
    <Sheet
      title={t("归档到 Lumibox")}
      icon={<Archive />}
      narrow
      keep
      quiet
      cover
      onClose={() => {
        if (!active.current) close();
      }}
    >
      {done ? (
        <div className="creator-archive-success">
          <CircleCheck size={36} />
          <strong>{t("已归档")}</strong>
          <span dir="auto">{done}</span>
          <Link target="_blank" rel="noopener noreferrer" className="btn btn-soft" to={filesLink(done)}>
            {t("在文件中查看")}
          </Link>
          <button type="button" className="btn btn-primary" onClick={close}>
            {t("完成")}
          </button>
        </div>
      ) : (
        <div className="publish-sheet creator-auto creator-archive-layout">
          <fieldset className="creator-review creator-archive" disabled={!!progress}>
            <button type="button" className="creator-archive-btn" onClick={() => setPick("folder")}>
              <Folder size={19} />
              <span className="row-text">
                <strong>{t("选择归档目录")}</strong>
                {root && <span dir="auto">{root}</span>}
              </span>
              <ChevronRight size={16} />
            </button>
            <label className="field">
              <span>{t("作品文件夹")}</span>
              <input
                value={name}
                maxLength={96}
                onChange={(e) => {
                  touched.current = true;
                  setName(e.target.value);
                }}
                placeholder={t("作品名称")}
              />
            </label>
            {assets.length > 0 && (
              <div className="creator-control">
                <div className="publish-line">
                  <strong>
                    {t("发布素材")} · {assets.length}
                  </strong>
                  <small>{humanSize(assets.reduce((n, f) => n + f.size, 0))}</small>
                </div>
                <Segments
                  value={shared ? "shared" : "own"}
                  options={[
                    { key: "shared", label: t("共用素材") },
                    { key: "own", label: t("本版专用") },
                  ]}
                  onChange={(v) => setShared(v === "shared")}
                />
              </div>
            )}
            <div className="creator-assets">
              <div className="publish-line">
                <strong>
                  {t("参考资料")}
                  {extra.length > 0 && <span className="creator-count">{extra.length}</span>}
                </strong>
                <div className="creator-import">
                  <button className="link" type="button" onClick={() => input.current?.click()}>
                    <Plus size={16} />
                    {t("本机")}
                  </button>
                  <input
                    hidden
                    type="file"
                    multiple
                    ref={input}
                    onChange={(e) => {
                      add(Array.from(e.currentTarget.files ?? [], fromDevice));
                      e.currentTarget.value = "";
                    }}
                  />
                  <button type="button" className="link" onClick={() => setPick("resource")}>
                    <Cloud size={16} />
                    Lumibox
                  </button>
                </div>
              </div>
              {related.length > 0 && (
                <details className="publish-materials">
                  <summary>
                    {t("原对话的附件")} · {related.length}
                  </summary>
                  <div className="creator-existing">
                    {related.map((f) => {
                      const pos = extra.findIndex((a) => a.id === f.id);
                      return (
                        <button
                          key={f.id}
                          type="button"
                          className="publish-file"
                          aria-pressed={pos >= 0}
                          onClick={() => (pos >= 0 ? remove(pos) : add([f]))}
                        >
                          {pos >= 0 ? <Check size={16} /> : <FileText size={16} />}
                          <span className="ellipsis" dir="auto">
                            {f.name}
                          </span>
                          <small>{humanSize(f.size)}</small>
                        </button>
                      );
                    })}
                  </div>
                </details>
              )}
              {extra.length > 0 && (
                <div className="creator-selection">
                  {extra.map((f, i) => (
                    <div className="selected-media" key={i}>
                      <span className="ellipsis" dir="auto">
                        {f.name}
                      </span>
                      <small>{humanSize(f.size)}</small>
                      <button type="button" className="icon-btn" aria-label={t("移除{file}", { file: f.name })} onClick={() => remove(i)}>
                        <X size={15} />
                      </button>
                    </div>
                  ))}
                </div>
              )}
              <p className="set-note">{t("参考资料仅归档，不会随作品发布。")}</p>
            </div>
            <div className="creator-tree">
              <strong>
                <Folder size={16} />
                {plan.project || t("作品文件夹")}
              </strong>
              {[...new Set(plan.assets.map((a) => a.dir))].map((dir) => (
                <span key={dir}>
                  <Folder size={15} />
                  {dir.split("/").join(" / ")}
                </span>
              ))}
              <span>
                <Folder size={15} />
                {plan.version.split("/").join(" / ")}
              </span>
              <small>{[...plan.docs.map((d) => d.name), plan.assets.length ? t("素材清单") + ".txt" : ""].filter(Boolean).join(" · ")}</small>
            </div>
          </fieldset>
          <div className="creator-confirm">
            {problem && (
              <p role="alert" className="form-error">
                {problem}
              </p>
            )}
            {progress ? (
              <>
                <p className="set-note ellipsis" role="status">
                  {progress.file}
                </p>
                <button type="button" className="btn btn-soft" onClick={() => active.current?.abort()}>
                  <LoaderCircle size={17} className="spin" />
                  {progress.percent}% · {t("取消")}
                </button>
              </>
            ) : (
              <>
                <p className="set-note">{t("保留原文件，同名自动编号。归档不会触发投稿。")}</p>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={!root || !plan.project || (!plan.docs.length && !plan.assets.length)}
                  onClick={() => void save()}
                >
                  <Archive size={17} />
                  {t("确认归档")}
                </button>
              </>
            )}
          </div>
          {pick && (
            <CreatorPicker
              drive={drive}
              onClose={() => setPick(null)}
              pick={
                pick === "folder"
                  ? {
                      kind: pick,
                      initial: root,
                      choose: (p) => {
                        manualRoot.current = true;
                        setRoot(p);
                        setPick(null);
                      },
                    }
                  : {
                      kind: pick,
                      existing: extra,
                      exclude: assets,
                      choose: (files) => {
                        add(files);
                        setPick(null);
                      },
                    }
              }
            />
          )}
        </div>
      )}
    </Sheet>
  );
}
