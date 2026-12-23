import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { decodeText, humanSize, iconOf, pageURL } from "../files";
import { MAX_BLOCKS, hasFace, readEpub } from "../html";
import { t } from "../i18n";
import { MAX_COLS, MAX_ROWS, readDelimited, readDocx, readXlsx } from "../office";
import type { Block, Sheet } from "../office";
import { readPptx } from "../slides";
import type { Deck } from "../slides";
import { dataURL, openZip } from "../zip";
import { Markdown } from "./Markdown";
import { SlideView, Slides, ptOf } from "./Slides";
import type { ViewFile } from "./Viewer";

// 在页面里看 Word、Excel、PPT、Markdown、CSV、电子书，还有压缩包里有什么；也管会话里各种文件的小预览。这个模块只在用到这几种文件时才下载。

type Data = { page?: boolean; docx?: Block[]; cut?: boolean; sheets?: Sheet[]; deck?: Deck; text?: string; src?: string; names?: { path: string; size: number }[] };

// peek 为真时只要开头（会话里的小预览）。
async function read(file: ViewFile, kind: string, signal: AbortSignal, peek = false): Promise<Data> {
  const part = peek && (kind === "text" || kind === "markdown" || kind === "csv" || kind === "tsv");
  const res = await fetch(file.url, { signal, headers: part ? { Range: "bytes=0-32767" } : undefined });
  if (!res.ok) throw new Error(t("请求失败（{status}）", { status: res.status }));
  const buf = await res.arrayBuffer();
  const bytes = new Uint8Array(buf);
  try {
    if (kind === "docx") return { docx: await readDocx(bytes) };
    if (kind === "html") return { page: hasFace(decodeText(buf)) };
    if (kind === "epub") {
      const { blocks, cut } = await readEpub(bytes, peek ? 24 : MAX_BLOCKS);
      return { docx: blocks, cut };
    }
    if (kind === "zip") return { names: openZip(bytes).list };
    if (kind === "xlsx") return { sheets: await readXlsx(bytes) };
    if (kind === "pptx") return { deck: await readPptx(bytes) };
    if (kind === "csv" || kind === "tsv") return { sheets: [readDelimited(decodeText(buf), kind === "csv" ? "," : "\t")] };
    if (kind === "picture") return { src: await dataURL(bytes, file.type ?? "") };
    return { text: decodeText(buf) };
  } catch {
    throw new Error(t("这个文件打不开，可能加了密码，或者内容坏了。可以下载以后用别的软件看。"));
  }
}

export default function Office({ file, kind }: { file: ViewFile; kind: string }) {
  const [data, setData] = useState<Data | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    read(file, kind, ctl.signal).then(setData, (e: Error) => !ctl.signal.aborted && setError(e.message));
    return () => ctl.abort();
    // 换文件时外面换了 key，这里只读一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  if (error)
    return (
      <p className="preview-note" role="alert">
        {error}
      </p>
    );
  if (!data) return <p className="preview-note">{t("正在读取…")}</p>;
  if (data.src) return <img className="preview-image preview-paint" src={data.src} alt={file.name} />;
  if (data.deck) return <Slides deck={data.deck} />;
  if (data.sheets) return <Sheets sheets={data.sheets} />;
  if (data.names) return <Names list={data.names} />;
  return (
    <div className="preview-scroll">
      <article className="preview-paper">{data.docx ? <Doc blocks={data.docx} /> : <Markdown text={data.text ?? ""} />}</article>
      {data.cut && <p className="preview-note">{t("内容很长，只显示了开头。完整内容请下载。")}</p>}
    </div>
  );
}

// ---------- 会话里的小预览：只画开头一屏，点开看全部 ----------

const PAGE = 720; // 按这么宽排版，再整个缩小
const WIDE = 960; // 网页按电脑上的宽度排

export function Thumb({ file, kind, onFail }: { file: ViewFile; kind: string; onFail: () => void }) {
  const [data, setData] = useState<Data | null>(null);
  const [scale, setScale] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const ctl = new AbortController();
    read(file, kind, ctl.signal, true).then(
      (d) => (d.page === false || d.docx?.length === 0 || d.deck?.slides.length === 0 || d.sheets?.[0]?.rows.length === 0 || d.text?.trim() === "" ? onFail() : setData(d)),
      () => !ctl.signal.aborted && onFail(),
    );
    return () => ctl.abort();
    // 换文件时外面换了 key，这里只读一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const fit = () => setScale(el.clientWidth / (kind === "html" ? WIDE : PAGE));
    fit();
    const seen = new ResizeObserver(fit);
    seen.observe(el);
    return () => seen.disconnect();
  }, []);
  const first = data?.docx?.[0];
  const cover = kind === "epub" && first?.kind === "image" ? first.src : ""; // 电子书先看封面
  const look = data?.page ? "page" : data?.deck ? "slide" : data?.sheets ? "sheet" : data?.src ? "picture" : cover ? "cover" : kind === "text" ? "text" : "paper";
  let page: ReactNode = null;
  // 小预览里不让网页运行脚本，只看它静止的样子
  if (data?.page) page = <iframe src={pageURL(file.url, false)} title="" sandbox="" tabIndex={-1} referrerPolicy="no-referrer" />;
  else if (data?.deck) page = <SlideView s={data.deck.slides[0]} ratio={data.deck.width / data.deck.height} pt={ptOf(data.deck)} />;
  else if (data?.sheets) {
    const s = data.sheets[0];
    page = <Grid s={{ ...s, rows: s.rows.slice(0, 14).map((r) => r.slice(0, 8)) }} />;
  } else if (data?.src || cover) page = <img src={data?.src || cover} alt="" />;
  else if (data?.docx) page = <Doc blocks={data.docx.slice(0, 24)} />;
  else if (data && kind === "markdown") page = <Markdown text={(data.text ?? "").slice(0, 2400)} />;
  else if (data) page = <pre>{(data.text ?? "").slice(0, 2400)}</pre>;
  return (
    <div className={`thumb thumb-${look}`} ref={box} inert aria-hidden>
      {page && (
        <div className="thumb-page" style={look === "slide" || look === "picture" || look === "cover" ? undefined : { width: look === "page" ? WIDE : PAGE, transform: `scale(${scale})` }}>
          {page}
        </div>
      )}
    </div>
  );
}

// ---------- 压缩包 ----------

const MAX_NAMES = 500;

function Names({ list }: { list: { path: string; size: number }[] }) {
  if (!list.length) return <p className="preview-note">{t("这个文件是空的。")}</p>;
  return (
    <div className="preview-scroll">
      <div className="preview-paper zip-list">
        <p className="zip-sum">{t("共 {n} 个文件，解开以后 {size}", { n: list.length, size: humanSize(list.reduce((n, x) => n + x.size, 0)) })}</p>
        <ul>
          {list.slice(0, MAX_NAMES).map((x) => {
            const Icon = iconOf(x.path, false);
            return (
              <li key={x.path}>
                <Icon size={17} strokeWidth={1.8} aria-hidden />
                <span>{x.path}</span>
                <small>{humanSize(x.size)}</small>
              </li>
            );
          })}
        </ul>
        {list.length > MAX_NAMES && <p className="zip-sum">{t("只列了前 {n} 个。", { n: MAX_NAMES })}</p>}
      </div>
    </div>
  );
}

// ---------- Word 和电子书 ----------

function Doc({ blocks }: { blocks: Block[] }) {
  if (!blocks.some((b) => b.kind !== "p" || b.runs.length)) return <p className="doc-empty">{t("这个文件是空的。")}</p>;
  return (
    <div className="doc">
      {blocks.map((b, i) => (
        <DocBlock key={i} b={b} />
      ))}
    </div>
  );
}

const ALIGN: Record<string, CSSProperties["textAlign"]> = { center: "center", right: "right", end: "right", both: "justify" };

function DocBlock({ b }: { b: Block }) {
  if (b.kind === "image" && !b.src) return <p className="doc-alt">{t("[图片：{alt}]", { alt: b.alt ?? "" })}</p>;
  if (b.kind === "image") return <img className="doc-image" src={b.src} alt="" style={{ width: Math.round(b.width) }} />;
  if (b.kind === "table")
    return (
      <div className="doc-table">
        <table>
          <tbody>
            {b.rows.map((r, i) => (
              <tr key={i}>
                {r.map((c, j) => (
                  <td key={j}>
                    {c.map((x, k) => (
                      <DocBlock key={k} b={x} />
                    ))}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  const text = b.runs.map((r, i) => {
    let node: ReactNode = r.text;
    if (r.bold) node = <strong>{node}</strong>;
    if (r.italic) node = <em>{node}</em>;
    if (r.href)
      node = (
        <a href={r.href} target="_blank" rel="noopener noreferrer">
          {node}
        </a>
      );
    return <span key={i}>{node}</span>;
  });
  const style = { textAlign: ALIGN[b.align] };
  if (b.level === 1) return <h2 style={style}>{text}</h2>;
  if (b.level) return <h3 className={`doc-h${b.level}`} style={style}>{text}</h3>;
  if (b.mark)
    return (
      <p className="doc-item" style={{ ...style, marginLeft: `${b.depth * 1.6}em` }}>
        <span className="doc-mark">{b.mark}</span>
        <span>{text}</span>
      </p>
    );
  return <p style={style}>{text}</p>;
}

// ---------- 表格 ----------

const letter = (i: number): string => (i >= 26 ? letter(Math.floor(i / 26) - 1) : "") + String.fromCharCode(65 + (i % 26));

function Grid({ s }: { s: Sheet }) {
  return (
    <table className="sheet-table">
      <thead>
        <tr>
          <th aria-hidden />
          {s.rows[0].map((_, i) => (
            <th key={i} scope="col">
              {letter(i)}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {s.rows.map((r, i) => (
          <tr key={i}>
            <th scope="row">{i + 1}</th>
            {r.map((c, j) => (
              <td key={j} className={s.numeric[j] ? "sheet-num" : undefined}>
                {c}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Sheets({ sheets }: { sheets: Sheet[] }) {
  const [cur, setCur] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState(false); // 右边还有没露出来的列：边上渐隐，看得出能往右滑
  const edge = useCallback(() => {
    const el = box.current;
    if (el) setMore(el.scrollWidth - el.scrollLeft - el.clientWidth > 4);
  }, []);
  useEffect(() => {
    edge();
    window.addEventListener("resize", edge);
    return () => window.removeEventListener("resize", edge);
  }, [cur, edge]);
  const s = sheets[cur];
  if (!s) return <p className="preview-note">{t("这个文件是空的。")}</p>;
  const cut = s.totalRows > MAX_ROWS || s.totalCols > MAX_COLS;
  return (
    <div className="preview-sheets">
      <div className={more ? "sheet-box sheet-more" : "sheet-box"} ref={box} onScroll={edge}>
        {s.rows.length === 0 ? (
          <p className="doc-empty">{t("这张表是空的。")}</p>
        ) : (
          <Grid s={s} />
        )}
      </div>
      {cut && <p className="preview-note">{t("这张表有 {r} 行 {c} 列，只显示了前 {mr} 行、前 {mc} 列。完整内容请下载。", { r: s.totalRows, c: s.totalCols, mr: MAX_ROWS, mc: MAX_COLS })}</p>}
      {sheets.length > 1 && (
        <div className="sheet-tabs" role="tablist" aria-label={t("工作表")}>
          {sheets.map((x, i) => (
            <button key={i} type="button" role="tab" aria-selected={i === cur} className="sheet-tab" onClick={() => setCur(i)}>
              {x.name}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
