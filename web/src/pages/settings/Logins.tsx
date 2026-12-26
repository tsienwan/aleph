import { ChevronRight, CircleX } from "lucide-react";
import { useState } from "react";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { deviceIcon } from "./AccountPane";
import { Label, SessionDetails, Tile } from "./parts";

export interface Login {
  id: string;
  at: number;
  ok: boolean;
  n?: number; // 连着输错了几次
  device?: string;
  from?: string; // 从哪个地址来的
  method?: "password" | "passkey" | "recovery";
  session?: string;
}

const few = 4; // 页面上先列几条

// 今年的不写年份：手机上一行放得下，不用把时刻挤到下一行
function when(sec: number): string {
  const d = new Date(sec * 1000);
  const year = d.getFullYear() === new Date().getFullYear() ? undefined : "numeric";
  return d.toLocaleString(document.documentElement.lang || undefined, { year, month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
}

// Logins 是登录记录：什么时候、什么设备、从哪个地址登录的，输错的也记。由 AccountPane 读好，和别的几段一起画。
export function Logins({ list }: { list: Login[] }) {
  const [all, setAll] = useState(false);
  if (list.length === 0) return null;
  const line = (x: Login) => {
    const how = x.method === "passkey" ? "Passkey" : x.method === "recovery" ? t("密码加恢复码") : t("密码加动态码");
    return <SessionDetails parts={[x.ok ? how : t("输错了 {n} 次", { n: x.n || 1 }), x.from, when(x.at)]} />;
  };
  const row = (x: Login) => (
    <div key={x.id} className="set-row">
      <Tile icon={x.ok ? deviceIcon(x.device) : CircleX} />
      <span className="row-text">
        <span className="set-device-title">
          <strong className="ellipsis">{x.device || t("未知设备")}</strong>
          {!x.ok && <span className="tag login-bad">{t("没登录上")}</span>}
        </span>
        {line(x)}
      </span>
    </div>
  );
  return (
    <>
      <Label>{t("登录记录")}</Label>
      <div className="set-group">
        {list.slice(0, few).map(row)}
        {list.length > few && (
          <button type="button" className="set-row set-row-btn" onClick={() => setAll(true)} aria-haspopup="dialog">
            <span className="row-text">
              <strong>{t("看全部 {n} 条", { n: list.length })}</strong>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </button>
        )}
      </div>
      <p className="set-foot">{t("有新设备登录，或者有人连着输错，铃铛里会提醒；在通知里可以打开推送。")}</p>
      {all && (
        <Sheet title={t("登录记录")} onClose={() => setAll(false)}>
          <div className="set-group">{list.map(row)}</div>
        </Sheet>
      )}
    </>
  );
}
