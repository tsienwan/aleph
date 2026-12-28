// 旧草稿沿用原有平台标识。自定义平台将名称和图文/视频类型一起存入原字段。
export const PLATFORMS = ["xiaohongshu", "douyin", "bilibili", "tiktok", "other"] as const;
export type BuiltinPlatform = (typeof PLATFORMS)[number];
export type Platform = BuiltinPlatform | `post:${string}` | `video:${string}`;

export function isCustomPlatform(p: string): p is Exclude<Platform, BuiltinPlatform> {
  return /^(?:post|video):[\p{L}\p{N}][\p{L}\p{N} ._-]{0,31}$/u.test(p) && p === p.trimEnd();
}

export function videoPlatform(p: Platform) {
  return p === "douyin" || p === "tiktok" || p === "bilibili" || p.startsWith("video:");
}

export function platformClass(p: Platform) {
  return PLATFORMS.some(x => x === p) ? p : "other";
}

export function platformOf(value: string): Platform {
  const label = value.trim();
  if (isCustomPlatform(label)) return label;
  const s = label.toLowerCase();
  // 同一行出现多个平台时不猜投放目标。
  const matches: BuiltinPlatform[] = [];
  if (/小红书|小紅書|\b(xiaohongshu|rednote|xhs)\b/.test(s)) matches.push("xiaohongshu");
  if (/抖音|\bdouyin\b/.test(s)) matches.push("douyin");
  if (/哔哩哔哩|嗶哩嗶哩|b站|\bbilibili\b/.test(s)) matches.push("bilibili");
  if (/\btik[ -]?tok\b/.test(s)) matches.push("tiktok");
  return matches.length === 1 ? matches[0] : "other";
}
