import { ChevronLeft, History, LoaderCircle, Palette, Server, TriangleAlert } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { get, send } from "../../api";
import type { BotJob, HoAgent, ModelPick, Peer } from "../../api";
import { BotFace, randomFace } from "../../components/BotFace";
import { toast } from "../../components/Sheet";
import { useMedia } from "../../components/ui";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { useHunch } from "../../keep";
import { backForm, holdForm, jobKey, jobPath, keepForm, pullForm, takeForm, tieForm } from "./botform";
import { Dice, DressSheet, DutyField, FacePick, Making, NameField, PersonaField } from "./BotParts";
import { hostName, pickNow } from "./hochat";
import { HostowerTools } from "./HostowerTools";
import { Menu, Option } from "./Menu";
import { availableHomes, instanceAt } from "../shortcuts/receivers";
import { offerAssignment, verifyOrigin, type Proposal } from "./Specialist";
import { useModels } from "./useHostower";

// 新建智能体：挑样子、起名字、写设定，点一下就在 Hermes 里建好，接着直接和它聊。
// 叫什么、什么性格、管哪些事全由你写，这里只给一份空的提纲，不预设任何智能体。
// 命令由 Hostower 拼、照常判级；要不要批准看 Aleph 那个会话令牌在 Hostower 里设的档位。

const open = (b: BotJob | null) => b?.state === "pending" || b?.state === "running";

// 还没建好就去看别的了，后面由会话页接着问（botform.ts 记着有哪些）。
export function NewBot({ at, agents, proposal, onAt, onDone, onClose }: { at: Peer | null; agents: HoAgent[] | null; proposal?: Proposal; onAt: (p: Peer) => void; onDone: (p: Peer) => void; onClose: () => void }) {
  // 从推荐卡进入的表单只在当前页编辑，既不读取也不冲掉用户上次没写完的普通草稿。
  const [first] = useState(() => (at || proposal ? undefined : takeForm()));
  const [again, setAgain] = useState(!!first);
  const [job, setJob] = useState<BotJob | null>(first?.job ?? null);
  const [face, setFace] = useState(() => first?.face ?? randomFace());
  const [name, setName] = useState(first?.name ?? proposal?.name ?? "");
  const [duty, setDuty] = useState(first?.duty ?? proposal?.duty ?? "");
  const [persona, setPersona] = useState(first?.persona ?? proposal?.persona ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [dress, setDress] = useState(false); // 手机上挑形状和颜色的弹窗
  const wide = useMedia("(min-width: 900px)");
  const here = useRef(true); // 这一页还开着
  const homes = useMemo(() => availableHomes(agents ?? [], proposal?.directory), [agents, proposal]);
  const [home, setHome] = useState(first?.home ?? (proposal && homes.length === 1 ? homes[0].host : ""));
  const host = homes.find((a) => a.host === home) ?? (proposal ? undefined : homes.find((a) => a.own) ?? homes[0]);
  const label = (p: Peer) => proposal ? hostName(p, homes) + " / " + instanceAt(proposal.directory, p.host) : hostName(p, homes);
  const submitted = useRef("");

  // 模型：不选就和那个 Hermes 用一样的
  const [raw, setRaw] = useState<ModelPick>(first?.pick ?? {});
  const { choices: some, sure } = useModels(useMemo(() => (host ? [host] : []), [host]));
  const choices = some === "mixed" ? null : some; // 只问一个，不会是几种混着的
  const pick = pickNow(choices, raw, sure);
  const tune = useHunch("aleph.hunch.tune", sure && choices ? pick.efforts.length > 0 : undefined, true); // 清单读到之前“思考强度”那一行先占着，下面的不会再被推下去

  // 看着它建好：等批准时也问，批准以后这里自己接着往下走。离开再回来（网址里有编号）接着看
  const id = at?.profile ? `${at.host}/${at.profile}` : "";
  const state = job?.state;
  useEffect(() => {
    if (!at?.profile || (state && state !== "pending" && state !== "running")) return;
    const ctl = new AbortController();
    const ask = () =>
      document.visibilityState === "visible" &&
      get<{ bot: BotJob }>(jobPath(at.host, at.profile!, proposal?.directory.url), ctl.signal).then(
        ({ bot }) => {
          if (ctl.signal.aborted) return;
          setJob(bot);
          setError("");
        },
        (e: Error) => !ctl.signal.aborted && setError(e.message),
      );
    if (!state) void ask();
    const timer = window.setInterval(ask, 2500);
    return () => {
      ctl.abort();
      window.clearInterval(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id, state]);
  useEffect(() => {
    if (job?.state !== "ready") return;
    haptic("done");
    pullForm(jobKey(job));
    const peer = { host: job.host, kind: job.kind, profile: job.profile };
    if (proposal && submitted.current === jobKey(job)) {
      submitted.current = "";
      const ctl = new AbortController();
      void offerAssignment(proposal, peer, job.name, ctl.signal).then(() => {
        if (!ctl.signal.aborted) onDone(peer);
      });
      return () => ctl.abort();
    } else onDone(peer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [job?.state]);
  // 没建成的回到表单：填过的都放回去
  useEffect(() => {
    if (job?.state !== "denied" && job?.state !== "failed") return;
    const f = pullForm(jobKey(job));
    setName((x) => x || job.name);
    setDuty((x) => x || (f?.duty ?? ""));
    setPersona((x) => x || (f?.persona ?? ""));
    if (f) setHome(f.home);
    if (f) setRaw(f.pick);
    if (job.face) setFace(job.face);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [job?.state]);

  // 边写边存：没写完就走开、页面被关掉，下次点“新建”接着写
  const form = { name, duty, persona, face, home, pick: raw, job: job ?? undefined };
  const latest = useRef(form);
  latest.current = form;
  const writing = !proposal && !busy && !open(job) && job?.state !== "ready" && !(at?.profile && !job);
  const keeping = useRef(writing);
  keeping.current = writing;
  useEffect(() => {
    if (!writing) return;
    const timer = window.setTimeout(() => keepForm(latest.current), 300);
    return () => window.clearTimeout(timer);
  }, [writing, name, duty, persona, face, home, raw]);
  useEffect(() => {
    here.current = true;
    const flush = () => keeping.current && keepForm(latest.current);
    window.addEventListener("pagehide", flush);
    return () => {
      here.current = false;
      flush();
      window.removeEventListener("pagehide", flush);
    };
  }, []);
  const wipe = () => {
    setAgain(false);
    setJob(null);
    setName("");
    setDuty("");
    setPersona("");
    setFace(randomFace(face));
    setRaw({});
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!host || !name.trim() || busy) return;
    haptic("tap");
    setBusy(true);
    setError("");
    keeping.current = false;
    const target = proposal ? { version: 1 as const, url: proposal.directory.url, instance: instanceAt(proposal.directory, host.host)! } : undefined;
    const held = holdForm({ ...form, home: host.host, target });
    try {
      if (proposal) {
        await verifyOrigin(proposal, host.host);
        if (!here.current) return void pullForm(held);
      }
      const retry = job && !open(job) && job.host === host.host ? job.profile : "";
      const { bot } = await send<{ bot: BotJob }>("POST", "/hostower/bots", {
        host: host.host, url: target?.url, instance: target?.instance, name: name.trim(), duty: duty.trim(), persona: persona.trim(),
        face, retry, provider: pick.provider, model: pick.model, effort: pick.effort,
      });
      tieForm(held, bot);
      if (proposal && bot.kind === "hermes" && bot.profile && bot.host === host.host) submitted.current = jobKey(bot);
      if (!here.current) {
        // 等的时候去看别的了：不拽回来，说一声到哪一步了
        if (bot.state === "pending") toast.ok(t("{name} 在等你批准，到 Hostower 里批准以后就会接着建。", { name: bot.name }));
        return;
      }
      setJob(bot);
      onAt({ host: bot.host, kind: bot.kind, profile: bot.profile });
    } catch (x) {
      if (!here.current) {
        backForm(held, form.job);
        return toast.error(t("{name} 没有建成，填好的还在，点“新建”接着改。{why}", { name: name.trim(), why: (x as Error).message }));
      }
      pullForm(held); // 还在表单里，接着边写边存
      setError((x as Error).message);
    }
    setBusy(false);
  };

  const head = (go?: ReactNode) => (
    <header className="nb-head">
      <button type="button" className="round" aria-label={t("返回")} title={t("返回")} onClick={onClose}>
        <ChevronLeft size={22} aria-hidden />
      </button>
      <h2>{t("新建智能体")}</h2>
      {go}
    </header>
  );
  // 出错时表单可能已经往下滑了：滑回来让人看见
  const bad = error && (
    <p className="nb-note" role="alert" ref={(el) => el?.scrollIntoView({ block: "center" })}>
      <TriangleAlert size={16} aria-hidden />
      <span>{error}</span>
    </p>
  );

  if (open(job) || job?.state === "ready" || (at?.profile && !job)) {
    const wait = job?.state === "pending";
    return (
      <div className="nb nb-wait">
        {head()}
        <Making
          face={job?.face}
          mood={!job || wait ? "idle" : job.state === "ready" ? "happy" : "busy"}
          title={!job ? t("正在读取…") : wait ? t("等你批准") : job.state === "ready" ? t("{name} 建好了", { name: job.name }) : t("正在建 {name}", { name: job.name })}
          text={!job ? undefined : wait ? t("Aleph 在 Hostower 里的档位还没有设成“自动”，所以这一次要到那边批准。批准以后这里自动接着建。") : t("一般十几秒。建好以后直接带你去和它聊。")}
          at={wait ? job : undefined}
          running={state === "running"}
        >
          {bad}
        </Making>
      </div>
    );
  }

  const dice = <Dice face={face} onPick={setFace} />;
  return (
    <form className="nb" onSubmit={save}>
      {head(
        <button type="submit" className="btn btn-primary nb-go" disabled={busy || !name.trim() || !host}>
          {busy && <LoaderCircle size={17} className="spin" aria-hidden />}
          {t("创建")}
        </button>,
      )}
      <div className="nb-look">
        {wide ? (
          <>
            <BotFace face={face} size={112} live follow />
            <FacePick face={face} onPick={setFace} />
            {dice}
          </>
        ) : (
          <>
            <button type="button" className="nb-face" aria-label={t("换个样子")} onClick={() => setDress(true)}>
              <BotFace face={face} size={96} live follow />
            </button>
            <div className="nb-acts">
              <button type="button" className="nb-dice" onClick={() => setDress(true)}>
                <Palette size={16} aria-hidden />
                {t("换个样子")}
              </button>
              {dice}
            </div>
          </>
        )}
        {dress && !wide && <DressSheet face={face} onPick={setFace} onClose={() => setDress(false)} />}
      </div>
      <div className="nb-form">
        {agents && !homes.length && (
          <p className="nb-note">
            <TriangleAlert size={16} aria-hidden />
            <span>{proposal ? t("没有可明确识别的在线 Hermes 容器。请检查主机和实例。") : t("现在没有在线的容器版 Hermes，没有地方放新的智能体。")}</span>
          </p>
        )}
        {bad}
        {(job || again) && (
          <p className={job ? "nb-note" : "nb-note calm"}>
            {job ? <TriangleAlert size={16} aria-hidden /> : <History size={16} aria-hidden />}
            <span>
              {!job ? t("接着上次没写完的。") : job.state === "denied" ? t("上次没有批准，还没建。改好再点一次就行。") : t("上次没建成，改好再点一次会接着做完。")}
              {job?.state === "failed" && job.error && <small>{job.error}</small>}
            </span>
            <button type="button" className="nb-outline" onClick={wipe}>
              {t("重新写")}
            </button>
          </p>
        )}
        <NameField value={name} focus={window.matchMedia("(hover: hover)").matches} onChange={setName} />
        <DutyField value={duty} onChange={setDuty} />
        <PersonaField value={persona} rows={wide ? 8 : 5} onChange={setPersona} />
        <div className="field">
          <div className="nb-set">
            {(homes.length > 1 || (proposal && homes.length > 0)) && (
              <Menu disabled={busy} label={t("放在哪个 Hermes 里")} row={t("放在哪里")} icon={<Server size={18} aria-hidden />} value={host ? label(host) : t("选择 Hermes")}>
                {(close) =>
                  homes.map((a) => (
                    <Option
                      key={a.host}
                      on={a.host === host?.host}
                      title={label(a)}
                      onPick={() => {
                        setHome(a.host);
                        close();
                      }}
                    />
                  ))
                }
              </Menu>
            )}
            <HostowerTools rows tune={choices ? pick.efforts.length > 0 : tune} choices={choices} pick={pick} onPick={setRaw} canWrite={false} write={false} onWrite={() => {}} />
          </div>
          <small className="nb-tip">{t("不选就和 Hermes 用一样的")}</small>
        </div>
      </div>
    </form>
  );
}
