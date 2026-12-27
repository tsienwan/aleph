import { t } from "../../i18n";
import { shortcutDevice, type Action } from "../../shortcuts";
import { ShortcutAddress } from "./BillGuide";
import { taskNames } from "./tasks";

type ManualAction = Exclude<Action, "bill">;
type Step = [heading: string, instruction: string];

// 每个动作的输出都要与下一步的输入对应。选文件和归档发票在 Aleph 内完成，不经过剪贴板。
function instructions(id: ManualAction, mac: boolean): Step[] {
  const name = t(taskNames[id]);
  const start: Step = [t("新建快捷指令"), mac
    ? t("在“快捷指令”窗口点 ＋，在顶部输入“{name}”。下面提到的操作都在右侧搜索，连按结果按顺序添加。", { name })
    : t("打开“快捷指令”，点右上角 ＋。点顶部名称，选“重新命名”，输入“{name}”。用底部搜索栏逐个搜索并轻点操作。", { name })];
  const open: Step = [t("打开 URL"), t("添加“打开 URL”。清除地址栏里自动填入的变量，粘贴上方的 Aleph 地址。地址里只放这个链接。")];
  const run: Step = [t("保存并试运行"), mac
    ? t("关闭编辑窗口即可保存。在“所有快捷指令”中点这条指令上的运行按钮。也可在“详细信息”中添加键盘快捷键。")
    : t("点“完成”或返回列表保存。在“所有快捷指令”中轻点“{name}”试运行。", { name })];
  const file = id === "files" || id === "invoice";
  if (file) return [start, open, run,
    [t("选择文件"), t("打开 Aleph 后，若提示“连接 Lumibox”，请先连接。点“选择文件”，在系统选择器中选中原件并核对文件名。")],
    ...(id === "invoice" ? [[t("归档月份"), t("点“归档月份”选发票所属年月，再点“选择目录”选上级文件夹。核对路径末尾的月份，例如 2026-03。")] as Step] : []),
    [t("存到 Lumibox"), id === "invoice"
      ? t("点“存到 Lumibox”。如果月份文件夹不存在，Aleph 会创建它。看到“已保存”后核对路径。")
      : t("点“选择目录”，选好目标文件夹，再点“存到 Lumibox”。等到显示“已保存”，核对保存路径。")],
  ];

  const share = id === "notes" || id === "bookmark";
  const steps: Step[] = [start];
  let output: string;
  switch (id) {
    case "chat":
      steps.push(
        [t("从菜单中选取"), t("添加“从菜单中选取”，把两个选项分别改为“文字”和“语音”。下方会出现对应的两个分支。")],
        [t("请求输入"), t("把“请求输入”拖到“文字”分支里，放在“语音”之前。类型选“文本”，提示填“想说什么？”")],
        [t("听写文本"), t("把“听写文本”拖到“语音”分支里，放在“结束菜单”之前。选择听写语言，按提示允许麦克风和语音识别。")],
      );
      output = t("菜单结果");
      break;
    case "today":
      steps.push(
        [t("查找日历日程"), t("添加“查找日历日程”，将筛选条件设为“开始日期是今天”，按开始日期从早到晚排序。")],
        [t("逐项重复"), t("添加“重复每一项”，输入选日历日程。在重复块里加入“文本”，插入两次“重复项目”，分别点选“开始日期”和“标题”属性。")],
        [t("查找提醒事项"), t("在第一个“结束重复”下添加“查找提醒事项”。若自动填入了“重复结果”，清除该变量，改为查找所有提醒事项。筛选未完成且截止日期为今天的项目。")],
        [t("提取提醒标题"), t("再添加“重复每一项”，输入选提醒事项。在重复块里加“文本”，插入“重复项目”，选择“标题”属性。")],
        [t("合并安排"), t("在第二个“结束重复”之后添加“文本”。分两行写“日程”和“提醒”，各自在后面插入对应的“重复结果”变量。")],
      );
      output = t("文本");
      break;
    case "agenda":
    case "parcel":
      steps.push(
        [t("截屏"), mac ? t("添加“截屏”，运行时选取包含目标信息的窗口。") : t("添加“截屏”。使用时先停在要识别的页面，再从控制中心或轻点背面运行这条指令。")],
        [t("从图像中提取文本"), t("添加“从图像中提取文本”，点图像参数，选上一步的“截屏”。不需要添加存储照片的操作。")],
      );
      output = t("提取的文本");
      break;
    case "notes":
    case "bookmark":
      steps.push(
        [t("在共享表单中显示"), mac
          ? t("点编辑器里的“详细信息”，勾选“在共享表单中显示”。如果系统要求开启共享扩展，按提示允许“快捷指令”。")
          : t("点编辑器下方的 ⓘ，打开“在共享表单中显示”，再回到编辑器。顶部会出现接收输入的操作。")],
        [t("快捷指令输入"), id === "notes"
          ? t("点顶部接收的输入类型，取消全选，只保留“文本”。添加“文本”操作，点空白处插入“快捷指令输入”变量。")
          : t("点顶部接收的输入类型，保留“URL”和“Safari 浏览器网页”。添加“从输入中获取 URL”，输入选“快捷指令输入”。")],
      );
      if (id === "bookmark") steps.push([t("文本"), t("添加“文本”，插入上一步获取的 URL 变量。分享时只取网页地址，标题在 Aleph 里补上。")]);
      output = t("文本");
      break;
    case "idea":
      steps.push([t("听写文本"), t("添加“听写文本”，选好语言，停止听写选“停顿后”。想用键盘时，改用“请求输入”，类型选“文本”，下步也选它的输出。")]);
      output = t("听写的文本");
      break;
    case "diary":
    case "download":
      steps.push([t("请求输入"), id === "diary"
        ? t("添加“请求输入”，类型选“文本”，提示填“今天发生了什么？”。展开选项允许多行输入。")
        : t("添加“请求输入”，类型选“文本”，提示填“粘贴下载链接”。运行时只粘贴一条 HTTP、HTTPS 或磁力链接。")]);
      output = t("提供的输入");
      break;
  }

  steps.push(
    [t("如果"), t("在前面所有操作之后添加“如果”。输入选“{output}”变量，条件选“有任何值”。把接下来两个操作都放在“如果”内、“否则”或“结束如果”之前。", { output })],
    [t("拷贝至剪贴板"), t("添加“拷贝至剪贴板”，输入选刚才判断的同一个变量。展开选项，打开“仅限本机”。“否则”分支留空。")],
    open,
  );
  if (!mac && (id === "agenda" || id === "parcel")) {
    steps.push([t("绑定快捷指令"), t("创建完成后，在“设置 → 辅助功能 → 触控 → 轻点背面”中选“轻点两下”或“轻点三下”，选一个未占用的手势绑定“{name}”。没有此选项时，可改用“选择照片”替换“截屏”。", { name })]);
  }
  if (share) {
    steps.push([t("保存并试运行"), id === "notes"
      ? t("保存后打开“备忘录”，选中一小段文字，点“共享”，选择“{name}”。只分享选中的文字。", { name })
      : t("保存后在 Safari 打开网页，点“共享”，选择“{name}”。", { name })]);
  } else if (id !== "parcel" && id !== "agenda") {
    steps.push(run);
  } else {
    if (mac) steps.push([t("绑定快捷指令"), t("在快捷指令的详细信息中添加键盘快捷键。")]);
    steps.push([t("保存并试运行"), id === "parcel"
      ? t("保存后打开快递详情，再用刚设置的方式运行。首次运行时允许截屏。")
      : t("保存后打开包含日期和地点的消息，再用刚设置的方式运行。首次运行时允许截屏。")]);
  }

  const finish: Record<Exclude<ManualAction, "files" | "invoice">, string> = {
    chat: t("任选文字或语音说一句话。回到 Aleph 点“粘贴消息”或手动粘贴，核对接收人和消息，点“发送”进入会话。"),
    today: t("首次运行允许访问日历和提醒事项。在 Aleph 粘贴结果，去掉不想分享的安排，补一句“帮我安排今天的时间”，再点“发送”。"),
    agenda: t("在 Aleph 粘贴识别文字，只保留有关的段落，点“发送”。核对回复中的日期、时间和地点，再到系统日历点 ＋ 添加日程。"),
    notes: t("在 Aleph 粘贴摘录，检查内容，补上“请提炼重点”，核对接收人后点“发送”。"),
    bookmark: t("在 Aleph 粘贴网址，在它上方补一行标题。点“选择目录”，再点“存到 Lumibox”保存为文本文件。"),
    download: t("在 Aleph 粘贴链接。看到“离线下载”后点“让 Lumibox 下载”，核对目录和文件名再确认。进度可在“下载任务”查看。"),
    idea: t("说出灵感后稍作停顿。在 Aleph 粘贴并校正文字，点“发送”交给智能体，或选目录存到 Lumibox。"),
    diary: t("写几句今天的经历。在 Aleph 粘贴，补充想要的日记风格，核对接收人后点“发送”。"),
    parcel: t("在 Aleph 粘贴并核对单号和取件信息，删去不需要的私人信息，点“选择目录”，再点“存到 Lumibox”。"),
  };
  steps.push([t("在 Aleph 中核对"), finish[id]]);
  return steps;
}

export function ManualGuide({ id, url }: { id: ManualAction; url: string }) {
  const mac = shortcutDevice() === "mac";
  const steps = instructions(id, mac);
  return <section className="sc-manual bill-guide" aria-label={t("手动创建")}>
    <div className="bill-intro">
      <h3>{t("手动创建")}</h3>
      <p className="sc-muted">{id === "files" || id === "invoice"
        ? t("只需添加一个“打开 URL”操作。先复制下面的地址，文件在 Aleph 中选择。")
        : t("先复制下面的地址，再打开编辑器。这条指令会拷贝内容并打开 Aleph，由你粘贴和确认。")}</p>
      <ShortcutAddress url={url} editor />
      {id !== "files" && id !== "invoice" && <p className="sc-muted">{mac
        ? t("插入变量时，按住 Control 点按输入框，选择“插入变量”，再选对应操作的输出。")
        : t("插入变量时，轻点输入框，选“选择变量”，再点对应操作下方的蓝色结果。")}</p>}
    </div>
    <ol className="bill-directions">
      {steps.map(([heading, instruction], i) => <li key={heading}>
        <span aria-hidden>{i + 1}</span>
        <div><h4>{heading}</h4><p>{instruction}</p></div>
      </li>)}
    </ol>
  </section>;
}
