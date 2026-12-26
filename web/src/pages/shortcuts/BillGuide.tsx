import { useRef, useState } from "react";
import { Copy, ExternalLink } from "lucide-react";
import { t } from "../../i18n";
import { shortcutDevice } from "../../shortcuts";
import { BillDevices } from "./BillDevices";
import { toast } from "../../components/Sheet";

export function ShortcutAddress({ url, editor = false, label }: { url: string; editor?: boolean; label?: string }) {
  const field = useRef<HTMLTextAreaElement>(null);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      toast.ok(t("已复制"));
    } catch {
      field.current?.focus();
      field.current?.select();
      toast.error(t("请选中地址后手动复制。"));
    }
  };
  return <>
    <div className="sc-url">
      <textarea ref={field} rows={2} readOnly value={url} aria-label={label ?? t("打开地址")} onFocus={(e) => e.target.select()} />
      <button type="button" className="ib" title={label ?? t("复制打开地址")} aria-label={label ?? t("复制打开地址")} onClick={copy}><Copy size={17} /></button>
    </div>
    {editor && <a className="btn btn-soft sc-create" href="shortcuts://create-shortcut">{t("打开快捷指令编辑器")}<ExternalLink size={15} /></a>}
  </>;
}

export function BillGuide({ url }: { url: string }) {
  const mac = shortcutDevice() === "mac";
  const [automatic, setAutomatic] = useState(true);
  const first = [
    [t("新建快捷指令"), automatic ? t("在“快捷指令”点 ＋，命名为“随手记账”。先填地址和 Origin，最后再配对并复制密钥。") : mac ? t("先复制地址，再打开编辑器。在顶部输入“随手记账”。也可以在“快捷指令”窗口点 ＋ 新建。") : t("先复制地址，再打开编辑器。点顶部名称，选“重新命名”，输入“随手记账”。也可以在“快捷指令”首页点 ＋ 新建。")],
    [t("截屏"), mac ? t("在右侧搜索“截屏”，连按结果加入，选择交易窗口。不要添加保存或删除照片的操作。") : t("轻点底部搜索栏，搜索“截屏”，点同名结果。无需添加存储或删除照片的操作。")],
    [t("从图像中提取文本"), mac ? t("搜索“从图像中提取文本”并拖入左侧。若输入为空，按住 Control 点按输入框，插入“截屏”变量。") : t("搜索“从图像中提取文本”并添加。点蓝色输入，选择上一步的“截屏”。已经填好就不用改。")],
    [t("如果"), automatic ? t("输入选“提取的文本”，条件选“有任何值”。把后续操作放在“如果”内，留空“否则”。") : t("添加“如果”，输入选“提取的文本”，条件选“有任何值”。如果有“否则”，把接下来的两个操作放在它上方。")],
  ];
  const steps = automatic ? [
    ...first,
    [t("获取 URL 内容"), t("在“如果”内添加，粘贴接口地址。展开选项，方法选 POST。添加 Origin 和 X-Aleph-Bill 请求头，请求体选 JSON，添加文本字段 text，值选“提取的文本”。")],
    [t("获取词典值"), t("将上一步结果设为变量“响应”。从“响应”获取 ticket 的值。添加第二个“如果”，条件选“有任何值”。")],
    [t("请求输入"), t("在第二个“如果”内，从“响应”获取 message，作为文本输入提示。支出输入 -25，收入输入 +25。取消就不记账。")],
    [t("提交确认"), t("复制第一个“获取 URL 内容”到输入操作下方。保留地址和请求头，删除 text，添加两个文本字段。ticket 选第 6 步获取的值，answer 选“请求输入”的结果。")],
    [t("显示通知"), t("在第二个“否则”中添加“获取变量”，选“响应”。在第二个“结束如果”后，从“如果结果”取 message 并显示通知。两次请求失败时检查 error.message。")],
    [t("绑定快捷指令"), t("保存后在交易详情页试运行，允许连接自己的 Aleph。无需拷贝至剪贴板或打开网页。")],
  ] : [
    ...first,
    [t("拷贝至剪贴板"), t("把“拷贝至剪贴板”拖进“如果”下方的缩进区。点输入选“提取的文本”，展开右侧箭头，打开“仅限本机”。")],
    [t("打开 URL"), t("把“打开 URL”放在拷贝操作下方，同样缩进。点地址栏，清除自动填入的变量，粘贴 Aleph 的打开地址。")],
    [t("完整流程"), t("核对两条缩进的操作都在“结束如果”上方。保存后在交易详情页运行，回到 Aleph 点“粘贴并识别”，核对后入账。")],
  ];
  return <section className="bill-guide" aria-label={t("创建随手记账")}>
    <div className="bill-modes">
      <button type="button" aria-pressed={automatic} onClick={() => setAutomatic(true)}>{t("自动入账")}</button>
      <button type="button" aria-pressed={!automatic} onClick={() => setAutomatic(false)}>{t("网页核对")}</button>
    </div>
    <div className="bill-intro">
      {automatic ? <>
        <h3>{t("截屏自动记账")}</h3>
        <p className="sc-muted">{t("在本机识别，整屏文字发至你的 Aleph。仅在交易详情页运行。金额或收支不明确时，直接在快捷指令里确认。")}</p>
        <BillDevices />
        <div className="bill-fields">
          <strong>{t("接口地址")}</strong>
          <ShortcutAddress url={location.origin + "/api/v1/ledger/capture"} label={t("复制接口地址")} />
          <strong>Origin</strong>
          <ShortcutAddress url={location.origin} label={t("复制站点地址")} />
          <strong>X-Aleph-Bill</strong>
          <small className="sc-muted">{t("填入配对时复制的密钥。")}</small>
        </div>
        <a className="btn btn-soft sc-create" href="shortcuts://create-shortcut">{t("打开快捷指令编辑器")}<ExternalLink size={15} /></a>
      </> : <>
      <h3>{t("创建随手记账")}</h3>
      <p className="sc-muted">{t("无需 iCloud 链接。快捷指令先在本机识别文字，再打开 Aleph 让你核对入账。")}</p>
      <ShortcutAddress url={url} editor />
      </>}
    </div>
    <ol className="bill-directions">
      {steps.map(([heading, instruction], i) => (
        <li key={heading}>
          <span aria-hidden>{i + 1}</span>
          <div>
            <h4>{heading}</h4>
            <p>{instruction}</p>
            {i === steps.length - 1 && <>
              <p>{mac ? t("在快捷指令的详细信息中添加键盘快捷键。") : t("在“设置 → 辅助功能 → 触控 → 轻点背面”选“轻点两下”，再选“随手记账”。")}</p>
              {!automatic && <p>{t("如果没有“粘贴并识别”，请在输入框内手动粘贴。")}</p>}
            </>}
          </div>
        </li>
      ))}
    </ol>
  </section>;
}
