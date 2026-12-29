import { Check, CircleAlert, Pencil } from "lucide-react";
import { useState } from "react";
import { ask, Sheet } from "../../components/Sheet";
import { parseDraft, platformName } from "../../draft";
import { t } from "../../i18n";
import { AccountFocus } from "./AccountFocus";
import { activePlatform, finalBlock, redoFrom, resultsOf, stages, totalSteps, type Channel, type Project } from "./stages";

export function versionDraft(p: Project, key: Channel) {
  const list = resultsOf(p, key);
  if (list.length !== stages.length) return null;
  const block = finalBlock(list[list.length - 1].text);
  const draft = block && parseDraft(block);
  return draft && draft.platform === key ? draft : null;
}

export function ProductionVersions({ project, locked, change }: {
  project: Project; locked: boolean; change: (next: Project) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState("");
  const key = activePlatform(project);
  const current = project.notes[key] ?? "";
  const hasWork = !!project.versions[key]?.length;
  const save = async () => {
    if (locked) return;
    if (text.trim() !== current) {
      if (hasWork && !await ask(t("重新改编这个平台？共用步骤、其他版本和已保存的成稿会保留。"), t("重新改编"))) return;
      change({ ...redoFrom(project, 2), notes: { ...project.notes, [key]: text.trim() } });
    }
    setEditing(false);
  };

  return <div className="make-versions">
    <div className="make-version-list" role="group" aria-label={t("平台版本")}>
      {project.platforms.map(k => {
        const finished = resultsOf(project, k).length === stages.length;
        const skipped = project.skipped.includes(k);
        const stagesDone = project.versions[k]?.length ?? 0;
        return <button key={k} type="button" aria-pressed={k === key} disabled={locked && k !== key}
          onClick={() => { if (!locked && key !== k) change({ ...project, selected: k }); }}>
          <span className="ellipsis">{platformName(k)}</span>
          {finished ? versionDraft(project, k) ? <Check size={15} className="make-check" aria-label={t("汇总成稿")} /> :
            <CircleAlert size={15} aria-label={t("未识别到对应平台的成稿。请查看回复或重做本步。")} /> :
            skipped ? <small>{t("已跳过")}</small> : stagesDone ? <small>{stagesDone}/3</small> : null}
        </button>;
      })}
    </div>
    <div className="make-version-note">
      <span className="ellipsis" dir="auto" title={current || undefined}>
        {current || t("共用 2 步，每个平台 3 步，共 {n} 步", { n: totalSteps(project) })}
      </span>
      <button type="button" className="link" disabled={locked} onClick={() => { setText(current); setEditing(true); }}>
        {current ? <Check size={14} aria-hidden /> : <Pencil size={14} aria-hidden />}{t("本版要求")}
      </button>
    </div>
    {editing && <Sheet title={t("本版要求")} sub={platformName(key)} keep onClose={() => setEditing(false)}>
      <div className="make-select">
        <textarea className="make-notes" value={text} rows={4} maxLength={600} aria-label={t("本版要求")}
          placeholder={t("补充画幅、时长、受众或文案风格…")} onChange={e => setText(e.target.value)} />
        <AccountFocus key={key} platform={key} text={text} limit={600} change={setText} />
        <p className="set-note">{t("只交给这个平台的改编、审核和成稿助手。")}</p>
        <button type="button" className="btn btn-primary" onClick={() => void save()}>
          {hasWork && text.trim() !== current ? t("重新改编") : t("完成")}
        </button>
      </div>
    </Sheet>}
  </div>;
}
