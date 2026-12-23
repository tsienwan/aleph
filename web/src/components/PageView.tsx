import { Globe } from "lucide-react";
import { useEffect, useState } from "react";
import { decodeText, pageURL } from "../files";
import { outside } from "../html";
import { t } from "../i18n";

// PageView 直接看 Agent 做的网页是什么效果。网页放在隔离的框里运行：后端发出来时带 sandbox（internal/server/page.go），
// 碰不到 Aleph 的登录和页面；它要用别的网站上的东西时默认不加载，由看的人决定。

const SANDBOX = "allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox"; // 和后端的一样

export default function PageView({ url, name, net, onNet }: { url: string; name: string; net: boolean; onNet: () => void }) {
  const [hosts, setHosts] = useState<string[]>([]);
  useEffect(() => {
    const ctl = new AbortController();
    fetch(url, { signal: ctl.signal })
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error())))
      .then((b) => setHosts(outside(decodeText(b))))
      .catch(() => null); // 只是为了提示一句，读不到就不提示
    return () => ctl.abort();
  }, [url]);
  return (
    <div className="preview-page">
      {hosts.length > 0 && !net && (
        <div className="page-net">
          <Globe size={18} strokeWidth={1.8} aria-hidden />
          <span>{t("这个网页要用 {hosts} 上的脚本、样式或图片，现在没有加载，样子可能不对。", { hosts: hosts.slice(0, 3).join(t("、")) + (hosts.length > 3 ? "…" : "") })}</span>
          <button type="button" onClick={onNet}>
            {t("加载")}
          </button>
        </div>
      )}
      <iframe key={String(net)} src={pageURL(url, net)} title={name} sandbox={SANDBOX} referrerPolicy="no-referrer" />
    </div>
  );
}
