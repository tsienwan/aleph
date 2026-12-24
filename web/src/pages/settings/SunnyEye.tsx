import { ChevronRight, Eye, KeyRound } from "lucide-react";
import { useState } from "react";
import { send } from "../../api";
import type { IconType } from "../../components/Logos";
import { Sheet, ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { ErrorLine, Fact, FormActions, Label, Prices, ServiceHead, Status, Tile } from "./parts";
import type { SunnyConf } from "./SunnyPane";
import { otherTip, priced, vendors } from "./vendors";
import type { Vendor } from "./vendors";

const blank = { url: "", key: "", model: "", in: "", out: "" };
const filled = (v: Vendor) => ({ url: v.url, model: v.model, ...priced(v) });
const seeing = vendors.filter((v) => v.sees);

// SunnyEye 是小葵的“眼睛”：看漫画时把这一页交给一个能看图的模型写成几句话，再给她聊。可以和聊天共用一个接口。
// stale 是 conf 还是上次读到的，这次的还没到：先不能改。
export function SunnyEye({ conf, stale, onChange, children }: { conf: SunnyConf; stale: boolean; onChange: (c: SunnyConf) => void; children: React.ReactNode }) {
  const eye = conf.eye;
  const [form, setForm] = useState<"same" | "other" | null>(null);
  const [pick, setPick] = useState(false);
  const [from, setFrom] = useState<Vendor | null>(null); // 选的是哪一家：地址是固定的，不用填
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
  const open = (kind: "same" | "other", v: Partial<typeof blank> = {}, vendor: Vendor | null = null) => {
    setFrom(vendor);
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
  const row = (title: string, note: string, onClick: () => void, icon: IconType = KeyRound) => (
    <button key={title} type="button" className="set-row set-row-btn" onClick={onClick}>
      <Tile icon={icon} />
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
  const mine = seeing.find((v) => v.url === conf.url); // 聊天用的就是这一家：它的模型也能看图，直接填好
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
                <span>{t("让角色看懂漫画的画面，和你聊正在看的这一页")}</span>
              </span>
              <ChevronRight size={18} aria-hidden className="set-chev" />
            </button>
        </div>
      )}
      {(pick || form) && (
        <Sheet key={form ?? "pick"} title={form && from ? t(from.name) : t("能看图的模型")} keep={!!form} onClose={close}>
          {form ? (
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            run(send<SunnyConf>("PUT", "/settings/sunny/eye", { same: form === "same", url: f.url, key: f.key, model: f.model, in_price: Number(f.in) || 0, out_price: Number(f.out) || 0 }));
          }}
        >
          {form === "other" && !eye.connected && <p className="set-note">{t(from?.tip ?? otherTip)}</p>}
          <div className="set-fields">
            {form === "other" && !from && field("url", t("接口地址"), { type: "url", required: true, placeholder: "https://api.example.com/v1" })}
            {form === "other" && field("key", t("接口密钥"), { type: "password", required: !kept, placeholder: kept ? t("不填就沿用已保存的") : "sk-…", autoFocus: !!from })}
            {field("model", t("能看图的模型"), { required: true, autoFocus: !from, placeholder: "glm-4.6v-flash" })}
            <Prices input={f.in} output={f.out} onInput={(v) => setF({ ...f, in: v })} onOutput={(v) => setF({ ...f, out: v })} />
          </div>
          <p className="set-note">{t("连接前会先发一张测试图，确认它看得见。花费和聊天算在一起，到每天的上限就停。")}</p>
          <ErrorLine error={error} />
          <FormActions busy={busy} busyLabel={t("正在连接…")} label={t("连接")} onCancel={close} />
        </form>
          ) : (
            <div className="set-group">
              {row(t("和聊天用同一个接口"), t("沿用聊天的地址和密钥，再填模型名"), () => open("same", mine && filled(mine)))}
              {seeing.filter((v) => v !== mine).map((v) => row(t(v.name), v.model, () => open("other", filled(v), v), v.icon))}
              {row(t("别的接口"), t("任何兼容 OpenAI、能看图的模型接口"), () => open("other"))}
            </div>
          )}
        </Sheet>
      )}
    </>
  );
}
