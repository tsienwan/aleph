import { LoaderCircle } from "lucide-react";
import { useEffect, useState } from "react";
import { t } from "../i18n";
import { suspect } from "../net";

// Loading 是页面脚本或内容还没取回来时的占位：点了马上看得到反应。
// 很快就好的不闪一下；等了很久还没来，多半是网络卡住了，给一个刷新的按钮。
export function Loading() {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const id = window.setTimeout(() => {
      setSlow(true);
      suspect(); // 也可能是连不上了
    }, 8000);
    return () => window.clearTimeout(id);
  }, []);
  return (
    <div className="loading" role="status">
      <LoaderCircle size={26} strokeWidth={1.8} className="spin" aria-hidden />
      <span className={slow ? "" : "sr-only"}>{slow ? t("网络有点慢，还在加载…") : t("正在读取…")}</span>
      {slow && (
        <button type="button" className="btn btn-soft" onClick={() => location.reload()}>
          {t("刷新")}
        </button>
      )}
    </div>
  );
}
