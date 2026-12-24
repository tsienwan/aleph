import { ChevronRight, Flower2, KeyRound, MessageCircle } from "lucide-react";
import { useState } from "react";
import { authChanged, send, useGet } from "../../api";
import { setPref, usePref } from "../../companion/prefs";
import type { Pref } from "../../companion/prefs";
import { Loading } from "../../components/Loading";
import { Sheet, ask, toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { SunnyEye, deepseek, openai } from "./SunnyEye";
import { SunnySky } from "./SunnySky";
import { Danger, ErrorLine, Fact, FormActions, Label, Prices, ServiceHead, Status, Switch, Tile } from "./parts";

export interface SunnyConf {
  connected: boolean;
  url: string;
  model: string;
  in_price: number; // 每百万 token 多少元
  out_price: number;
  daily: number; // 每天最多花多少元
  light_model?: string; // 看片、看书、自言自语时用的；空着就和上面一样
  light_in_price?: number;
  light_out_price?: number;
  calls?: number; // 今天说了几次
  spent?: number; // 今天花了多少元
  tokens?: number;
  eye: { connected: boolean; url: string; model: string; in_price: number; out_price: number }; // 看漫画画面用的
}

// 几个现成的选择。价格是 2026-12 在官网查的，填好以后还能改。
// 百炼的接口地址里带业务空间编号，所以只要填编号，地址由这里拼。
interface Preset {
  id: string;
  name: string;
  note: string;
  url: (space: string) => string;
  space?: boolean;
  model: string;
  price: [number, number];
}
const presets = (): Preset[] => [
  {
    id: "bailian-us",
    name: t("阿里云百炼 · 美国"),
    note: t("角色扮演专用的千问模型，每百万 token 输入 0.25 元、输出 1.5 元。服务器在国外时选这个，密钥要在同一个地域创建。"),
    url: (s) => `https://${s}.us-east-1.maas.aliyuncs.com/compatible-mode/v1`,
    space: true,
    model: "qwen-flash-character",
    price: [0.25, 1.5],
  },
  {
    id: "bailian-cn",
    name: t("阿里云百炼 · 北京"),
    note: t("和上面是同一个模型，服务器在国内时选这个，密钥要在同一个地域创建。"),
    url: (s) => `https://${s}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1`,
    space: true,
    model: "qwen-flash-character",
    price: [0.25, 1.5],
  },
  {
    id: "openai",
    name: t("OpenAI · 官方接口"),
    note: t("便宜的 gpt-6-luna，每百万 token 输入 0.1 美元、输出 0.5 美元，按 1 美元合 7 元填好。服务器要在 OpenAI 支持的地区。"),
    url: () => openai.url,
    model: openai.model,
    price: openai.price,
  },
  {
    id: "deepseek",
    name: t("DeepSeek · 官方接口"),
    note: t("deepseek-flash，每百万 token 输入 1 元、输出 4 元；工作日白天的高峰时段翻倍，按高峰价填好。"),
    url: () => deepseek.url,
    model: deepseek.model,
    price: deepseek.price,
  },
  {
    id: "zhipu",
    name: t("智谱 · 免费模型"),
    note: t("不花钱，但同时只能回很少的请求，忙的时候会让你等一会儿再说。"),
    url: () => "https://open.bigmodel.cn/api/paas/v4",
    model: "glm-4.6v-flash",
    price: [0, 0],
  },
  { id: "other", name: t("别的接口"), note: t("任何兼容 OpenAI 的纯模型接口（/chat/completions）。不要填能动工具的 Agent 接口。"), url: () => "", model: "", price: [0, 0] },
];

function Row({ p, title, hint, disabled }: { p: Pref; title: string; hint: string; disabled?: boolean }) {
  const on = usePref(p);
  return (
    <div className="set-row">
      <span className="row-text">
        <strong>{title}</strong>
        <span>{hint}</span>
      </span>
      <Switch
        on={on && !disabled}
        disabled={disabled}
        label={title}
        onChange={(v) => {
          setPref(p, v);
          haptic("tap");
        }}
      />
    </div>
  );
}

const blank = { url: "", key: "", model: "", in: "", out: "", daily: "0.3", light: "", lin: "", lout: "" };

// SunnyPane 是小葵的设置：上面几个开关只管这台设备，下面是她聊天用的模型（存在 Aleph 的后端，手机和电脑共用）。
export function SunnyPane({ onSaved }: { onSaved: () => void }) {
  const loaded = useGet<SunnyConf>("/settings/sunny", 0, true);
  const [saved, setSaved] = useState<SunnyConf | null>(null);
  const conf = saved ?? loaded.data;
  const wait = !conf && !loaded.error; // 还不知道连没连：不先画“接一个模型”，天气也一起等，免得又被推下去
  const stale = !saved && !loaded.read; // 画的还是上次读到的：看得到，改和断开要等这次的
  const show = usePref("show");
  const [form, setForm] = useState<Preset | null>(null);
  const [pick, setPick] = useState(false);
  const [space, setSpace] = useState("");
  const [f, setF] = useState(blank);
  const [two, setTwo] = useState(false); // 看片时另用一个模型
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const open = (p: Preset) => {
    setForm(p);
    setPick(false);
    setError(null);
    setSpace("");
    setTwo(false);
    setF({ ...blank, url: p.space ? "" : p.url(""), key: "", model: p.model, in: p.price[0] ? String(p.price[0]) : "", out: p.price[1] ? String(p.price[1]) : "", daily: String(conf?.daily || 0.3) });
  };
  const edit = () => {
    if (!conf) return;
    setError(null);
    setForm({ id: "edit", name: "", note: "", url: () => conf.url, model: conf.model, price: [0, 0] });
    setTwo(!!conf.light_model);
    setF({ ...blank, light: conf.light_model ?? "", lin: conf.light_in_price ? String(conf.light_in_price) : "", lout: conf.light_out_price ? String(conf.light_out_price) : "", url: conf.url, key: "", model: conf.model, in: conf.in_price ? String(conf.in_price) : "", out: conf.out_price ? String(conf.out_price) : "", daily: String(conf.daily) });
  };
  const done = (c: SunnyConf) => {
    setSaved(c);
    close();
    onSaved();
    window.dispatchEvent(new Event(authChanged)); // 重新读一次启动信息，她马上就会聊天
  };
  const run = async (p: Promise<SunnyConf>, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      done(await p);
    } catch (e) {
      fail((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const field = (key: keyof typeof f, label: string, more: React.InputHTMLAttributes<HTMLInputElement> = {}, full = false) => (
    <label className={full ? "field field-full" : "field"}>
      <span>{label}</span>
      <input autoComplete="off" spellCheck={false} value={f[key]} onChange={(e) => setF({ ...f, [key]: e.target.value })} {...more} />
    </label>
  );
  const close = () => {
    setForm(null);
    setPick(false);
  };
  const same = !!conf?.connected && f.url === conf.url;

  return (
    <>
      <Label>{t("现在的角色")}</Label>
      <div className="set-group">
        <div className="set-row">
          <Tile icon={Flower2} />
          <span className="row-text">
            <strong>{t("小葵")}</strong>
            <span>{t("头上别着向日葵的女孩")}</span>
          </span>
        </div>
      </div>
      <Label>{t("这台设备")}</Label>
      <div className="set-group">
        <Row p="show" title={t("显示角色")} hint={t("和 Agent 对话时站在输入框上，跟着 Agent 的进度做动作；点一下会有反应")} />
        <Row p="everywhere" title={t("在别的页面也陪着我")} hint={t("看片、看书、逛别的页面时也在，各个页面记得待在哪")} disabled={!show} />
        <Row p="talk" title={t("让角色说话")} hint={t("偶尔打招呼、自言自语，点一下也会回应")} disabled={!show} />
      </div>
      {wait && <Loading />}
      {!wait && <Label>{t("聊天")}</Label>}
      <ErrorLine error={saved ? null : loaded.error} />
      {!conf ? null : conf.connected ? (
        <>
          <ServiceHead
            icon={MessageCircle}
            disabled={stale}
            title={conf.light_model ? t("{a}，看片时 {b}", { a: conf.model, b: conf.light_model }) : conf.model}
            onEdit={edit}
            facts={
              <>
                <Status ok>{t("已连接")}</Status>
                <Fact>{conf.in_price || conf.out_price ? t("今天 {n} 次，{y} / {max} 元", { n: conf.calls ?? 0, y: (conf.spent ?? 0).toFixed(3), max: conf.daily }) : t("今天 {n} 次", { n: conf.calls ?? 0 })}</Fact>
              </>
            }
          />
          <div className="set-group set-gap">
            <Row p="react" title={t("主动找话说")} hint={t("看剧时放到没台词的空档、看书看到一半，或者很久没说话时，偶尔自己说一句；最多花掉每天上限的两成")} disabled={!show} />
            <Row p="context" title={t("一起看正在看的内容")} hint={t("聊天时把刚放过的字幕、刚读过的正文发给这个模型。后面的情节不会发")} disabled={!show} />
          </div>
          <div className="set-gap">
            <Danger title={t("断开")} hint={t("Aleph 会删掉保存的密钥。角色还会说固定的那些话，只是不能聊天了")} disabled={busy || stale} onClick={async () => (await ask(t("断开聊天用的模型？"), t("断开"), { danger: true })) && run(send<SunnyConf>("DELETE", "/settings/sunny"), toast.error)} />
          </div>
          <SunnyEye conf={conf} stale={stale} onChange={done}>
            <Row p="pages" title={t("一起看正在看的漫画")} hint={t("聊天和主动找话说时，把你翻到的这一页发给上面这个模型。后面的页不会发")} disabled={!show} />
          </SunnyEye>
        </>
      ) : (
        <>
          <div className="set-group">
              <button type="button" className="set-row set-row-btn" disabled={stale} onClick={() => setPick(true)}>
                <Tile icon={MessageCircle} />
                <span className="row-text">
                  <strong>{t("接一个聊天用的模型")}</strong>
                  <span>{t("接上以后就能陪你聊天、聊剧情。这个模型没有任何工具，动不了你的东西")}</span>
                </span>
                <ChevronRight size={18} aria-hidden className="set-chev" />
              </button>
          </div>
        </>
      )}
      <SunnySky show={!wait} />
      {(pick || form) && (
        <Sheet key={form?.id ?? "pick"} title={form?.name || (form ? t("聊天用的模型") : t("选一个模型"))} wide={!!form} keep={!!form} onClose={close}>
          {form ? (
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            const url = form.space ? form.url(space.trim()) : f.url;
            run(send<SunnyConf>("PUT", "/settings/sunny", { url, key: f.key, model: f.model, in_price: Number(f.in) || 0, out_price: Number(f.out) || 0, daily: Number(f.daily) || 0, ...(two && { light_model: f.light, light_in_price: Number(f.lin) || 0, light_out_price: Number(f.lout) || 0 }) }));
          }}
        >
          {form.note && <p className="set-note">{form.note}</p>}
          <div className="set-fields">
            {form.space ? (
              <label className="field">
                <span>{t("业务空间编号")}</span>
                <input required autoFocus autoComplete="off" spellCheck={false} placeholder="llm-xxxxxxxx" pattern="[A-Za-z0-9-]+" value={space} onChange={(e) => setSpace(e.target.value)} />
              </label>
            ) : (
              field("url", t("接口地址"), { type: "url", required: true, placeholder: "https://api.example.com/v1" })
            )}
            {field("key", t("接口密钥"), { type: "password", required: !same, placeholder: same ? t("不填就沿用已保存的") : "sk-…" })}
            <p className="set-note field-full">{t("密钥加密保存在 Aleph 的后端，浏览器之后拿不到它。")}</p>
            {field("model", t("模型"), { required: true, placeholder: "qwen-flash-character" }, true)}
            <Prices input={f.in} output={f.out} onInput={(v) => setF({ ...f, in: v })} onOutput={(v) => setF({ ...f, out: v })} />
            {field("daily", t("每天最多花多少（元）"), { inputMode: "decimal", required: true })}
            <p className="set-note field-side">{t("价格只用来算花了多少、到上限就停；免费或者不知道价格时，按每天 20 万 token 封顶。")}</p>
          </div>
          <div className="set-group">
            <div className="set-row">
              <span className="row-text">
                <strong>{t("看片时换一个更便宜的模型")}</strong>
              </span>
              <Switch on={two} label={t("看片时换一个更便宜的模型")} onChange={setTwo} />
            </div>
          </div>
          {two && (
            <div className="set-fields">
              {field("light", t("看片、看书时用的模型"), { required: true }, true)}
              <Prices input={f.lin} output={f.lout} onInput={(v) => setF({ ...f, lin: v })} onOutput={(v) => setF({ ...f, lout: v })} />
            </div>
          )}
          <ErrorLine error={error} />
          <FormActions
            busy={busy}
            busyLabel={t("正在连接…")}
            label={t("连接")}
            onCancel={close}
          />
        </form>
          ) : (
            <div className="set-group">
              {presets().map((p) => (
                <button key={p.id} type="button" className="set-row set-row-btn" onClick={() => open(p)}>
                  <Tile icon={KeyRound} />
                  <span className="row-text">
                    <strong>{p.name}</strong>
                    <span>{p.note}</span>
                  </span>
                  <ChevronRight size={18} aria-hidden className="set-chev" />
                </button>
              ))}
            </div>
          )}
        </Sheet>
      )}
    </>
  );
}
