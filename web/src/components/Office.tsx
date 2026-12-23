import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { decodeText } from "../files";
import { t } from "../i18n";
import { MAX_COLS, MAX_ROWS, readDelimited, readDocx, readXlsx } from "../office";
import type { Block, Sheet } from "../office";
import { readPptx } from "../slides";
import type { Deck, Shape, Slide, Text } from "../slides";
import { dataURL } from "../zip";
import { Markdown } from "./Markdown";
import type { ViewFile } from "./Viewer";

// 在页面里看 Word、Excel、PPT、Markdown 和 CSV。这个模块只在打开这几种文件时才下载。

type Data = { docx?: Block[]; sheets?: Sheet[]; deck?: Deck; text?: string; src?: string };

async function read(file: ViewFile, kind: string, signal: AbortSignal): Promise<Data> {
  const res = await fetch(file.url, { signal });
  if (!res.ok) throw new Error(t("请求失败（{status}）", { status: res.status }));
  const buf = await res.arrayBuffer();
  const bytes = new Uint8Array(buf);
  try {
    if (kind === "docx") return { docx: await readDocx(bytes) };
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
  return (
    <div className="preview-scroll">
      <article className="preview-paper">{data.docx ? <Doc blocks={data.docx} /> : <Markdown text={data.text ?? ""} />}</article>
    </div>
  );
}

// ---------- Word ----------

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

// ---------- PPT ----------

// 一页的宽度是 100cqw（styles 里把 .slide 设成容器），所有字号和间距按页宽换算，页面缩放时版式不变。
function Slides({ deck }: { deck: Deck }) {
  const pt = useMemo(() => (n: number) => `${((n / deck.width) * 100).toFixed(4)}cqw`, [deck.width]);
  if (!deck.slides.length) return <p className="preview-note">{t("这个文件是空的。")}</p>;
  return (
    <div className="preview-scroll">
      <div className="slides">
        {deck.slides.map((s, i) => (
          <section key={i} aria-label={t("第 {n} 页", { n: i + 1 })}>
            <SlideView s={s} ratio={deck.width / deck.height} pt={pt} />
            <p className="slide-no">
              {i + 1} / {deck.slides.length}
            </p>
            {s.notes.length > 0 && (
              <div className="slide-notes">
                <strong>{t("备注")}</strong>
                {s.notes.map((n, j) => (
                  <p key={j}>{n}</p>
                ))}
              </div>
            )}
          </section>
        ))}
      </div>
    </div>
  );
}

type Pt = (n: number) => string;

const CLIPS: Record<string, string> = {
  triangle: "polygon(50% 0, 100% 100%, 0 100%)",
  rtTriangle: "polygon(0 0, 100% 100%, 0 100%)",
  diamond: "polygon(50% 0, 100% 50%, 50% 100%, 0 50%)",
  hexagon: "polygon(25% 0, 75% 0, 100% 50%, 75% 100%, 25% 100%, 0 50%)",
  parallelogram: "polygon(25% 0, 100% 0, 75% 100%, 0 100%)",
  trapezoid: "polygon(25% 0, 75% 0, 100% 100%, 0 100%)",
  homePlate: "polygon(0 0, 75% 0, 100% 50%, 75% 100%, 0 100%)",
  chevron: "polygon(0 0, 75% 0, 100% 50%, 75% 100%, 0 100%, 25% 50%)",
  rightArrow: "polygon(0 25%, 60% 25%, 60% 0, 100% 50%, 60% 100%, 60% 75%, 0 75%)",
  leftArrow: "polygon(100% 25%, 40% 25%, 40% 0, 0 50%, 40% 100%, 40% 75%, 100% 75%)",
  downArrow: "polygon(25% 0, 75% 0, 75% 60%, 100% 60%, 50% 100%, 0 60%, 25% 60%)",
  upArrow: "polygon(25% 100%, 75% 100%, 75% 40%, 100% 40%, 50% 0, 0 40%, 25% 40%)",
};

function SlideView({ s, ratio, pt }: { s: Slide; ratio: number; pt: Pt }) {
  return (
    <div className="slide" style={{ aspectRatio: ratio, background: s.back }}>
      {s.image && <img className="slide-back" src={s.image} alt="" />}
      {s.shapes.map((x, i) => (
        <ShapeView key={i} s={x} ratio={ratio} pt={pt} />
      ))}
    </div>
  );
}

function ShapeView({ s, ratio, pt }: { s: Shape; ratio: number; pt: Pt }) {
  const at: CSSProperties = { left: `${s.x}%`, top: `${s.y}%`, width: `${s.w}%`, height: `${s.h}%`, transform: s.turn ? `rotate(${s.turn}deg)` : undefined };
  if (/line|connector/i.test(s.geom))
    return (
      <svg className="slide-line" style={at} viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden>
        <line x1="0" y1={s.flip ? 100 : 0} x2="100" y2={s.flip ? 0 : 100} style={{ stroke: s.edge?.color, strokeWidth: pt(s.edge?.width ?? 1) }} vectorEffect="non-scaling-stroke" />
      </svg>
    );
  const side = Math.min(s.w, s.h / ratio); // 短边，换算成页宽的百分之几
  const look: CSSProperties = {
    background: s.fill,
    border: s.edge ? `${pt(s.edge.width)} solid ${s.edge.color}` : undefined,
    borderRadius: s.geom === "ellipse" ? "50%" : s.round ? `${((side * s.round) / 100).toFixed(3)}cqw` : undefined,
    clipPath: CLIPS[s.geom],
  };
  return (
    <div className="slide-shape" style={at}>
      {(s.fill || s.edge || s.image) && (
        <div className="slide-look" style={look}>
          {s.image && <Cropped {...s.image} />}
        </div>
      )}
      {s.text && <TextBox text={s.text} pt={pt} />}
      {s.table && (
        <table className="slide-table">
          <colgroup>
            {s.table.cols.map((w, i) => (
              <col key={i} style={{ width: `${w}%` }} />
            ))}
          </colgroup>
          <tbody>
            {s.table.rows.map((r, i) => (
              <tr key={i}>
                {r.map((c, j) => (
                  <td key={j} style={{ background: c.fill, padding: c.text.inset.map(pt).join(" ") }}>
                    <Paras text={c.text} pt={pt} />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

function Cropped({ src, crop: [top, right, bottom, left] }: { src: string; crop: [number, number, number, number] }) {
  const w = 1 - left - right || 1;
  const h = 1 - top - bottom || 1;
  return <img src={src} alt="" style={{ width: `${100 / w}%`, height: `${100 / h}%`, left: `${(-left / w) * 100}%`, top: `${(-top / h) * 100}%` }} />;
}

function TextBox({ text, pt }: { text: Text; pt: Pt }) {
  return (
    <div className="slide-text" style={{ justifyContent: text.anchor, padding: text.inset.map(pt).join(" ") }}>
      <Paras text={text} pt={pt} />
    </div>
  );
}

function Paras({ text, pt }: { text: Text; pt: Pt }) {
  return (
    <>
      {text.paras.map((p, i) => (
        <p key={i} style={{ textAlign: p.align, paddingLeft: pt(p.indent), marginTop: i ? pt(p.before) : undefined, lineHeight: 1.2 * p.line, fontSize: pt(p.runs[0].size) }}>
          {p.bullet && p.runs.some((r) => r.text) && (
            <span className="slide-bullet" style={{ marginLeft: pt(-Math.max(p.hang, 0)), minWidth: pt(Math.max(p.hang, 0)), color: p.runs[0].color }}>
              {p.bullet}
            </span>
          )}
          {p.runs.map((r, j) => (
            <span key={j} style={{ fontSize: pt(r.size), fontWeight: r.bold ? 700 : 400, fontStyle: r.italic ? "italic" : undefined, textDecoration: r.under ? "underline" : undefined, color: r.color }}>
              {r.text || "\u200b"}
            </span>
          ))}
        </p>
      ))}
    </>
  );
}
