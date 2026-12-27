import { Brain, Eye, PencilLine, Sparkles } from "lucide-react";
import type { ModelPick, ModelRef } from "../../api";
import { t } from "../../i18n";
import type { Choices } from "./hochat";
import { Group, Menu, Option } from "./Menu";
import { EFFORTS } from "./Messages";

// 经 Hostower 聊时输入框里的几个菜单：选模型、思考强度、能不能改文件。新建智能体时也用它选模型（rows：一项占一行）。
// tune 是有没有思考强度可调；没说就看现在选的这个模型。

// “只读”在别处是接在一串小字里的，译文是小写开头；单独当名字用时首字母大写
const mode = (write: boolean) => {
  const s = write ? t("可改文件") : t("只读");
  return s[0].toUpperCase() + s.slice(1);
};

export const effortName = (e: string) => t(EFFORTS[e] ?? e);

function authName(auth: string): string | undefined {
  if (auth === "key") return "API Key";
  if (auth === "own") return t("自己加的接口");
  if (auth === "login") return t("订阅登录");
  if (auth === "free") return t("免登录");
}

// range 是一个模型能调的思考强度：只有一档就写那一档，几档写头尾。
export function range(efforts: string[]): string {
  if (efforts.length === 0) return t("强度不能调");
  if (efforts.length === 1) return effortName(efforts[0]);
  return `${effortName(efforts[0])}–${effortName(efforts[efforts.length - 1])}`;
}

// ModelGroups 是菜单里按供应商分组的那些模型，和读不全时的说明。taken 说这一个为什么不能选（选备用模型时用，那里不用写思考强度）。
export function ModelGroups({ choices: c, on, taken, onPick, hint }: { choices: Choices | null; on?: (m: ModelRef) => boolean; taken?: (m: ModelRef) => string | undefined; onPick: (m: ModelRef, efforts: string[]) => void; hint?: string }) {
  return (
    <>
      {c?.providers.map((p) => (
        <Group key={p.id} label={p.name} side={authName(p.auth)}>
          {p.models.map((m) => {
            const me = { provider: p.id, model: m.id };
            const no = taken?.(me);
            return <Option key={m.id} on={!!on?.(me)} title={m.name} side={taken ? no : range(m.efforts)} disabled={!!no} onPick={() => onPick(me, m.efforts)} />;
          })}
        </Group>
      ))}
      {!c && <p className="mpick-hint">{t("正在读取…")}</p>}
      {c && !c.known && <p className="mpick-hint">{hint || t("Hostower 还没读过它有哪些模型。在 Hostower 的会话里读一次，这里就能选。")}</p>}
      {!!c?.expired.length && <p className="mpick-hint">{t("{names} 的登录过期了，它的模型没有列出来。", { names: c.expired.map((p) => p.name).join(t("、")) })}</p>}
    </>
  );
}

export function HostowerTools({ choices, pick, onPick, canWrite, write, onWrite, rows, tune = pick.efforts.length > 0 }: { choices: Choices | null | "mixed"; pick: Required<ModelPick> & { name: string; efforts: string[] }; onPick: (p: ModelPick) => void; canWrite: boolean; write: boolean; onWrite: (v: boolean) => void; rows?: boolean; tune?: boolean }) {
  const c = choices === "mixed" ? null : choices;
  const now = c?.now ?? "";
  return (
    <>
      {choices !== "mixed" && (
        <Menu label={t("选择模型")} row={rows ? t("模型") : undefined} icon={<Sparkles size={rows ? 18 : 14} aria-hidden />} value={pick.name || t(rows ? "默认" : "默认模型")} className={pick.name ? "mpick-model" : "mpick-model mpick-def"}>
          {(close) => (
            <>
              <Option
                on={!pick.model}
                title={t("默认模型")}
                hint={now ? t("现在是 {model}", { model: now }) : t("用助手自己设好的模型")}
                side={c ? range(c.follow) : undefined}
                onPick={() => {
                  onPick({ effort: pick.effort });
                  close();
                }}
              />
              <ModelGroups
                choices={c}
                on={(m) => pick.provider === m.provider && pick.model === m.model}
                onPick={(m) => {
                  onPick({ ...m, effort: pick.effort });
                  close();
                }}
              />
            </>
          )}
        </Menu>
      )}
      {tune && (
        <Menu label={t("思考强度")} row={rows ? t("思考强度") : undefined} icon={<Brain size={rows ? 18 : 14} aria-hidden />} value={rows && !pick.effort ? t("默认") : effortName(pick.effort)} className={pick.effort ? "mpick-effort" : "mpick-effort mpick-def"}>
          {(close) => (
            <>
              {["", ...pick.efforts].map((v) => (
                <Option
                  key={v}
                  on={pick.effort === v}
                  title={effortName(v)}
                  hint={v === "" ? t("用助手自己设好的强度") : undefined}
                  onPick={() => {
                    onPick({ provider: pick.provider, model: pick.model, effort: v });
                    close();
                  }}
                />
              ))}
              {!c && <p className="mpick-hint">{t("正在读取…")}</p>}
            </>
          )}
        </Menu>
      )}
      {canWrite && (
        <Menu label={t("能不能改文件")} icon={write ? <PencilLine size={14} aria-hidden /> : <Eye size={14} aria-hidden />} value={mode(write)} className={write ? "mpick-lit" : "mpick-quiet"}>
          {(close) =>
            [false, true].map((v) => (
              <Option
                key={String(v)}
                on={write === v}
                title={mode(v)}
                hint={v ? t("只放开工作目录里的修改，别的命令和别处的文件仍会被拒绝") : t("只能看、不能改，要它执行命令时会被拒绝")}
                onPick={() => {
                  onWrite(v);
                  close();
                }}
              />
            ))
          }
        </Menu>
      )}
    </>
  );
}
