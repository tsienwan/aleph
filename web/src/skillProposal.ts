import type { CredentialId, SkillDraft } from "./skillCredentials";

// 名称和简介只能占一行。按 Unicode 码点计数，与后端一致。拒绝不可见的方向控制符。
function validText(value: unknown, limit: number, multiline = false): value is string {
  if (typeof value !== "string" || !value.trim() || [...value].length > limit) return false;
  if (!multiline && /[\u2028\u2029]/.test(value)) return false;
  const text = multiline ? value.replace(/[\r\n\t]/g, "") : value;
  return !/[\p{Cc}\p{Cs}\u202a-\u202e\u2066-\u2069]/u.test(text);
}

// 回复只能包含一份独立的技能草稿。不能悄悄丢弃额外字段、隐藏的服务或重复的依赖。
export function parseSkillProposal(text: string, allowed: readonly CredentialId[]): SkillDraft | undefined {
  if (text.length > 128_000) return;
  const block = /^`{3}aleph-skill[ \t]*\r?\n([\s\S]+)\r?\n`{3}$/.exec(text.trim());
  if (!block) return;
  let draft: Record<string, unknown>;
  try {
    draft = JSON.parse(block[1]);
  } catch {
    return;
  }
  if (!draft || typeof draft !== "object" || Array.isArray(draft) || Object.keys(draft).length !== 4) return;
  const { name, description, instructions, requires } = draft;
  if (!validText(name, 48) || !validText(description, 180) || !validText(instructions, 8000, true)) return;
  if (!Array.isArray(requires) || requires.length > allowed.length || !requires.every(id => allowed.includes(id)) ||
    new Set(requires).size !== requires.length) return;
  // JSON.parse 遇到同名字段只保留最后一个。原文应只有四个键、三段文字和每个服务各一个字符串。
  if (block[1].match(/"(?:[^"\\]|\\.)*"/g)?.length !== 7 + requires.length) return;
  return { name: name.trim(), description: description.trim(), instructions: instructions.trim(), requires };
}
