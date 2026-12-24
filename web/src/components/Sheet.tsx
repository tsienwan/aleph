import { CircleCheck, TriangleAlert, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { t } from "../i18n";
import { SheetHead } from "./Reader";
import { aboveKeys, openDialog } from "./dialog";

// 点一下才出现的东西放哪里：要填、要选、要看清楚的用弹窗（Sheet），要确认的用 ask，说一声结果的用 toast。
// 它们都浮在页面上面，不往页面里插内容，原来看着的地方不会被顶走。

// Sheet 是弹窗：手机上从底部升起，电脑上居中。keep 为真时点外面不关，免得填了一半的东西丢掉。
interface SheetProps {
  title: string;
  sub?: string; // 标题下面的一行说明
  icon?: ReactNode; // 标题前面的图标
  onClose: () => void;
  keep?: boolean;
  wide?: boolean;
  narrow?: boolean; // 只有几个操作时，电脑上窄一点
  cover?: boolean; // 会从别的弹窗里打开：开着时把下面那个收起来，不在四周露出一圈
  children: ReactNode;
}

export function Sheet({ title, sub, icon, onClose, keep, wide, narrow, cover, children }: SheetProps) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    openDialog(el, true);
    const off = aboveKeys(el);
    return () => {
      off();
      el?.close();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className={`sheet pop-sheet ${wide ? "pop-wide" : narrow ? "pop-narrow" : ""} ${cover ? "pop-cover" : ""}`}
      aria-label={title}
      onCancel={(e) => {
        if (e.target !== ref.current) return; // 里面的文件选择框取消时也会冒泡上来
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => !keep && e.target === ref.current && onClose()}
    >
      <div className="sheet-body">
        <SheetHead title={title} sub={sub} icon={icon} onClose={onClose} />
        {children}
      </div>
    </dialog>
  );
}

interface Ask {
  text: string;
  ok: string;
  danger?: boolean;
  no?: string; // 不做时那个按钮上的字，默认是“取消”
  input?: { label: string; max: number }; // 要填一个名字
}
interface Note {
  id: number;
  text: string;
  bad: boolean;
}

let showAsk: ((a: Ask) => Promise<string | null>) | null = null;
let showNote: ((text: string, bad: boolean) => void) | null = null;

// ask 弹出一个确认框，点了 ok 才是 true。
export async function ask(text: string, ok: string, opt: { danger?: boolean; no?: string } = {}): Promise<boolean> {
  return (await showAsk?.({ text, ok, ...opt })) != null;
}

// askText 问一个名字；取消了是 null。
export async function askText(label: string, ok: string, max = 255): Promise<string | null> {
  return (await showAsk?.({ text: label, ok, input: { label, max } })) ?? null;
}

// toast 在屏幕底部说一声，过几秒自己收起来。
export const toast = {
  ok: (text: string) => showNote?.(text, false),
  error: (text: string) => showNote?.(text, true),
};

// Dialogs 是 ask 和 toast 显示的地方，整个应用只挂一个。
export function Dialogs() {
  const [q, setQ] = useState<Ask | null>(null);
  const [value, setValue] = useState("");
  const done = useRef<((v: string | null) => void) | null>(null);
  const [note, setNote] = useState<Note | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    let id = 0;
    showAsk = (a) =>
      new Promise((resolve) => {
        done.current?.(null);
        done.current = resolve;
        setValue("");
        setQ(a);
      });
    showNote = (text, bad) => setNote({ id: ++id, text, bad });
    return () => {
      showAsk = null;
      showNote = null;
      done.current?.(null);
    };
  }, []);

  useEffect(() => {
    if (!q) return;
    const el = dialog.current;
    el?.showModal();
    el?.querySelector<HTMLElement>(q.input ? "input" : "[data-no]")?.focus();
    const off = aboveKeys(el);
    return () => {
      off();
      el?.close();
    };
  }, [q]);

  useEffect(() => {
    const el = box.current;
    if (!note || !el) return;
    // 放进最上层，弹窗开着的时候也看得见
    el.showPopover?.();
    const timer = window.setTimeout(() => setNote(null), note.bad ? 8000 : 4000);
    return () => window.clearTimeout(timer);
  }, [note]);

  const finish = (v: string | null) => {
    done.current?.(v);
    done.current = null;
    setQ(null);
  };

  return (
    <>
      {q && (
        <dialog
          ref={dialog}
          className="sheet pop-sheet ask-sheet"
          aria-labelledby="ask-text"
          onCancel={(e) => (e.preventDefault(), finish(null))}
          onClick={(e) => e.target === dialog.current && finish(null)}
        >
          <form
            className="sheet-body"
            onSubmit={(e) => {
              e.preventDefault();
              finish(value.trim());
            }}
          >
            <p id="ask-text" className="ask-text">
              {q.text}
            </p>
            {q.input && (
              <div className="field">
                <input required maxLength={q.input.max} autoComplete="off" enterKeyHint="done" aria-label={q.input.label} value={value} onChange={(e) => setValue(e.target.value)} />
              </div>
            )}
            <div className="sheet-actions">
              <button type="button" data-no className="btn btn-soft" onClick={() => finish(null)}>
                {q.no ?? t("取消")}
              </button>
              <button type="submit" className={q.danger ? "btn btn-danger" : "btn btn-primary"} disabled={!!q.input && !value.trim()}>
                {q.ok}
              </button>
            </div>
          </form>
        </dialog>
      )}
      {note && (
        <div key={note.id} ref={box} popover="manual" className="toast" role={note.bad ? "alert" : "status"}>
          {note.bad ? <TriangleAlert size={18} strokeWidth={1.9} className="toast-bad" aria-hidden /> : <CircleCheck size={18} strokeWidth={1.9} className="toast-ok" aria-hidden />}
          <span>{note.text}</span>
          <button type="button" className="toast-x" onClick={() => setNote(null)} aria-label={t("关闭")}>
            <X size={16} strokeWidth={2} aria-hidden />
          </button>
        </div>
      )}
    </>
  );
}
