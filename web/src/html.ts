// 读电子书（.epub）里的正文，得到的和 Word 一样是纯数据，页面再画成 React 元素；另外看一眼网页（.html）里写了什么。
// 解析用 DOMParser：解析出来的文档不运行脚本、不加载任何东西；它的标记不插进页面，样式和脚本都不要。
// 网页本身的效果在隔离的框里看，见 components/PageView.tsx。
import type { Block, Run } from "./office";
import { all, attr, dataURL, openZip, picture } from "./zip";
import type { Zip } from "./zip";

export const MAX_BLOCKS = 3000; // 再长的只显示开头，免得把页面拖慢

const SKIP = new Set(["script", "style", "noscript", "template", "head", "iframe", "object", "embed", "video", "audio", "canvas", "button", "input", "select", "textarea"]);
const FLOW = new Set([
  "address", "article", "aside", "blockquote", "body", "dd", "details", "div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr",
  "legend", "li", "main", "nav", "ol", "p", "pre", "section", "summary", "ul",
]);
const ALIGN = /text-align:\s*(center|right|justify)/i;

interface Style {
  bold: boolean;
  italic: boolean;
  href: string;
  level: number;
  depth: number; // 在第几层列表里，0 是不在列表里
  align: string;
  pre: boolean;
}

type Picture = (src: string) => Promise<string | null>;

// 网页里自带的图片（data: 地址）能显示；别处的不去取，也免得打开一个文件就让别人知道。
const inline: Picture = async (src) => (/^data:image\//i.test(src) ? src : null);

// flatten 把一棵解析出来的树摊成一段一段。图片要等内容，先占位，最后一起等。
async function flatten(root: Element, image: Picture, left: number): Promise<{ blocks: Block[]; cut: boolean }> {
  const wait: Promise<void>[] = [];
  let count = 0;
  let cut = false;

  const walk = (el: Element, style: Style): Block[] => {
    const out: Block[] = [];
    let runs: Run[] = [];
    let mark = "";
    let cur = style;
    const flush = () => {
      const text = runs.map((r) => r.text).join("");
      if (text.trim()) {
        if (!cur.pre) {
          runs[0].text = runs[0].text.trimStart();
          runs[runs.length - 1].text = runs[runs.length - 1].text.trimEnd();
        }
        out.push({ kind: "p", level: cur.level, mark, depth: Math.max(0, cur.depth - 1), align: cur.align, runs: runs.filter((r) => r.text) });
        mark = "";
        if (++count >= left) cut = true;
      }
      runs = [];
    };
    const show = (src: Promise<string | null>, width: number, alt: string) => {
      flush();
      const b: Block = { kind: "image", src: "", width };
      out.push(b);
      wait.push(src.then((s) => void ((b.src = s ?? ""), (b.alt = alt)), () => void (b.alt = alt)));
    };
    const step = (node: Node, s: Style) => {
      if (cut) return;
      if (node.nodeType === Node.TEXT_NODE) {
        let text = node.nodeValue ?? "";
        if (!s.pre) {
          text = text.replace(/[ \t\r\n\f]+/g, " ");
          const last = runs[runs.length - 1]?.text;
          if (!last || /[ \n]$/.test(last)) text = text.trimStart();
        }
        if (!text) return;
        cur = s;
        runs.push({ text, bold: s.bold, italic: s.italic, href: s.href || undefined });
        return;
      }
      if (node.nodeType !== Node.ELEMENT_NODE) return;
      const x = node as Element;
      const name = x.localName;
      if (SKIP.has(name) || x.hasAttribute("hidden")) return;
      if (name === "br") return void runs.push({ text: "\n", bold: false, italic: false });
      if (name === "img" || name === "image") {
        const src = x.getAttribute("src") ?? attr(x, "href") ?? "";
        return show(image(src), Number(x.getAttribute("width")) || 720, x.getAttribute("alt") ?? "");
      }
      if (name === "svg") {
        // 画成图片：放进 <img> 的 SVG 不运行脚本，也不加载别的东西
        const pics = Array.from(x.getElementsByTagNameNS("*", "image"));
        if (pics.length === 1 && x.children.length === 1) return step(pics[0], s); // 电子书的封面常这样包一层
        const box = (x.getAttribute("viewBox") ?? "").split(/[\s,]+/).map(Number);
        const width = parseFloat(x.getAttribute("width") ?? "") || box[2] || 480;
        return show(dataURL(new TextEncoder().encode(new XMLSerializer().serializeToString(x)), "image/svg+xml"), width, "");
      }
      if (name === "table") {
        flush();
        const rows: Block[][][] = [];
        for (const tr of Array.from((x as HTMLTableElement).rows)) {
          if (cut) break;
          rows.push(Array.from(tr.cells).map((c) => walk(c, { ...s, level: 0, depth: 0, bold: s.bold || c.localName === "th", align: "" })));
        }
        if (rows.length) out.push({ kind: "table", rows });
        return;
      }
      const flow = FLOW.has(name);
      if (flow) flush();
      const next: Style = { ...s };
      if (/^h[1-6]$/.test(name)) next.level = Math.min(4, Number(name[1]));
      else if (name === "b" || name === "strong") next.bold = true;
      else if (name === "i" || name === "em" || name === "cite") next.italic = true;
      else if (name === "dt") next.bold = true;
      else if (name === "pre") next.pre = true;
      else if (name === "ul" || name === "ol") next.depth = s.depth + 1;
      else if (name === "a") {
        const href = x.getAttribute("href") ?? "";
        if (/^https?:\/\//i.test(href)) next.href = href;
      } else if (name === "li") {
        const list = x.parentElement;
        const n = list?.localName === "ol" ? (Number(list.getAttribute("start")) || 1) + Array.from(list.children).filter((c) => c.localName === "li").indexOf(x) : 0;
        mark = n ? `${n}.` : "•";
      }
      if (flow) next.align = ALIGN.exec(x.getAttribute("style") ?? "")?.[1] ?? x.getAttribute("align") ?? s.align;
      for (const c of Array.from(x.childNodes)) step(c, next);
      if (flow) {
        flush();
        if (name === "li") mark = "";
      }
    };
    for (const c of Array.from(el.childNodes)) step(c, style);
    flush();
    return out;
  };

  const blocks = walk(root, { bold: false, italic: false, href: "", level: 0, depth: 0, align: "", pre: false });
  await Promise.all(wait);
  return { blocks: blocks.filter((b) => b.kind !== "image" || b.src || b.alt), cut };
}

const parse = (text: string) => new DOMParser().parseFromString(text, "text/html");

// outside 列出一个网页要从哪些网站加载脚本、样式、图片这些；预览时默认不加载。
export function outside(text: string): string[] {
  const doc = parse(text);
  const urls: string[] = [];
  for (const x of Array.from(doc.querySelectorAll("script[src], img[src], source[src], video[src], audio[src]"))) urls.push(x.getAttribute("src") ?? "");
  for (const x of Array.from(doc.querySelectorAll('link[href][rel~="stylesheet" i], link[href][rel~="modulepreload" i]'))) urls.push(x.getAttribute("href") ?? "");
  const css = Array.from(doc.querySelectorAll("style"), (x) => x.textContent ?? "").concat(Array.from(doc.querySelectorAll("[style]"), (x) => x.getAttribute("style") ?? ""));
  for (const c of css) for (const m of c.matchAll(/(?:url\(\s*|@import\s+)["']?((?:https:)?\/\/[^"')\s]+)/gi)) urls.push(m[1]);
  for (const x of Array.from(doc.querySelectorAll("script:not([src])"))) {
    const map = /importmap/i.test(x.getAttribute("type") ?? "");
    for (const m of (x.textContent ?? "").matchAll(map ? /:\s*["'](https:\/\/[^"']+)/g : /\b(?:from|import)\s*\(?\s*["'](https:\/\/[^"']+)/g)) urls.push(m[1]);
  }
  const hosts = new Set<string>();
  for (const u of urls) if (/^(https:)?\/\//i.test(u.trim())) hosts.add(new URL(u.trim(), "https://x.invalid").host);
  return [...hosts];
}

// hasFace 说一个网页不运行脚本时有没有东西可看：全靠脚本画出来的，小预览里会是一片空白。
export function hasFace(text: string): boolean {
  const body = parse(text).body;
  if (body.querySelector("svg, img, input, textarea")) return true;
  body.querySelectorAll("script, style, noscript, template").forEach((x) => x.remove());
  return (body.textContent ?? "").replace(/\s+/g, "").length > 3;
}

// resolve 把电子书里一个文件写的相对地址换成包里的路径。
function resolve(base: string, href: string): string {
  const steps = base.split("/").slice(0, -1);
  for (const s of decodeURIComponent(href.split(/[?#]/)[0]).split("/")) {
    if (s === "..") steps.pop();
    else if (s && s !== ".") steps.push(s);
  }
  return steps.join("/");
}

// readEpub 按书里排好的顺序一章一章读，读够 most 段就停。
export async function readEpub(data: Uint8Array<ArrayBuffer>, most = MAX_BLOCKS): Promise<{ blocks: Block[]; cut: boolean }> {
  const zip: Zip = openZip(data);
  const opf = attr(all(await zip.xml("META-INF/container.xml"), "rootfile")[0], "full-path") ?? "";
  const book = await zip.xml(opf);
  if (!book) throw new Error("no book");
  const items = new Map(all(book, "item").map((x) => [attr(x, "id") ?? "", resolve(opf, attr(x, "href") ?? "")]));
  const blocks: Block[] = [];
  for (const ref of all(book, "itemref")) {
    const path = items.get(attr(ref, "idref") ?? "");
    const b = path ? await zip.bytes(path) : null;
    if (!b || !path) continue;
    const got = await flatten(parse(new TextDecoder().decode(b)).body, (src) => (/^data:image\//i.test(src) ? inline(src) : picture(zip, resolve(path, src))), most - blocks.length);
    blocks.push(...got.blocks);
    if (got.cut || blocks.length >= most) return { blocks, cut: true };
  }
  return { blocks, cut: false };
}
