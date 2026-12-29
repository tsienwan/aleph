import { Check, ChevronRight, Download, FolderOpen, LoaderCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send } from "../../api";
import { bookWebsiteLink, canImportBookInstead, canRenewBookCookie } from "../../bookAddress";
import { comicTitle } from "../../comicTitle";
import { DirPicker } from "../../components/DirPicker";
import { Sheet } from "../../components/Sheet";
import { k, t, tError } from "../../i18n";
import { type Found, missing, validBookBase, volumes, type Volumes, volumeText } from "./bookEditions";
import { ErrorLine, RadioCards } from "./parts";

export interface BookReceipt { name: string; file: string; size: number; id: string }
interface Props {
  selected: Found; kind?: "comic" | "novel"; owned: Volumes[];
  done?: BookReceipt; onReady: (receipt: BookReceipt) => void;
  onClose: () => void; onTaken: () => void; onQueued: (id: string) => void; onRenew: () => void; onWebsite: () => void;
}

export function BookDownload({ selected, kind, owned, done, onReady, onClose, onTaken, onQueued, onRenew, onWebsite }: Props) {
  const { source, results, book } = selected;
  // Kindle 文件可以是漫画或文字书。没有明确格式时优先用当前书架。
  const library = /^(CBZ|CBR|ZIP)$/.test(book.format) ? "comic" : /^(TXT|EPUB)$/.test(book.format) ? "novel" : kind;
  const only = [...new Set([...(results.comic ?? []), ...(results.novel ?? [])])];
  const folder = (library && results[library]?.[0]) || (!library && only.length === 1 ? only[0] : "");
  const [dir, setDir] = useState(folder);
  const [toDrive, setToDrive] = useState(!!results.root && !!folder);
  const [pick, setPick] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error & { code?: string }>();
  const pending = useRef<AbortController | null>(null);
  const suffix = book.name.match(/\.[a-z\d]+$/i)?.[0] ?? "";
  const original = suffix ? book.name.slice(0, -suffix.length) : book.name;
  const [base, setBase] = useState(() => {
    if (library !== "comic") return original;
    // 后端建议的文件名可能已从中间截断，先从完整书目提取卷次。
    const full = comicTitle(book.title);
    return validBookBase(full) ? full : comicTitle(original);
  });
  const range = volumes(book.title, true);
  const filename = base.trim().replace(/\s+/g, " ") + suffix;
  const invalidName = !validBookBase(base.trim());
  const gaps = range && missing(range, owned);

  useEffect(() => () => pending.current?.abort(), []);

  async function save() {
    if (!book.id || (toDrive && !dir) || done || pending.current || invalidName) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setError(undefined);
    try {
      const receipt = await send<BookReceipt>("POST", "/books/" + encodeURIComponent(book.id) + (toDrive ? "/enqueue" : "/download"),
        { revision: source.revision, source_id: source.id, dir: toDrive ? dir : "", filename }, ctl.signal);
      if (ctl.signal.aborted) return;
      if (toDrive) onQueued(receipt.id);
      else onReady(receipt);
    } catch (e) {
      if (!ctl.signal.aborted) setError(e as Error);
    } finally {
      pending.current = null;
      setBusy(false);
    }
  }
  return <Sheet title={t("确认下载")} sub={source.name} icon={<Download aria-hidden />} quiet keep cover onClose={() => { if (!busy) onClose(); }}>
    <div className="book-summary"><strong>{book.title}</strong><small>{[book.author, book.translator, book.year, book.language, book.format, book.size].filter(Boolean).join(" · ")}</small></div>
    {done ? <>
      <div role="status" className="book-saved"><Check size={18} aria-hidden />{done.name}</div>
      <p className="set-note">{t("文件已就绪，请在 3 分钟内取走。")}</p>
      <a className="btn btn-primary" download={done.name} href={"/api/v1/books/" + encodeURIComponent(done.file) + "/file"}
        onClick={() => window.setTimeout(onTaken, 0)}>
        <Download size={17} aria-hidden />{t("下载到本机")}
      </a>
    </> : <>
      {results.root && <>
        <div className="set-fields" inert={busy}>
          <RadioCards label={t("保存到")} className="segments book-mode" item="segment" value={toDrive ? "drive" : "local"}
            items={[{ key: "local", label: k("下载到本机") }, { key: "drive", label: k("保存到 Lumibox") }]}
            onPick={v => { if (!busy) { setToDrive(v === "drive"); setError(undefined); } }}>{(_k, _on, title) => title}</RadioCards>
        </div>
        {toDrive && <button type="button" className="book-folder" disabled={busy} onClick={() => setPick(true)}>
          <FolderOpen size={19} aria-hidden /><span>{dir || t("选择目录")}</span><ChevronRight size={16} aria-hidden />
        </button>}
      </>}
      <label className="field bs-name"><span>{t("预计名称")}</span>
        <span><input value={base} disabled={busy} maxLength={180} onChange={e => setBase(e.target.value)} />{suffix}</span>
      </label>
      {invalidName && <ErrorLine error={tError("bad_name", "请检查文件名，不能留空或包含路径。")} />}
      {gaps && owned.length > 0 && <p className="set-note">{t("书架卷次 · {n}", { n: volumeText(owned) })} · {gaps.length ?
        t("可能缺卷 · {n}", { n: volumeText(gaps) }) : t("书架已含这些卷次，请核对版本。")}</p>}
      {/^(AZW3|MOBI)$/.test(book.format) && <p className="set-note">{t("可阅读未加密的 AZW3 和 MOBI（含 HUFF/CDIC 压缩）。漫画存入漫画目录，文字书存入小说目录。解压后的正文最多 16 MiB，不含图片。")}</p>}
      {/^(FB2|DJVU|CBR)$/.test(book.format) && <p className="set-note">{t("可以保存原文件，Aleph 暂不支持直接阅读这种格式。")}</p>}
      <p className="set-note">{t("请确认有权下载此版本。下载可能消耗网站额度，同名文件不会覆盖。")}</p>
      <ErrorLine error={error?.message ?? null} />
      {canImportBookInstead(error?.code) && source.kind === "webform" && bookWebsiteLink(source.url) &&
        <button className="link" type="button" onClick={onWebsite}>{t("在原站获取")}</button>}
      {canRenewBookCookie(error?.code) && source.kind === "webform" && bookWebsiteLink(source.url) && <div className="bs-toolbar">
        <a className="link" href={bookWebsiteLink(source.url)} target="_blank" rel="noopener noreferrer">{t("前往原站登录")}</a>
        <button className="link" onClick={onRenew}>{t("更新 Cookie")}</button>
      </div>}
      <div className="sheet-actions">
        <button className="btn btn-soft" disabled={busy} onClick={onClose}>{t("取消")}</button>
        <button type="button" className="btn btn-primary" disabled={busy || (toDrive && !dir) || invalidName} onClick={() => void save()}>
          {busy ? <><LoaderCircle size={16} className="spin" aria-hidden />{toDrive ? t("正在提交…") : t("正在下载并检查文件…")}</>
            : <><Download size={17} aria-hidden />{t("确认下载")}</>}
        </button>
      </div>
      {pick && <DirPicker title={t("选择目录")} initial={dir || results.root} onClose={() => setPick(false)}
        onPick={value => { setDir(value); setPick(false); setError(undefined); }} />}
    </>}
  </Sheet>;
}
