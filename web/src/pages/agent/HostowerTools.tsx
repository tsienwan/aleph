import { Brain, Eye, PencilLine, Sparkles } from "lucide-react";
import type { AgentKind, HoAgent, ModelPick, Peer } from "../../api";
import { t } from "../../i18n";
import { peerKey, samePeer } from "./hochat";
import type { Choices } from "./hochat";
import { Group, Menu, Option } from "./Menu";
import { EFFORTS } from "./Messages";
import { AGENT_LOGOS, AGENT_NAMES, kindLogo, kindName, peerName } from "./names";
import type { Hostower } from "./useHostower";

// 输入框里的几个菜单：选 Agent（两边的放在一起）；经 Hostower 聊时选模型、思考强度、能不能改文件。

// “只读”在别处是接在一串小字里的，译文是小写开头；单独当名字用时首字母大写
const mode = (write: boolean) => {
  const s = write ? t("可改文件") : t("只读");
  return s[0].toUpperCase() + s.slice(1);
};

const effortName = (e: string) => t(EFFORTS[e] ?? e);

// WhoMenu 选新对话跟谁聊：先是直接连在 Aleph 上的，再是 Hostower 上的。不在线的列出来，但不能选。
export function WhoMenu({ own, agent, hs, peer, onAgent, onPeer }: { own: AgentKind[]; agent: AgentKind; hs: Hostower; peer: Peer | null; onAgent: (a: AgentKind) => void; onPeer: (p: HoAgent) => void }) {
  const list = hs.agents ?? [];
  if (!hs.on && own.length < 2) return null;
  const Logo = peer ? kindLogo(peer.kind) : AGENT_LOGOS[agent];
  const mine = (close: () => void) =>
    own.map((a) => (
      <Option
        key={a}
        on={!peer && a === agent}
        icon={AGENT_LOGOS[a]}
        title={AGENT_NAMES[a]}
        onPick={() => {
          onAgent(a);
          close();
        }}
      />
    ));
  return (
    <Menu label={t("选择 Agent")} icon={<Logo size={14} aria-hidden />} value={peer ? peerName(peer, hs.agents) : AGENT_NAMES[agent]} className="mpick-who">
      {(close) =>
        !hs.on ? (
          mine(close)
        ) : (
          <>
            {own.length > 0 && <Group label={t("直接连在 Aleph 上")}>{mine(close)}</Group>}
            <Group label="Hostower">
              {list.map((a) => (
                <Option
                  key={peerKey(a)}
                  on={!!peer && samePeer(peer, a)}
                  icon={kindLogo(a.kind)}
                  title={a.name || kindName(a.kind)}
                  hint={[a.name && kindName(a.kind), a.host].filter(Boolean).join(" · ")}
                  side={!a.online ? t("不在线") : a.lead ? t("主 Agent") : undefined}
                  disabled={!a.online}
                  onPick={() => {
                    onPeer(a);
                    close();
                  }}
                />
              ))}
              {list.length === 0 && <p className="mpick-hint">{hs.agents ? t("Hostower 上还没有能聊的助手。") : hs.trouble ? t("没读到 Hostower 上有哪些助手。") : t("正在读取…")}</p>}
            </Group>
          </>
        )
      }
    </Menu>
  );
}

function authName(auth: string): string | undefined {
  if (auth === "key") return "API Key";
  if (auth === "own") return t("自己加的接口");
  if (auth === "login") return t("订阅登录");
  if (auth === "free") return t("免登录");
}

// range 是一个模型能调的思考强度：只有一档就写那一档，几档写头尾。
function range(efforts: string[]): string {
  if (efforts.length === 0) return t("强度不能调");
  if (efforts.length === 1) return effortName(efforts[0]);
  return `${effortName(efforts[0])}–${effortName(efforts[efforts.length - 1])}`;
}

export function HostowerTools({ choices, pick, onPick, canWrite, write, onWrite }: { choices: Choices | null | "mixed"; pick: Required<ModelPick> & { name: string; efforts: string[] }; onPick: (p: ModelPick) => void; canWrite: boolean; write: boolean; onWrite: (v: boolean) => void }) {
  const c = choices === "mixed" ? null : choices;
  const now = c?.now ?? "";
  return (
    <>
      {choices !== "mixed" && (
        <Menu label={t("选择模型")} icon={<Sparkles size={14} aria-hidden />} value={pick.name || t("默认模型")} className="mpick-model">
          {(close) => (
            <>
              <Option
                on={!pick.model}
                title={t("默认模型")}
                hint={now ? t("助手自己设好的，现在是 {model}", { model: now }) : t("用助手自己设好的模型")}
                side={c ? range(c.follow) : undefined}
                onPick={() => {
                  onPick({ effort: pick.effort });
                  close();
                }}
              />
              {c?.providers.map((p) => (
                <Group key={p.id} label={p.name} side={authName(p.auth)}>
                  {p.models.map((m) => (
                    <Option
                      key={m.id}
                      on={pick.provider === p.id && pick.model === m.id}
                      title={m.name}
                      side={range(m.efforts)}
                      onPick={() => {
                        onPick({ provider: p.id, model: m.id, effort: pick.effort });
                        close();
                      }}
                    />
                  ))}
                </Group>
              ))}
              {!c && <p className="mpick-hint">{t("正在读取…")}</p>}
              {c && !c.known && <p className="mpick-hint">{t("Hostower 还没读过它有哪些模型。在 Hostower 的会话里读一次，这里就能选。")}</p>}
              {!!c?.expired.length && <p className="mpick-hint">{t("{names} 的登录过期了，它的模型没有列出来。", { names: c.expired.join(t("、")) })}</p>}
            </>
          )}
        </Menu>
      )}
      {pick.efforts.length > 0 && (
        <Menu label={t("思考强度")} icon={<Brain size={14} aria-hidden />} value={effortName(pick.effort)} className="mpick-effort">
          {(close) =>
            ["", ...pick.efforts].map((v) => (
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
            ))
          }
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
