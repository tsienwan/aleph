import { ChevronRight, KeyRound, PackageSearch } from "lucide-react";
import { useState } from "react";
import { send, useGet } from "../../api";
import { Sheet, ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import type { Grant } from "../../resourceAccess";
import { AgentAccess } from "./AgentAccess";
import { Danger, ErrorLine, Fact, FormActions, Label, ResourceNameNote, ServiceHead, Status, Tile } from "./parts";

export interface IndexerConf {
  connected: boolean;
  url: string;
  kind: "" | "prowlarr" | "torznab";
  grants: Grant[];
}

// IndexerPane 接一个资源索引（Prowlarr、Jackett 或别的 Torznab 接口）：搜索页的“网上的资源”从它那里找。
// 是哪一种由后端自己认，所以这里只要填地址和密钥。
export function IndexerPane({ onSaved }: { onSaved: () => void }) {
  const loaded = useGet<IndexerConf>("/settings/indexer");
  const [saved, setSaved] = useState<IndexerConf | null>(null);
  const conf = saved ?? loaded.data;
  const [editing, setEditing] = useState(false);
  const [url, setUrl] = useState("");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = async (p: Promise<IndexerConf>, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      setSaved(await p);
      setEditing(false);
      setKey("");
      onSaved();
    } catch (err) {
      fail((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  if (loaded.error) return <ErrorLine error={loaded.error} />;
  if (!conf) return null;
  const same = conf.connected && url === conf.url;
  const sheet = editing && (
    <Sheet title={t("连接资源索引")} keep onClose={() => setEditing(false)}>
      <form
        className="set-form"
        onSubmit={(e) => {
          e.preventDefault();
          run(send<IndexerConf>("PUT", "/settings/indexer", { url, key }));
        }}
      >
        <label className="field">
          <span>{t("地址")}</span>
          <input type="url" inputMode="url" required autoFocus autoComplete="off" spellCheck={false} placeholder="https://prowlarr.example.com" value={url} onChange={(e) => setUrl(e.target.value)} />
        </label>
        <label className="field">
          <span>{t("API 密钥")}</span>
          <input type="password" required={!same} autoComplete="off" spellCheck={false} placeholder={same ? t("不填就沿用已保存的") : undefined} value={key} onChange={(e) => setKey(e.target.value)} />
        </label>
        <p className="set-note">{t("Prowlarr 的密钥在“设置 → 通用”里，Jackett 的在首页右上角；别的 Torznab 接口填完整的接口地址。密钥加密保存在 Aleph 的后端，浏览器之后拿不到它。")}</p>
        <ErrorLine error={error} />
        <FormActions busy={busy} busyLabel={t("正在连接…")} label={t("连接")} onCancel={() => setEditing(false)} />
      </form>
    </Sheet>
  );
  const edit = () => {
    setUrl(conf.url);
    setKey("");
    setError(null);
    setEditing(true);
  };
  if (!conf.connected) {
    return (
      <>
        <Label>{t("连接方式")}</Label>
        <div className="set-group">
          <button type="button" className="set-row set-row-btn" onClick={edit}>
            <Tile icon={KeyRound} />
            <span className="row-text">
              <strong>{t("填地址和密钥")}</strong>
              <span>{t("支持 Prowlarr、Jackett 和别的 Torznab 接口，会自己认出是哪一种")}</span>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </button>
        </div>
        <p className="set-foot">{t("Aleph 自己不带任何资源站。找哪些站由你在 Prowlarr 或 Jackett 里加；没有的话，先在自己的服务器上装一个。")}</p>
        <ResourceNameNote />
        {sheet}
      </>
    );
  }
  return (
    <>
      <ServiceHead
        icon={PackageSearch}
        title={conf.url}
        onEdit={edit}
        facts={
          <>
            <Status ok>{t("已连接")}</Status>
            <Fact>{conf.kind === "prowlarr" ? "Prowlarr" : "Torznab"}</Fact>
          </>
        }
      />
      <ResourceNameNote />
      <AgentAccess conf={conf} onChange={setSaved} />
      <div className="set-gap">
        <Danger
          title={t("断开连接")}
          hint={t("删掉 Aleph 里保存的地址和密钥")}
          disabled={busy}
          onClick={async () => (await ask(conf.grants?.length ? t("断开资源搜索？Agent 也不能再帮你找和存了。") : t("断开资源搜索？"), t("断开"), { danger: true })) && run(send<IndexerConf>("DELETE", "/settings/indexer"), toast.error)}
        />
      </div>
      {sheet}
    </>
  );
}
