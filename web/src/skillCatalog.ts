import type { DirectBot, DirectGroup, SkillState } from "./resourcePair";

export type SkillFilter = "all" | "installed" | "update";
export interface CatalogEntry {
  id: string;
  title: string;
  summary: string;
  installed: number;
  update: boolean;
}

// 同一插件通过两个已保存的地址连接时只统计一次。绝不用名字或单独的 profile 合并不同实例。
export function skillUsage(groups: DirectGroup[], stateOf: (bot: DirectBot) => SkillState | undefined) {
  const targets = new Map<string, DirectBot>();
  let update = false;
  for (const group of groups) {
    if (group.kind !== "plugin" || group.problem) continue;
    for (const bot of group.bots) {
      const state = stateOf(bot);
      const { instance, identity } = bot.target;
      if (!instance || !identity || (state !== "installed" && state !== "update")) continue;
      targets.set(JSON.stringify([instance, identity]), bot);
      if (state === "update" && bot.online && !bot.conflict) update = true;
    }
  }
  return { installed: targets.size, update, examples: [...targets.values()].slice(0, 3) };
}

export function filterSkills<T extends CatalogEntry>(items: T[], filter: SkillFilter, query: string): T[] {
  const words = query.trim().toLowerCase().split(/\s+/);
  return items.filter((item) => {
    if (filter === "installed" && !item.installed || filter === "update" && !item.update) return false;
    const text = [item.title, item.summary, item.id].join(" ").toLowerCase();
    return words.every((word) => text.includes(word));
  });
}
