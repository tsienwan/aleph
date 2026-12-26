import { ChevronRight, Copy, Plus, ShieldCheck } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { send, useGet } from "../../api";
import { shortcutDevice } from "../../shortcuts";
import { ask, toast } from "../../components/Sheet";
import { ago, day, t, tError } from "../../i18n";

interface BillDevice {
  id: string;
  name: string;
  expires: number;
  last_used: number;
}

const path = "/auth/bill-sessions";
const hex = (bytes: Uint8Array) => Array.from(bytes, (x) => x.toString(16).padStart(2, "0")).join("");

export function BillDevices() {
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<{ enabled: boolean; total: number; items: BillDevice[] }>(path, rev);
  const [adding, setAdding] = useState(false);
  const [name, setName] = useState(() => shortcutDevice() === "mac" ? "Mac" : /iPad/.test(navigator.userAgent) || navigator.platform === "MacIntel" ? "iPad" : "iPhone");
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState<BillDevice | null>(null);
  // 密钥只留在本次配对的内存里。接口只接收摘要，页面和设备列表都不显示明文。
  const key = useRef("");
  const request = useRef<AbortController | null>(null);
  const known = data?.items ?? [];
  const items = pending ? [pending, ...known.filter((device) => device.id !== pending.id)] : known;
  const elsewhere = Math.max(0, (data?.total ?? known.length) - known.length);
  const total = items.length + elsewhere;
  const full = total >= 5;
  const enabled = data?.enabled && location.protocol === "https:" && !!crypto.subtle;
  const refresh = () => setRev((n) => n + 1);
  const forget = () => {
    key.current = "";
    setPending(null);
  };
  // 返回上一页或离开设置时，不把未复制的密钥留在浏览器的页面快照中。
  useEffect(() => {
    const clear = () => {
      request.current?.abort();
      key.current = "";
      setPending(null);
    };
    window.addEventListener("pagehide", clear);
    return () => {
      window.removeEventListener("pagehide", clear);
      request.current?.abort();
      key.current = "";
    };
  }, []);

  const pair = async () => {
    if (!enabled || full || busy || pending || !name.trim()) return;
    setBusy(true);
    const ctl = new AbortController();
    request.current = ctl;
    try {
      const secret = hex(crypto.getRandomValues(new Uint8Array(32)));
      const digest = hex(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(secret))));
      const result = await send<{ id: string; expires: number }>("POST", path, { digest, name: name.trim() }, ctl.signal);
      if (ctl.signal.aborted) return;
      key.current = secret;
      setPending({ id: result.id, name: name.trim(), expires: result.expires, last_used: 0 });
      setAdding(false);
      setName("");
    } catch (e) {
      if (!ctl.signal.aborted) toast.error((e as Error).message);
    } finally {
      request.current = null;
      setBusy(false);
      refresh();
    }
  };
  const copy = async () => {
    if (!key.current || busy) return;
    setBusy(true);
    try {
      await navigator.clipboard.writeText(key.current);
      forget();
      toast.ok(t("已复制"));
    } catch {
      toast.error(t("复制失败，请允许访问剪贴板后重试。"));
    } finally {
      setBusy(false);
    }
  };
  const revoke = async (device: BillDevice) => {
    if (!await ask(t("撤销“{name}”的记账权限？已有账目会保留。", { name: device.name }), t("撤销授权"), { danger: true })) return;
    setBusy(true);
    try {
      await send("DELETE", `/auth/sessions/${encodeURIComponent(device.id)}`);
      if (pending?.id === device.id) forget();
    } catch (e) {
      if (pending?.id === device.id && (e as { code?: string }).code === "no_session") forget();
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
      refresh();
    }
  };
  const controls = () => {
    if (error) return <div role="alert">
      <p className="sc-muted">{error}</p>
      <button type="button" className="btn btn-soft btn-sm" onClick={refresh}>{t("重试")}</button>
    </div>;
    if (!data) return <p className="sc-muted">{t("正在读取…")}</p>;
    if (!enabled) return <p className="sc-muted">{tError("bill_https", "请用公开的 HTTPS 地址打开 Aleph 后再配对。")}</p>;
    if (pending) return null;
    if (full) return <p className="sc-muted">{tError("bill_limit", "最多配对 5 台记账设备，请先移除不用的设备。")}</p>;
    if (items.length && !adding) return <button type="button" disabled={busy} className="bill-device-more" onClick={() => setAdding(true)}>
      <Plus size={16} aria-hidden />{t("再配对一台")}
    </button>;
    return <form onSubmit={(event) => { event.preventDefault(); void pair(); }}>
      <label><span className="sr-only">{t("设备名称")}</span>
        <input value={name} disabled={busy} maxLength={32} autoComplete="off" placeholder={t("设备名称")} onChange={(e) => setName(e.target.value)} />
      </label>
      {!!items.length && <button type="button" disabled={busy} onClick={() => setAdding(false)}>{t("取消")}</button>}
      <button type="submit" className="btn btn-primary" disabled={busy || !name.trim()}>{t("配对设备")}</button>
    </form>;
  };
  return <section className="bill-devices" aria-label={t("记账设备")}>
    <div className="bill-devices-head">
      <ShieldCheck size={18} aria-hidden />
      <strong>{t("记账设备")}</strong>
      {enabled && total > 0 && <span>{t("已配对")} · {total} / 5</span>}
    </div>
    <p className="sc-muted">{t("只允许新增账目，不能查看或修改已有记录。")}</p>
    {items.map((device) => <div key={device.id}>
      <div className="bill-device-row">
        <div>
          <strong>{device.name}</strong>
          <small>{t("有效期至")} {day(device.expires)}</small>
          {ago(device.last_used) && <small>{t("最近使用：{when}", { when: ago(device.last_used) })}</small>}
        </div>
        <button type="button" disabled={busy || !!error} className="btn btn-sm" onClick={() => revoke(device)}>{t("撤销授权")}</button>
      </div>
      {pending?.id === device.id && <div className="bill-devices-key" role="status">
        <p>{t("密钥只能复制一次。请立即粘贴到 X-Aleph-Bill，离开后无法找回。不要分享已填密钥的指令。")}</p>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={copy}>
          <Copy size={16} aria-hidden />{t("复制密钥")}
        </button>
      </div>}
    </div>)}
    {controls()}
    {enabled && !pending && !error && (full || elsewhere > 0) && <>
      {elsewhere > 0 && <p className="sc-muted">{t("所有地址共用配对名额。这里只显示当前地址的设备。")}</p>}
      <Link className="bill-device-more set-text-btn" to="/settings/account#devices">
        {t("登录过的设备")}<ChevronRight size={16} aria-hidden />
      </Link>
    </>}
  </section>;
}
