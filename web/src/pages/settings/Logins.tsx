import { ChevronRight, CircleX } from "lucide-react";
import { useState } from "react";
import { useGet } from "../../api";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { deviceIcon } from "./AccountPane";
import { Label, Tile } from "./parts";

interface Login {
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

// Logins 是登录记录：什么时候、什么设备、从哪个地址登录的，输错的也记。
export function Logins({ rev }: { rev: number }) {
  const { data } = useGet<{ logins: Login[] }>("/auth/logins", rev);
  const [all, setAll] = useState(false);
  const list = data?.logins ?? [];
  if (list.length === 0) return null;
  const line = (x: Login) => {
    const how = x.method === "passkey" ? "Passkey" : x.method === "recovery" ? t("密码加恢复码") : t("密码加动态码");
    return [x.ok ? how : t("输错了 {n} 次", { n: x.n || 1 }), x.from, new Date(x.at * 1000).toLocaleString(document.documentElement.lang || undefined, { dateStyle: "short", timeStyle: "short" })].filter(Boolean).join(" · ");
  };
  const row = (x: Login) => (
    <div key={x.id} className="set-row">
      <Tile icon={x.ok ? deviceIcon(x.device) : CircleX} />
      <span className="row-text">
        <strong className="ellipsis">
          {x.device || t("未知设备")}
          {!x.ok && <span className="tag login-bad">{t("没登录上")}</span>}
        </strong>
        <span>{line(x)}</span>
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
