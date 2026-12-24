import { CircleCheck, TriangleAlert, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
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
  quiet?: boolean; // 里面有输入框，但不是一打开就要打字的：焦点不放进去，免得手机上弹出键盘
  wide?: boolean;
  narrow?: boolean; // 只有几个操作时，电脑上窄一点
  cover?: boolean; // 会从别的弹窗里打开：开着时把下面那个收起来，不在四周露出一圈
  children: ReactNode;
}

export function Sheet({ title, sub, icon, onClose, keep, quiet, wide, narrow, cover, children }: SheetProps) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    openDialog(el, !quiet);
    const off = aboveKeys(el);
    return () => {
      off();
      el?.close();
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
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
  go?: Go;
}
// Go 是提示条后面带的一个去处，比如“看下载任务”。
interface Go {
  label: string;
  to: string;
}

let showAsk: ((a: Ask) => Promise<string | null>) | null = null;
let showNote: ((text: string, bad: boolean, go?: Go) => void) | null = null;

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
  ok: (text: string, go?: Go) => showNote?.(text, false, go),
  error: (text: string, go?: Go) => showNote?.(text, true, go),
};

// lift 量一量底下能打字的地方（会话的输入框、小葵的聊天框）在哪，提示条停在它上面 12px，不挡着打字和发送；没有时按样式里写的摆。
// 会话的输入框在右边那一栏里，提示条跟着它居中，不骑在两栏中间。
function lift(el: HTMLElement) {
  const seen = (q: string) => {
    const x = document.querySelector(q);
    const r = x?.getBoundingClientRect();
    return x && r && r.height && r.top < window.innerHeight && getComputedStyle(x).visibility !== "hidden" ? r : null;
  };
  const box = seen(".composer");
  if (box) {
    el.style.left = `${Math.round(box.left)}px`;
    el.style.right = `${Math.round(document.documentElement.clientWidth - box.right)}px`;
  } else el.style.left = el.style.right = "";
  const me = el.getBoundingClientRect();
  const her = seen(".sunny-cap");
  const tops = [box, her && her.left < me.right && her.right > me.left ? her : null].map((r) => (r ? window.innerHeight - r.top + 12 : 0));
  el.style.setProperty("--toast-up", `${Math.round(Math.max(...tops))}px`);
}

// Dialogs 是 ask 和 toast 显示的地方，整个应用只挂一个。
export function Dialogs() {
  const [q, setQ] = useState<Ask | null>(null);
  const [value, setValue] = useState("");
  const done = useRef<((v: string | null) => void) | null>(null);
  const [notes, setNotes] = useState<Note[]>([]);
  const box = useRef<HTMLDivElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const over = useRef<Element | null>(null); // 提示条上次盖在哪个弹窗上面

  useEffect(() => {
    let id = 0;
    showAsk = (a) =>
      new Promise((resolve) => {
        done.current?.(null);
        done.current = resolve;
        setValue("");
        setQ(a);
      });
    // 接连几条就往上摞，最多三条；同一句话只留最新的
    showNote = (text, bad, go) => {
      const n = { id: ++id, text, bad, go };
      setNotes((l) => [...l.filter((x) => x.text !== text), n].slice(-3));
    };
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

  useLayoutEffect(() => {
    const el = box.current;
    if (!notes.length || !el) return;
    // 放进最上层，弹窗开着的时候也看得见；后来又开了弹窗的，拿下来重新放一次才在它上面
    const top = [...document.querySelectorAll("dialog[open]")].at(-1) ?? null;
    const shown = !!el.dataset.on;
    if (shown && top !== over.current) el.hidePopover?.();
    if (!shown || top !== over.current) el.showPopover?.();
    el.dataset.on = "1";
    over.current = top;
    lift(el);
    // 打着字输入框会变高、键盘会弹起来：显示着的这几秒里跟着挪
    const timer = window.setInterval(() => lift(el), 200);
    return () => window.clearInterval(timer);
  }, [notes]);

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
      {notes.length > 0 && (
        <div ref={box} popover="manual" className="toasts">
          {notes.map((n) => (
            <Toast key={n.id} note={n} onClose={() => setNotes((l) => l.filter((x) => x.id !== n.id))} />
          ))}
        </div>
      )}
    </>
  );
}

function Toast({ note, onClose }: { note: Note; onClose: () => void }) {
  const shut = useRef(onClose);
  shut.current = onClose;
  useEffect(() => {
    const timer = window.setTimeout(() => shut.current(), note.bad || note.go ? 8000 : 4000);
    return () => window.clearTimeout(timer);
  }, [note]);
  return (
    <div className="toast" role={note.bad ? "alert" : "status"}>
      {note.bad ? <TriangleAlert size={18} strokeWidth={1.9} className="toast-bad" aria-hidden /> : <CircleCheck size={18} strokeWidth={1.9} className="toast-ok" aria-hidden />}
      <span>{note.text}</span>
      {note.go && (
        <Link to={note.go.to} className="toast-go" onClick={onClose}>
          {note.go.label}
        </Link>
      )}
      <button type="button" className="toast-x" onClick={onClose} aria-label={t("关闭")}>
        <X size={16} strokeWidth={2} aria-hidden />
      </button>
    </div>
  );
}
