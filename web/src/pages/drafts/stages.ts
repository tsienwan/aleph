import type { ChatView } from "../../api";
import type { Platform } from "../../draftPlatforms";

export const stages = ["plan", "copy", "visual", "review", "final"] as const;
export type Stage = (typeof stages)[number];
export type Channel = Exclude<Platform, "other">;
export interface Maker { id: string; name: string; instance: string; profile: string }
export interface Dispatch { id: string; chat?: string; run?: string }
export interface Result { chat: string; text: string; agent: string }
export interface Project {
  platform: Channel;
  brief: string;
  assigned: string[];
  results: Result[];
  pending?: Dispatch;
}

export const freshProject = (): Project => ({ platform: "xiaohongshu", brief: "", assigned: [], results: [] });

export function inputProblem(text: string) {
  return !text.trim() ? "empty" : [...text].length > 6000 ? "long" : null;
}

// 每步独立开对话，只取自己提交的第一问与紧接的完整回答。被追加了其他输入时不能继续转交。
export function stageReply(view: ChatView, sent: Dispatch) {
  const [user, answer] = view.chat.messages;
  if (!sent.chat || !sent.run || sent.chat !== view.chat.id || user?.role !== "user" || user.id !== sent.id ||
    view.chat.messages.length > 2 || view.chat.queue?.length || view.held ||
    (view.run && view.run !== sent.run)) return "changed";
  if (view.run) return "waiting";
  if (!answer) return "failed";
  if (answer?.role !== "assistant" || answer.proactive || answer.run !== sent.run) return "changed";
  if (answer.state !== "completed" || answer.error || !answer.text.trim()) return "failed";
  return { text: answer.text.trim() };
}

// 最终稿必须是这个平台的独立草稿块，不能把审稿意见或多个版本拼成一篇。
export function finalBlock(text: string) {
  const m = /^`{3}draft[ \t]*\r?\n([\s\S]*?)\r?\n`{3}$/i.exec(text.trim());
  if (!m || /^`{3}/m.test(m[1]) || !/^\s*-{3,}\s*$/m.test(m[1])) return null;
  return m[1];
}
