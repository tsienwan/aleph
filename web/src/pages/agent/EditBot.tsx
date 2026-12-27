import { ArrowDown, ArrowUp, Brain, ExternalLink, History, LoaderCircle, Palette, Plus, RefreshCw, Sparkles, TriangleAlert, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent } from "react";
import { get, send } from "../../api";
import type { BotChange, BotFallback, BotJob, HoAgent, ModelRef } from "../../api";
import { BotFace } from "../../components/BotFace";
import { Sheet, ask, toast } from "../../components/Sheet";
import { useMedia } from "../../components/ui";
import { haptic } from "../../haptics";
import { k, t } from "../../i18n";
import { usePatient } from "../../keep";
import { suspect } from "../../net";
import { RadioCards } from "../settings/parts";
import { blocked, changesOf, draftOf, everything, isEmpty, keepDraft, mainOf, moved, mustDrop, nowOf, oddOf, openEdits, ownList, sameHouse, sameModel } from "./botedit";
import type { BotNow } from "./botedit";
import { jobKey } from "./botform";
import { DressSheet, DutyField, Making, NameField, PersonaField } from "./BotParts";
import { editEfforts, type Choices } from "./hochat";
import { ModelGroups, effortName } from "./HostowerTools";
import { Menu, Option } from "./Menu";
import { useEditModels } from "./useHostower";

// 修改一个智能体：头像、名字、介绍、设定、默认模型和备用模型，每个智能体各改各的。
// 打开时先读一次现在的内容，读到才画表单；只把改过的几项交给 Hostower，要不要批准看 Aleph 那个会话令牌在 Hostower 里设的档位。
// 改了一半就关掉的留在这台设备上（botedit.ts），再打开接着改；交出去以后关掉窗口，由会话页接着问（useEditsAway）。

type Job = NonNullable<NonNullable<BotJob["edit"]>["job"]>;
const going = (j?: Job) => j?.state === "pending" || j?.state === "running";
const pathOf = (key: string) => {
  const i = key.lastIndexOf("/"); // 编号里没有 /，主机名里可能有
  return `/hostower/bots/${encodeURIComponent(key.slice(0, i))}/${encodeURIComponent(key.slice(i + 1))}`;
};
const glide = () => (matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth"); // 系统里关了动效就直接到
const read = (key: string, signal?: AbortSignal) => get<{ bot: BotJob }>(pathOf(key), signal).then((d) => d.bot);

// notDone 是关掉窗口以后才知道没改成时说的话。
const notDone = (name: string, why: string) => t("{name} 没有改成，改过的还在，再打开“修改”接着改。{why}", { name, why });
const whyNot = (j: Job) => (j.state === "denied" ? t("这次没有批准。") : (j.error ?? ""));

// useEditsAway 接着问交出去、又关掉了窗口的那几个：改好了、没改成都说一声。now 是正开着窗口的那一个，由它自己问。
export function useEditsAway(on: boolean, now: string, onDone: (key: string) => void) {
  const done = useRef(onDone);
  done.current = onDone;
  useEffect(() => {
    if (!on) return;
    let stop = false;
    let round = 0;
    const asking = new Set<string>();
    const misses = new Map<string, number>();
    const look = () => {
      if (document.visibilityState !== "visible") return;
      round++;
      for (const k of openEdits()) {
        if (k === now || asking.has(k) || round % Math.min(2 ** (misses.get(k) ?? 0), 16)) continue; // 一直连不上就隔得越来越久
        asking.add(k);
        read(k)
          .then(
            (bot) => {
              misses.delete(k);
              const job = bot.edit?.job;
              const mine = draftOf(k);
              if (stop || going(job) || !mine?.sent) return;
              if (job) {
                keepDraft(k, { change: mine.change });
                return toast.error(notDone(bot.name, whyNot(job)));
              }
              keepDraft(k, null);
              toast.ok(t("{name} 改好了", { name: bot.name }));
              done.current(k);
            },
            (e: Error & { code?: string }) => {
              misses.set(k, (misses.get(k) ?? 0) + 1);
              if (e.code === "hostower_gone") keepDraft(k, null); // 智能体已经删掉了
            },
          )
          .finally(() => asking.delete(k));
      }
    };
    const timer = window.setInterval(look, 4000);
    document.addEventListener("visibilitychange", look); // 到 Hostower 里批准完切回来，马上问
    return () => {
      stop = true;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", look);
    };
  }, [on, now]);
}

export function EditBot({ card, onDone, onClose }: { card: HoAgent; onDone: (key: string) => void; onClose: () => void }) {
  const key = jobKey(card);
  const [bot, setBot] = useState<BotJob | null>(null); // 最后读到的
  const [form, setForm] = useState<BotNow | null>(null);
  const [redo, setRedo] = useState<string[]>([]); // 上次没做成的是哪几项：再存时一起交
  const [again, setAgain] = useState(false); // 接着上次没改完的
  const [away, setAway] = useState(""); // 打开时没读到，为什么
  const [slow, setSlow] = useState(false);
  const [lost, setLost] = useState(""); // 正等着做完，连着几次都问不到，为什么
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ text: string; web?: boolean } | null>(null);
  const [dress, setDress] = useState(false);
  const wide = useMedia("(min-width: 900px)");
  const box = useRef<HTMLFormElement>(null);
  const here = useRef(true); // 窗口还开着
  const waited = useRef(false); // 刚才还没做完
  const out = useRef({ onDone, onClose });
  out.current = { onDone, onClose };
  const models = useEditModels(card);
  const home = useEditModels({ host: card.host, kind: card.kind });

  const was = useMemo(() => (bot ? nowOf(bot) : null), [bot]);
  const job = bot?.edit?.job;
  const open = going(job);
  const stuck = !!job && !open; // 上次没批准或者没做成
  const change = was && form ? changesOf(was, form, redo) : {};
  const dirty = !isEmpty(change);
  const hermes = bot?.edit?.hermes ?? null;
  const main = form ? mainOf(form.tune, hermes) : null;
  const drop = form ? mustDrop(form, main, change) : [];
  const can = !!form && !busy && (dirty || stuck) && !blocked(form, change);

  // meet 是读到一份以后该画什么：没做完的画进度；不然画表单，上次改了一半的叠上去
  const meet = useCallback(
    (b: BotJob) => {
      const now = nowOf(b);
      if (!now) return setAway(t("Hostower 没有给出它现在的内容，到那边改。"));
      setAway("");
      setLost("");
      setBot(b);
      const j = b.edit!.job;
      const mine = draftOf(key);
      const half = mine?.change ?? {};
      const same = isEmpty(changesOf(now, { ...now, ...half }));
      const over = waited.current && !going(j);
      waited.current = going(j);
      if (going(j)) {
        setError(null);
        if (mine && j!.wait && same) keepDraft(key, { change: half, sent: true }); // 交出去了，只是没等到回音
        return;
      }
      if (mine?.sent && !j) {
        // 交出去的做完了
        keepDraft(key, null);
        haptic("done");
        toast.ok(t("已改好"));
        out.current.onDone(key);
        return out.current.onClose();
      }
      if (over) out.current.onDone(key); // 别处改的也做完了：名单跟着换
      if (mine?.sent) keepDraft(key, { change: half });
      setForm({ ...now, ...half });
      setRedo(j ? Object.keys(half) : []);
      setAgain(!j && !same);
    },
    [key],
  );

  // 打开时读一次；没做完的隔一会儿再问，刚交出去的那一下问得快一点
  const [nth, setNth] = useState(0); // 第几次重试
  const state = open ? job!.state : "";
  useEffect(() => {
    if (bot && !state) return;
    const ctl = new AbortController();
    let timer = 0;
    let wait = 1000;
    let asking = false;
    let misses = 0;
    const look = async () => {
      if (!bot || document.visibilityState === "visible")
        try {
          asking = true;
          const b = await read(key, ctl.signal);
          if (ctl.signal.aborted) return;
          misses = 0;
          meet(b);
        } catch (e) {
          if (ctl.signal.aborted) return;
          // 做到哪一步问不到就过一会儿再问，不换画面，几次都问不到才写一句为什么；智能体没了才换
          if (!bot || (e as { code?: string }).code === "hostower_gone") return setAway((e as Error).message);
          if (++misses >= 3) setLost((e as Error).message);
        } finally {
          asking = false;
        }
      if (!bot) return;
      timer = window.setTimeout(look, wait);
      wait = 2500;
    };
    // 到 Hostower 里批准完切回来，马上问
    const back = () => {
      if (!bot || asking || document.visibilityState !== "visible") return;
      window.clearTimeout(timer);
      wait = 1000;
      void look();
    };
    document.addEventListener("visibilitychange", back);
    if (bot) timer = window.setTimeout(look, wait);
    else void look();
    return () => {
      ctl.abort();
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", back);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, !bot, state, nth, meet]);
  useEffect(() => {
    if (bot || away) return;
    const timer = window.setTimeout(() => {
      setSlow(true);
      suspect(); // 也可能是连不上了
    }, 8000);
    return () => window.clearTimeout(timer);
  }, [!bot, away, nth]); // eslint-disable-line react-hooks/exhaustive-deps
  const retry = () => {
    setBot(null);
    setAway("");
    setSlow(false);
    setNth(nth + 1);
  };

  // 边改边存：窗口关掉、页面被关掉，再打开接着改
  const half = useRef<BotChange | null>(null);
  half.current = form && !busy && !open ? change : null;
  const flush = useCallback(() => {
    if (half.current) keepDraft(key, { change: half.current });
  }, [key]);
  const draft = JSON.stringify(half.current);
  useEffect(() => {
    const timer = window.setTimeout(flush, 300);
    return () => window.clearTimeout(timer);
  }, [draft, flush]);
  useEffect(() => {
    here.current = true;
    window.addEventListener("pagehide", flush);
    return () => {
      here.current = false;
      flush();
      window.removeEventListener("pagehide", flush);
    };
  }, [flush]);

  // 没批准、没做成的说明在表单最上面，存的时候多半已经往下滑了
  useEffect(() => {
    if (stuck) box.current?.closest(".sheet-body")?.scrollTo({ top: 0 });
  }, [bot, stuck]);

  const set = (x: Partial<BotNow>) => form && setForm({ ...form, ...x });
  const reset = () => {
    setForm(was);
    setRedo([]);
    setAgain(false);
    setError(null);
  };
  const cancel = async () => {
    if (dirty) {
      if (!(await ask(t("改过的还没有保存，不要了？"), t("不要了"), { danger: true, no: t("接着改") }))) return;
      half.current = {};
      keepDraft(key, null);
    }
    onClose();
  };
  // 点右上角、按 Esc 关掉的，改过的留着
  const leave = () => {
    if (half.current && !isEmpty(half.current)) toast.ok(t("改过的先留着，再打开“修改”接着改。"));
    onClose();
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!can || !form || !was) return;
    haptic("tap");
    if (drop.length) {
      // 默认模型又排在备用里：带到那一行去，原因和去掉它的按钮都在那里
      const row = box.current?.querySelector(".fb-bad")?.closest(".fb-row");
      row?.querySelector<HTMLElement>('[data-act="x"]')?.focus({ preventScroll: true });
      return row?.scrollIntoView({ block: "center", behavior: glide() });
    }
    const body = dirty ? change : changesOf(was, form, everything);
    keepDraft(key, { change: body });
    setBusy(true);
    setError(null);
    try {
      const { bot: b } = await send<{ bot: BotJob }>("PUT", pathOf(key), body);
      const j = b.edit?.job;
      if (j?.state === "denied") {
        // 刚交的不会马上被拒绝：这是说和现在的一样，没有提交，还留着上一次的结果
        keepDraft(key, null);
        toast.ok(t("和现在的一样，没有要改的。"));
        if (here.current) onClose();
        return;
      }
      keepDraft(key, { change: body, sent: !j || going(j) });
      if (here.current) meet(b);
      else if (!j) {
        keepDraft(key, null);
        toast.ok(t("{name} 改好了", { name: b.name }));
        onDone(key);
      } else if (j.state === "pending") toast.ok(t("{name} 的修改在等你批准，到 Hostower 里批准以后就会改好。", { name: b.name }));
      else if (!going(j)) toast.error(notDone(b.name, whyNot(j)));
    } catch (x) {
      const err = x as Error & { code?: string };
      if (!here.current) return toast.error(notDone(card.name || form.name, err.message));
      setError({ text: err.message, web: err.code === "bot_edit_web" });
      if (err.code === "bot_edit_busy") read(key).then((b) => here.current && going(b.edit?.job) && setBot(b), () => null); // 别处刚改过：换成等它做完的画面，这里改的留着
    }
    setBusy(false);
  };

  const patient = usePatient(!bot);
  const drawn = !!form && !open && (!!models.choices || !patient); // 模型的名字也等一等，不先写编号再换掉
  // 别处改的只知道做到哪一步；另一台设备上从 Aleph 改的，已经在做时也分不出来，所以不说是谁改的
  const mine = open && (!!job!.wait || !!draftOf(key)?.sent);
  const web = card.url && (
    <a className="nb-tier" href={card.url} target="_blank" rel="noopener noreferrer">
      {t("在 Hostower 里修改")}
      <ExternalLink size={14} strokeWidth={2} aria-hidden />
    </a>
  );
  return (
    <Sheet wide keep quiet title={t("修改智能体")} onClose={leave}>
      <form className="be" onSubmit={save} ref={box}>
        {open && !away ? (
          <Making
            face={bot!.face}
            mood={job!.state === "pending" ? "idle" : "busy"}
            title={!mine ? t("上一次的改动还没做完") : job!.state === "pending" ? t("等你在 Hostower 里批准") : t("正在改 {name}", { name: bot!.name })}
            text={!mine ? (job!.state === "pending" ? t("它在等你到 Hostower 里批准，有了结果这里就能接着改。") : t("等它做完，这里就能接着改。")) : job!.state === "pending" ? t("Aleph 在 Hostower 里的档位还没有设成“自动”，所以这一次要到那边批准。批准以后自动改好，窗口可以先关掉。") : t("一般十几秒。窗口可以先关掉，改好了会说一声。")}
            at={mine ? job : undefined}
            running={job!.state === "running"}
          >
            {!mine && web}
            {lost && (
              <p className="nb-note" role="status">
                <TriangleAlert size={16} aria-hidden />
                <span>{lost}</span>
              </p>
            )}
          </Making>
        ) : away ? (
          <div className="be-off" role="alert">
            <TriangleAlert size={26} strokeWidth={1.8} aria-hidden />
            <h3>{t("没读到它现在的内容")}</h3>
            <p>{away}</p>
            <button type="button" className="btn btn-soft" onClick={retry}>
              {t("再试一次")}
            </button>
            {web}
          </div>
        ) : !drawn ? (
          <div className="be-off be-wait" role="status">
            <LoaderCircle size={26} strokeWidth={1.8} className="spin" aria-hidden />
            <p className={slow ? "" : "sr-only"}>{slow ? t("网络有点慢，还在加载…") : t("正在读取…")}</p>
            {slow && (
              <button type="button" className="btn btn-soft" onClick={retry}>
                {t("再试一次")}
              </button>
            )}
          </div>
        ) : (
          <>
            {(stuck || again) && (
              <p className={stuck ? "nb-note" : "nb-note calm"}>
                {stuck ? <TriangleAlert size={16} aria-hidden /> : <History size={16} aria-hidden />}
                <span>
                  {!stuck ? t("接着上次没改完的。") : job!.state === "failed" ? t("上次的修改没有写进 Hermes，再存一次试试。") : redo.length ? t("上次的修改没有批准，改过的还在。再存一次就会重新提交。") : t("上次的修改没有批准。还想改的话，改好再存一次。")}
                  {stuck && job!.error && <small>{job!.error}</small>}
                </span>
                {again && (
                  <button type="button" className="nb-outline" onClick={reset}>
                    {t("还原")}
                  </button>
                )}
              </p>
            )}
            <div className="be-form" inert={busy}>
              <div className="be-who">
                <div className="be-look">
                  <button type="button" className="nb-face" aria-label={t("换个样子")} onClick={() => setDress(true)}>
                    <BotFace face={form.face} size={wide ? 88 : 76} live follow />
                  </button>
                  <button type="button" className="nb-dice" onClick={() => setDress(true)}>
                    <Palette size={16} aria-hidden />
                    {t("换个样子")}
                  </button>
                </div>
                <NameField value={form.name} onChange={(name) => set({ name })} />
                <DutyField value={form.duty} onChange={(duty) => set({ duty })} />
                <PersonaField value={form.persona} rows={5} onChange={(persona) => set({ persona })} />
              </div>
              <div className="be-model">
                <Tune form={form} hermes={hermes} models={models} home={home} onChange={(tune) => set({ tune })} />
                <Backup key={again ? "half" : "whole"} value={form.fallback} main={main} chain={hermes?.fallback ?? null} odd={oddOf(bot!.edit!, form.fallback.mode)} max={bot!.edit!.maxFallback || 3} choices={models.choices} drop={drop} onChange={(fallback) => set({ fallback })} />
              </div>
            </div>
            <div className="sheet-actions">
              {error && (
                <p className="be-error" role="alert">
                  <TriangleAlert size={16} aria-hidden />
                  <span>
                    {error.text} {error.web && web}
                  </span>
                </p>
              )}
              <button type="button" className="btn btn-soft" onClick={cancel} disabled={busy}>
                {t("取消")}
              </button>
              <button type="submit" className="btn btn-primary" disabled={!can}>
                {busy && <LoaderCircle size={17} className="spin" aria-hidden />}
                {t("保存")}
              </button>
            </div>
          </>
        )}
      </form>
      {dress && form && <DressSheet cover face={form.face} onPick={(face) => set({ face })} onClose={() => setDress(false)} />}
    </Sheet>
  );
}

// find 是清单里的这个模型；登录过期的、Hostower 还没读到的不在里面，照编号写。
function find(c: Choices | null, m: ModelRef) {
  for (const p of c?.providers ?? []) {
    const x = p.models.find((x) => sameModel(m, { provider: p.id, model: x.id }));
    if (x) return { name: x.name, house: p.name, efforts: x.efforts };
  }
}
const houseOf = (c: Choices | null, p: string) => [...(c?.providers ?? []), ...(c?.expired ?? [])].find((x) => sameHouse(x.id, p))?.name ?? p;

// Tune 是默认模型和思考强度两行。现在用的不在清单里时照样留着，不自己换掉。
type ModelList = ReturnType<typeof useEditModels>;
function Tune({ form, hermes, models, home, onChange }: { form: BotNow; hermes: ModelRef | null; models: ModelList; home: ModelList; onChange: (v: BotNow["tune"]) => void }) {
  const { tune } = form;
  const { choices } = models;
  const own = tune.model ? find(choices, tune) : undefined;
  const base = hermes?.model ? (find(home.choices, hermes)?.name ?? hermes.model) : (home.choices?.now ?? "");
  const efforts = editEfforts(choices, home.choices, tune.model, own?.efforts) ?? [];
  const steps = tune.effort && !efforts.includes(tune.effort) ? [tune.effort, ...efforts] : efforts;
  const fit = (list: string[]) => (list.includes(tune.effort) ? tune.effort : "");
  const loading = models.loading || home.loading;
  const current = tune.model ? choices : home.choices;
  const limited = current?.known && (!tune.model || own) && !efforts.length;
  const message = loading ? t("正在读取…")
    : models.failed || (!tune.model && home.failed) ? t("模型清单读取失败，已保留当前选择。")
    : !current?.known && efforts.length ? t("尚未获取模型清单，仅列出 Hermes 的通用思考强度。")
    : !current?.known || !choices?.providers.length ? t("尚未获取可选模型。")
    : tune.model && !own ? t("当前模型不在清单中，已保留原设置。") : "";
  return (
    <div className="field">
      <div className="nb-set">
        <Menu label={t("默认模型")} row={t("默认模型")} icon={<Sparkles size={18} aria-hidden />} value={tune.model ? (own?.name ?? tune.model) : t("跟着 Hermes")} tail={tune.model ? undefined : base}>
          {(close) => (
            <>
              <Option
                on={!tune.model}
                title={t("跟着 Hermes")}
                hint={base ? t("现在是 {model}", { model: base }) : undefined}
                onPick={() => {
                  if (tune.model) onChange({ provider: "", model: "", effort: fit(home.choices?.follow ?? []) });
                  close();
                }}
              />
              {tune.model && !own && <Option on title={tune.model} hint={houseOf(choices, tune.provider)} onPick={close} />}
              <ModelGroups
                choices={choices}
                hint={message}
                on={(m) => !!tune.model && sameModel(m, tune)}
                onPick={(m, efforts) => {
                  if (!sameModel(m, tune) || !tune.provider) onChange({ ...m, effort: fit(efforts) });
                  close();
                }}
              />
            </>
          )}
        </Menu>
        <Menu label={t("思考强度")} row={t("思考强度")} icon={<Brain size={18} aria-hidden />} value={tune.effort ? effortName(tune.effort) : limited ? t("强度不能调") : t("默认")} disabled={!steps.length}>
          {(close) => (
            <>
              {["", ...steps].map((v) => (
                <Option
                  key={v}
                  on={tune.effort === v}
                  title={effortName(v)}
                  hint={v === "" ? t("用模型自己的默认") : undefined}
                  onPick={() => {
                    onChange({ ...tune, effort: v });
                    close();
                  }}
                />
              ))}
              {message && <p className="mpick-hint">{message}</p>}
            </>
          )}
        </Menu>
      </div>
      <div className="be-model-read nb-tip">
        {message && <span role="status">{message}</span>}
        <button type="button" className="link" disabled={loading} onClick={() => { models.reload(); home.reload(); }}>
          <RefreshCw size={14} className={loading ? "spin" : undefined} aria-hidden />{t("重新读取模型")}
        </button>
      </div>
    </div>
  );
}

const modes: { key: BotFallback["mode"]; label: string }[] = [
  { key: "follow", label: k("跟着 Hermes") },
  { key: "own", label: k("自己选") },
  { key: "off", label: k("不用备用") },
];

// Backup 是备用模型：跟着 Hermes、自己排几个、不用备用。odd 是另外有几个这里改不了的；drop 是和默认模型一样、要先去掉才能存的。
function Backup({ value, main, chain, odd, max, choices, drop, onChange }: { value: BotFallback; main: ModelRef | null; chain: ModelRef[] | null; odd: number; max: number; choices: Choices | null; drop: ModelRef[]; onChange: (v: BotFallback) => void }) {
  const [kept, setKept] = useState(value.mode === "own" ? value.list : null); // 换到别的又换回来，刚才排的还在
  const part = useRef<HTMLDivElement>(null);
  const box = useRef<HTMLOListElement>(null);
  const pick = (mode: BotFallback["mode"]) => {
    if (mode === value.mode) return;
    if (value.mode === "own") setKept(value.list);
    onChange({ mode, list: mode === "own" ? (kept ?? ownList(chain ?? [], main, max)) : [] });
    part.current?.scrollIntoView({ block: "nearest", behavior: glide() }); // 手机上选的时候下面几行常在屏幕外
  };
  const put = (list: ModelRef[]) => onChange({ mode: "own", list });
  // 挪了、去掉了一个以后，焦点跟着它走，不掉到页面上去
  const refocus = useRef<{ i: number; act: string } | null>(null);
  useEffect(() => {
    const f = refocus.current;
    refocus.current = null;
    if (!f) return;
    const row = box.current?.children[Math.min(f.i, box.current.children.length - 1)];
    (row?.querySelector<HTMLElement>(`[data-act="${f.act}"]:not(:disabled)`) ?? row?.querySelector<HTMLElement>("button:not(:disabled)"))?.focus();
  }, [value]);
  const row = (m: ModelRef, i: number, acts: boolean) => {
    const x = find(choices, m);
    const house = x?.house ?? houseOf(choices, m.provider);
    const over = !x && !!choices?.expired.some((e) => sameHouse(e.id, m.provider));
    return (
      <li key={`${m.provider}/${m.model}`} className="fb-row">
        <span className="fb-n">{i + 1}</span>
        <span className="fb-name">
          <b>{x?.name ?? m.model}</b>
          <small>{house}</small>
          {drop.includes(m) ? <small className="fb-bad">{t("它已经是默认模型了，去掉它才能保存。")}</small> : main && sameModel(m, main) && <small>{t("它就是默认模型，轮到时会跳过。")}</small>}
          {over && <small>{t("这一家的登录过期了，重新登录以后才用得上。")}</small>}
        </span>
        {acts && (
          <span className="fb-acts">
            {value.list.length > 1 &&
              ([-1, 1] as const).map((by) => (
                <button
                  key={by}
                  type="button"
                  data-act={by}
                  disabled={!value.list[i + by]}
                  aria-label={`${by < 0 ? t("上移") : t("下移")} ${m.model}`}
                  title={by < 0 ? t("上移") : t("下移")}
                  onClick={() => {
                    refocus.current = { i: i + by, act: String(by) };
                    put(moved(value.list, i, by));
                  }}
                >
                  {by < 0 ? <ArrowUp size={17} aria-hidden /> : <ArrowDown size={17} aria-hidden />}
                </button>
              ))}
            <button
              type="button"
              data-act="x"
              aria-label={`${t("移除")} ${m.model}`}
              title={t("移除")}
              onClick={() => {
                refocus.current = { i, act: "x" };
                put(value.list.filter((_, k) => k !== i));
              }}
            >
              <X size={17} aria-hidden />
            </button>
          </span>
        )}
      </li>
    );
  };
  return (
    <div className="field be-back" ref={part}>
      <span aria-hidden>{t("备用模型")}</span>
      <RadioCards label={t("备用模型")} className="segments" item="segment" items={modes} value={value.mode} onPick={pick}>
        {(_, __, name) => name}
      </RadioCards>
      {value.mode === "follow" &&
        (chain?.length ? <ol className="nb-set still">{chain.map((m, i) => row(m, i, false))}</ol> : !odd && <p className="nb-tip">{chain ? t("Hermes 还没设备用模型。") : t("还没读到 Hermes 现在的备用模型。")}</p>)}
      {value.mode === "own" && (
        <ol className="nb-set" ref={box}>
          {value.list.map((m, i) => row(m, i, true))}
          {value.list.length < max && (
            <li>
              <Menu label={t("选一个备用模型")} row={value.list.length ? t("再加一个") : t("选一个备用模型")} icon={<Plus size={18} aria-hidden />} value="">
                {(close) => (
                  <ModelGroups
                    choices={choices}
                    taken={(m) => (main && sameModel(m, main) ? t("默认模型") : value.list.some((x) => sameModel(x, m)) ? t("已经选了") : undefined)}
                    onPick={(m) => {
                      refocus.current = { i: value.list.length, act: "x" };
                      close();
                      put([...value.list, m]);
                    }}
                  />
                )}
              </Menu>
            </li>
          )}
        </ol>
      )}
      {odd > 0 && <p className="nb-tip">{t("另有 {n} 个名字特殊的，这里改不了，原样留着。", { n: odd })}</p>}
      <p className="nb-tip">{value.mode === "off" ? t("默认模型用不了时直接报错，不换别的。") : t("默认模型限流、额度用完、出错或连不上时，按顺序换下一个；下一条消息再先试默认的。")}</p>
    </div>
  );
}
