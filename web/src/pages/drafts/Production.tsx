import { ArrowUpRight, Check, ChevronRight, Film, GalleryHorizontal, Lightbulb, ListChecks, LoaderCircle, NotebookPen, Pause, Play, RotateCcw, Square, Text } from "lucide-react";
import { Link } from "react-router-dom";
import { PageBack } from "../../components/Back";
import { DraftCard } from "../../components/DraftCard";
import { ask } from "../../components/Sheet";
import { parseDraft, platformClass, platformName, videoPlatform } from "../../draft";
import { t } from "../../i18n";
import { Menu, Option } from "../agent/Menu";
import { ErrorLine, Switch } from "../settings/parts";
import { PlatformPicker } from "./PlatformPicker";
import { finalBlock, freshProject, inputProblem, stages, type Maker } from "./stages";
import { useProduction } from "./useProduction";

function chatLink(chat: string) {
  return <Link className="link make-chat" to={"/agent?c=" + encodeURIComponent(chat)}>
    {t("查看对话")}<ArrowUpRight size={14} aria-hidden />
  </Link>;
}

const locationOf = (a: Maker) => [a.instance, a.profile].filter(Boolean).join(" · ");

// 成稿第一次挂载时回到页首。保存、展开步骤或刷新助手列表时不打断阅读。
function revealDraft(node: HTMLDivElement | null) {
  node?.scrollIntoView({ block: "start" });
}

export default function Production() {
  const { project, assigned, agents, auto, setAuto, pause, busy, stop, start, change, canStart,
    failedChat, loadError, error, loading, refresh } = useProduction();
  const { brief, platform, results, pending } = project;
  const count = results.length;
  const locked = busy || !!pending;
  const finished = count === stages.length;
  const setup = !count && !locked;
  const video = videoPlatform(platform);
  const steps = [
    { icon: Lightbulb, label: t("选题策划") },
    { icon: Text, label: video ? t("口播文案") : t("图文文案") },
    { icon: video ? Film : GalleryHorizontal, label: video ? t("视频分镜") : t("逐图设计") },
    { icon: ListChecks, label: t("内容审核") },
    { icon: NotebookPen, label: t("汇总成稿") },
  ];
  const last = results.at(-1);
  const block = finished && last && finalBlock(last.text);
  const draft = block && parseDraft(block);
  const source = <details className={finished ? "make-source" : "make-source make-brief"}>
    <summary>
      {finished ? <span>{t("创作需求")}</span> :
        <strong className={`draft-plat draft-${platformClass(platform)}`}>{platformName(platform)}</strong>}
      <span className="ellipsis" dir="auto">{brief}</span>
      <ChevronRight className="make-arrow" size={16} aria-hidden />
    </summary>
    <p>{brief}</p>
  </details>;

  const reset = async () => {
    if (await ask(t("清空本次分工和结果？已有对话和草稿会保留。"), t("重新制作"))) {
      pause();
      change(freshProject());
      refresh();
    }
  };
  const redo = async (i: number) => {
    if (i + 1 < count && !await ask(t("重做这一步？后续结果将从本次制作中移除，已有对话会保留。"), t("重做本步"))) return;
    pause();
    change({ ...project, results: results.slice(0, i) });
  };

  return <div className="page drafts production">
    <PageBack />
    <header className="page-head">
      <h1>{t("分工制作")}</h1>
      {!busy && (count > 0 || pending || failedChat) && <button type="button" className="btn btn-soft btn-sm" onClick={reset}>
        <RotateCcw size={15} aria-hidden />{t("重新制作")}
      </button>}
    </header>
    {setup && <p className="page-lead only-desk">{t("同一份需求，分给不同智能体完成，最后汇成待确认的草稿。")}</p>}
    {!finished && (setup ? <div className="set-form make-start">
      <PlatformPicker value={platform} onChange={platform => change({ ...project, platform })} />
      <label className="draft-field">
        <span>{t("创作需求")}</span>
        <textarea value={brief} rows={3} maxLength={2000} onChange={e => change({ ...project, brief: e.target.value })}
          placeholder={t("想写什么、给谁看、有哪些素材或限制？")} />
      </label>
    </div> : source)}
    {finished && <div className="make-result" role="region" aria-label={t("汇总成稿")} ref={revealDraft}>
      {draft && draft.platform === platform && last ? <DraftCard draft={draft} chat={last.chat} live={false} /> :
        <div className="set-form">
          <p className="form-error" role="alert">{t("未识别到对应平台的草稿。请查看回复或重做本步。")}</p>
          <button type="button" className="btn btn-soft" onClick={() => void redo(count - 1)}>{t("重做本步")}</button>
        </div>}
    </div>}
    <h2 className="set-label make-heading">
      {busy ? t("正在制作") : setup ? t("分配智能体") : t("制作进度")}
      {!setup && <span>{count} / {steps.length}</span>}
    </h2>
    {loading && <p role="status">{t("正在读取…")}</p>}
    <ErrorLine error={loadError} />
    {!loading && !loadError && !agents.length && <p className="set-note">{t("还没有可用的直连智能体。")}</p>}
    {(loadError || !loading && !agents.length) && <button type="button" className="link" onClick={refresh}>{t("再试一次")}</button>}
    <div className="set-group make-team">
      {steps.map(({ label, icon: Icon }, i) => {
        const done = results[i];
        const person = agents.find(a => a.id === (done?.agent ?? assigned[i]));
        const running = busy && i === count;
        const sameName = person && agents.some(a => a.id !== person.id && a.name === person.name);
        const tail = sameName ? locationOf(person) : undefined;
        if (!done) return <div className="make-step" key={stages[i]}>
          <Menu row={label} label={label} value={person?.name || t("选择智能体")} tail={tail}
            icon={running ? <LoaderCircle size={17} className="spin" aria-hidden /> : <Icon size={17} aria-hidden />}
            disabled={locked || !!loadError || !agents.length}>
            {close => agents.map(a => <Option key={a.id} title={a.name} hint={locationOf(a)} on={person?.id === a.id}
              onPick={() => { change({ ...project, assigned: assigned.map((id, j) => i === j ? a.id : id) }); close(); }} />)}
          </Menu>
        </div>;
        const by = person ? [person.name, tail].filter(Boolean).join(" · ") : t("不可用");
        return <details key={stages[i]} className="make-step" open={i === count - 1 && !finished && !busy}>
          <summary>
            <Check size={17} className="make-check" aria-hidden />
            <span className="make-stage">{label}</span>
            <span className="make-by" dir="auto" title={by}>{by}</span>
            <ChevronRight className="make-arrow" size={16} aria-hidden />
          </summary>
          <div className="make-output" role="group" aria-label={t("本步产出")}>
            {i === count - 1 && !finished && !locked ? <label className="draft-field">
              <textarea rows={3} value={done.text} aria-label={label} onChange={e => change({
                ...project, results: [...results.slice(0, i), { ...done, text: e.target.value }],
              })} />
              <small className={inputProblem(done.text) === "long" ? "draft-over" : "set-note"}>
                {inputProblem(done.text) === "long" ? t("这一步的内容超过 6000 字，请精简后再继续。") : t("后续步骤将使用修改后的内容。")}
              </small>
            </label> : <p>{done.text}</p>}
            <div className="make-links">
              {chatLink(done.chat)}
              {!locked && <button type="button" className="link" onClick={() => void redo(i)}>{t("重做本步")}</button>}
            </div>
          </div>
        </details>;
      })}
    </div>
    {finished && source}
    {!finished && !busy && <div className="set-group make-auto">
      <div className="set-row">
        <span className="row-text"><strong>{t("自动交接")}</strong><span>{t("每步完成后自动发给下一位。离开本页即暂停交接。")}</span></span>
        <Switch label={t("自动交接")} on={auto} onChange={setAuto} />
      </div>
    </div>}
    <ErrorLine error={error} />
    {(pending?.chat || failedChat) && <div className="make-links" role="status">
      {busy && <span>{t("等待回复")} · {steps[count]?.label}</span>}{chatLink(pending?.chat || failedChat)}
    </div>}
    {!finished && <div className="make-actions">
      {busy ? <>
        {auto && <button type="button" className="btn btn-soft" onClick={pause}><Pause size={16} aria-hidden />{t("暂停交接")}</button>}
        <button type="button" className="btn btn-soft" disabled={!pending?.run} onClick={() => void stop()}><Square size={14} aria-hidden />{t("停止本步")}</button>
      </> : <button type="button" className="btn btn-primary" disabled={!canStart} onClick={() => void start()}>
        <Play size={16} aria-hidden />{error ? t("再试一次") : count || pending ? t("继续制作") : t("开始制作")}
      </button>}
    </div>}
    {!finished && <p className="set-foot">{setup
      ? t("每步都会新建对话，需求和前面各步的内容会交给所选智能体。只制作草稿，不会自动发布。")
      : t("完成后可在发布草稿里编辑和确认。刷新或关闭页面后，已发出的任务仍可在对话里查看。")}</p>}
  </div>;
}
