import type { Action } from "../../shortcuts";

export function readTemplate(text: string, title: string, note: string, task: Action) {
  if (!text.startsWith(title + "\n") || !text.endsWith("\n\n" + note)) return;
  const body = text.slice(0, -note.length - 2);
  if (!body.slice(title.length + 1).trim()) return;
  return { body, task, note };
}

export function specialistBlock(text: string) {
  if (text.length > 128_000 || text.match(/^[ \t]*(?:`{3,}|~{3,})[ \t]*aleph-specialist\b/gm)?.length !== 1) return;
  const match = /^[ \t]*(`{3,}|~{3,})[ \t]*aleph-specialist[ \t]*\n([\s\S]*?)\n[ \t]*\1[ \t]*$/m.exec(text.replace(/\r\n?/g, "\n"));
  return match?.[2];
}

// 模型只提供文案。主机、模型、授权、接手哪个任务都不能由回复指定。
export interface Suggestion {
  task: Action;
  name: string;
  duty: string;
  persona: string;
  reason: string;
}

export function suggestionOf(task: Action | undefined, body: string): Suggestion | undefined {
  if (!task || body.length > 32_768) return;
  let data: Record<string, unknown>;
  try {
    data = JSON.parse(body);
  } catch {
    return;
  }
  // 只收五个字段、五个字符串。JSON.parse 本身会吞掉重复的键。
  if (!data || typeof data !== "object" || data.task !== task || Object.keys(data).length !== 5 ||
    body.match(/"(?:[^"\\]|\\.)*"/g)?.length !== 10) return;
  const plain = (v: unknown, max: number): v is string =>
    typeof v === "string" && !!v.trim() && v.length <= max && !/[\u0000-\u0008\u000b-\u001f\u007f\u202a-\u202e\u2066-\u2069]/.test(v);
  const { name, duty, persona, reason } = data;
  if (!plain(name, 40) || !plain(duty, 300) || !plain(persona, 4000) || !plain(reason, 600) || /[\n\t]/.test(name + duty)) return;
  return { task, name: name.trim(), duty: duty.trim(), persona: persona.trim(), reason: reason.trim() };
}
