import { ClipboardPaste } from "lucide-react";
import { useRef, useState } from "react";
import { t } from "../../i18n";
import { toast } from "../../components/Sheet";

// 使用系统听写，不向网页开放麦克风。只有用户点发送后才交给助手。
export function MessageInput({ value, onChange }: { value: string; onChange: (text: string) => void }) {
  const input = useRef<HTMLTextAreaElement>(null);
  const [reading, setReading] = useState(false);
  const paste = async () => {
    const el = input.current;
    if (reading || !el || el.value) return;
    setReading(true);
    try {
      const raw = (await navigator.clipboard.readText()).trim();
      if (!el.isConnected || el.value) return;
      if ([...raw].length > 4000) return toast.error(t("内容过长，请缩小范围后重试。"));
      if (raw) onChange(raw);
      else toast.error(t("没有识别到文字，请手动输入。"));
    } catch {
      if (el.isConnected) toast.error(t("请在输入框中手动粘贴。"));
    } finally {
      setReading(false);
    }
  };
  return <div className="sc-chat">
    <textarea ref={input} autoComplete="off" rows={4} value={value} aria-label={t("发给智能体")} placeholder={t("输入消息，或使用键盘听写")}
      onChange={(e) => onChange(e.target.value)} />
    {!value && typeof navigator.clipboard?.readText === "function" &&
      <button className="sc-paste" type="button" disabled={reading} onClick={paste}><ClipboardPaste size={16} />{t("粘贴消息")}</button>}
  </div>;
}

export function Capture({ onDraft }: { onDraft: (value: string) => void }) {
  const [reading, setReading] = useState(false);
  const input = useRef<HTMLTextAreaElement>(null);
  const [value, setValue] = useState("");
  const read = async () => {
    if (reading) return;
    const current = input.current;
    setReading(true);
    try {
      // Safari 要求由当次手势发起读取。等待授权过程中关闭或换页时忽略结果。
      const text = (await navigator.clipboard.readText()).trim();
      if (!current?.isConnected || current.value.trim()) return;
      if (text.length > 4096) return toast.error(t("内容过长，请缩小范围后重试。"));
      if (text) return onDraft(text);
      current.focus();
      toast.error(t("没有识别到文字，请手动输入。"));
    } catch {
      if (!current?.isConnected) return;
      current.focus();
      toast.error(t("请在输入框中手动粘贴。"));
    } finally {
      setReading(false);
    }
  };
  return <>
    <label className="field">
      <span>{t("输入一句话或粘贴截图文字")}</span>
      <textarea ref={input} autoComplete="off" spellCheck={false} rows={2} maxLength={4096} placeholder={t("例如，午餐 36 元，或工资到账 8000 元")}
        readOnly={reading} value={value} onChange={(e) => setValue(e.target.value)} />
    </label>
    <div className="sc-capture">
      {!value.trim() && typeof navigator.clipboard?.readText === "function" && <button type="button" className="btn btn-primary" disabled={reading} onClick={read}>
        <ClipboardPaste size={17} />{t("粘贴并识别")}
      </button>}
      <button type="button" className={"btn " + (value.trim() ? "btn-primary" : "btn-soft")} disabled={reading} onClick={() => onDraft(value)}>
        {value.trim() ? t("随手记账") : t("手动填写")}
      </button>
    </div>
  </>;
}
