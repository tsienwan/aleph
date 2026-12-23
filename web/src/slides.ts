// 读 PowerPoint 文件：每一页的底色、形状、文字、图片和表格，连同它们的位置，得到纯数据，由 Slides 组件照着画。
// 只求看得清内容和版式：动画、阴影、艺术字、SmartArt 不画；图表画成数据表。
import { all, attr, dig, kids, num, openZip, picture, relID, rels } from "./zip";
import type { Zip } from "./zip";

// 位置和大小都是占整页的百分之几；字号的单位是磅。
export interface TextRun {
  text: string;
  size: number;
  bold: boolean;
  italic: boolean;
  under: boolean;
  color: string;
}

export interface Para {
  align: "left" | "center" | "right" | "justify";
  bullet: string;
  indent: number; // 左边空多少磅
  hang: number; // 首行（项目符号）往左退多少磅
  before: number; // 段前空多少磅
  line: number; // 行高的倍数
  runs: TextRun[];
}

export interface Text {
  anchor: "start" | "center" | "end";
  inset: [number, number, number, number]; // 上右下左，磅
  paras: Para[];
}

export interface Shape {
  x: number;
  y: number;
  w: number;
  h: number;
  turn: number; // 旋转多少度
  fill?: string;
  edge?: { color: string; width: number };
  geom: string;
  round: number; // 圆角占短边的百分之几
  flip?: boolean; // 线条：从左下到右上
  image?: { src: string; crop: [number, number, number, number] }; // 裁掉的上右下左，0 到 1
  text?: Text;
  table?: { cols: number[]; rows: { fill?: string; text: Text }[][] };
}

export interface Slide {
  back: string;
  image?: string;
  shapes: Shape[];
  notes: string[];
}

export interface Deck {
  width: number; // 磅
  height: number;
  slides: Slide[];
}

const PT = 12700; // 一磅是多少 EMU

type Paint = (el: Element | null | undefined) => string | undefined;

const PRESET: Record<string, string> = { black: "000000", white: "FFFFFF", red: "FF0000", green: "008000", blue: "0000FF", yellow: "FFFF00", gray: "808080", orange: "FFA500", purple: "800080" };

// tune 按 lumMod、lumOff、tint、shade、alpha 调整一个颜色。
function tune(hex: string, el: Element): string {
  let c = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255);
  if (c.some(Number.isNaN)) return "";
  let alpha = 1;
  for (const m of kids(el)) {
    const v = num(m, "val") / 100000;
    if (m.localName === "lumMod" || m.localName === "shade") c = c.map((x) => x * v);
    else if (m.localName === "lumOff") c = c.map((x) => x + v);
    else if (m.localName === "tint") c = c.map((x) => x * v + 1 - v);
    else if (m.localName === "alpha") alpha = v;
  }
  const [r, g, b] = c.map((x) => Math.round(Math.min(1, Math.max(0, x)) * 255));
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

interface Part {
  path: string;
  root: Element | null;
  map: Map<string, { path: string; type: string }>;
}

async function load(zip: Zip, path: string | undefined): Promise<Part | null> {
  if (!path || !zip.has(path)) return null;
  return { path, root: (await zip.xml(path))?.documentElement ?? null, map: await rels(zip, path) };
}

const next = (p: Part | null, type: string) => [...(p?.map.values() ?? [])].find((r) => r.type === type)?.path;
const tree = (p: Part | null) => dig(p?.root, "cSld", "spTree");

export async function readPptx(data: Uint8Array<ArrayBuffer>): Promise<Deck> {
  const zip = openZip(data);
  const pres = await load(zip, "ppt/presentation.xml");
  if (!pres?.root) throw new Error("no presentation");
  const sz = dig(pres.root, "sldSz");
  const W = num(sz, "cx", 9144000);
  const H = num(sz, "cy", 6858000);
  const slides: Slide[] = [];
  for (const id of all(pres.root, "sldId")) {
    const slide = await load(zip, pres.map.get(relID(id))?.path);
    if (slide?.root && attr(slide.root, "show") !== "0") slides.push(await readSlide(zip, slide, W, H, dig(pres.root, "defaultTextStyle")));
  }
  return { width: W / PT, height: H / PT, slides };
}

async function readSlide(zip: Zip, slide: Part, W: number, H: number, defaults: Element | null): Promise<Slide> {
  const layout = await load(zip, next(slide, "slideLayout"));
  const master = await load(zip, next(layout, "slideMaster"));
  const theme = await load(zip, next(master, "theme"));

  // ---------- 颜色 ----------
  const scheme = new Map(kids(all(theme?.root, "clrScheme")[0]).map((c) => [c.localName, attr(c.firstElementChild, "lastClr") ?? attr(c.firstElementChild, "val") ?? "000000"]));
  const clrMap = dig(master?.root, "clrMap");
  const base = (name: string) => scheme.get(attr(clrMap, name) ?? name) ?? scheme.get({ tx1: "dk1", bg1: "lt1", tx2: "dk2", bg2: "lt2" }[name] ?? "") ?? "000000";
  const color: Paint = (el) => {
    for (const c of kids(el)) {
      const v = attr(c, "val") ?? "";
      if (c.localName === "srgbClr") return tune(v, c);
      if (c.localName === "schemeClr") return tune(base(v), c);
      if (c.localName === "sysClr") return tune(attr(c, "lastClr") ?? "000000", c);
      if (c.localName === "prstClr") return tune(PRESET[v] ?? "808080", c);
    }
    return undefined;
  };
  // fill 读填充：undefined 是没写（要往上找），"none" 是写明了不填
  const fill: Paint = (el) => {
    for (const c of kids(el)) {
      if (c.localName === "noFill") return "none";
      if (c.localName === "solidFill") return color(c);
      if (c.localName === "gradFill") {
        const stops = all(c, "gs").map((g) => `${color(g) ?? "transparent"} ${num(g, "pos") / 1000}%`);
        return stops.length > 1 ? `linear-gradient(${num(dig(c, "lin"), "ang") / 60000 + 90}deg, ${stops.join(", ")})` : undefined;
      }
    }
    return undefined;
  };

  // ---------- 占位符：位置、字号这些没写时，依次用版式、母版里同一个占位符的 ----------
  const holder = (p: Part | null, type: string, idx: string | null) => {
    const list = all(tree(p), "sp").filter((s) => all(s, "ph").length);
    const kind = (s: Element) => attr(all(s, "ph")[0], "type") ?? "body";
    const same: Record<string, string> = { ctrTitle: "title", subTitle: "body", obj: "body" };
    return (idx !== null ? list.find((s) => attr(all(s, "ph")[0], "idx") === idx) : undefined) ?? list.find((s) => kind(s) === type) ?? list.find((s) => kind(s) === (same[type] ?? type)) ?? null;
  };
  const chain = (sp: Element): Element[] => {
    const ph = all(dig(sp, "nvSpPr") ?? dig(sp, "nvPicPr"), "ph")[0];
    if (!ph) return [sp];
    const type = attr(ph, "type") ?? "body";
    const inLayout = holder(layout, type, attr(ph, "idx"));
    const up = holder(master, inLayout ? (attr(all(inLayout, "ph")[0], "type") ?? type) : type, null);
    return [sp, inLayout, up].filter((x): x is Element => !!x);
  };
  const styleOf = (sp: Element) => {
    const ph = all(dig(sp, "nvSpPr"), "ph")[0];
    const type = ph ? (attr(ph, "type") ?? "body") : "";
    const name = /title/i.test(type) ? "titleStyle" : type ? (["dt", "ftr", "sldNum"].includes(type) ? "otherStyle" : "bodyStyle") : "otherStyle";
    return dig(master?.root, "txStyles", name);
  };

  // ---------- 文字 ----------
  const readText = (body: Element | null, above: Element[], style: Element | null, ink: string | undefined, bold = false): Text | undefined => {
    if (!body) return undefined;
    const props = [dig(body, "bodyPr"), ...above.map((s) => dig(s, "txBody", "bodyPr"))];
    const first = (name: string) => props.map((p) => attr(p, name)).find((v) => v !== null) ?? null;
    const inset = (name: string, or: number) => Number(first(name) ?? or) / PT;
    const scale = num(all(props[0], "normAutofit")[0], "fontScale", 100000) / 100000;
    const paras = kids(body, "p").map((p): Para => {
      const pPr = dig(p, "pPr");
      const level = `lvl${num(pPr, "lvl") + 1}pPr`;
      const lists = [pPr, dig(body, "lstStyle", level), ...above.map((s) => dig(s, "txBody", "lstStyle", level)), dig(style, level), dig(defaults, level)].filter((x): x is Element => !!x);
      const p1 = (name: string) => lists.map((l) => attr(l, name)).find((v) => v !== null) ?? null;
      const run = (r: Element, text: string): TextRun => {
        const rs = [dig(r, "rPr"), ...lists.map((l) => dig(l, "defRPr"))].filter((x): x is Element => !!x);
        const r1 = (name: string) => rs.map((l) => attr(l, name)).find((v) => v !== null) ?? null;
        const own = color(dig(r, "rPr", "solidFill"));
        return {
          text,
          size: (Number(r1("sz") ?? 1800) / 100) * scale,
          bold: r1("b") === null ? bold : r1("b") === "1" || r1("b") === "true",
          italic: r1("i") === "1" || r1("i") === "true",
          under: !["none", null].includes(r1("u")),
          color: own ?? ink ?? rs.map((l) => color(dig(l, "solidFill"))).find(Boolean) ?? `#${base("tx1")}`,
        };
      };
      const runs = kids(p).flatMap((r) => (r.localName === "r" || r.localName === "fld" ? [run(r, dig(r, "t")?.textContent ?? "")] : r.localName === "br" ? [run(r, "\n")] : []));
      if (!runs.length) runs.push(run(p, "")); // 空段落也占一行
      const mark = lists.map((l) => kids(l).find((x) => /^bu(None|Char|AutoNum)$/.test(x.localName))).find(Boolean);
      const spacing = (name: string) => lists.map((l) => dig(l, name)?.firstElementChild).find(Boolean) ?? null;
      const before = spacing("spcBef");
      const line = spacing("lnSpc");
      const align = p1("algn");
      return {
        align: align === "ctr" ? "center" : align === "r" ? "right" : align === "just" ? "justify" : "left",
        bullet: mark?.localName === "buChar" ? (attr(mark, "char") ?? "•") : mark?.localName === "buAutoNum" ? "#" : "",
        indent: Number(p1("marL") ?? 0) / PT,
        hang: -Number(p1("indent") ?? 0) / PT,
        before: before?.localName === "spcPts" ? num(before, "val") / 100 : before ? (num(before, "val") / 100000) * runs[0].size : 0,
        line: line?.localName === "spcPct" ? num(line, "val") / 100000 : 1,
        runs,
      };
    });
    // 自动编号：同一级连着的几段依次数
    let n = 0;
    for (const p of paras) {
      if (p.bullet === "#" && p.runs.some((r) => r.text)) p.bullet = `${++n}.`;
      else if (p.bullet !== "#") n = 0;
    }
    if (!paras.some((p) => p.runs.some((r) => r.text.trim()))) return undefined;
    const anchor = first("anchor");
    return { anchor: anchor === "ctr" ? "center" : anchor === "b" ? "end" : "start", inset: [inset("tIns", 45720), inset("rIns", 91440), inset("bIns", 45720), inset("lIns", 91440)], paras };
  };

  // ---------- 形状 ----------
  type Move = (x: number, y: number, w: number, h: number) => [number, number, number, number];
  const place = (xfrm: Element | null, move: Move) => {
    const off = dig(xfrm, "off");
    const ext = dig(xfrm, "ext");
    if (!off || !ext) return null;
    const [x, y, w, h] = move(num(off, "x"), num(off, "y"), num(ext, "cx"), num(ext, "cy"));
    return { x: (x / W) * 100, y: (y / H) * 100, w: (w / W) * 100, h: (h / H) * 100, turn: num(xfrm, "rot") / 60000 };
  };
  const edgeOf = (ln: Element | null, ref: Element | null): Shape["edge"] => {
    const c = fill(ln) ?? (num(ref, "idx") > 0 ? color(ref) : undefined);
    return c && c !== "none" ? { color: c, width: num(ln, "w", 9525) / PT } : undefined;
  };

  const walk = async (part: Part, el: Element | null, move: Move, own: boolean): Promise<Shape[]> => {
    const out: Shape[] = [];
    for (const s of kids(el)) {
      const ph = all(kids(s).find((x) => x.localName.startsWith("nv")), "ph").length > 0;
      if (ph && !own) continue; // 版式和母版上的占位符只是提示，不画
      if (s.localName === "grpSp") {
        const x = dig(s, "grpSpPr", "xfrm");
        const [ox, oy, w, h] = [num(dig(x, "off"), "x"), num(dig(x, "off"), "y"), num(dig(x, "ext"), "cx"), num(dig(x, "ext"), "cy")];
        const [cx, cy, cw, ch] = [num(dig(x, "chOff"), "x"), num(dig(x, "chOff"), "y"), num(dig(x, "chExt"), "cx") || w || 1, num(dig(x, "chExt"), "cy") || h || 1];
        out.push(...(await walk(part, s, (a, b, c, d) => (x ? move(ox + ((a - cx) * w) / cw, oy + ((b - cy) * h) / ch, (c * w) / cw, (d * h) / ch) : move(a, b, c, d)), own)));
        continue;
      }
      if (s.localName === "graphicFrame") {
        const at = place(dig(s, "xfrm"), move);
        const tbl = all(s, "tbl")[0];
        const chart = all(s, "chart")[0];
        const table = tbl ? readTable(tbl) : chart ? await readChart(part.map.get(relID(chart))?.path) : undefined;
        if (at && table) out.push({ ...at, geom: "rect", round: 0, table });
        continue;
      }
      if (!["sp", "pic", "cxnSp"].includes(s.localName)) continue;
      const above = own ? chain(s) : [s];
      const at = above.map((x) => place(dig(x, "spPr", "xfrm"), move)).find(Boolean);
      if (!at) continue;
      const spPr = dig(s, "spPr");
      const style = dig(s, "style");
      const ref = dig(style, "fillRef");
      const back = above.map((x) => fill(dig(x, "spPr"))).find((v) => v !== undefined) ?? (num(ref, "idx") > 0 ? color(ref) : undefined);
      const geom = above.map((x) => attr(dig(x, "spPr", "prstGeom"), "prst")).find(Boolean) ?? "rect";
      const adj = /(-?\d+)/.exec(attr(all(dig(spPr, "prstGeom"), "gd")[0], "fmla") ?? "")?.[1];
      const shape: Shape = {
        ...at,
        geom,
        round: geom === "roundRect" ? Math.min(50, Number(adj ?? 16667) / 1000) : 0,
        fill: back === "none" ? undefined : back,
        edge: edgeOf(dig(spPr, "ln"), dig(style, "lnRef")),
        flip: (attr(dig(spPr, "xfrm"), "flipV") === "1") !== (attr(dig(spPr, "xfrm"), "flipH") === "1"),
      };
      const blip = all(s.localName === "pic" ? dig(s, "blipFill") : dig(spPr, "blipFill"), "blip")[0];
      if (blip) {
        const src = await picture(zip, part.map.get(relID(blip, "embed"))?.path);
        const cut = dig(blip.parentElement, "srcRect");
        if (src) shape.image = { src, crop: [num(cut, "t") / 100000, num(cut, "r") / 100000, num(cut, "b") / 100000, num(cut, "l") / 100000] };
      }
      if (s.localName === "sp") shape.text = readText(dig(s, "txBody"), above.slice(1), styleOf(s), color(dig(style, "fontRef")));
      if (shape.fill || shape.edge || shape.image || shape.text) out.push(shape);
    }
    return out;
  };

  const readTable = (tbl: Element): Shape["table"] => {
    const cols = all(dig(tbl, "tblGrid"), "gridCol").map((c) => num(c, "w", 1));
    const total = cols.reduce((a, b) => a + b, 0) || 1;
    const pr = dig(tbl, "tblPr");
    const head = attr(pr, "firstRow") === "1";
    const band = attr(pr, "bandRow") === "1";
    const accent = base("accent1");
    const tint = (v: number) => tune(accent, new DOMParser().parseFromString(`<c><tint val="${v}"/></c>`, "application/xml").documentElement);
    const rows = kids(tbl, "tr").map((tr, r) =>
      kids(tr, "tc")
        .filter((tc) => attr(tc, "hMerge") !== "1")
        .map((tc) => {
          const own = fill(dig(tc, "tcPr"));
          const top = head && r === 0;
          return {
            fill: own === "none" ? undefined : (own ?? (top ? `#${accent}` : band ? tint(r % 2 ? 40000 : 20000) : undefined)),
            text: readText(dig(tc, "txBody"), [], null, top && !own ? "#ffffff" : undefined, top) ?? { anchor: "start" as const, inset: [3.6, 7.2, 3.6, 7.2] as [number, number, number, number], paras: [] },
          };
        }),
    );
    return { cols: cols.map((c) => (c / total) * 100), rows };
  };

  // 图表不照样子画，列出它的数据
  const readChart = async (path: string | undefined): Promise<Shape["table"]> => {
    const doc = path ? await zip.xml(path) : null;
    const series = all(doc, "ser").slice(0, 6);
    if (!series.length) return undefined;
    const points = (el: Element | null) => new Map(all(el, "pt").map((p) => [num(p, "idx"), dig(p, "v")?.textContent ?? ""]));
    const cats = points(dig(series[0], "cat") ?? dig(series[0], "xVal"));
    const vals = series.map((s) => points(dig(s, "val") ?? dig(s, "yVal")));
    const cell = (text: string, top: boolean, align: Para["align"]) => ({
      fill: top ? `#${base("accent1")}` : undefined,
      text: { anchor: "center" as const, inset: [3, 6, 3, 6] as [number, number, number, number], paras: [{ align, bullet: "", indent: 0, hang: 0, before: 0, line: 1, runs: [{ text, size: 12, bold: top, italic: false, under: false, color: top ? "#ffffff" : `#${base("tx1")}` }] }] },
    });
    const rows = [[cell("", true, "left"), ...series.map((s) => cell(all(dig(s, "tx"), "v")[0]?.textContent ?? "", true, "right"))]];
    for (const i of [...(cats.size ? cats : vals[0]).keys()].slice(0, 20)) rows.push([cell(cats.get(i) ?? String(i + 1), false, "left"), ...vals.map((v) => cell(short(v.get(i) ?? ""), false, "right"))]);
    return { cols: Array.from({ length: series.length + 1 }, () => 100 / (series.length + 1)), rows };
  };

  // ---------- 底色 ----------
  let back = `#${base("bg1")}`;
  let image: string | undefined;
  for (const p of [slide, layout, master]) {
    const bg = dig(p?.root, "cSld", "bg");
    if (!p || !bg) continue;
    const pr = dig(bg, "bgPr");
    back = (pr ? fill(pr) : color(dig(bg, "bgRef"))) ?? back;
    image = (await picture(zip, p.map.get(relID(all(pr, "blip")[0], "embed"))?.path)) ?? undefined;
    break;
  }

  const same: Move = (x, y, w, h) => [x, y, w, h];
  const shapes: Shape[] = [];
  const hide = (p: Part | null) => attr(p?.root, "showMasterSp") === "0";
  if (master && !hide(slide) && !hide(layout)) shapes.push(...(await walk(master, tree(master), same, false)));
  if (layout && !hide(slide)) shapes.push(...(await walk(layout, tree(layout), same, false)));
  shapes.push(...(await walk(slide, tree(slide), same, true)));

  const notes = await load(zip, next(slide, "notesSlide"));
  const said = all(tree(notes), "sp")
    .filter((s) => attr(all(s, "ph")[0], "type") === "body")
    .flatMap((s) => all(s, "p").map((p) => all(p, "t").map((x) => x.textContent ?? "").join("")))
    .filter((s) => s.trim());
  return { back, image, shapes, notes: said };
}

const short = (v: string) => (v !== "" && Number.isFinite(Number(v)) ? String(Number(Number(v).toPrecision(6))) : v);
