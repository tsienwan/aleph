import { Check, ChevronRight, Link2, Unplug } from "lucide-react";
import { useState } from "react";
import { send } from "../../api";
import { Sheet, ask } from "../../components/Sheet";
import { t } from "../../i18n";
import type { Grant } from "../../resourceAccess";
import { directPath, sameTarget, type DirectDirectory, type ResourceTarget } from "../../resourcePair";
import { AssistantFace } from "./AssistantFace";
import type { Choice } from "./GrantPicker";
import { ErrorLine, FormActions } from "./parts";

export function DirectHermes({ directory, grants, query, choose, refresh, faceOf }: {
  directory: DirectDirectory; grants: Grant[]; query: string; choose: (item: Choice) => void; refresh: () => void;
  faceOf: (target: ResourceTarget) => string | undefined;
}) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const remove = async (id: string) => {
    if (busy || !(await ask(t("移除此连接？Hermes 中的其他设置不会改变。"), t("移除"), { danger: true }))) return;
    setBusy(true);
    try {
      await send("DELETE", directPath + "/" + encodeURIComponent(id));
      refresh();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };
  return <>
    {directory.groups.map(({ id, url, problem, bots }) => {
      const rows = bots.filter(({ name, target }) =>
        [url, name, target.profile || t("默认助手")].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
      if (!rows.length && (!problem || query.trim())) return null;
      return <section key={id} className="grant-direct">
        <div className="grant-source">
          <h3><Link2 size={15} /><span>{url.replace(/^https?:\/\//, "")}</span></h3>
          {id !== "direct" && <button type="button" disabled={busy} title={t("移除")} aria-label={t("移除") + " " + url}
            onClick={() => void remove(id)}><Unplug size={16} /></button>}
        </div>
        {problem && <p>{problem === "endpoint" ? t("请核对 Hermes 允许的 Aleph 地址。") : t("未能直连。请检查 Hermes 插件，或添加控制台连接。")}</p>}
        {rows.map(({ name, target, conflict, online }) => {
          const exists = grants.some((g) => sameTarget(g.target, target));
          const title = name || target.profile || t("默认助手");
          const face = faceOf(target);
          return <button type="button" key={target.identity || target.profile} disabled={!online || conflict || exists}
            onClick={() => choose({ name: title, target, face })}>
            <AssistantFace profile={target.profile} face={face} />
            <span className="grant-caption"><b>{title}</b>{target.profile && <small>{target.profile}</small>}</span>
            {exists ? <small><Check size={14} />{t("已授权")}</small> : conflict ? <small>{t("已有配置")}</small>
              : online ? <ChevronRight size={17} /> : <small>{t("离线")}</small>}
          </button>;
        })}
      </section>;
    })}
    <ErrorLine error={error} />
  </>;
}

export function AddHermesLink({ base, onClose, onAdded, pluginOnly }: { base?: string; onClose: () => void; onAdded: () => void; pluginOnly?: boolean }) {
  const [kind, setKind] = useState<"dashboard" | "plugin">(pluginOnly ? "plugin" : "dashboard");
  const [url, setURL] = useState("");
  const [address, setAddress] = useState(base || location.origin);
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (busy) return;
    setBusy(true);
    try {
      await send("POST", directPath, { kind, url, base: address, key });
      onAdded();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };
  const dashboard = kind === "dashboard";
  return <Sheet title={t("连接 Hermes")} keep quiet onClose={() => !busy && onClose()}>
    <form className="set-form grant-form grant-create" autoComplete="off" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <fieldset disabled={busy}>
        {!pluginOnly && <div className="link-kind">
          {(["dashboard", "plugin"] as const).map((x) => <button type="button" key={x} aria-pressed={kind === x}
            onClick={() => { if (x !== kind) { setKind(x); setKey(""); setURL(""); setError(""); } }}>
            {x === "dashboard" ? t("控制台") : t("直连插件")}
          </button>)}
        </div>}
        <p className="set-note">{dashboard ? t("独立部署可使用控制台的专用令牌。它拥有管理权限，请只连接可信实例。") :
          t("请先在 Hermes 启用 aleph-link，并允许下方的 Aleph 地址。")}</p>
        <label className="field"><span>{dashboard ? t("控制台地址") : t("接口地址")}</span>
          <input required type="url" autoCapitalize="none" spellCheck={false} value={url}
            placeholder={dashboard ? "https://dashboard.example.com" : "https://hermes.example.com"} onChange={(e) => { setURL(e.target.value); setKey(""); }} />
        </label>
        <label className="field"><span>{dashboard ? t("控制台令牌") : t("接口密钥")}</span>
          <input required type="password" autoComplete="new-password" value={key} onChange={(e) => setKey(e.target.value)}
            placeholder={dashboard ? "HERMES_DASHBOARD_SESSION_TOKEN" : "API_SERVER_KEY"} />
        </label>
        <label className="field"><span>{t("Hermes 能访问的 Aleph 地址")}</span>
          <input required type="url" value={address} placeholder="https://aleph.example.com" autoCapitalize="none" spellCheck={false} onChange={(e) => setAddress(e.target.value)} />
        </label>
        <ErrorLine error={error} />
      </fieldset>
      <FormActions busy={busy} busyLabel={t("正在接入…")} label={t("连接 Hermes")} onCancel={() => !busy && onClose()} />
    </form>
  </Sheet>;
}
