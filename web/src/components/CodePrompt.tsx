import { ShieldCheck } from "lucide-react";
import { useEffect, useState } from "react";
import { setVerificationPrompt } from "../api";
import { t } from "../i18n";
import { verificationQueue, type Verification } from "../verification";
import { VerificationSheet } from "./VerificationSheet";

// 只有验证成功才通知等待中的请求继续。退出登录、切换账号或关闭弹窗都按取消处理。
export function CodePrompt() {
  const [prompt, setPrompt] = useState<Verification | null>(null);

  useEffect(() => {
    const queue = verificationQueue(setPrompt);
    setVerificationPrompt(queue.ask);
    return () => {
      setVerificationPrompt(null);
      queue.cancel();
    };
  }, []);

  if (!prompt) return null;
  return (
    <VerificationSheet
      key={prompt.id}
      target="settings"
      title={t("确认是你本人")}
      icon={<ShieldCheck />}
      passkey={prompt.passkey}
      onClose={() => prompt.finish(false)}
      onDone={() => prompt.finish(true)}
    >
      <p className="set-note">{t("验证后，当前会话可在 5 分钟内连接账号或修改敏感设置。")}</p>
    </VerificationSheet>
  );
}
