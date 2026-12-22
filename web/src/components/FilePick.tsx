import type { ChangeEvent, ReactNode } from "react";

/** 选文件的按钮：透明的文件框盖在图标上，手指直接点到它。
 *  不用脚本去点一个藏起来的文件框——iPhone 上那样有时第一下没反应。 */
export function FilePick({ label, className, onPick, children }: { label: string; className: string; onPick: (e: ChangeEvent<HTMLInputElement>) => void; children: ReactNode }) {
  return (
    <span className={`${className} file-pick`}>
      {children}
      <input type="file" multiple aria-label={label} title={label} onChange={onPick} />
    </span>
  );
}
