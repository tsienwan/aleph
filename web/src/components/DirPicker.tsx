import { useEffect, useRef, useState } from "react";
import { ChevronRight, CornerLeftUp } from "lucide-react";
import { useGet } from "../api";
import type { DirsData } from "../api";
import { join } from "../files";
import { t } from "../i18n";
import { FileArt } from "./FileArt";
import { Sheet } from "./Sheet";

// DirPicker 是选 Lumibox 目录的弹窗：一层一层点进去，停在哪一层就选哪一层。
// 路径和列表合起来一样高：读取中、空的、出错、路径长得折行，弹窗的高都不变，按钮一直在手指底下。
export function DirPicker({
  title,
  initial,
  onPick,
  onClose,
  requireFolder,
}: {
  title: string;
  initial: string;
  onPick: (path: string) => void;
  onClose: () => void;
  requireFolder?: boolean;
}) {
  const [path, setPath] = useState(initial || "/");
  const [again, setAgain] = useState(0);
  const { data, error } = useGet<DirsData>(`/lumibox/dirs?path=${encodeURIComponent(path)}`, again);
  return (
    <Sheet title={title} keep cover onClose={onClose}>
      <DirList path={path} setPath={setPath} dirs={data?.dirs} error={error} retry={() => setAgain(again + 1)} />
      <div className="sheet-actions">
        <button type="button" className="btn btn-soft" onClick={onClose}>
          {t("取消")}
        </button>
        <button type="button" className="btn btn-primary" disabled={!data || !!error || (requireFolder && path === "/")} onClick={() => onPick(path)}>
          {t("用这个目录")}
        </button>
      </div>
    </Sheet>
  );
}

// 创作素材和普通目录选择器共用路径导航。受限令牌只能回到它可见的起点。
export function DirList({
  path,
  root = "/",
  setPath,
  dirs,
  error,
  retry,
  children,
  empty,
}: {
  path: string;
  root?: string;
  setPath: (p: string) => void;
  dirs?: string[];
  error: string | null;
  retry: () => void;
  children?: React.ReactNode;
  empty?: string;
}) {
  const list = useRef<HTMLDivElement>(null);
  const trail = useRef<HTMLElement>(null);
  const parts = path.slice(root.length).split("/").filter(Boolean);
  const upTo = (n: number) => (n <= 0 ? root : join(root, parts.slice(0, n).join("/")));

  // 换了目录，刚点的那一行就没了：回到最上面，键盘接着从列表走
  const first = useRef(true);
  useEffect(() => {
    if (first.current) first.current = false;
    else list.current?.focus();
    list.current?.scrollTo(0, 0);
    trail.current?.scrollTo(0, trail.current.scrollHeight); // 特别深时路径自己滚，露出最后一层
  }, [path]);

  const crumb = (n: number, name: string) => (
    <button type="button" aria-current={n === parts.length ? "true" : undefined} onClick={() => setPath(upTo(n))}>
      {name}
    </button>
  );

  return (
    <div className="dir">
      <nav ref={trail} className="crumbs" aria-label={t("所在的目录")}>
        {crumb(0, root === "/" ? t("全部文件") : root.split("/").at(-1)!)}
        {parts.map((name, i) => (
          <span className="crumb" key={i}>
            <ChevronRight size={14} aria-hidden />
            {crumb(i + 1, name)}
          </span>
        ))}
      </nav>
      <div ref={list} className="dir-list" tabIndex={-1} aria-busy={!dirs && !error}>
        {parts.length > 0 && (
          <button type="button" className="dir-row" onClick={() => setPath(upTo(parts.length - 1))}>
            <span className="dir-icon">
              <CornerLeftUp size={19} strokeWidth={1.8} aria-hidden />
            </span>
            <span className="dir-name">{t("上一级")}</span>
          </button>
        )}
        {dirs?.map((name) => (
          <button type="button" key={name} className="dir-row" onClick={() => setPath(join(path, name))}>
            <span className="dir-icon">
              <FileArt name={name} isDir />
            </span>
            <span className="dir-name">{name}</span>
            <ChevronRight size={18} className="set-chev" aria-hidden />
          </button>
        ))}
        {children}
        {!children && dirs?.length === 0 && (
          <div className="dir-none">
            <FileArt name="" isDir />
            <p>{empty ?? t("这里没有子目录了。")}</p>
          </div>
        )}
        {!dirs && !error && (
          <div className="dir-wait" role="status" aria-label={t("正在读取…")}>
            {[46, 62, 34, 54, 40].map((w) => (
              <span key={w} className="dir-row" aria-hidden>
                <span className="skel dir-icon" />
                <span className="skel skel-line" style={{ width: `${w}%` }} />
              </span>
            ))}
          </div>
        )}
        {error && (
          <div className="dir-none">
            <p className="alert-text" role="alert">
              {error}
            </p>
            <button type="button" className="btn btn-soft" onClick={retry}>
              {t("再试一次")}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
