import { CopyButton } from "../../components/Markdown";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";

// KeySheet 把刚生成的密钥写成 Hermes 的一段配置给你看，只有这一次：让 Agent 查记忆、让 Agent 找资源都用它。
// name 是这个接口在 Hermes 里叫什么，path 是它的地址。
// Hermes 每分钟看一次 config.yaml，自己接上新加的；不写 /reload mcp，在 Aleph 里对它说这句没有用。
export function KeySheet({ title, name, path, secret, onClose }: { title: string; name: string; path: string; secret: string; onClose: () => void }) {
  const config = `mcp_servers:
  ${name}:
    url: "${location.origin}${path}"
    headers:
      Authorization: "Bearer ${secret}"
    skip_preflight: true`;
  const local = ["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
  return (
    <Sheet title={title} keep onClose={onClose}>
      <p className="set-note">{t("把这几行加进 Hermes 的 config.yaml；里面已经有 mcp_servers 的，只加它下面那几行，有旧的就换掉。大约一分钟后生效，没有生效就重启 Hermes。密钥只显示这一次，关掉再打开会换一把新的。")}</p>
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
      <div className="sheet-actions">
        <button type="button" className="btn btn-primary" onClick={onClose}>
          {t("我记下了")}
        </button>
      </div>
    </Sheet>
  );
}
