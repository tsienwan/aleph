import { Bot, FolderDown, KeyRound } from "lucide-react";
import { useState } from "react";
import { send } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import type { IndexerConf } from "./IndexerPane";
import { KeySheet } from "./KeySheet";
import { DirList, Label, Switch, Tile } from "./parts";

const path = "/settings/indexer/agent";
const maxDirs = 10; // 和后端一样

// AgentAccess 是资源搜索里“让 Agent 帮你找和存”这一组：打开、选它可以存到哪些目录、换密钥。
// 它能做的都由后端管着（internal/server/agentres.go），这里只是开关。
export function AgentAccess({ conf, onChange }: { conf: IndexerConf; onChange: (c: IndexerConf) => void }) {
  const { on, dirs } = conf.agent;
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const [key, setKey] = useState(""); // 只在打开、换一把那一次拿得到

  const run = async (method: "POST" | "PUT" | "DELETE", body?: object) => {
    if (busy) return; // 上一次还没回来，目录还是旧的：连着去掉两个，后一次会把前一个又加回来
    setBusy(true);
    try {
      const { key: got, ...next } = await send<IndexerConf & { key?: string }>(method, path, body);
      setKey(got ?? "");
      onChange(next);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <Label>Agent</Label>
      <div className="set-group">
        <div className="set-row">
          <Tile icon={Bot} />
          <span className="row-text">
            <strong>{t("让 Agent 帮你找和存")}</strong>
            <span>{t("对它说“找某某，存到电影”，它列出结果，你挑好了就由 Lumibox 下载")}</span>
          </span>
          <Switch on={on} label={t("让 Agent 帮你找和存")} disabled={busy || (!on && dirs.length === 0)} onChange={(v) => run(v ? "POST" : "DELETE")} />
        </div>
        <div className="set-block">
          <div className="set-block-head">
            <Tile icon={FolderDown} />
            <span className="row-text">
              <strong>{t("可以存到的目录")}</strong>
              <span>{dirs.length ? t("它只能存到这里面，最多选 {n} 个", { n: maxDirs }) : t("至少选一个才能打开")}</span>
            </span>
          </div>
          <DirList dirs={dirs} onRemove={(d) => run("PUT", { dirs: dirs.filter((x) => x !== d) })} onAdd={dirs.length < maxDirs ? () => setPicking(true) : undefined} addLabel={t("选 Agent 可以存到的目录")} />
        </div>
        {on && (
          <button
            type="button"
            className="set-row set-row-btn"
            disabled={busy}
            onClick={async () => (await ask(t("换一把密钥？现在这把马上不能用，要把新的填进 Hermes。"), t("换一把"))) && run("POST")}
          >
            <Tile icon={KeyRound} />
            <span className="row-text">
              <strong>{t("换一把密钥")}</strong>
              <span>{t("密钥弄丢了，或者怕别人拿到了")}</span>
            </span>
          </button>
        )}
      </div>
      <p className="set-foot">{t("它只能在上面接的资源搜索里按名字找，每小时最多存 10 次；不收网址和磁力链，看不到你自己加的下载，也不能改设置、删文件。存之前先问你，靠的是它自己遵守，Aleph 拦不住。")}</p>
      {picking && (
        <DirPicker
          title={t("选 Agent 可以存到的目录")}
          initial="/"
          onClose={() => setPicking(false)}
          onPick={(dir) => {
            setPicking(false);
            if (!dirs.includes(dir)) run("PUT", { dirs: [...dirs, dir] });
          }}
        />
      )}
      {key && <KeySheet title={t("让 Agent 帮你找和存")} name="aleph_resources" path="/agent-resources" secret={key} onClose={() => setKey("")} />}
    </>
  );
}
