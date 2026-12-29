import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronRight, Eye, EyeOff, Fingerprint, FolderLock, LockKeyhole, ShieldCheck } from "lucide-react";
import { Link } from "react-router-dom";
import { send, useGet } from "../../api";
import { SecondField } from "../../components/SecondField";
import { Sheet, toast } from "../../components/Sheet";
import { filesLink } from "../../files";
import { t } from "../../i18n";
import { passkeyAssertion, passkeySupported } from "../../passkey";

export type FolderProof = { action: "hide" | "hidden" | "vault"; path: string };

const api = "/files/privacy";
export function FolderVerification({ proof, passkey, onDone, onClose }: { proof: FolderProof; passkey: boolean; onDone: () => void; onClose: () => void }) {
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const useKey = passkey && passkeySupported();
  const hide = proof.action === "hide";
  const vault = proof.action === "vault";
  const verify = async (value?: string) => {
    if (request.current || (value !== undefined && value.length !== 6)) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    try {
      const response = value === undefined ? { credential: await passkeyAssertion(api + "/begin", proof, controller.signal) } : { code: value };
      if (controller.signal.aborted) return;
      await send("POST", api + "/unlock", { ...proof, ...response }, controller.signal);
      if (!controller.signal.aborted) onDone();
    } catch (e) {
      if (controller.signal.aborted) return;
      setCode("");
      const err = e as Error & { code?: string };
      if (err.name !== "NotAllowedError" && err.name !== "AbortError") {
        setError(err.code === "bad_code" ? t("动态码无效或已用过，请等新的动态码。") : err.code ? err.message : t("验证未完成，请重试。"));
      }
    } finally {
      request.current = null;
      setBusy(false);
    }
  };
  return (
    <Sheet
      title={hide ? t("隐藏文件夹") : vault ? t("解锁加密库") : t("已隐藏的文件夹")}
      icon={vault ? <FolderLock /> : <EyeOff />}
      narrow
      keep
      quiet={useKey}
      onClose={onClose}
    >
      <form
        className="set-form code-form folder-verify"
        onSubmit={(e) => {
          e.preventDefault();
          void verify(code);
        }}
      >
        {hide && <strong className="private-folder-name">{proof.path.split("/").pop()}</strong>}
        <p className="set-note">
          {hide
            ? t("仅在 Aleph 中隐藏。验证身份后可查看或恢复显示，网盘文件保持原样。")
            : vault
              ? t("仅解锁当前设备上的这个库。闲置后按 Lumibox 的设置自动锁定。")
              : t("验证后可在此设备上查看和恢复显示，闲置 5 分钟后自动锁定。")}
        </p>
        {useKey && (
          <button type="button" className="btn btn-primary folder-passkey" disabled={busy} onClick={() => void verify()}>
            <Fingerprint size={20} aria-hidden />
            {t("用 Passkey 验证")}
          </button>
        )}
        <div className="folder-otp">{useKey ? t("或输入动态码") : t("动态码")}</div>
        <SecondField
          big
          spare={false}
          readOnly={busy}
          autoFocus={!useKey}
          describedBy="folder-say"
          value={code}
          onChange={(v) => {
            setCode(v);
            if (v.length === 6) void verify(v);
          }}
        />
        <p id="folder-say" role={error ? "alert" : "status"} className={error ? "code-say alert-text" : "code-say"}>
          {error || (busy ? t("正在验证…") : t("打开验证器，输入现在显示的 6 位数字。"))}
        </p>
        <div className="sheet-actions">
          <button className="btn btn-soft" type="button" onClick={onClose}>
            {t("取消")}
          </button>
          <button className={useKey ? "btn btn-soft" : "btn btn-primary"} type="submit" disabled={code.length !== 6 || busy}>
            {t("确认")}
          </button>
        </div>
      </form>
    </Sheet>
  );
}

// 列表本身也需要授权，不能在公开目录中暴露隐私文件夹的名称或数量。
export function HiddenFolders({
  onClose,
  onChanged,
  onLock,
  onVerify,
}: {
  onClose: () => void;
  onChanged: () => void;
  onLock: (expired: boolean) => void;
  onVerify: () => void;
}) {
  const [rev, setRev] = useState(0);
  const [restore, setRestore] = useState("");
  const [busy, setBusy] = useState(false);
  const { data, error, errorCode } = useGet<{ items: string[]; seconds: number }>(api, rev);
  useEffect(() => {
    if (errorCode === "hidden_folder") onVerify();
  }, [errorCode, onVerify]);
  usePrivateIdle(data?.seconds ?? 0, "", () => onLock(true));
  const confirm = async () => {
    if (!restore || busy) return;
    setBusy(true);
    try {
      await send("POST", api + "/restore", { path: restore });
      setRestore("");
      setRev((v) => v + 1);
      onChanged();
      toast.ok(t("已恢复显示"));
    } catch (e) {
      if ((e as { code?: string }).code === "hidden_folder") onVerify();
      else toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  if (errorCode === "hidden_folder") return null;
  return (
    <Sheet title={restore ? t("恢复显示") : t("已隐藏的文件夹")} icon={restore ? <Eye /> : <EyeOff />} onClose={onClose} narrow>
      {error ? (
        <p className="set-note alert-text">{error}</p>
      ) : !data ? (
        <p className="set-note">{t("加载中…")}</p>
      ) : restore ? (
        <div className="set-form">
          <strong className="private-folder-name" dir="auto">
            {restore.split("/").pop()}
          </strong>
          <p className="set-note">{t("恢复显示后，无需验证即可在普通列表中看到这个文件夹。")}</p>
        </div>
      ) : !data.items.length ? (
        <div className="private-empty">
          <ShieldCheck size={32} aria-hidden />
          <strong>{t("没有隐藏的文件夹")}</strong>
          <p>{t("长按或右键点文件夹，选择“隐藏文件夹”。")}</p>
        </div>
      ) : (
        <div className="card private-list">
          {data.items.map((path) => {
            const parent = path.slice(0, path.lastIndexOf("/"));
            return (
              <div key={path} className="private-row">
                <Link to={filesLink(path)} onClick={onClose}>
                  <FolderLock size={21} aria-hidden />
                  <span>
                    <strong dir="auto">{path.split("/").pop()}</strong>
                    {parent && <small dir="auto">{parent}</small>}
                  </span>
                  <ChevronRight size={16} aria-hidden />
                </Link>
                <button type="button" className="btn btn-soft" onClick={() => setRestore(path)}>
                  {t("恢复显示")}
                </button>
              </div>
            );
          })}
        </div>
      )}
      <div className="sheet-actions">
        {restore && data && !error ? (
          <>
            <button className="btn btn-soft" type="button" disabled={busy} onClick={() => setRestore("")}>
              {t("取消")}
            </button>
            <button className="btn btn-primary" type="button" disabled={busy} onClick={() => void confirm()}>
              {t("恢复显示")}
            </button>
          </>
        ) : (
          <button className="btn btn-soft" type="button" onClick={() => onLock(false)}>
            <LockKeyhole size={16} aria-hidden />
            {t("立即锁定")}
          </button>
        )}
      </div>
    </Sheet>
  );
}

export function PrivateGate({ vault, open }: { vault: boolean; open: () => void }) {
  return (
    <div className="empty files-empty private-gate">
      {vault ? <FolderLock size={38} aria-hidden /> : <EyeOff size={38} aria-hidden />}
      <strong>{vault ? t("加密库已锁定") : t("已隐藏的文件夹")}</strong>
      <button className="btn btn-primary" type="button" onClick={open}>
        {t("验证身份")}
      </button>
    </div>
  );
}

// 页面切到后台时计时器可能暂停，恢复到前台时用绝对时间再检查一次。
export function usePrivateIdle(seconds: number, dir: string, onLock: () => void) {
  const callback = useRef(onLock);
  useEffect(() => {
    callback.current = onLock;
  }, [onLock]);
  const lock = useCallback(() => callback.current(), []);
  useEffect(() => {
    if (!seconds) return;
    const timeout = seconds * 1000;
    let last = Date.now();
    let timer = 0;
    let stopped = false;
    let pending = false;
    const expire = () => {
      if (!stopped) {
        stopped = true;
        lock();
      }
    };
    const check = () => {
      if (Date.now() - last >= timeout) expire();
    };
    const touch = () => {
      check();
      if (stopped || pending || Date.now() - last < Math.min(timeout / 4, 15000)) return;
      const started = Date.now();
      pending = true;
      void send("POST", api + "/touch", { path: dir })
        .then(() => {
          if (stopped) return;
          last = started;
          window.clearTimeout(timer);
          timer = window.setTimeout(expire, Math.max(0, last + timeout - Date.now()));
        }, expire)
        .finally(() => {
          pending = false;
        });
    };
    timer = window.setTimeout(expire, timeout);
    document.addEventListener("pointerdown", touch, true);
    document.addEventListener("keydown", touch, true);
    document.addEventListener("scroll", touch, true);
    document.addEventListener("visibilitychange", check);
    window.addEventListener("pageshow", check);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      document.removeEventListener("pointerdown", touch, true);
      document.removeEventListener("keydown", touch, true);
      document.removeEventListener("scroll", touch, true);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("pageshow", check);
    };
  }, [dir, seconds, lock]);
}
