import { useState } from "react";
import { send, useBoot, useGet } from "../../api";
import { toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { t } from "../../i18n";
import { announceFolderChange } from "../../net";
import { FolderVerification, usePrivacyDeadline } from "../files/FolderPrivacy";
import { Switch } from "./parts";

// 开关反映当前登录会话的授权，不把显示状态写入偏好、备份或浏览器存储。
export function HiddenFolderSwitch() {
  const { boot } = useBoot();
  const [rev, setRev] = useState(0);
  const [verify, setVerify] = useState(false);
  const [busy, setBusy] = useState(false);
  const connected = !!boot?.services?.lumibox && !boot.demo;
  const { data, error } = useGet<{ remaining_ms: number }>(connected ? "/files/privacy/status" : null, rev);
  const refresh = () => setRev((n) => n + 1);
  usePrivacyDeadline(data?.remaining_ms, refresh);
  if (!connected) return null;
  const changed = () => {
    setVerify(false);
    announceFolderChange();
    refresh();
  };
  const change = async (on: boolean) => {
    haptic("tap");
    if (on) {
      setVerify(true);
      return;
    }
    setBusy(true);
    try {
      await send("POST", "/files/privacy/lock", { hidden: true });
      changed();
    } catch (e) {
      toast.error((e as Error).message);
      refresh();
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="set-row">
      <span className="row-text">
        <strong>{t("显示隐藏文件夹")}</strong>
        <span>{error ?? t("验证后在原目录中显示，闲置 5 分钟自动关闭。加密库需单独解锁。")}</span>
      </span>
      {error ? (
        <button type="button" className="btn btn-soft" onClick={refresh}>
          {t("重试")}
        </button>
      ) : (
        <Switch label={t("显示隐藏文件夹")} on={!!data?.remaining_ms} disabled={!data || busy || verify} onChange={change} />
      )}
      {verify && <FolderVerification proof={{ action: "hidden", path: "" }} passkey={!!boot?.passkey} onClose={() => setVerify(false)} onDone={changed} />}
    </div>
  );
}
