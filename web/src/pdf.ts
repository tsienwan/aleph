// PDF 用 pdf.js 在浏览器里一页一页画成图片，交给漫画阅读器显示。这个模块只在打开 PDF 时才下载（约 500 KB）。
// pdf.js 要的字体、CMap 和图片解码器在 /pdfjs/ 下（构建时从 pdfjs-dist 复制，见 vite.config.ts），不走 CDN；
// 不用 wasm（pdf.js 6 也不再用 eval），内容安全策略不用放开。
import { GlobalWorkerOptions, getDocument } from "pdfjs-dist";
import type { PDFDocumentProxy } from "pdfjs-dist";
import workerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";

GlobalWorkerOptions.workerSrc = workerUrl;

export interface PdfDoc {
  count: number;
  ratio: number; // 第一页的宽高比，没画出来的页先按它占位
  render: (n: number, width: number) => Promise<{ url: string; ratio: number }>;
  outline: () => Promise<{ title: string; page: number }[]>;
  close: () => void;
}

export async function openPdf(url: string): Promise<PdfDoc> {
  const task = getDocument({
    url,
    cMapUrl: "/pdfjs/cmaps/",
    cMapPacked: true,
    standardFontDataUrl: "/pdfjs/standard_fonts/",
    iccUrl: "/pdfjs/iccs/",
    wasmUrl: "/pdfjs/wasm/",
    useWasm: false,
    disableAutoFetch: true, // 翻到哪页取哪段，不在后台把整个文件下完
    rangeChunkSize: 256 * 1024,
  });
  const doc: PDFDocumentProxy = await task.promise;
  const first = (await doc.getPage(1)).getViewport({ scale: 1 });
  return {
    count: doc.numPages,
    ratio: first.width / first.height,
    async render(n, width) {
      const page = await doc.getPage(n + 1);
      const base = page.getViewport({ scale: 1 });
      const viewport = page.getViewport({ scale: width / base.width });
      const canvas = document.createElement("canvas");
      canvas.width = Math.ceil(viewport.width);
      canvas.height = Math.ceil(viewport.height);
      await page.render({ canvas, viewport }).promise;
      page.cleanup();
      // 内容安全策略只允许 data: 图片，所以用 data 地址；JPEG 比 PNG 小得多，文字页在这个清晰度下看不出差别
      const out = canvas.toDataURL("image/jpeg", 0.88);
      canvas.width = canvas.height = 0;
      return { url: out, ratio: base.width / base.height };
    },
    async outline() {
      const items = (await doc.getOutline()) ?? [];
      const out: { title: string; page: number }[] = [];
      const walk = async (list: typeof items, depth: number) => {
        for (const it of list) {
          try {
            const dest = typeof it.dest === "string" ? await doc.getDestination(it.dest) : it.dest;
            if (dest && dest[0]) out.push({ title: `${"  ".repeat(depth)}${it.title}`, page: await doc.getPageIndex(dest[0]) });
          } catch {
            // 指向的位置读不出来就跳过这一条
          }
          if (it.items?.length && depth < 2) await walk(it.items, depth + 1);
        }
      };
      await walk(items, 0);
      return out;
    },
    close: () => void task.destroy(),
  };
}
