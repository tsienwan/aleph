import { get } from "../../api";
import type { Chat } from "../../api";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import { fileName, saveFile } from "../../save";
import { AGENT_NAMES } from "./names";

// exportChat 把一个会话存成 Markdown：标题、每一条说了什么、附件的名字、用过的工具。附件本身不在里面。
export async function exportChat(id: string): Promise<boolean> {
  const { chat } = await get<{ chat: Chat }>(`/chats/${encodeURIComponent(id)}`);
  return saveFile(`${fileName(chat.title) || "aleph-chat"}.md`, new Blob([toMarkdown(chat)], { type: "text/markdown" }));
}

export function toMarkdown(chat: Chat): string {
  const agent = chat.bot?.name ?? AGENT_NAMES[chat.agent ?? "hermes"];
  const time = (sec: number) => (sec > 0 ? new Date(sec * 1000).toLocaleString(document.documentElement.lang || undefined, { dateStyle: "medium", timeStyle: "short" }) : "");
  const out = [`# ${chat.title || t("新对话")}`, "", `> ${[agent, time(chat.created)].filter(Boolean).join(" · ")}`, ""];
  for (const m of chat.messages) {
    const who = m.role === "user" ? t("我") : agent;
    out.push("## " + [who, m.proactive && t("主动消息"), time(m.at)].filter(Boolean).join(" · "), "");
    if (m.text) out.push(m.text.trim(), "");
    if (m.files?.length) out.push(...m.files.map((f) => `- ${t("附件：{name}", { name: `${f.name} (${humanSize(f.size)})` })}`), "");
    if (m.made?.length) out.push(...m.made.map((f) => `- ${t("附件：{name}", { name: f.file ? `${f.name} (${humanSize(f.file.size)})` : f.name })}`), "");
    if (m.tools?.length) out.push(...m.tools.map((x) => `- ${t("用了工具：{name}", { name: x.preview ? `${x.tool} — ${x.preview.replace(/\s+/g, " ").slice(0, 200)}` : x.tool })}`), "");
    if (m.error) out.push(`> ${m.error}`, "");
  }
  return `${out.join("\n").trim()}\n`;
}
