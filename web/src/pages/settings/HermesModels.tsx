import { useState } from "react";
import { send } from "../../api";
import type { ModelOptions } from "../../api";
import { toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { ErrorLine, Label, Status, Switch } from "./parts";

// HermesModels 决定选模型时列哪几家服务。Hermes 会把机器上碰巧找到登录信息的服务也报上来，
// 所以默认只列正在用的，和用户填了密钥或自己加的；别的要用，在这里打开。只有一家时不用选，什么都不显示。
// list 由 AgentPane 读好；stale 是画的还是上次读到的，先不能改，error 是这次没读出来。
export function HermesModels({ list, stale, error }: { list: ModelOptions["providers"]; stale: boolean; error: string | null }) {
  const [set, setSet] = useState<Record<string, boolean>>({});
  if (list.length < 2) return null;
  const change = (id: string, show: boolean) => {
    haptic("tap");
    setSet((x) => ({ ...x, [id]: show }));
    send("PUT", "/settings/hermes/providers", { id, show }).catch((e: Error) => {
      setSet((x) => ({ ...x, [id]: !show }));
      toast.error(e.message);
    });
  };
  return (
    <>
      <Label>{t("选模型时列出哪几家")}</Label>
      <div className="set-group">
        {list.map((p) => (
          <div key={p.id} className="set-row">
            <span className="row-text">
              <strong>{p.name}</strong>
              <span>{t("{n} 个模型", { n: p.models.length })}</span>
            </span>
            {p.current ? <Status ok>{t("正在用")}</Status> : <Switch on={set[p.id] ?? !p.hidden} disabled={stale} label={p.name} onChange={(v) => change(p.id, v)} />}
          </div>
        ))}
      </div>
      <ErrorLine error={error} />
      <p className="set-foot">{t("默认只列 Hermes 正在用的，和你在 Hermes 里填了密钥或自己加的。其余的是 Hermes 在那台机器上找到了登录信息，不一定真能用。")}</p>
    </>
  );
}
