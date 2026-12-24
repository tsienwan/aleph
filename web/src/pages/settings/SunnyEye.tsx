import { ChevronRight, Eye, KeyRound } from "lucide-react";
import { useState } from "react";
import { send } from "../../api";
import { Sheet, ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { ErrorLine, Fact, FormActions, Label, Prices, ServiceHead, Status, Tile } from "./parts";
import type { SunnyConf } from "./SunnyPane";

const blank = { url: "", key: "", model: "", in: "", out: "" };

// 两家自己的接口，各取最便宜的那个模型，聊天和看图都行。价格是 2026-12 在官网查的：OpenAI 按 1 美元合 7 元算，
// DeepSeek 平时是这里的一半，按高峰价填，免得每天的上限算少了。
interface Vendor {
  url: string;
  model: string;
  price: [number, number];
}
export const openai: Vendor = { url: "https://api.openai.com/v1", model: "gpt-6-luna", price: [0.7, 3.5] };
export const deepseek: Vendor = { url: "https://api.deepseek.com", model: "deepseek-flash", price: [2, 8] };
const filled = (v: Vendor) => ({ url: v.url, model: v.model, in: String(v.price[0]), out: String(v.price[1]) });

// SunnyEye 是小葵的“眼睛”：看漫画时把这一页交给一个能看图的模型写成几句话，再给她聊。可以和聊天共用一个接口。
// stale 是 conf 还是上次读到的，这次的还没到：先不能改。
export function SunnyEye({ conf, stale, onChange, children }: { conf: SunnyConf; stale: boolean; onChange: (c: SunnyConf) => void; children: React.ReactNode }) {
  const eye = conf.eye;
  const [form, setForm] = useState<"same" | "other" | null>(null);
  const [pick, setPick] = useState(false);
  const [f, setF] = useState(blank);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = async (p: Promise<SunnyConf>, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      onChange(await p);
      setForm(null);
    } catch (e) {
      fail((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const open = (kind: "same" | "other", v: Partial<typeof blank> = {}) => {
    setF({ ...blank, ...v });
    setForm(kind);
    setPick(false);
    setError(null);
  };
  const field = (key: keyof typeof f, label: string, more: React.InputHTMLAttributes<HTMLInputElement> = {}) => (
    <label className="field">
      <span>{label}</span>
      <input autoComplete="off" spellCheck={false} value={f[key]} onChange={(e) => setF({ ...f, [key]: e.target.value })} {...more} />
    </label>
  );
  const row = (title: string, note: string, onClick: () => void) => (
    <button type="button" className="set-row set-row-btn" onClick={onClick}>
      <Tile icon={KeyRound} />
      <span className="row-text">
        <strong>{title}</strong>
        <span>{note}</span>
      </span>
      <ChevronRight size={18} aria-hidden className="set-chev" />
    </button>
  );
  const close = () => {
    setForm(null);
    setPick(false);
  };
  const kept = eye.connected && f.url === eye.url;
  const mine = [openai, deepseek].find((v) => v.url === conf.url); // 聊天用的就是这一家：它的模型也能看图，直接填好
  return (
    <>
      <Label>{t("看漫画")}</Label>
      {eye.connected ? (
        <>
          <ServiceHead
            icon={Eye}
            disabled={stale}
            title={eye.model}
            onEdit={() => open(eye.url === conf.url ? "same" : "other", { url: eye.url, model: eye.model, in: eye.in_price ? String(eye.in_price) : "", out: eye.out_price ? String(eye.out_price) : "" })}
            facts={
              <>
                <Status ok>{t("已连接")}</Status>
                <Fact>{eye.url === conf.url ? t("和聊天用同一个接口") : t("单独的接口")}</Fact>
              </>
            }
          />
          <div className="set-group set-gap">
            {children}
            <button type="button" className="set-row set-row-btn set-danger" disabled={busy || stale} onClick={async () => (await ask(t("断开看图的模型？"), t("断开"), { danger: true })) && run(send<SunnyConf>("DELETE", "/settings/sunny/eye"), toast.error)}>
              <span className="row-text">
                <strong>{t("断开看图的模型")}</strong>
              </span>
            </button>
          </div>
        </>
      ) : (
        <div className="set-group">
            <button type="button" className="set-row set-row-btn" disabled={stale} onClick={() => (setForm(null), setPick(true))}>
              <Tile icon={Eye} />
              <span className="row-text">
                <strong>{t("接一个能看图的模型")}</strong>
                <span>{t("漫画没有字幕，要先有模型看懂画面，才能聊这一页")}</span>
              </span>
              <ChevronRight size={18} aria-hidden className="set-chev" />
            </button>
        </div>
      )}
      {(pick || form) && (
        <Sheet key={form ?? "pick"} title={t("能看图的模型")} keep={!!form} onClose={close}>
          {form ? (
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            run(send<SunnyConf>("PUT", "/settings/sunny/eye", { same: form === "same", url: f.url, key: f.key, model: f.model, in_price: Number(f.in) || 0, out_price: Number(f.out) || 0 }));
          }}
        >
          <div className="set-fields">
            {form === "other" && field("url", t("接口地址"), { type: "url", required: true, placeholder: "https://api.example.com/v1" })}
            {form === "other" && field("key", t("接口密钥"), { type: "password", required: !kept, placeholder: kept ? t("不填就沿用已保存的") : "sk-…" })}
            {field("model", t("能看图的模型"), { required: true, autoFocus: true, placeholder: "glm-4.6v-flash" })}
            <Prices input={f.in} output={f.out} onInput={(v) => setF({ ...f, in: v })} onOutput={(v) => setF({ ...f, out: v })} />
          </div>
          <p className="set-note">{t("保存前会先给它看一张红色的图，确认它真的看得见。花的钱和聊天算在一起，到每天的上限就停。")}</p>
          <ErrorLine error={error} />
          <FormActions busy={busy} busyLabel={t("正在连接…")} label={t("连接")} onCancel={close} />
        </form>
          ) : (
            <div className="set-group">
              {row(t("和聊天用同一个接口"), t("地址和密钥都不用再填，只要填一个能看图的模型名"), () => open("same", mine && filled(mine)))}
              {mine !== openai && row(t("OpenAI · 官方接口"), t("gpt-6-luna 能看图。服务器要在 OpenAI 支持的地区"), () => open("other", filled(openai)))}
              {mine !== deepseek && row(t("DeepSeek · 官方接口"), t("deepseek-flash 能看图。密钥在 DeepSeek 的开放平台创建"), () => open("other", filled(deepseek)))}
              {row(t("智谱 · 免费模型"), t("glm-4.6v-flash 不花钱，忙的时候会慢一点。要在智谱的开放平台申请密钥"), () => open("other", { url: "https://open.bigmodel.cn/api/paas/v4", model: "glm-4.6v-flash" }))}
              {row(t("别的接口"), t("任何兼容 OpenAI、能收图片的接口"), () => open("other"))}
            </div>
          )}
        </Sheet>
      )}
    </>
  );
}
