import { actionOf, type Action } from "../../shortcuts";
import { t } from "../../i18n";
import { taskNames } from "../shortcuts/tasks";
import { readTemplate } from "./specialistData";

export function instruction(task: Action) {
  return [t("先完成这项事务。只有确实适合长期分工时才建议新建专属智能体，说明理由，不要自行创建或执行操作。"),
    t("如需推荐，在末尾用 aleph-specialist 代码块给出 JSON，依次填写事务、名称、一句话介绍、设定、理由。"),
    JSON.stringify({ task, name: "…", duty: "…", persona: "…", reason: "…" }), "[aleph-task:" + task + "]"].join("\n");
}

// 只将当前语言下 Aleph 实际生成的模板折叠。单独粘贴的标记和不完整的原文照常显示。
export function questionOf(text: string) {
  if (!text.endsWith("]")) return;
  const task = actionOf(/\n\[aleph-task:([a-z]+)\]$/.exec(text)?.[1] ?? null);
  if (!task || task === "chat") return;
  return readTemplate(text, t(taskNames[task]), instruction(task), task);
}
