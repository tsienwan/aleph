import { platformName } from "../../draft";
import { t } from "../../i18n";
import { contentPlatforms, contentSkillId, type ChatSkill, type ContentPlatform } from "../../taskSkills";

export function skillName(skill: ChatSkill) {
  switch (skill.id) {
    case "custom": return skill.name;
    case "ebook-library": return t("搜索图书");
    case "aleph-skill-creator": return t("制作技能");
    case "aleph-production": return skill.platforms.length > 1 ? t("多平台创作") : t("分工制作");
    default: return contentTitle(skill.platform);
  }
}

export function skillLabel(id: string) {
  if (id === "aleph-skill-creator") return t("制作技能");
  const platform = contentPlatforms.find(p => contentSkillId(p) === id);
  return platform ? contentTitle(platform) : t("自定义技能");
}

export function contentTitle(p: ContentPlatform) {
  return p === "xiaohongshu" ? t("{p}图文", { p: platformName(p) }) : t("{p}视频脚本", { p: platformName(p) });
}

export function contentSummary(p: ContentPlatform) {
  switch (p) {
    case "xiaohongshu": return t("撰写标题、笔记正文和配图建议。");
    case "douyin": return t("设计开场、口播文案和短视频分镜。");
    case "bilibili": return t("组织视频章节、讲解、封面文案和简介。");
    case "tiktok": return t("为目标受众编排竖屏镜头、节奏和字幕。");
  }
}

export function skillExample(p?: ContentPlatform) {
  if (!p) return t("请分工制作周末城市漫步的小红书图文和抖音视频脚本。");
  if (p === "xiaohongshu") return t("帮我写一篇小红书笔记，介绍周末城市漫步。");
  return t("帮我写一份{p}视频脚本，介绍周末城市漫步。", { p: platformName(p) });
}

// 经 Hostower 聊天没有独立的创作参数，只给当前单聊补充创作范围。不可借用直连账号发布。
export function contentPrompt(p: ContentPlatform, text: string) {
  return [contentTitle(p), contentSummary(p), t("仅提供创作内容，不执行发布。"), "", t("我的需求"), text].join("\n");
}

export function contentQuestion(text: string) {
  for (const platform of contentPlatforms) {
    const prefix = contentPrompt(platform, "");
    if (text.startsWith(prefix) && text.length > prefix.length) return { body: text.slice(prefix.length), platform };
  }
}
