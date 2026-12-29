import { PLATFORMS, type BuiltinPlatform, type Platform } from "./draftPlatforms.ts";

// 只在用户点击时，打开固定的官方网页。不能从成稿、Agent 回答或账号备注拼接登录地址。
export type CreatorPlatform = Exclude<BuiltinPlatform, "other">;
export const creatorSites: Record<CreatorPlatform, { home: string; compose: string }> = {
  xiaohongshu: { home: "https://creator.xiaohongshu.com/", compose: "https://creator.xiaohongshu.com/publish/publish" },
  douyin: { home: "https://creator.douyin.com/", compose: "https://creator.douyin.com/creator-micro/content/upload" },
  bilibili: { home: "https://member.bilibili.com/", compose: "https://member.bilibili.com/platform/upload/video/frame" },
  tiktok: { home: "https://www.tiktok.com/tiktokstudio", compose: "https://www.tiktok.com/tiktokstudio/upload" },
};

export function hasCreatorPage(p: Platform): p is CreatorPlatform {
  return Object.hasOwn(creatorSites, p);
}
export const creatorPlatforms = PLATFORMS.filter(hasCreatorPage);

// 别名用于在多个赛道间选择；只有创作页实际显示的登录名可用于核对。
export interface CreatorAccount {
  id: string;
  platform: CreatorPlatform;
  alias: string;
  focus?: string;
  identity?: string;
  ver: string;
}
