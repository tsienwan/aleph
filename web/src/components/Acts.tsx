import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

// Acts 是“更多”弹窗里的一列操作：一行一个，前面是图标。会丢东西的那一项（danger）用红字，和上面的隔一条线。
export function Acts({ children }: { children: ReactNode }) {
  return <div className="acts">{children}</div>;
}

interface ActProps {
  icon: LucideIcon;
  label: string;
  danger?: boolean;
  download?: { url: string; name: string }; // 给了就是一个下载链接
  href?: string; // 给了就在新标签页里打开这个地址
  onClick: () => void;
}

export function Act({ icon: Icon, label, danger, download, href, onClick }: ActProps) {
  const body = (
    <>
      <Icon size={21} strokeWidth={1.8} aria-hidden />
      <span>{label}</span>
    </>
  );
  const cls = danger ? "act act-danger" : "act";
  return download ? (
    <a className={cls} href={download.url} download={download.name} onClick={onClick}>
      {body}
    </a>
  ) : href ? (
    <a className={cls} href={href} target="_blank" rel="noopener noreferrer" onClick={onClick}>
      {body}
    </a>
  ) : (
    <button type="button" className={cls} onClick={onClick}>
      {body}
    </button>
  );
}
