import { Dices, ExternalLink, ListPlus } from "lucide-react";
import { useId } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { ApproveWait } from "../../api";
import { BotFace, faceColor, faceColors, faceShapes, parseFace, randomFace } from "../../components/BotFace";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";

// 新建（NewBot.tsx）和修改（EditBot.tsx）智能体共用的几块：挑样子、名字介绍设定、等批准和正在做的画面。

// FacePick 是挑形状和颜色。
export function FacePick({ face, onPick }: { face: string; onPick: (f: string) => void }) {
  const [shape, color] = parseFace(face);
  return (
    <>
      <div className="nb-shapes" role="radiogroup" aria-label={t("形状")}>
        {faceShapes.map((s, i) => (
          <button key={s} type="button" role="radio" aria-checked={s === shape} aria-label={`${t("形状")} ${i + 1}`} className={s === shape ? "bf-hover on" : "bf-hover"} onClick={() => onPick(`${s}.${color}`)}>
            <BotFace face={`${s}.${color}`} size={36} />
          </button>
        ))}
      </div>
      <div className="nb-colors" role="radiogroup" aria-label={t("颜色")}>
        {faceColors.map((c, i) => (
          <button key={c} type="button" role="radio" aria-checked={c === color} aria-label={`${t("颜色")} ${i + 1}`} className={c === color ? "on" : ""} style={{ "--c": faceColor(`.${c}`) } as CSSProperties} onClick={() => onPick(`${shape}.${c}`)} />
        ))}
      </div>
    </>
  );
}

export function Dice({ face, onPick }: { face: string; onPick: (f: string) => void }) {
  return (
    <button type="button" className="nb-dice" onClick={() => onPick(randomFace(face))}>
      <Dices size={16} aria-hidden />
      {t("随机换一个")}
    </button>
  );
}

// DressSheet 是在弹窗里挑样子，点了马上换。cover：是从别的弹窗里打开的。
export function DressSheet({ face, onPick, cover, onClose }: { face: string; onPick: (f: string) => void; cover?: boolean; onClose: () => void }) {
  return (
    <Sheet title={t("换个样子")} cover={cover} onClose={onClose}>
      <div className="nb-look nb-dress">
        <BotFace face={face} size={96} live />
        <FacePick face={face} onPick={onPick} />
        <Dice face={face} onPick={onPick} />
      </div>
    </Sheet>
  );
}

const optional = () => <small>{t("可以不填")}</small>;

export function NameField({ value, focus, onChange }: { value: string; focus?: boolean; onChange: (v: string) => void }) {
  return (
    <label className="field">
      <span>{t("名字")}</span>
      <input value={value} maxLength={40} autoComplete="off" autoFocus={focus} placeholder={t("你怎么叫它")} onChange={(e) => onChange(e.target.value)} />
    </label>
  );
}

// 介绍只有一段话，写长了折行，不在框里横着藏起来
export function DutyField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <label className="field">
      <span>
        {t("一句话介绍")} {optional()}
      </span>
      <textarea className="nb-line" rows={1} value={value} maxLength={300} placeholder={t("它负责什么")} onChange={(e) => onChange(e.target.value.replace(/\s*\n\s*/g, " "))} onKeyDown={(e) => e.key === "Enter" && !e.nativeEvent.isComposing && e.preventDefault()} />
    </label>
  );
}

export function PersonaField({ value, rows, onChange }: { value: string; rows: number; onChange: (v: string) => void }) {
  const id = useId();
  return (
    <div className="field">
      <span className="nb-label">
        <label htmlFor={id}>
          {t("设定")} {optional()}
        </label>
        {!value.trim() && (
          <button type="button" className="nb-outline" onClick={() => onChange(t("性格和语气：\n\n负责什么：\n\n不做什么：\n\n资料从哪里来：\n\n哪些事先问我："))}>
            <ListPlus size={15} aria-hidden />
            {t("用提纲写")}
          </button>
        )}
      </span>
      <textarea id={id} rows={rows} maxLength={4000} value={value} placeholder={t("它是什么性格、管哪些事、资料从哪里来、哪些事要先问你，都由你定。先空着也行：建好以后直接告诉它，它会记住。")} onChange={(e) => onChange(e.target.value)} />
    </div>
  );
}

// Making 是交出去以后的画面：等批准时给去批准的链接，和以后不用每次批准的办法；正在做时是一根来回跑的进度条。
export function Making({ face, mood, title, text, at, running, children }: { face?: string; mood: "idle" | "busy" | "happy"; title: string; text?: string; at?: ApproveWait; running?: boolean; children?: ReactNode }) {
  return (
    <div className="nb-making">
      <BotFace face={face} size={112} live mood={mood} />
      <h3>{title}</h3>
      {text && <p>{text}</p>}
      {at?.wait?.approve_url && (
        <a className="btn btn-primary" href={at.wait.approve_url} target="_blank" rel="noopener noreferrer">
          {t("去批准")}
          <ExternalLink size={15} strokeWidth={2} aria-hidden />
        </a>
      )}
      {at?.tier_url && (
        <a className="nb-tier" href={at.tier_url} target="_blank" rel="noopener noreferrer">
          {t("设成“自动”，以后不用批准")}
        </a>
      )}
      {running && (
        <span className="nb-bar" aria-hidden>
          <i />
        </span>
      )}
      {children}
    </div>
  );
}
