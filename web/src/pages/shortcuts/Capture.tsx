import { ClipboardPaste } from "lucide-react";
import { useRef, useState } from "react";
import { t } from "../../i18n";
import { shortcutDevice } from "../../shortcuts";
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

// 把“截屏”的图像直接连到识别动作，不经过相册。已有截图也不应被快捷指令删除。
export function CaptureSteps() {
  return <>
    <li>{shortcutDevice() === "mac"
      ? t("添加“截屏”，选择交易窗口。也可以用已有截图作为输入。")
      : t("添加“截屏”，在交易详情页运行。也可以从分享表单接收已有截图。")}</li>
    <li>{t("把图像直接交给“从图像中提取文本”。不要添加存储、上传或删除照片的动作。")}</li>
    <li>{t("没有文字时停止。将提取的文字“拷贝至剪贴板”，仅限本机，建议两分钟后过期。")}</li>
  </>;
}

export function CaptureHelp() {
  return <p className="sc-muted">{shortcutDevice() === "mac"
    ? t("可分配键盘快捷键。打开 Aleph 后点“粘贴并识别”，核对后保存。")
    : t("iPhone 可在“辅助功能 → 触控 → 轻点背面”绑定这条指令。打开 Aleph 后点“粘贴并识别”，核对后保存。")}</p>;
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
