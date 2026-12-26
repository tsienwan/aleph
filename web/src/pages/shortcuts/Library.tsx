import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { ChevronDown, ChevronLeft, ChevronRight, Copy, ExternalLink, ListOrdered, Settings2, Wallet } from "lucide-react";
import { send, useBoot, useGet } from "../../api";
import { Sheet, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { actionOf, iCloudLink, shortcutDevice, shortcutLink, type Action } from "../../shortcuts";
import { OfflineCard } from "../Search";
import { Capture, CaptureHelp, CaptureSteps, MessageInput } from "./Capture";
import { Archive } from "./Archive";
import { Featured } from "./Featured";
import { FinancePicker, Dispatch } from "./FinanceAgent";
import { Ledger } from "./Ledger";
import { optionsPath, type Options } from "./receivers";
import { taskNames, recipes } from "./tasks";
import { Illustration } from "./Illustration";
import { ShortcutLogo } from "./ShortcutLogo";
import { ShortcutGrid } from "./ShortcutGrid";

function Setup({ id, options, saved }: { id: Action; options: Options; saved: () => void }) {
  const current = options.items[id];
  const [link, setLink] = useState(current.link);
  const [agent, setAgent] = useState(current.agent);
  const [busy, setBusy] = useState(false);
  const clean = iCloudLink(link);
  const url = shortcutLink(id, location.origin);
  const canMessage = id !== "files" && id !== "invoice" && id !== "download";
  const save = async () => {
    setBusy(true);
    try {
      await send("PUT", optionsPath, { id, ...(current.agent !== agent && { agent }), ...(current.link !== clean && { link: clean }) });
      saved();
      toast.ok(t("已保存"));
    } catch (e) { toast.error((e as Error).message); }
    finally { setBusy(false); }
  };
  return <div className="sc-box">
    {canMessage && <FinancePicker value={agent} onChange={setAgent} />}
    <label className="field"><span>{t("iCloud 共享链接（可选）")}</span>
      <small className="sc-muted">{t("有模板时，保存链接后点“获取快捷指令”，在系统中确认添加。没有模板也可以直接在 Aleph 使用。")}</small>
      <input type="url" autoComplete="off" placeholder="https://www.icloud.com/shortcuts/…" value={link} maxLength={120} onChange={(e) => setLink(e.target.value)} />
    </label>
    {!!link && !clean && <small role="alert">{t("请粘贴快捷指令的 iCloud 共享链接。")}</small>}
    <button type="button" className="btn btn-primary" disabled={busy || (!!link && !clean) || (current.link === clean && current.agent === agent)} onClick={save}>{t("保存")}</button>
    <details className="sc-guide">
      <summary><ListOrdered size={17} aria-hidden />{t("手动创建")}<ChevronDown size={17} aria-hidden /></summary>
      <div>
        <ol className="sc-steps">
          <li>{t("在系统“快捷指令”中新建指令。")}</li>
          {id === "bill" ? <CaptureSteps /> : <li>{id === "chat" ? t("用“从菜单中选取”提供两个选项。文字用“询问输入”，语音用“听写文本”，没有内容就停止。") : t(recipes[id])} {id !== "files" && id !== "invoice" && t("把文字拷贝至剪贴板，在 Aleph 中粘贴并核对。")}</li>}
          <li>{t("最后添加“打开 URL”，填入下面的地址。")}</li>
        </ol>
        <div className="sc-url"><textarea rows={2} readOnly value={url} aria-label={t("打开地址")} onFocus={(e) => e.target.select()} />
          <button type="button" className="ib" aria-label={t("复制")} onClick={async () => {
            try { await navigator.clipboard.writeText(url); toast.ok(t("已复制")); }
            catch { toast.error(t("请选中地址后手动复制。")); }
          }}><Copy size={17} /></button>
        </div>
        <a className="btn btn-soft sc-create" href="shortcuts://create-shortcut">{t("打开快捷指令编辑器")}<ExternalLink size={15} /></a>
        {id === "bill" && <CaptureHelp />}
      </div>
    </details>
  </div>;
}

function Run({ id, openBill }: { id: Action; openBill: (s: string) => void }) {
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<Options>(optionsPath, rev);
  const [text, setText] = useState("");
  const [setup, setSetup] = useState(false);
  const { boot } = useBoot();
  const cfg = data?.items[id];
  const link = iCloudLink(cfg?.link ?? "");
  const files = id === "files" || id === "invoice";
  const download = id === "download";
  const canArchive = !download && id !== "chat" && id !== "bill" && boot?.services?.lumibox;
  const valid = /^(https?:\/\/\S+|magnet:\?\S+)$/i.test(text.trim());
  return <div className="sc-content">
    {!setup && <div className={"sc-poster sf-" + id}>
      <div><ShortcutLogo id={id} /><p>{t(recipes[id])}</p></div>
      <Illustration action={id} />
    </div>}
    {setup && <div className="sc-top">
      <h3>{t("添加与设置")}</h3>
      <button type="button" className="sc-toggle" onClick={() => setSetup(false)}><ChevronLeft size={15} aria-hidden />{t("返回")}</button>
    </div>}
    {error && <p role="alert">{error}</p>}
    {setup ? data && <Setup id={id} options={data} saved={() => { setSetup(false); setRev(rev + 1); }} /> :
      <>
        {id === "chat" ? <MessageInput value={text} onChange={setText} /> : !files && id !== "bill" && <label className="field"><span>{t("输入或粘贴内容")}</span>
          <textarea rows={5} value={text} maxLength={4096} onChange={(e) => setText(e.target.value)} />
        </label>}
        {id === "bill" ? <Capture onDraft={openBill} />
          : download ? valid && <OfflineCard key={text.trim()} links={[text.trim()]} />
          : !files && cfg && <Dispatch key={cfg.agent} task={id} agent={cfg.agent} text={text} />}
        {canArchive && (files || text.trim()) && <Archive id={id} text={text} />}
        {(files || download) && boot && !boot.services?.lumibox && <Link to="/settings/lumibox">{t("连接 Lumibox")}</Link>}
        <div className="sc-tools">
          {link && <a className="btn btn-soft" href={link} rel="noopener noreferrer" target="_blank">{t("获取快捷指令")}<ExternalLink size={15} /></a>}
          <button type="button" className="sc-toggle" onClick={() => setSetup(true)}><Settings2 size={16} aria-hidden />{t("添加与设置")}<ChevronRight size={16} aria-hidden /></button>
        </div>
      </>}
  </div>;
}

export default function Library() {
  const [params, setParams] = useSearchParams();
  const id = actionOf(params.get("run"));
  const [bill, setBill] = useState<string | null>(null);
  if (!shortcutDevice()) return null;
  const open = (name: string) => { if (actionOf(name)) setParams({ run: name }, { replace: !!id }); };
  const close = () => { setBill(null); setParams({}, { replace: true }); };
  return <div className="sc-panel">
    <Featured onOpen={open} covered={!!id} />
    <div className="sc-bar"><h3 className="set-label">{t("全部指令")}</h3><Link to="/settings/ledger"><Wallet size={15} />{t("我的账本")}</Link></div>
    <ShortcutGrid onOpen={open} />
    {id && (bill !== null && id === "bill" ? <Ledger start="new" text={bill} onClose={close} /> :
      <Sheet title={t(taskNames[id])} key={id} quiet onClose={close}>
        <Run id={id} openBill={setBill} />
      </Sheet>)}
  </div>;
}
