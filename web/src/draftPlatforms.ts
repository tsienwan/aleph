// 旧草稿沿用原有平台标识。自定义平台将名称和图文/视频类型一起存入原字段。
export const PLATFORMS = ["xiaohongshu", "douyin", "bilibili", "tiktok", "other"] as const;
export type BuiltinPlatform = (typeof PLATFORMS)[number];
export type Platform = BuiltinPlatform | `post:${string}` | `video:${string}`;

export interface DraftContent {
  platform: Platform;
  title: string;
  body: string;
  tags: string[];
  images: string[];
}

// 整份文案可单独复制。带到创作页的视频简介只用标题和话题，保留脚本供拍摄参考。
export function plainText(d: DraftContent, mode: "full" | "caption" = "full"): string {
  const body = mode === "caption" && videoPlatform(d.platform) ? "" : d.body;
  return [d.title, body, d.tags.map((x) => `#${x}`).join(" ")].filter(Boolean).join("\n\n");
}

export function isCustomPlatform(p: string): p is Exclude<Platform, BuiltinPlatform> {
  return /^(?:post|video):[\p{L}\p{N}][\p{L}\p{N} ._-]{0,31}$/u.test(p) && p === p.trimEnd();
}

export function videoPlatform(p: Platform) {
  return p === "douyin" || p === "tiktok" || p === "bilibili" || p.startsWith("video:");
}

export function platformClass(p: Platform) {
  return PLATFORMS.some(x => x === p) ? p : "other";
}

export function platformsOf(value: string) {
  const s = value.toLowerCase();
  const matches: Exclude<BuiltinPlatform, "other">[] = [];
  if (/小红书|小紅書|샤오홍슈|\b(xiaohongshu|rednote|xhs)\b/.test(s)) matches.push("xiaohongshu");
  if (/抖音|더우인|\bdouyin\b/.test(s)) matches.push("douyin");
  if (/哔哩哔哩|嗶哩嗶哩|b站|\bbilibili\b/.test(s)) matches.push("bilibili");
  if (/\btik[ -]?tok\b/.test(s)) matches.push("tiktok");
  return matches;
}

// 解析已有成稿时必须唯一匹配。多平台的创作请求在分工页分别产出成稿。
export function platformOf(value: string): Platform {
  const label = value.trim();
  if (isCustomPlatform(label)) return label;
  const matches = platformsOf(label);
  return matches.length === 1 ? matches[0] : "other";
}
