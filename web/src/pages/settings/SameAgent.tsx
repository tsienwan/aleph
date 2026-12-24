import { useState } from "react";
import { send } from "../../api";
import type { HoAgent } from "../../api";
import { toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { forget } from "../../keep";
import { hostName, peerKey } from "../agent/hochat";
import { kindName } from "../agent/names";
import { ErrorLine, Label, Switch } from "./parts";

// SameAgent 说明这里连的和 Hostower 里哪台主机上的是同一个，打开就合并。Hostower 里没有这种助手时什么都不显示。
// agents 由 AgentPane 读好；stale 是画的还是上次读到的，先不能改，error 是这次没读出来。
export function SameAgent({ kind, name, agents, stale, error }: { kind: string; name: string; agents: HoAgent[]; stale: boolean; error: string | null }) {
  const [picked, setPicked] = useState<string | null>(null); // 刚改成和哪台主机上的合并；空的是分开，null 是还没改过
  const list = agents.filter((a) => a.kind === kind && !a.profile);
  if (list.length === 0) return null;
  const on = (a: HoAgent) => (picked === null ? a.own : picked === a.host);
  const change = (a: HoAgent, v: boolean) => {
    const was = list.find(on)?.host ?? "";
    haptic("tap");
    setPicked(v ? a.host : "");
    send("PUT", "/hostower/agents/own", { host: a.host, kind, on: v }).then(
      () => {
        // 留着的两份名单里写的还是改之前的：下次进来、回到会话页都不能先画它
        forget("/hostower/agents");
        forget("ho.agents");
      },
      (e: Error) => {
        setPicked(was);
        toast.error(e.message);
      },
    );
  };
  return (
    <>
      <Label>{t("和 Hostower 里的合并")}</Label>
      <div className="set-group">
        {list.map((a) => (
          <div key={peerKey(a)} className="set-row">
            <span className="row-text">
              <strong>{hostName(a, agents)}</strong>
              <span>{a.name || kindName(a.kind)}</span>
            </span>
            <Switch on={on(a)} disabled={stale} label={hostName(a, agents)} onChange={(v) => change(a, v)} />
          </div>
        ))}
      </div>
      <ErrorLine error={error} />
      <p className="set-foot">{t("这里连的和那台主机上的是同一个 {name} 时打开：选 Agent 时只列一个，新对话直接发给它。两边已有的会话都留着。", { name })}</p>
    </>
  );
}
