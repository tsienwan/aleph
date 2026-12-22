import { useRef } from "react";
import { PdfView } from "../pages/play/Comic";
import type { ReaderCtl } from "../pages/play/parts";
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
