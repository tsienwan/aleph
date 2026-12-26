import type { Action } from "../../shortcuts";
import { k } from "../../i18n";

export const taskNames: Record<Action, string> = {
  bill: k("随手记账"), chat: k("发给智能体"), today: k("今日安排"), agenda: k("智能日程"), notes: k("备忘录摘录"),
  bookmark: k("随手收藏"), files: k("存到 Lumibox"), download: k("智能下载"), idea: k("灵感速记"),
  diary: k("每日日记"), parcel: k("快递记录"), invoice: k("发票归档"),
};

export const recipes: Record<Action, string> = {
  bill: k("识别截图中的收支金额、交易方和方式，也可以直接输入一笔收支。"),
  chat: k("输入消息或用系统听写，发送后进入会话继续聊。"),
  today: k("查找今天的日历日程和未完成的提醒事项，只组合标题和时间。"),
  agenda: k("从聊天截图提取文字，让助手整理出日程，核对后在系统日历中添加。"),
  notes: k("在备忘录中分享选中的段落，让助手提炼重点。"),
  bookmark: k("分享网页链接和标题，保存为文本文件。"),
  files: k("在文件选择器中选择照片或文件，再选择保存目录。"),
  download: k("分享一个下载链接，核对目录和文件名后交给 Lumibox。"),
  idea: k("用“听写文本”记录灵感，或写下一句话。"),
  diary: k("输入今天的片段，让助手整理成日记。"),
  parcel: k("从截图中提取快递单号和取件信息，核对后保存。"),
  invoice: k("选择发票原件，按月份归档到指定目录。"),
};
