import { LogOut, Monitor, MonitorOff, Plus, Smartphone } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { useLocation } from "react-router-dom";
import { authChanged, send, useGet } from "../../api";
import { Loading } from "../../components/Loading";
import { ask, toast } from "../../components/Sheet";
import { jumpToSection } from "../../components/topbarScroll";
import { ago, day, t } from "../../i18n";
import { usePatient } from "../../keep";
import { clearAll } from "../../offline";
import { passkeyAdd, passkeySupported } from "../../passkey";
import type { PasskeyList } from "../../passkey";
import { Logins } from "./Logins";
import type { Login } from "./Logins";
import { Security } from "./Security";
import { Danger, ErrorLine, Label, SessionDetails, Tile } from "./parts";

export interface SessionInfo {
  id: string;
  device?: string;
  method?: "password" | "passkey" | "recovery" | "bill";
  created_at?: number;
  last_used?: number;
  current?: boolean;
}

export function deviceIcon(device = ""): LucideIcon {
  return /iPhone|iPad|Android|Mobile/i.test(device) ? Smartphone : Monitor;
}

export function loginMethod(method: SessionInfo["method"]) {
  if (method === "bill") return t("随手记账");
  if (method === "passkey") return "Passkey";
  return method === "recovery" ? t("密码加恢复码") : t("密码加动态码");
}

// AccountPane 管 Passkey、密码和验证器、登录过的设备、登录记录和退出登录。敏感改动要求近期验证过身份。
export function AccountPane({ onSaved }: { onSaved: () => void }) {
  const [rev, setRev] = useState(0); // 改过密码、换过恢复码以后重新读一遍
  const me = useGet<PasskeyList>("/auth/me", rev, true);
  const [keys, setKeys] = useState<PasskeyList | null>(null);
  const sess = useGet<{ sessions: SessionInfo[] }>("/auth/sessions", rev, true);
  const [devices, setDevices] = useState<SessionInfo[] | null>(null);
  const logins = useGet<{ logins: Login[] }>("/auth/logins", rev, true);
  // 三样都读到（或者读不出来）再一起画，不然“退出登录”会被一段一段插进来的内容推下去；慢的话先画到手的，它总要点得到。
  // 只看有没有内容，不看 rev：改过密码会重新读，那时开着的弹窗不能跟着没了
  const patient = usePatient();
  const wait = patient && [me, sess, logins].some((x) => !x.data && !x.error);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const passkeys = keys ?? me.data;
  const list = devices ?? sess.data?.sessions;
  const { hash } = useLocation();
  // 从配对页来，等登录设备列表出现并且设置页回到顶部后再定位。
  useEffect(() => {
    if (hash !== "#devices" || wait || (!sess.read && !sess.error)) return;
    const frame = requestAnimationFrame(() => jumpToSection("devices"));
    return () => cancelAnimationFrame(frame);
  }, [hash, wait, sess.read, sess.error]);
  // 看过这一页，铃铛里的登录提醒就不用再提了
  useEffect(() => {
    send("POST", "/inbox/read", { what: "logins" }).catch(() => null);
  }, []);
  const changed = () => {
    setKeys(null);
    setDevices(null);
    setRev((n) => n + 1);
    onSaved();
  };

  const runKeys = async (p: Promise<PasskeyList>) => {
    try {
      setKeys(await p);
      setName("");
      onSaved();
    } catch (err) {
      if ((err as Error).name !== "NotAllowedError") toast.error((err as Error).message);
    }
  };
  const runDevices = async (method: "DELETE" | "POST", path: string) => {
    setBusy(true);
    try {
      setDevices((await send<{ sessions: SessionInfo[] }>(method, path)).sessions);
      onSaved();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const revokeDevice = async (s: SessionInfo) => {
    const name = s.device || t("未知设备");
    const bill = s.method === "bill";
    const message = bill
      ? t("撤销“{name}”的记账权限？已有账目会保留。", { name })
      : t("让“{device}”退出登录？那台设备要重新登录才能再用。", { device: name });
    if (await ask(message, bill ? t("撤销授权") : t("退出"), { danger: true })) {
      await runDevices("DELETE", `/auth/sessions/${encodeURIComponent(s.id)}`);
    }
  };
  const logout = async () => {
    setBusy(true); // 浏览器清缓存可能要几秒
    try {
      await send("POST", "/auth/logout", {});
    } catch (err) {
      // 没送到就还登录着：说清楚，别清掉本机的内容、装作退出了
      setBusy(false);
      toast.error((err as Error).message);
      return;
    }
    await clearAll().catch(() => null); // 存到本机的内容和存下的启动信息一起删掉
    window.dispatchEvent(new Event(authChanged));
  };
  const line = (s: SessionInfo) => {
    const parts: string[] = [];
    if (s.method) parts.push(loginMethod(s.method));
    if (s.created_at)
      parts.push(
        t("登录于 {date}", { date: day(s.created_at) }),
      );
    if (s.current) parts.push(t("正在使用"));
    else if (ago(s.last_used)) parts.push(t("最近使用：{when}", { when: ago(s.last_used) }));
    return <SessionDetails parts={parts} />;
  };

  // 没读到的那一段写明是还在读，还是读不出来；画着上次的、这次没读出来时也写在下面，不然只看到按钮一直点不了
  const miss = (error: string | null) => (
    <div className="set-row">
      {error ? (
        <ErrorLine error={error} />
      ) : (
        <span className="row-text">
          <span>{t("正在读取…")}</span>
        </span>
      )}
    </div>
  );

  if (wait) return <Loading />;
  return (
    <>
      <Label>Passkey</Label>
      <div className="set-group">
        {passkeys?.passkeys.map((p) => (
          <div key={p.id} className="set-row">
            <span className="row-text">
              <strong className="ellipsis">{p.name}</strong>
              <span>
                {t("添加于 {date}", {
                  date: day(p.created_at),
                })}
              </span>
            </span>
            <button
              type="button"
              className="btn btn-soft btn-sm"
              disabled={!keys && !me.read} // 画的可能还是上次读到的，删和退出都等这次的
              onClick={async () =>
                (await ask(t("删掉这个 Passkey？之后不能再用它登录。"), t("删除"), { danger: true })) &&
                runKeys(send<PasskeyList>("DELETE", `/auth/passkeys/${encodeURIComponent(p.id)}`))
              }
            >
              {t("删除")}
            </button>
          </div>
        ))}
        {(!passkeys || (!keys && me.error)) && miss(me.error)}
        {passkeySupported() ? (
          <form
            className="set-row set-row-form"
            onSubmit={(e) => {
              e.preventDefault();
              runKeys(passkeyAdd(name));
            }}
          >
            <label className="field field-inline">
              <span className="sr-only">{t("给这个 Passkey 起个名字")}</span>
              <input
                maxLength={64}
                placeholder={t("给这个 Passkey 起个名字")}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
            <button type="submit" className="btn btn-soft btn-sm">
              <Plus size={16} strokeWidth={2.2} aria-hidden />
              {t("添加 Passkey")}
            </button>
          </form>
        ) : (
          <div className="set-row">
            <span className="row-text">
              <span>{t("Passkey 要用 https 的域名（或 localhost）打开 Aleph 才能添加和使用。")}</span>
            </span>
          </div>
        )}
      </div>
      <p className="set-foot">
        {t("可用指纹、面容或设备密码登录和验证身份。添加或删除 Passkey 前需要验证身份。")}
      </p>

      {passkeys && <Security recovery={passkeys.recovery} onChanged={changed} />}

      <h3 className="set-label" id="devices">{t("登录过的设备")}</h3>
      <div className="set-group">
        {list?.map((s) => (
          <div key={s.id} className="set-row set-device">
            <Tile icon={deviceIcon(s.device)} />
            <span className="row-text">
              <span className="set-device-title">
                <strong className="ellipsis">{s.device || t("未知设备")}</strong>
                {s.current && <span className="tag tag-after">{t("这台设备")}</span>}
              </span>
              {line(s)}
            </span>
            {!s.current && (
              <button
                type="button"
                className="btn btn-soft btn-sm"
                disabled={busy || (!devices && !sess.read)}
                onClick={() => revokeDevice(s)}
              >
                {s.method === "bill" ? t("撤销授权") : t("退出")}
              </button>
            )}
          </div>
        ))}
        {(!list || (!devices && sess.error)) && miss(sess.error)}
      </div>
      {list && list.length > 1 && (
        <Danger
          title={t("其他设备")}
          hint={t("验证身份后，其他设备将退出登录。这台设备会保持登录。")}
          icon={MonitorOff}
          action={t("全部退出")}
          disabled={busy || (!devices && !sess.read)}
          onClick={async () =>
            (await ask(t("让除了这台以外的所有设备都退出登录？"), t("退出"), { danger: true })) &&
            runDevices("POST", "/auth/sessions/revoke-others")
          }
        />
      )}

      <Logins list={logins.data?.logins ?? []} />

      <Danger
        title={t("这台设备")}
        hint={t("退出后会清除本机的离线内容和聊天草稿。")}
        icon={LogOut}
        action={t("退出登录")}
        disabled={busy}
        onClick={logout}
      />
    </>
  );
}

// ---------- 目录 ----------
