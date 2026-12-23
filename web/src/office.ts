// 读 Word 和 Excel 文件里的内容，得到的是纯数据，页面再画成 React 元素；不执行、不插入文档里的任何标记。
// PowerPoint 在 slides.ts 里。旧的二进制格式（.doc、.xls、.ppt）不支持，只给下载。
import { all, attr, dig, kids, num, openZip, picture, relID, rels } from "./zip";

type Bytes = Uint8Array<ArrayBuffer>;

// ---------- 表格 ----------

export interface Sheet {
  name: string;
  rows: string[][];
  numeric: boolean[]; // 哪几列是数字，靠右排
  totalRows: number;
  totalCols: number;
}

export const MAX_ROWS = 1000;
export const MAX_COLS = 60;

const isNumber = (s: string) => /^[-+]?[\d,]*\.?\d+%?$/.test(s);

function finish(name: string, rows: string[][], totalRows: number, totalCols: number): Sheet {
  const width = Math.min(Math.max(0, ...rows.map((r) => r.length)), MAX_COLS);
  for (const r of rows) while (r.length < width) r.push("");
  const numeric = Array.from({ length: width }, (_, c) => {
    const cells = rows.slice(1).map((r) => r[c]).filter(Boolean);
    return cells.length > 0 && cells.every(isNumber);
  });
  return { name, rows, numeric, totalRows, totalCols };
}

// column 把 “AB12” 里的列字母变成从 0 开始的序号。
function column(ref: string): number {
  let n = 0;
  for (const ch of ref) {
    const c = ch.charCodeAt(0);
    if (c < 65 || c > 90) break;
    n = n * 26 + (c - 64);
  }
  return n - 1;
}

// show 按单元格的数字格式显示一个数：日期、百分比、千分位和小数位数；别的按 15 位有效数字，去掉浮点误差。
function show(v: number, format: string): string {
  const f = format.replace(/"[^"]*"|\\.|\[[^\]]*\]/g, "").split(";")[0];
  if (/[ymdhs]/i.test(f) && !/general/i.test(f)) {
    const d = new Date(Math.round((v - 25569) * 86400) * 1000); // Excel 的日期从 1899-12-30 数起
    if (Number.isNaN(d.getTime())) return String(v);
    const iso = d.toISOString();
    const day = /[yd]/i.test(f) ? iso.slice(0, 10) : "";
    const time = /[hs]/i.test(f) ? iso.slice(11, /s/i.test(f) ? 19 : 16) : "";
    return [day, time].filter(Boolean).join(" ") || iso.slice(0, 7);
  }
  const digits = /\.(0+)/.exec(f)?.[1].length ?? 0;
  if (f.includes("%")) return `${(v * 100).toFixed(digits)}%`;
  if (/[0#]/.test(f)) {
    const s = v.toFixed(digits);
    return f.includes(",") ? s.replace(/\B(?<!\.\d*)(?=(\d{3})+(?!\d))/g, ",") : s;
  }
  return String(Number(v.toPrecision(15)));
}

// 内置的数字格式只列用得到的；日期那几个写成大致的样子就行。
const BUILTIN: Record<number, string> = { 1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 9: "0%", 10: "0.00%", 14: "yyyy-mm-dd", 15: "yyyy-mm-dd", 16: "yyyy-mm-dd", 17: "yyyy-mm-dd", 18: "h:mm", 19: "h:mm:ss", 20: "h:mm", 21: "h:mm:ss", 22: "yyyy-mm-dd h:mm", 37: "#,##0", 38: "#,##0", 39: "#,##0.00", 40: "#,##0.00", 45: "h:mm:ss", 46: "h:mm:ss", 47: "h:mm:ss" };

export async function readXlsx(data: Bytes): Promise<Sheet[]> {
  const zip = openZip(data);
  const book = "xl/workbook.xml";
  const [wb, map, sst, styles] = [await zip.xml(book), await rels(zip, book), await zip.xml("xl/sharedStrings.xml"), await zip.xml("xl/styles.xml")];
  if (!wb) throw new Error("no workbook");
  const text = (el: Element) => all(el, "t").filter((x) => x.parentElement?.localName !== "rPh").map((x) => x.textContent ?? "").join("");
  const shared = all(sst, "si").map(text);
  const custom = new Map(all(styles, "numFmt").map((x) => [num(x, "numFmtId"), attr(x, "formatCode") ?? ""]));
  const formats = kids(all(styles, "cellXfs")[0], "xf").map((x) => {
    const id = num(x, "numFmtId");
    return custom.get(id) ?? BUILTIN[id] ?? "";
  });
  const out: Sheet[] = [];
  for (const sh of all(wb, "sheet")) {
    if (attr(sh, "state") === "hidden" || attr(sh, "state") === "veryHidden") continue;
    const doc = await zip.xml(map.get(relID(sh))?.path ?? "");
    const rows: string[][] = [];
    let totalRows = 0;
    let totalCols = 0;
    for (const row of all(doc, "row")) {
      const r = num(row, "r", totalRows + 1) - 1;
      let next = 0;
      for (const c of kids(row, "c")) {
        const ref = attr(c, "r");
        const at = ref ? column(ref) : next;
        next = at + 1;
        const v = dig(c, "v")?.textContent ?? "";
        const type = attr(c, "t") ?? "n";
        let s = v;
        if (type === "s") s = shared[Number(v)] ?? "";
        else if (type === "inlineStr") s = text(c);
        else if (type === "b") s = v === "1" ? "TRUE" : "FALSE";
        else if (type === "n" && v !== "" && Number.isFinite(Number(v))) s = show(Number(v), formats[num(c, "s")] ?? "");
        if (s === "") continue; // 只有格式、没有内容的格子不算
        totalRows = Math.max(totalRows, r + 1);
        totalCols = Math.max(totalCols, at + 1);
        if (r >= MAX_ROWS || at >= MAX_COLS || at < 0) continue;
        while (rows.length <= r) rows.push([]);
        while (rows[r].length <= at) rows[r].push("");
        rows[r][at] = s;
      }
    }
    out.push(finish(attr(sh, "name") ?? "", rows, totalRows, totalCols));
  }
  return out;
}

// readDelimited 读 CSV、TSV：处理引号里的分隔符、换行和写成两个的引号。
export function readDelimited(text: string, sep: string): Sheet {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  let total = 0;
  let cols = 0;
  const push = () => {
    row.push(cell);
    cell = "";
  };
  const end = () => {
    push();
    total++;
    cols = Math.max(cols, row.length);
    if (rows.length < MAX_ROWS) rows.push(row.slice(0, MAX_COLS));
    row = [];
  };
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') {
        cell += '"';
        i++;
      } else if (ch === '"') quoted = false;
      else cell += ch;
    } else if (ch === '"' && cell === "") quoted = true;
    else if (ch === sep) push();
    else if (ch === "\n") end();
    else if (ch !== "\r") cell += ch;
  }
  if (cell !== "" || row.length) end();
  return finish("", rows, total, cols);
}

// ---------- Word ----------

export interface Run {
  text: string;
  bold: boolean;
  italic: boolean;
  href?: string; // 网页和电子书里的链接，只有 http 和 https 的
}

export type Block =
  | { kind: "p"; level: number; mark: string; depth: number; align: string; runs: Run[] } // level：几级标题，0 是正文；mark：列表的点或序号
  | { kind: "image"; src: string; width: number; alt?: string } // width 是像素；取不到图片时 src 是空的，显示 alt
  | { kind: "table"; rows: Block[][][] };

const on = (pr: Element | null, name: string) => {
  const el = dig(pr, name);
  return !!el && !["0", "false", "none"].includes(attr(el, "val") ?? "");
};

export async function readDocx(data: Bytes): Promise<Block[]> {
  const zip = openZip(data);
  const part = "word/document.xml";
  const [doc, map, styles, numbering] = [await zip.xml(part), await rels(zip, part), await zip.xml("word/styles.xml"), await zip.xml("word/numbering.xml")];
  const body = all(doc, "body")[0];
  if (!body) throw new Error("no document");

  // 样式的编号因语言而异（中文 Word 里“标题 1”的编号是 1），名字才统一
  const names = new Map(all(styles, "style").map((s) => [attr(s, "styleId") ?? "", (attr(dig(s, "name"), "val") ?? "").toLowerCase()]));
  const lists = new Map<string, Element | undefined>();
  for (const n of all(numbering, "num")) {
    const id = attr(dig(n, "abstractNumId"), "val");
    lists.set(attr(n, "numId") ?? "", all(numbering, "abstractNum").find((x) => attr(x, "abstractNumId") === id));
  }
  const counts = new Map<string, number>();

  const marker = (pPr: Element | null, style: string): { mark: string; depth: number } => {
    const numPr = dig(pPr, "numPr");
    const depth = num(dig(numPr, "ilvl"), "val");
    const id = attr(dig(numPr, "numId"), "val") ?? "";
    if (id === "0" || (!numPr && !/^list (bullet|number|paragraph)/.test(style))) return { mark: "", depth: 0 };
    if (!numPr && style.startsWith("list paragraph")) return { mark: "", depth: 0 };
    const level = kids(lists.get(id), "lvl").find((x) => num(x, "ilvl") === depth);
    const format = attr(dig(level, "numFmt"), "val") ?? (style.startsWith("list number") ? "decimal" : "bullet");
    if (format === "bullet" || format === "none") return { mark: "•", depth };
    const key = `${id || style}/${depth}`;
    const n = (counts.get(key) ?? 0) + 1;
    counts.set(key, n);
    for (const k of counts.keys()) if (k.startsWith(`${id || style}/`) && Number(k.split("/").pop()) > depth) counts.delete(k); // 上一级往前走，下面的重新数
    return { mark: `${n}.`, depth };
  };

  const paragraph = async (p: Element): Promise<Block[]> => {
    const pPr = dig(p, "pPr");
    const id = attr(dig(pPr, "pStyle"), "val") ?? "";
    const style = names.get(id) ?? id.toLowerCase().replace(/^(heading)(\d)$/, "$1 $2");
    const level = style === "title" ? 1 : Math.min(4, Number(/^heading (\d)/.exec(style)?.[1] ?? -1) + 1);
    const out: Block[] = [];
    const runs: Run[] = [];
    for (const r of all(p, "r")) {
      const rPr = dig(r, "rPr");
      let text = "";
      for (const c of kids(r)) {
        if (c.localName === "t") text += c.textContent ?? "";
        else if (c.localName === "tab") text += "\t";
        else if (c.localName === "br" || c.localName === "cr") text += "\n";
        else if (c.localName === "drawing") {
          const src = await picture(zip, map.get(relID(all(c, "blip")[0], "embed"))?.path);
          if (src) out.push({ kind: "image", src, width: num(all(c, "extent")[0], "cx") / 9525 || 480 });
        }
      }
      if (text) runs.push({ text, bold: on(rPr, "b"), italic: on(rPr, "i") });
    }
    if (runs.length || !out.length) out.unshift({ kind: "p", level: Math.max(0, level), ...marker(pPr, style), align: attr(dig(pPr, "jc"), "val") ?? "", runs });
    return out;
  };

  const walk = async (el: Element): Promise<Block[]> => {
    const out: Block[] = [];
    for (const x of kids(el)) {
      if (x.localName === "p") out.push(...(await paragraph(x)));
      else if (x.localName === "sdt") out.push(...(await walk(dig(x, "sdtContent") ?? x)));
      else if (x.localName === "tbl") {
        const rows: Block[][][] = [];
        for (const tr of kids(x, "tr")) {
          const cells: Block[][] = [];
          for (const tc of kids(tr, "tc")) cells.push(await walk(tc));
          rows.push(cells);
        }
        out.push({ kind: "table", rows });
      }
    }
    return out;
  };
  return walk(body);
}
