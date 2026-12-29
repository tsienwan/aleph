import { ArrowUpRight, Check, ChevronRight, Film, GalleryHorizontal, Lightbulb, ListChecks, LoaderCircle, NotebookPen, Pause, Play, RotateCcw, Square, Text } from "lucide-react";
import { useContext, useLayoutEffect, useState } from "react";
import { Link } from "react-router-dom";
import { PageBack } from "../../components/Back";
import { DraftCard } from "../../components/DraftCard";
import { ask } from "../../components/Sheet";
import { platformClass, platformName, videoPlatform } from "../../draft";
import { t } from "../../i18n";
import { MadeSlot } from "../agent/Made";
import { Menu, Option } from "../agent/Menu";
import { ErrorLine, Switch } from "../settings/parts";
import { AccountFocus } from "./AccountFocus";
import { ProductionPicker } from "./PlatformPicker";
import { ProductionMaterials } from "./ProductionMaterials";
import { ProductionVersions, versionDraft } from "./ProductionVersions";
import {
  activePlatform, assignStep, finishedSteps, freshProject, inputProblem, nextPlatform, recordResult, redoFrom, resultsOf,
  stages, teamFor, totalSteps, type Maker, type ProductionRequest, type Project,
} from "./stages";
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

export default function Production({ request, resume }: { request?: ProductionRequest; resume?: Project }) {
  const { project, assigned, defaults, unavailable, agents, auto, setAuto, pause, busy, stop, start, change, canStart,
    failedChat, loadError, error, loading, refresh, conflict } = useProduction(request, resume);
  const { brief, platforms, pending } = project;
  const platform = activePlatform(project);
  const results = resultsOf(project);
  const multi = platforms.length > 1;
  const next = nextPlatform(project);
  const progress = finishedSteps(project);
  const count = results.length;
  const locked = busy || !!pending;
  const finished = count === stages.length;
  const setup = !progress && !locked;
  const [editBrief, setEditBrief] = useState(false);
  const compact = request && setup && brief === request.brief && !editBrief;
  const [showTeam, setShowTeam] = useState(false);
  const staff = [...assigned.slice(0, 2), ...platforms.flatMap(k => teamFor({ ...project, assigned: defaults }, k).slice(2))]
    .map(id => agents.find(a => a.id === id));
  const preview = compact && multi && !loadError && staff.every(a => !!a);
  const names = (from: number, end?: number) => [...new Set(staff.slice(from, end).map(a => {
    if (!a) return "";
    return agents.some(b => b.name === a.name && a.id !== b.id) ? a.name + " · " + locationOf(a) : a.name;
  }))].join(" · ");
  const [expanded, setExpanded] = useState(false);
  const grow = useContext(MadeSlot)?.grow;
  useLayoutEffect(() => {
    if (request && !finished) grow?.();
  }, [request, grow, loading, setup, finished, error, multi, platform]);
  const picker = <ProductionPicker value={platforms} onChange={list => change({
    ...project, platforms: list, selected: list.includes(platform) ? platform : list[0],
    assigned: list.length === 1 ? teamFor({ ...project, assigned: defaults }, list[0]) : defaults,
    teams: list.length === 1 ? {} : Object.fromEntries(list.filter(k => project.teams[k]).map(k => [k, project.teams[k]])),
    notes: Object.fromEntries(list.filter(k => project.notes[k]).map(k => [k, project.notes[k]])),
  })} />;
  const video = videoPlatform(platform);
  const steps = [
    { icon: Lightbulb, label: multi ? t("共用选题") : t("选题策划") },
    { icon: multi ? GalleryHorizontal : Text, label: multi ? t("共用设计") : video ? t("口播文案") : t("图文文案") },
    { icon: video ? Film : GalleryHorizontal, label: multi ? t("平台改编") : video ? t("视频分镜") : t("逐图设计") },
    { icon: ListChecks, label: t("内容审核") },
    { icon: NotebookPen, label: t("汇总成稿") },
  ];
  const source = <details className={finished ? "make-source" : "make-source make-brief"}>
    <summary>
      {finished || multi ? <span>{t("创作需求")}</span> :
        <strong className={`draft-plat draft-${platformClass(platform)}`}>{platformName(platform)}</strong>}
      <span className="ellipsis" dir="auto">{brief}</span>
      <ChevronRight className="make-arrow" size={16} aria-hidden />
    </summary>
    <p>{brief}</p>
  </details>;

  const reset = async () => {
    if (await ask(t("清空本次分工和结果？已有对话和保存的内容会保留。"), t("重新制作"))) {
      pause();
      setExpanded(false);
      change(freshProject());
      refresh();
    }
  };
  const redo = async (i: number) => {
    if (multi && i < 2 && progress > 2) {
      if (!await ask(t("重做共用步骤会重置所有平台的后续结果。已有对话和保存的成稿会保留。"), t("重做本步"))) return;
    } else if (i + 1 < count && !await ask(t("重做这一步？后续结果将从本次制作中移除，已有对话会保留。"), t("重做本步"))) return;
    pause();
    if (i === 0) setEditBrief(true);
    change(redoFrom(project, i));
  };

  return <div className={request ? "drafts production make-inline" : "page drafts production"}>
    {!request && <PageBack />}
    <header className={request ? "make-title" : "page-head"}>
      {request ? <strong><NotebookPen size={17} aria-hidden />{multi ? t("多平台创作") : t("分工制作")}</strong> : <h1>{t("分工制作")}</h1>}
      {compact && picker}
      {!busy && (count > 0 || pending || failedChat) && <button type="button" className="btn btn-soft btn-sm" onClick={reset}>
        <RotateCcw size={15} aria-hidden />{t("重新制作")}
      </button>}
    </header>
    {resume && !finished && !busy && project.shared === resume.shared && <p className="set-note">{t("已恢复提交过的步骤。请核对分工和各平台要求后再继续。")}</p>}
    {setup && !request && <p className="page-lead only-desk">{t("按步骤分配创作和审核，成稿由你确认后发布。")}</p>}
    {!finished && !compact && (setup ? <div className="set-form make-start">
      {picker}
      <label className="draft-field">
        <span>{t("创作需求")}</span>
        <textarea value={brief} rows={3} maxLength={2000} onChange={e => change({ ...project, brief: e.target.value })}
          placeholder={t("想写什么、给谁看、有哪些素材或限制？")} />
      </label>
      {!multi && <AccountFocus key={platform} platform={platform} text={brief} limit={2000} change={value => change({ ...project, brief: value })} />}
    </div> : source)}
    {setup && !!request?.choices?.length && <ProductionMaterials choices={request.choices} project={project} change={change} />}
    {multi && <ProductionVersions project={project} locked={locked} change={change} />}
    {setup && !!project.images.length && <p className="set-note">{t("{n} 张参考图只发给第一步的助手。后续步骤只使用文字方案。", { n: project.images.length })}</p>}
    {platforms.map(key => {
      const list = resultsOf(project, key);
      if (list.length !== stages.length) return null;
      const draft = versionDraft(project, key);
      const chat = list[list.length - 1].chat;
      return <div key={chat} hidden={key !== platform} className="make-result" role="region" aria-label={t("汇总成稿")}
        ref={request || key !== platform ? undefined : revealDraft}>
        {draft ? <DraftCard draft={draft} savedId={list[list.length - 1].saved} chat={chat} live={false} /> :
          <div className="set-form">
            <p className="form-error" role="alert">{t("未识别到对应平台的成稿。请查看回复或重做本步。")}</p>
            <button type="button" className="btn btn-soft" onClick={() => void redo(count - 1)}>{t("重做本步")}</button>
          </div>}
      </div>;
    })}
    {request && finished ? <button type="button" className="make-toggle" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
      {progress === totalSteps(project) && <Check size={16} className="make-check" aria-hidden />}{t("制作进度")} <span>{progress} / {totalSteps(project)}</span><ChevronRight className="make-arrow" size={16} aria-hidden />
    </button> : !compact && <h2 className="set-label make-heading">
      {busy ? t("正在制作") : setup ? t("分配智能体") : t("制作进度")}
      {!setup && <span>{progress} / {totalSteps(project)}</span>}
    </h2>}
    {loading && <p role="status">{t("正在读取…")}</p>}
    <ErrorLine error={loadError} />
    {!loading && !loadError && !agents.length && <p className="set-note">{t("还没有可用的直连智能体。")}</p>}
    {(loadError || !loading && !agents.length) && <button type="button" className="link" onClick={refresh}>{t("再试一次")}</button>}
    {preview && (showTeam ? <button type="button" className="make-toggle" aria-expanded onClick={() => setShowTeam(false)}>
      {t("分配智能体")}<span>{t("收起")}</span><ChevronRight className="make-arrow" size={16} aria-hidden />
    </button> : <button type="button" className="make-roles" aria-expanded={false} onClick={() => setShowTeam(true)}>
      <span><Lightbulb size={17} aria-hidden />{t("共用选题和设计")}<strong dir="auto">{names(0, 2)}</strong></span>
      <span><NotebookPen size={17} aria-hidden />{t("分别改编、审核和成稿")}<strong dir="auto">{names(2)}</strong></span>
      <ChevronRight size={16} aria-hidden />
    </button>)}
    {multi && !finished && !locked && (!preview || showTeam) && agents.length > 1 &&
      <p className="make-team-tip">{t("后 3 步的分工只用于{p}。", { p: platformName(platform) })}</p>}
    <div className={multi ? "set-group make-team make-multi" : "set-group make-team"} hidden={!!request && finished && !expanded || !!preview && !showTeam}>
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
              onPick={() => { change(assignStep({ ...project, assigned: defaults }, i, a.id)); close(); }} />)}
          </Menu>
        </div>;
        const by = person ? [person.name, tail].filter(Boolean).join(" · ") : t("不可用");
        return <details key={stages[i]} className="make-step" open={i === count - 1 && !finished && !busy && (!resume || progress !== finishedSteps(resume))}>
          <summary>
            <Check size={17} className="make-check" aria-hidden />
            <span className="make-stage">{label}</span>
            <span className="make-by" dir="auto" title={by}>{by}</span>
            <ChevronRight className="make-arrow" size={16} aria-hidden />
          </summary>
          <div className="make-output" role="group" aria-label={t("本步产出")}>
            {!multi && i === count - 1 && !finished && !locked ? <label className="draft-field">
              <textarea rows={3} value={done.text} aria-label={label} onChange={e => change(recordResult(redoFrom(project, i), { ...done, text: e.target.value }))} />
              <small className={inputProblem(done.text) === "long" ? "draft-over" : "set-note"}>
                {inputProblem(done.text) === "long" ? t("这一步的内容超过 6000 字，请精简后再继续。") : t("后续步骤将使用修改后的内容。")}
              </small>
            </label> : <>
              <p>{done.text}</p>
              {multi && !finished && inputProblem(done.text) === "long" &&
                <small className="draft-over">{t("这一步超过 6000 字，请重做本步。")}</small>}
            </>}
            <div className="make-links">
              {chatLink(done.chat)}
              {!locked && <button type="button" className="link" onClick={() => void redo(i)}>{t("重做本步")}</button>}
            </div>
          </div>
        </details>;
      })}
    </div>
    {finished && (!request || expanded) && source}
    {!finished && !busy && <div className="set-group make-auto">
      <div className="set-row">
        <span className="row-text"><strong>{t("自动交接")}</strong><span>{request ? t("离开页面暂停交接") : t("每步完成后自动发给下一位。离开本页即暂停交接。")}</span></span>
        <Switch label={t("自动交接")} on={auto} onChange={setAuto} />
      </div>
    </div>}
    {auto && !locked && !finished && !loading && !loadError && unavailable && unavailable !== platform &&
      <p className="form-error" role="alert">{t("请为{p}重新选择可用的助手。", { p: platformName(unavailable) })}</p>}
    <ErrorLine error={error} />
    {(pending?.chat || failedChat) && <div className="make-links" role="status">
      {busy && <span>{t("等待回复")} · {steps[count]?.label}</span>}{chatLink(pending?.chat || failedChat)}
    </div>}
    {multi && next && !locked && count >= 2 && <div className="make-links">
      {finished ? <button className="link" type="button" onClick={() => change({ ...project, selected: next })}>
        {t("继续制作{p}", { p: platformName(next) })}<ChevronRight size={16} aria-hidden />
      </button> : <button type="button" className="link" onClick={() => {
        change({ ...project, selected: next, skipped: [...new Set([...project.skipped, platform])] });
      }}>{t("跳过本版")}</button>}
    </div>}
    {!finished && <div className="make-actions">
      {conflict ? <Link className="btn btn-primary" to={"/drafts/make?project=" + encodeURIComponent(conflict)}>{t("打开最新版本")}</Link> : busy ? <>
        {auto && <button type="button" className="btn btn-soft" onClick={pause}><Pause size={16} aria-hidden />{t("暂停交接")}</button>}
        <button type="button" className="btn btn-soft" disabled={!pending?.run} onClick={() => void stop()}><Square size={14} aria-hidden />{t("停止本步")}</button>
      </> : <button type="button" className="btn btn-primary" disabled={!canStart} onClick={() => void start()}>
        <Play size={16} aria-hidden />{error ? t("再试一次") : count || pending ? t("继续制作") : request ? t("确认分工并开始") : t("开始制作")}
      </button>}
    </div>}
    {!finished && <p className="set-foot">{setup
      ? multi ? t("每步新建对话。前两步共用，之后只交接共用资料和本版内容。各平台分别确认发布。")
        : t("每步新建对话，只把本次需求和前面各步的内容交给所选智能体。不会自动发布。")
      : multi ? t("创作中心只保留已提交的步骤。")
        : t("成稿可保存到创作中心。刷新或关闭页面后，已发出的任务仍可在对话里查看。")}</p>}
  </div>;
}
