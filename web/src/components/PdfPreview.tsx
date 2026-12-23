import { useEffect, useRef, useState } from "react";
import { PdfView } from "../pages/play/Comic";
import type { ReaderCtl } from "../pages/play/parts";
import { openPdf } from "../pdf";
import { useReadPrefs } from "./Reader";

// PdfPreview 在预览里一页一页显示 PDF：和媒体库里的 PDF 用同一个阅读器，固定竖着滚动，不记看到哪里。
export default function PdfPreview({ url }: { url: string }) {
  const [prefs] = useReadPrefs();
  const ctl = useRef<ReaderCtl | null>(null);
  return (
    <div className="preview-pdf">
      <PdfView url={url} query="" resume={0} onProgress={() => {}} onNext={null} prefs={{ ...prefs, comicMode: "scroll" }} ctl={ctl} />
    </div>
  );
}

// 画好的第一页留着：来回滚动、切换会话时不用重画。
const firsts = new Map<string, string>();

// PdfThumb 是会话里的小预览：只画第一页。
export function PdfThumb({ url, onFail }: { url: string; onFail: () => void }) {
  const [src, setSrc] = useState(firsts.get(url));
  useEffect(() => {
    if (src) return;
    let off = false;
    (async () => {
      const doc = await openPdf(url);
      try {
        const { url: page } = await doc.render(0, 840);
        firsts.set(url, page);
        if (firsts.size > 24) firsts.delete(firsts.keys().next().value!);
        if (!off) setSrc(page);
      } finally {
        doc.close();
      }
    })().catch(() => !off && onFail());
    return () => {
      off = true;
    };
    // 换文件时外面换了 key，这里只画一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return <div className="thumb thumb-pdf">{src && <img src={src} alt="" />}</div>;
}
