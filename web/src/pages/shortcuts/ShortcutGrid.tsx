import { k, t } from "../../i18n";
import { actions, type Action } from "../../shortcuts";
import { ShortcutLogo } from "./ShortcutLogo";
import { taskNames } from "./tasks";

const descriptions: Record<Action, string> = {
  bill: k("截图或输入，记录收支"),
  chat: k("打字或语音，直接聊"),
  today: k("查看日程与待办"),
  agenda: k("从对话中提取安排"),
  notes: k("提炼笔记里的重点"),
  bookmark: k("保存网页标题和链接"),
  files: k("上传照片或文件"),
  download: k("把链接交给网盘"),
  idea: k("说下刚想到的事"),
  diary: k("把片段整理成日记"),
  parcel: k("提取单号和取件码"),
  invoice: k("按月份整理发票"),
};

// 整张卡只有一个焦点，点图标或名称都进入同一个核对页面。
export function ShortcutGrid({ onOpen }: { onOpen: (id: Action) => void }) {
  return (
    <div className="sc-library">
      {actions.map((id) => (
        <button type="button" className={"sc-card sf-" + id} key={id} data-action={id} aria-haspopup="dialog" onClick={() => onOpen(id)}>
          <ShortcutLogo id={id} />
          <strong>{t(taskNames[id])}</strong>
          <span>{t(descriptions[id])}</span>
        </button>
      ))}
    </div>
  );
}
