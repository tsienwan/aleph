import { useEffect } from "react";
import { CloudOff, LoaderCircle, Wifi } from "lucide-react";
import { Link, useLocation } from "react-router-dom";
import { t } from "../i18n";
import { useNet } from "../net";
import { useSaved } from "../offline";
import { canUpdateShell, watchShellUpdate } from "../shellUpdate";

// NetBar 说一声连不上了：浮在顶栏下面，不顶走正在看的内容。Aleph 会自己一直重试，连上以后页面自动刷新，它过两秒收起来。
export function NetBar() {
  const { down, back, rev } = useNet();
  const items = useSaved();
  const saved = items.some((s) => s.state === "done");
  const { pathname } = useLocation();
  const ready = !down && canUpdateShell(pathname) && !items.some((s) => s.state === "saving");
  useEffect(() => {
    if (ready) return watchShellUpdate();
  }, [ready, rev]);
  if (!down && !back) return null;
  if (!down)
    return (
      <div className="netbar" role="status">
        <Wifi size={17} strokeWidth={2} className="toast-ok" aria-hidden />
        <span>{t("又连上了")}</span>
      </div>
    );
  return (
    <div className="netbar" role="status">
      <CloudOff size={17} strokeWidth={2} className="toast-bad" aria-hidden />
      <span>{navigator.onLine ? t("连不上 Aleph，正在重试") : t("没有网络")}</span>
      {navigator.onLine && <LoaderCircle size={15} className="spin netbar-spin" aria-hidden />}
      {saved && (
        <Link to="/downloads" className="netbar-link">
          {t("看存到本机的")}
        </Link>
      )}
    </div>
  );
}
