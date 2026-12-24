import { iconOf } from "../files";

// FileArt 画一个文件夹或一张纸：文件夹跟着主题色，纸上有这种文件的图标；big 是网格里的大图，图标下面还写着扩展名。
export function FileArt({ name, isDir, big }: { name: string; isDir: boolean; big?: boolean }) {
  if (isDir)
    return (
      <svg className="art art-dir" viewBox="0 0 64 52" aria-hidden>
        <path className="art-back" d="M4 10a6 6 0 0 1 6-6h13.4a6 6 0 0 1 4.4 1.9l2.6 2.9a4 4 0 0 0 3 1.3H54a6 6 0 0 1 6 6V26H4z" />
        <path className="art-front" d="M4 21a6 6 0 0 1 6-6h44a6 6 0 0 1 6 6v21a6 6 0 0 1-6 6H10a6 6 0 0 1-6-6z" />
        <path className="art-shine" d="M4.5 21A5.5 5.5 0 0 1 10 15.5h44a5.5 5.5 0 0 1 5.5 5.5" />
      </svg>
    );
  const Icon = iconOf(name, false);
  const ext = big && /\.([a-z0-9]{1,4})$/i.exec(name)?.[1].toUpperCase();
  return (
    <svg className="art art-doc" viewBox="0 0 44 56" aria-hidden>
      <path className="art-page" d="M2 8a6 6 0 0 1 6-6h19l15 15v31a6 6 0 0 1-6 6H8a6 6 0 0 1-6-6z" />
      <path className="art-fold" d="M27 2v9a6 6 0 0 0 6 6h9z" />
      <Icon className="art-kind" x={ext ? 12 : 10} y={ext ? 19 : 21} size={ext ? 20 : 24} strokeWidth={1.7} />
      {ext && (
        <text x={22} y={48.5} textAnchor="middle">
          {ext}
        </text>
      )}
    </svg>
  );
}
