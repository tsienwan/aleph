import { ChevronLeft, Dices, ExternalLink, History, ListPlus, LoaderCircle, Palette, Server, TriangleAlert } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, FormEvent, ReactNode } from "react";
import { get, send } from "../../api";
import type { BotJob, HoAgent, HoModels, ModelPick, Peer } from "../../api";
import { BotFace, faceColor, faceColors, faceShapes, parseFace, randomFace } from "../../components/BotFace";
import { Sheet, toast } from "../../components/Sheet";
import { useMedia } from "../../components/ui";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { backForm, holdForm, jobKey, keepForm, pullForm, takeForm, tieForm } from "./botform";
import { choicesOf, fixPick, peerKey, peerQuery } from "./hochat";
import { HostowerTools } from "./HostowerTools";
import { Menu, Option } from "./Menu";

// 新建智能体：挑样子、起名字、写设定，点一下就在 Hermes 里建好，接着直接和它聊。
// 叫什么、什么性格、管哪些事全由你写，这里只给一份空的提纲，不预设任何智能体。
// 命令由 Hostower 拼、照常判级；要不要批准看 Aleph 那个会话令牌在 Hostower 里设的档位。

const open = (b: BotJob | null) => b?.state === "pending" || b?.state === "running";

// 还没建好就去看别的了，后面由会话页接着问（botform.ts 记着有哪些）。
export function NewBot({ at, agents, onAt, onDone, onClose }: { at: Peer | null; agents: HoAgent[] | null; onAt: (p: Peer) => void; onDone: (p: Peer) => void; onClose: () => void }) {
  const [first] = useState(() => (at ? undefined : takeForm())); // 上次没写完的，或者没建成的
  const [again, setAgain] = useState(!!first);
  const [job, setJob] = useState<BotJob | null>(first?.job ?? null);
  const [face, setFace] = useState(() => first?.face ?? randomFace());
  const [name, setName] = useState(first?.name ?? "");
  const [duty, setDuty] = useState(first?.duty ?? "");
  const [persona, setPersona] = useState(first?.persona ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [dress, setDress] = useState(false); // 手机上挑形状和颜色的弹窗
  const wide = useMedia("(min-width: 900px)");
  const here = useRef(true); // 这一页还开着
  const homes = useMemo(() => (agents ?? []).filter((a) => a.kind === "hermes" && a.container && !a.profile && a.online), [agents]);
  const [home, setHome] = useState(first?.home ?? "");
  const host = homes.find((a) => a.host === home) ?? homes.find((a) => a.own) ?? homes[0];

  // 模型：不选就和那个 Hermes 用一样的
  const [models, setModels] = useState<Record<string, HoModels>>({});
  const [raw, setRaw] = useState<ModelPick>(first?.pick ?? {});
  const base = host ? peerKey(host) : "";
  useEffect(() => {
    if (!host || models[base]) return;
    get<HoModels>(`/hostower/models?${new URLSearchParams(peerQuery(host))}`).then(
      (m) => setModels((x) => ({ ...x, [base]: m })),
      () => setModels((x) => ({ ...x, [base]: { caps: null, efforts: [] } })),
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [base]);
  const choices = models[base] ? choicesOf([models[base]]) : null;
  const pick = choices ? fixPick(choices, raw) : { provider: "", model: "", name: "", effort: "", efforts: [] };

  // 看着它建好：等批准时也问，批准以后这里自己接着往下走。离开再回来（网址里有编号）接着看
  const id = at?.profile ? `${at.host}/${at.profile}` : "";
  const state = job?.state;
  useEffect(() => {
    if (!at?.profile || (state && state !== "pending" && state !== "running")) return;
    const ctl = new AbortController();
    const ask = () =>
      document.visibilityState === "visible" &&
      get<{ bot: BotJob }>(`/hostower/bots/${encodeURIComponent(at.host)}/${encodeURIComponent(at.profile!)}`, ctl.signal).then(
        ({ bot }) => {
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
    onDone({ host: job.host, kind: job.kind, profile: job.profile });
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
  const writing = !busy && !open(job) && job?.state !== "ready" && !(at?.profile && !job);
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
    const held = holdForm({ ...form, home: host.host });
    try {
      const retry = job && !open(job) && job.host === host.host ? job.profile : "";
      const { bot } = await send<{ bot: BotJob }>("POST", "/hostower/bots", { host: host.host, name: name.trim(), duty: duty.trim(), persona: persona.trim(), face, retry, provider: pick.provider, model: pick.model, effort: pick.effort });
      tieForm(held, bot);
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
        <div className="nb-making">
          <BotFace face={job?.face} size={112} live mood={!job || wait ? "idle" : job.state === "ready" ? "happy" : "busy"} />
          <h3>{!job ? t("正在读取…") : wait ? t("等你批准") : job.state === "ready" ? t("{name} 建好了", { name: job.name }) : t("正在建 {name}", { name: job.name })}</h3>
          {job && (
            <p>
              {wait
                ? t("Aleph 在 Hostower 里的档位还没有设成“自动”，所以这一次要到那边批准。批准以后这里自动接着建。")
                : t("一般十几秒。建好以后直接带你去和它聊。")}
            </p>
          )}
          {wait && job.wait?.approve_url && (
            <a className="btn btn-primary" href={job.wait.approve_url} target="_blank" rel="noopener noreferrer">
              {t("去批准")}
              <ExternalLink size={15} strokeWidth={2} aria-hidden />
            </a>
          )}
          {wait && job.tier_url && (
            <a className="nb-tier" href={job.tier_url} target="_blank" rel="noopener noreferrer">
              {t("设成“自动”，以后不用批准")}
            </a>
          )}
          {state === "running" && (
            <span className="nb-bar" aria-hidden>
              <i />
            </span>
          )}
          {bad}
        </div>
      </div>
    );
  }

  const optional = <small>{t("可以不填")}</small>;
  const dice = (
    <button type="button" className="nb-dice" onClick={() => setFace(randomFace(face))}>
      <Dices size={16} aria-hidden />
      {t("随机换一个")}
    </button>
  );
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
        {dress && !wide && (
          <Sheet title={t("换个样子")} onClose={() => setDress(false)}>
            <div className="nb-look nb-dress">
              <BotFace face={face} size={96} live />
              <FacePick face={face} onPick={setFace} />
              {dice}
            </div>
          </Sheet>
        )}
      </div>
      <div className="nb-form">
        {agents && !homes.length && (
          <p className="nb-note">
            <TriangleAlert size={16} aria-hidden />
            <span>{t("现在没有在线的容器版 Hermes，没有地方放新的智能体。")}</span>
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
        <label className="field">
          <span>{t("名字")}</span>
          <input value={name} maxLength={40} autoComplete="off" autoFocus={window.matchMedia("(hover: hover)").matches} placeholder={t("你怎么叫它")} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="field">
          <span>
            {t("一句话介绍")} {optional}
          </span>
          <input value={duty} maxLength={300} autoComplete="off" placeholder={t("它负责什么")} onChange={(e) => setDuty(e.target.value)} />
        </label>
        <div className="field">
          <span className="nb-label">
            <label htmlFor="nb-persona">
              {t("设定")} {optional}
            </label>
            {!persona.trim() && (
              <button type="button" className="nb-outline" onClick={() => setPersona(t("性格和语气：\n\n负责什么：\n\n不做什么：\n\n资料从哪里来：\n\n哪些事先问我："))}>
                <ListPlus size={15} aria-hidden />
                {t("用提纲写")}
              </button>
            )}
          </span>
          <textarea id="nb-persona" rows={wide ? 8 : 5} maxLength={8000} value={persona} placeholder={t("它是什么性格、管哪些事、资料从哪里来、哪些事要先问你，都由你定。先空着也行：建好以后直接告诉它，它会记住。")} onChange={(e) => setPersona(e.target.value)} />
        </div>
        <div className="field">
          <div className="nb-set">
            {homes.length > 1 && host && (
              <Menu label={t("放在哪个 Hermes 里")} row={t("放在哪里")} icon={<Server size={18} aria-hidden />} value={host.host}>
                {(close) =>
                  homes.map((a) => (
                    <Option
                      key={a.host}
                      on={a.host === host.host}
                      title={a.host}
                      onPick={() => {
                        setHome(a.host);
                        close();
                      }}
                    />
                  ))
                }
              </Menu>
            )}
            <HostowerTools rows choices={choices} pick={pick} onPick={setRaw} canWrite={false} write={false} onWrite={() => {}} />
          </div>
          <small className="nb-tip">{t("不选就和 Hermes 用一样的")}</small>
        </div>
      </div>
    </form>
  );
}

// FacePick 是挑形状和颜色：电脑上一直摆在旁边，手机上在弹窗里。
function FacePick({ face, onPick }: { face: string; onPick: (f: string) => void }) {
  const [shape, color] = parseFace(face);
  return (
    <>
      <div className="nb-shapes" role="radiogroup" aria-label={t("形状")}>
        {faceShapes.map((s, i) => (
          <button key={s} type="button" role="radio" aria-checked={s === shape} aria-label={`${t("形状")} ${i + 1}`} className={s === shape ? "bf-hover on" : "bf-hover"} onClick={() => onPick(`${s}.${color}`)}>
            <BotFace face={`${s}.${color}`} size={36} />
          </button>
        ))}
      </div>
      <div className="nb-colors" role="radiogroup" aria-label={t("颜色")}>
        {faceColors.map((c, i) => (
          <button key={c} type="button" role="radio" aria-checked={c === color} aria-label={`${t("颜色")} ${i + 1}`} className={c === color ? "on" : ""} style={{ "--c": faceColor(`.${c}`) } as CSSProperties} onClick={() => onPick(`${shape}.${c}`)} />
        ))}
      </div>
    </>
  );
}
