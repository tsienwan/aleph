import { useCharacter, nameOf } from "./characters";
import { BookHeart, Check, Smile, Trash2 } from "lucide-react";
import { createPortal } from "react-dom";
import { useNavigate } from "react-router-dom";
import { DropMenu } from "../components/Drop";
import type { DropItem } from "../components/Drop";
import { k, t } from "../i18n";
import { ctl } from "./ctl";
import type { Mode, Side } from "./spot";

// 小葵的“更多”：上面一排挑她站在哪里，下面是别的事。电脑上贴着按钮弹，手机上从底部升起来（都由 DropMenu 管）。

const PLACES: { mode: Mode; side?: Side; label: string }[] = [
  { mode: "stand", side: "left", label: k("站在左边") },
  { mode: "stand", side: "right", label: k("站在右边") },
  { mode: "edge", side: "left", label: k("从左边探头") },
  { mode: "edge", side: "right", label: k("从右边探头") },
  { mode: "tucked", label: k("收起来") },
];

export function SunnyMenu({ anchor, mode, side, onClear, onClose }: { anchor: HTMLElement; mode: string; side: Side; onClear?: () => void; onClose: () => void }) {
  const castName = nameOf(useCharacter());
  const navigate = useNavigate();
  // 菜单先收起来，她再走过去；用键盘选的，焦点跟到她身上，不然聊天框一收就不知道在哪了
  const go = (f: () => void) => () => {
    const keys = !!document.activeElement?.matches("[role^=menuitem]:focus-visible");
    onClose();
    f();
    if (keys) document.querySelector<HTMLElement>(".sunny-hit")?.focus();
  };
  const items: DropItem[] = [
    { icon: Smile, label: t("角色设置"), line: true, act: () => navigate("/settings/sunny") },
    { icon: BookHeart, label: t("记忆"), act: () => navigate("/settings/memory") },
    ...(onClear ? [{ icon: Trash2, label: t("清空这次聊天"), danger: true, line: true, act: onClear }] : []),
  ];
  const top = (
    <div className="sunny-where" role="group" aria-label={t("站在哪里")}>
      <div className="sunny-where-head">
        <span aria-hidden>{t("站在哪里")}</span>
        <button type="button" role="menuitem" onClick={go(() => (ctl.closeChat(), ctl.reset()))}>
          {t("回到默认的位置")}
        </button>
      </div>
      <div className="sunny-spots" role="none" data-row>
        {PLACES.map((p) => {
          const on = p.mode === mode && (!p.side || p.side === side);
          return (
            <button key={p.label} type="button" role="menuitemradio" aria-checked={on} aria-label={t(p.label)} title={t(p.label)} onClick={go(() => ctl.place(p.mode, p.side ?? side))}>
              <Place mode={p.mode} side={p.side ?? side} />
              {on && (
                <i>
                  <Check size={10} strokeWidth={3.6} aria-hidden />
                </i>
              )}
            </button>
          );
        })}
      </div>
    </div>
  );
  // 她这一层的字和框都盖在页面上，弹窗开着时会整层让开；菜单放到最外面，不跟着藏起来
  return createPortal(<DropMenu anchor={anchor} near={anchor.closest<HTMLElement>(".sunny-cap") ?? anchor} label={t("更多")} title={castName} className="sunny-menu" side="left" top={top} items={items} onClose={onClose} />, document.body);
}

// Place 是一小块屏幕，画着她在哪：站着是整个人，探头是边上露出半个头，收起来只剩边上的小把手。
function Place({ mode, side }: { mode: Mode; side: Side }) {
  return (
    <svg viewBox="0 0 24 24" width="26" height="26" fill="none" aria-hidden>
      <rect x="2.75" y="4.75" width="18.5" height="14.5" rx="3.75" stroke="currentColor" strokeWidth="1.5" opacity="0.55" />
      <g fill="currentColor" transform={side === "right" ? "matrix(-1 0 0 1 24 0)" : undefined}>
        {mode === "stand" ? (
          <>
            <circle cx="8" cy="10.4" r="2.1" />
            <path d="M4.9 16.9a3.1 3.1 0 0 1 6.2 0z" />
          </>
        ) : mode === "edge" ? (
          <path d="M3.5 8.4a3.6 3.6 0 0 1 0 7.2z" />
        ) : (
          <rect x="1.9" y="8.8" width="2.9" height="6.4" rx="1.45" />
        )}
      </g>
    </svg>
  );
}
