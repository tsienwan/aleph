import { BotMessageSquare, Brain, Eye, Merge, PencilLine, Sparkles } from "lucide-react";
import { useEffect, useState } from "react";
import type { AgentKind, Bot, HoAgent, ModelPick, Peer } from "../../api";
import { faceIcon } from "../../components/BotFace";
import { toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { peerKey, samePeer } from "./hochat";
import type { Choices } from "./hochat";
import { Action, Group, Menu, Option } from "./Menu";
import { EFFORTS } from "./Messages";
import { AGENT_LOGOS, AGENT_NAMES, kindName, ownBots, ownName, peerLogo, peerName, toBot, twinOf } from "./names";
import type { Hostower } from "./useHostower";

// 输入框里的几个菜单：选 Agent（两边的放在一起）；经 Hostower 聊时选模型、思考强度、能不能改文件。

// “只读”在别处是接在一串小字里的，译文是小写开头；单独当名字用时首字母大写
const mode = (write: boolean) => {
  const s = write ? t("可改文件") : t("只读");
  return s[0].toUpperCase() + s.slice(1);
};

const effortName = (e: string) => t(EFFORTS[e] ?? e);

const MANY_KEY = "aleph.chat.many"; // 上次有没有得选：助手的清单还没读到时，先按它决定放不放这个按钮，免得一会儿有一会儿没有

// WhoMenu 选新对话跟谁聊：先是直接连在 Aleph 上的，再是自己建的智能体，最后是 Hostower 上别的助手；两边连的是同一个时可以合并成一项。
// 不在线的列出来，但不能选。只有一个能聊的、又没法新建智能体，就不放这个菜单。
export function WhoMenu({ own, agent, bot, hs, peer, onAgent, onPeer }: { own: AgentKind[]; agent: AgentKind; bot?: Bot; hs: Hostower; peer: Peer | null; onAgent: (a: AgentKind, b?: Bot) => void; onPeer: (p: HoAgent) => void }) {
  const [busy, setBusy] = useState(false);
  const far = (hs.agents ?? []).filter((a) => !a.own && !a.profile);
  const mine = own.includes("hermes") ? ownBots(hs.agents) : [];
  const bots = [...mine, ...(hs.agents ?? []).filter((a) => a.profile && !mine.includes(a))];
  // 直接连着的还没合并，Hostower 里又正好只有一个同类的：问一句是不是同一个。有好几个时到设置里选
  const twins = far.filter((a) => own.includes(a.kind as AgentKind) && !twinOf(a.kind as AgentKind, hs.agents) && far.filter((x) => x.kind === a.kind).length === 1);
  const twin = twins.find((a) => a.kind === (peer?.kind ?? agent)) ?? twins[0]; // 先问正选着的那个
  const known = !hs.on || !!hs.agents;
  const many = own.length + far.length + bots.length > 1 || !!hs.newBot;
  useEffect(() => {
    if (known) localStorage.setItem(MANY_KEY, many ? "1" : "");
  }, [known, many]);
  if (!many && (known || (own.length > 0 && !hs.trouble && !localStorage.getItem(MANY_KEY)))) return null;
  const Logo = peer ? peerLogo(peer, hs.agents) : bot ? faceIcon(bot.face) : AGENT_LOGOS[agent];
  return (
    <Menu label={t("选择 Agent")} icon={<Logo size={14} aria-hidden />} value={peer ? peerName(peer, hs.agents) : bot ? bot.name : ownName(agent, hs.agents)} className="mpick-who">
      {(close) => (
        <>
          {own.map((a) => {
            const same = twinOf(a, hs.agents);
            return (
              <Option
                key={a}
                on={!peer && !bot && a === agent}
                icon={AGENT_LOGOS[a]}
                title={ownName(a, hs.agents)}
                tag={same?.lead ? t("主 Agent") : undefined}
                hint={same ? [same.name && AGENT_NAMES[a], same.host].filter(Boolean).join(" · ") : far.length > 0 ? t("直接连接") : undefined}
                onPick={() => {
                  onAgent(a);
                  close();
                }}
              />
            );
          })}
          {bots.map((a) => {
            const direct = mine.includes(a);
            return (
              <Option
                key={peerKey(a)}
                on={direct ? !peer && bot?.profile === a.profile : !!peer && samePeer(peer, a)}
                icon={faceIcon(a.face)}
                title={a.name || a.profile!}
                hint={a.duty || [t("智能体"), a.host].join(" · ")}
                side={a.online ? undefined : t("不在线")}
                disabled={!a.online}
                onPick={() => {
                  if (direct) onAgent("hermes", toBot(a));
                  else onPeer(a);
                  close();
                }}
              />
            );
          })}
          {far.map((a) => (
            <Option
              key={peerKey(a)}
              on={!!peer && samePeer(peer, a)}
              icon={peerLogo(a, hs.agents)}
              title={a.name || kindName(a.kind)}
              tag={a.lead ? t("主 Agent") : undefined}
              hint={[a.name && kindName(a.kind), a.host].filter(Boolean).join(" · ")}
              side={a.online ? undefined : t("不在线")}
              disabled={!a.online}
              onPick={() => {
                onPeer(a);
                close();
              }}
            />
          ))}
          {!known && <p className="mpick-hint">{hs.trouble ? t("没读到 Hostower 上有哪些助手。") : t("正在读取…")}</p>}
          {twin && (
            <Action
              icon={Merge}
              title={t("和 {host} 上的合并", { host: twin.host })}
              hint={t("两边是同一个 {name} 时用，合并后只列一个", { name: AGENT_NAMES[twin.kind as AgentKind] })}
              disabled={busy}
              onPick={async () => {
                setBusy(true);
                const ok = await hs.merge(twin, true);
                setBusy(false);
                if (!ok) return;
                if (peer && samePeer(peer, twin)) onAgent(twin.kind as AgentKind);
                toast.ok(t("合并好了。要分开，到“设置 → {name}”里关掉。", { name: AGENT_NAMES[twin.kind as AgentKind] }));
                close();
              }}
            />
          )}
          {hs.newBot && (
            <Action
              icon={BotMessageSquare}
              title={t("新建智能体")}
              hint={t("在 Hostower 里建，名字、性格、管哪些事都由你定")}
              onPick={() => {
                window.open(hs.newBot!, "_blank", "noopener");
                close();
              }}
            />
          )}
        </>
      )}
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
