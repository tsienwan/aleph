// 读 zip 包里的文件，用浏览器自带的解压（DecompressionStream），不用另外的库。
// Office 文档（docx、xlsx、pptx）都是 zip 包。内容来自远端，所以解出来的大小有上限，防止很小的包解出几个 GB。

const MAX_TOTAL = 200 << 20;

export interface Zip {
  has: (path: string) => boolean;
  bytes: (path: string) => Promise<Uint8Array<ArrayBuffer> | null>;
  xml: (path: string) => Promise<Document | null>;
  list: { path: string; size: number }[]; // 包里的文件（不含目录）和解开以后的大小
}

interface Entry {
  method: number;
  size: number; // 压缩后的大小
  full: number; // 解开以后的大小
  at: number; // 本地文件头的位置
}

export function openZip(data: Uint8Array<ArrayBuffer>): Zip {
  const v = new DataView(data.buffer, data.byteOffset, data.byteLength);
  let end = data.length - 22;
  while (end >= 0 && end > data.length - 65558 && v.getUint32(end, true) !== 0x06054b50) end--;
  if (end < 0 || v.getUint32(end, true) !== 0x06054b50) throw new Error("not a zip");
  const entries = new Map<string, Entry>();
  let p = v.getUint32(end + 16, true);
  for (let n = v.getUint16(end + 10, true); n > 0 && v.getUint32(p, true) === 0x02014b50; n--) {
    const nameLen = v.getUint16(p + 28, true);
    const name = new TextDecoder().decode(data.subarray(p + 46, p + 46 + nameLen));
    entries.set(name, { method: v.getUint16(p + 10, true), size: v.getUint32(p + 20, true), full: v.getUint32(p + 24, true), at: v.getUint32(p + 42, true) });
    p += 46 + nameLen + v.getUint16(p + 30, true) + v.getUint16(p + 32, true);
  }
  let left = MAX_TOTAL;

  const bytes = async (path: string) => {
    const e = entries.get(path);
    if (!e) return null;
    const from = e.at + 30 + v.getUint16(e.at + 26, true) + v.getUint16(e.at + 28, true);
    const raw = data.subarray(from, from + e.size);
    if (e.method === 0) return raw;
    if (e.method !== 8) return null;
    const rd = new Blob([raw]).stream().pipeThrough(new DecompressionStream("deflate-raw")).getReader();
    const parts: Uint8Array[] = [];
    let size = 0;
    for (;;) {
      const { done, value } = await rd.read();
      if (done) break;
      size += value.length;
      left -= value.length;
      if (left < 0) {
        void rd.cancel();
        throw new Error("zip too large");
      }
      parts.push(value);
    }
    const out = new Uint8Array(size);
    let at = 0;
    for (const x of parts) {
      out.set(x, at);
      at += x.length;
    }
    return out;
  };

  const docs = new Map<string, Promise<Document | null>>();
  return {
    has: (path) => entries.has(path),
    list: [...entries].filter(([path]) => !path.endsWith("/")).map(([path, e]) => ({ path, size: e.full })),
    bytes,
    xml(path) {
      let d = docs.get(path);
      if (!d) {
        d = bytes(path).then((b) => {
          if (!b) return null;
          const doc = new DOMParser().parseFromString(new TextDecoder().decode(b), "application/xml");
          return doc.getElementsByTagName("parsererror").length ? null : doc;
        });
        docs.set(path, d);
      }
      return d;
    },
  };
}

// ---------- XML 和关系文件的小工具，按本地名找，不管命名空间前缀 ----------

type Node = Element | Document;

export const all = (el: Node | null | undefined, name: string): Element[] => (el ? Array.from(el.getElementsByTagNameNS("*", name)) : []);
export const kids = (el: Element | null | undefined, name?: string): Element[] => (el ? Array.from(el.children).filter((c) => !name || c.localName === name) : []);
// dig 沿着一串名字往下找第一个：dig(sp, "spPr", "xfrm")。
export function dig(el: Element | null | undefined, ...path: string[]): Element | null {
  let cur: Element | null = el ?? null;
  for (const name of path) cur = kids(cur, name)[0] ?? null;
  return cur;
}
export const attr = (el: Element | null | undefined, name: string): string | null => el?.getAttribute(name) ?? Array.from(el?.attributes ?? []).find((a) => a.localName === name)?.value ?? null;
export const num = (el: Element | null | undefined, name: string, or = 0): number => {
  const v = attr(el, name);
  const n = v === null ? NaN : Number(v);
  return Number.isFinite(n) ? n : or;
};

const REL = "http://schemas.openxmlformats.org/officeDocument/2006/relationships";
export const relID = (el: Element | null | undefined, name = "id"): string => el?.getAttributeNS(REL, name) ?? "";

// rels 读一个部件的关系文件：编号 → 包里的路径和种类。指向外部网址的不要。
export async function rels(zip: Zip, part: string): Promise<Map<string, { path: string; type: string }>> {
  const cut = part.lastIndexOf("/") + 1;
  const doc = await zip.xml(`${part.slice(0, cut)}_rels/${part.slice(cut)}.rels`);
  const out = new Map<string, { path: string; type: string }>();
  for (const r of all(doc, "Relationship")) {
    const target = attr(r, "Target");
    if (!target || attr(r, "TargetMode") === "External") continue;
    const steps: string[] = [];
    for (const s of (target.startsWith("/") ? target.slice(1) : part.slice(0, cut) + target).split("/")) {
      if (s === "..") steps.pop();
      else if (s && s !== ".") steps.push(s);
    }
    out.set(attr(r, "Id") ?? "", { path: steps.join("/"), type: (attr(r, "Type") ?? "").split("/").pop() ?? "" });
  }
  return out;
}

const IMAGES: Record<string, string> = { png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", gif: "image/gif", webp: "image/webp", bmp: "image/bmp", svg: "image/svg+xml" };

// dataURL 把内容变成 data: 地址：内容安全策略只允许同源和 data: 的图片。图片里的脚本不会执行。
export function dataURL(b: Uint8Array<ArrayBuffer>, type: string): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(r.result as string);
    r.onerror = () => reject(new Error("read failed"));
    r.readAsDataURL(new Blob([b], { type }));
  });
}

// picture 取包里的一张图片；浏览器画不了的格式（emf、wmf）返回 null。
export async function picture(zip: Zip, path: string | undefined): Promise<string | null> {
  const type = IMAGES[path?.split(".").pop()?.toLowerCase() ?? ""];
  const b = type && path ? await zip.bytes(path) : null;
  return b ? dataURL(b, type) : null;
}
