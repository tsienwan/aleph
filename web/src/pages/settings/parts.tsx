import { BookOpen, FileText, Film, FolderOpen, Plus, Unplug, X } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useId } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import type { MediaKind } from "../../api";
import { Tile } from "../../components/Logos";
import type { IconType } from "../../components/Logos";
import { ask } from "../../components/Sheet";
import { k, t } from "../../i18n";
import type { ThemeChoice } from "../../theme";

export const themes: { key: ThemeChoice; label: string }[] = [
  { key: "system", label: k("跟随系统") },
  { key: "light", label: k("浅色") },
  { key: "dark", label: k("深色") },
];

// RadioCards 是一排单选的小卡片（外观、主题色）：上面一张小预览，下面是名字。item 是每一张的样子，几选一的那种一条也用它。
// 方向键在卡片之间换，Tab 只停在选中的那一张，和系统的单选框一样。
export function RadioCards<T extends string>({ label, className, item = "set-theme", items, value, onPick, children }: { label: string; className: string; item?: string; items: { key: T; label: string }[]; value: T; onPick: (v: T) => void; children: (key: T, on: boolean, name: string) => ReactNode }) {
  const step = (e: KeyboardEvent<HTMLDivElement>) => {
    const d = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (!d) return;
    e.preventDefault();
    const i = (items.findIndex((x) => x.key === value) + d + items.length) % items.length;
    onPick(items[i].key);
    (e.currentTarget.children[i] as HTMLElement).focus();
  };
  return (
    <div className={className} role="radiogroup" aria-label={label} onKeyDown={step}>
      {items.map((x) => (
        <button key={x.key} type="button" role="radio" aria-checked={value === x.key} tabIndex={value === x.key ? 0 : -1} className={item} onClick={() => onPick(x.key)}>
          {children(x.key, value === x.key, t(x.label))}
        </button>
      ))}
    </div>
  );
}

export const libraries: {
  key: MediaKind;
  label: string;
  pick: string;
  icon: LucideIcon;
}[] = [
  { key: "video", label: k("视频"), pick: k("选视频的目录"), icon: Film },
  { key: "comic", label: k("漫画"), pick: k("选漫画的目录"), icon: BookOpen },
  { key: "novel", label: k("小说"), pick: k("选小说的目录"), icon: FileText },
];

// dirCount 是目录那一行下面的小字：选了几个；不止一个时说明它们合在一起显示。
export function dirCount(n: number): string {
  if (n === 0) return t("还没有选");
  if (n === 1) return t("1 个目录");
  return t("{n} 个目录 · 合在一起显示", { n });
}

// DirList 是选好的目录：一行一个，文件夹名加粗，上一级路径小字写在下面，长了从中间省略。没有 onAdd 时不能再加。
export function DirList({ dirs, onRemove, onAdd, addLabel }: { dirs: string[]; onRemove: (dir: string) => void; onAdd?: () => void; addLabel: string }) {
  return (
    <ul className="set-dirs">
      {dirs.map((d) => {
        const cut = d.lastIndexOf("/");
        const leaf = d.slice(cut + 1) || "/";
        return (
          <li key={d} className="set-dir" title={d}>
            <FolderOpen size={18} strokeWidth={1.8} className="set-dir-icon" aria-hidden />
            <span className="set-dir-text">
              <strong className="ellipsis">{leaf}</strong>
              {cut > 0 && <span className="ellipsis">{d.slice(0, cut)}</span>}
            </span>
            <button type="button" className="set-dir-x" aria-label={t("移除 {dir}", { dir: d })} title={t("移除 {dir}", { dir: d })} onClick={() => onRemove(d)}>
              <X size={16} strokeWidth={2} aria-hidden />
            </button>
          </li>
        );
      })}
      {onAdd && (
        <li>
          <button type="button" className="set-add" onClick={onAdd} aria-label={addLabel}>
            <Plus size={18} strokeWidth={2} aria-hidden />
            {t("添加目录")}
          </button>
        </li>
      )}
    </ul>
  );
}

// ---------- 小零件 ----------

export { Tile };

// Status 用圆点加文字表达连没连上：连上是实心点，没连上是空心圈，不只靠颜色。
export function Status({ ok, children }: { ok: boolean; children: ReactNode }) {
  return <span className={ok ? "set-st set-st-ok" : "set-st"}>{children}</span>;
}

export function Fact({ children }: { children: ReactNode }) {
  return <span className="set-fact">{children}</span>;
}

export function ErrorLine({ error }: { error: string | null }) {
  if (!error) return null;
  return (
    <p className="form-error" role="alert">
      {error}
    </p>
  );
}

export function Label({ children }: { children: ReactNode }) {
  return <h3 className="set-label">{children}</h3>;
}

// 登录方式、日期和状态各自换行，避免设备名或地址太长时把短词拆开。
export function SessionDetails({ parts }: { parts: (string | undefined)[] }) {
  if (!parts.some(Boolean)) return null;
  return <span className="set-session-details">{parts.map((part, i) => part && <span key={i}>{part}</span>)}</span>;
}

// ServiceHead 是一个已连接服务的头：图标、地址、几个事实，右边是“更改”。
export function ServiceHead({
  icon,
  title,
  facts,
  onEdit,
  disabled,
}: {
  icon: IconType;
  title: string;
  facts: ReactNode;
  onEdit?: () => void;
  disabled?: boolean; // 现在画的还是上次读到的，“更改”先不能点
}) {
  return (
    <div className="set-svc">
      <Tile icon={icon} big />
      <div className="set-svc-text">
        <strong className="ellipsis">{title}</strong>
        <div className="set-facts">{facts}</div>
      </div>
      {onEdit && (
        <button type="button" className="btn btn-soft btn-sm" disabled={disabled} onClick={onEdit}>
          {t("更改")}
        </button>
      )}
    </div>
  );
}

export function Disconnect({
  service,
  hint,
  question,
  disabled,
  onDisconnect,
}: {
  service: string;
  hint?: string;
  question: string;
  disabled?: boolean;
  onDisconnect: () => void;
}) {
  return (
    <Danger
      title={service}
      hint={hint}
      action={t("断开连接")}
      icon={Unplug}
      disabled={disabled}
      onClick={async () => {
        if (await ask(question, t("断开"), { danger: true })) onDisconnect();
      }}
    />
  );
}

// 只让按钮发起操作，说明可以选中、滚动。读屏时一并读出操作对象和影响。
export function Danger({
  title,
  hint,
  action,
  icon: Icon,
  disabled,
  onClick,
}: {
  title: string;
  hint?: string;
  action: string;
  icon: LucideIcon;
  disabled?: boolean;
  onClick: () => void;
}) {
  const id = useId();
  return (
    <div className="set-disconnect">
      <strong id={id}>{title}</strong>
      {hint && <span id={id + "-hint"}>{hint}</span>}
      <button
        type="button"
        disabled={disabled}
        aria-labelledby={id + "-action " + id}
        aria-describedby={hint ? id + "-hint" : undefined}
        onClick={onClick}
      >
        <Icon size={16} aria-hidden />
        <span id={id + "-action"}>{action}</span>
      </button>
    </div>
  );
}

export function Switch({
  on,
  label,
  onChange,
  disabled,
}: {
  on: boolean;
  label: string;
  onChange: (v: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      className="set-switch"
      disabled={disabled}
      onClick={() => onChange(!on)}
    />
  );
}

// FormActions 是表单底部的按钮：左边可以放一个次要的链接按钮，右边是取消和提交。
export function FormActions({
  busy,
  disabled,
  busyLabel,
  label,
  onCancel,
  extra,
}: {
  busy: boolean;
  disabled?: boolean;
  busyLabel: string;
  label: string;
  onCancel?: () => void;
  extra?: ReactNode;
}) {
  return (
    <div className="set-actions">
      {extra && <span className="set-actions-extra">{extra}</span>}
      {/* 两个按钮总在一起：左边的字太长时整组换到下一行，不会拆开 */}
      <span className="set-actions-btns">
        {onCancel && (
          <button type="button" className="btn btn-soft btn-sm" onClick={onCancel}>
            {t("取消")}
          </button>
        )}
        <button type="submit" className="btn btn-primary btn-sm" disabled={busy || disabled}>
          {busy ? busyLabel : label}
        </button>
      </span>
    </div>
  );
}

// 连接模型前和设置资源搜索时都能看到资源名的用途。
export function ResourceNameNote({ form = false }: { form?: boolean }) {
  return <p className={form ? "set-note" : "set-foot"}>{t("手动下载时，只有规则和资料库都没找到候选作品，Aleph 才会把资源名（最多 300 字）发给看片、看书用的模型，没另设时用聊天模型。同名同类型每小时最多问一次，计入聊天的每日用量。Agent 下载时不会发送。")}</p>;
}

// Prices 是一个模型的输入、输出两格价格：总是一起填，所以共用一行名字，手机上也并排。
export function Prices({ input, output, onInput, onOutput }: { input: string; output: string; onInput: (v: string) => void; onOutput: (v: string) => void }) {
  const box = (label: string, value: string, onChange: (v: string) => void) => (
    <label className="field">
      <span>{label}</span>
      <input inputMode="decimal" autoComplete="off" value={value} onChange={(e) => onChange(e.target.value)} />
    </label>
  );
  const name = t("价格（元 / 百万 token），不知道就空着");
  return (
    <div className="set-pair" role="group" aria-label={name}>
      <span>{name}</span>
      {box(t("输入"), input, onInput)}
      {box(t("输出"), output, onOutput)}
    </div>
  );
}

export function randomKey(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
}

export function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

// ---------- 通用 ----------
