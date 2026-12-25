import { CopyButton } from "../../components/Markdown";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";

// KeySheet 把刚生成的密钥写成 Hermes 的一段配置给你看，只有这一次：让 Agent 查记忆、让 Agent 找资源都用它。
// name 是这个接口在 Hermes 里叫什么，path 是它的地址。
// Hermes 每分钟看一次 config.yaml，自己接上新加的；不写 /reload mcp，在 Aleph 里对它说这句没有用。
export function KeySheet({ title, name, path, secret, onClose, pairing = false }: { title: string; name: string; path: string; secret: string; onClose: () => void; pairing?: boolean }) {
  const config = `mcp_servers:
  ${name}:
    url: "${location.origin}${path}"
    headers:
      Authorization: "Bearer ${secret}"
    skip_preflight: true`;
  const local = ["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
  const yaml = (
    <>
      <p className="set-note">{t("把这几行加进 Hermes 的 config.yaml；里面已经有 mcp_servers 的，只加它下面那几行，有旧的就换掉。大约一分钟后生效，没有生效就重启 Hermes。密钥只显示这一次。")}</p>
      <figure className="md-code">
        <figcaption className="md-code-head">
          <span>config.yaml</span>
          <CopyButton text={config} />
        </figcaption>
        <pre>
          <code>{config}</code>
        </pre>
      </figure>
      {local && <p className="set-note">{t("你是用本机地址打开的 Aleph。Hermes 装在容器里或别的机器上时，要把上面的 {host} 换成它连得到的地址，比如同一个 Docker 网络里的 aleph:8660。", { host: location.host })}</p>}
    </>
  );
  return (
    <Sheet title={title} keep onClose={onClose}>
      {pairing ? (
        <>
          <p className="set-note">{t("密钥只显示这一次。请只交给这位助手。")}</p>
          <div className="grant-pair">
            <div><span>{location.origin}{path}</span><CopyButton text={location.origin + path} label={t("复制地址")} /></div>
            <div><span>{t("API 密钥")} · ••••••••</span><CopyButton text={secret} label={t("复制密钥")} /></div>
          </div>
          <h3 className="grant-label">Hostower</h3>
          <p className="set-note">{t("在“应用 → 已安装”打开容器版 Hermes 的更多菜单，选“接入 Aleph 资源”。选定助手和相同权限，粘贴密钥，再选本机 Aleph 或填入可访问的地址。预览后提交审批。")}</p>
          <p className="set-note">{t("Hostower 会为这位助手配置密钥。解绑时先在 Aleph 撤销授权，再移除 Hostower 中的配置。")}</p>
          <details className="grant-manual">
            <summary>{t("手动配置 Hermes")}</summary>
            {yaml}
          </details>
        </>
      ) : yaml}
      <div className="sheet-actions">
        <button type="button" className="btn btn-primary" onClick={onClose}>
          {t("我记下了")}
        </button>
      </div>
    </Sheet>
  );
}
