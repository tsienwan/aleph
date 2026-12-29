import bilibili from "../assets/brands/bilibili.png";
import douyin from "../assets/brands/douyin.png";
import tiktok from "../assets/brands/tiktok.png";
import xiaohongshu from "../assets/brands/xiaohongshu.png";
import type { CreatorPlatform } from "../creatorSites";

// 账号与投稿使用平台标志，技能库的创作插画只表示能力。资源随包加载，不请求第三方。
// 哔哩哔哩取自其 GitHub 组织的透明字标，其余取自各自的 App Store 应用图标。
const marks: Record<CreatorPlatform, string> = { xiaohongshu, douyin, bilibili, tiktok };

export function CreatorLogo({ platform, size = 36 }: { platform: CreatorPlatform; size?: number }) {
  return (
    <span aria-hidden className={"creator-logo creator-logo-" + platform} style={{ width: size, height: size }}>
      <img alt="" src={marks[platform]} width={size} height={size} draggable={false} />
    </span>
  );
}
