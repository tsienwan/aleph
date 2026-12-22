import { t } from "./i18n";

// 发布草稿：Agent 把要发布的内容写在 draft 代码块里，页面显示成草稿卡片。格式（键可以写中文或英文）：
//   平台: 小红书
//   标题: …
//   标签: #a #b
//   图片: https://…（可以有多行）
//   ---
//   正文
// 没有 --- 时整块都算正文。

export type Platform = "xiaohongshu" | "douyin" | "other";
export type DraftStatus = "draft" | "confirmed" | "published";

export interface DraftContent {
  platform: Platform;
  title: string;
  body: string;
  tags: string[];
  images: string[];
}

export interface Draft extends DraftContent {
  id: string;
  chat: string;
  status: DraftStatus;
  link?: string;
  ver: string;
  created: number;
  updated: number;
  confirmed?: number;
}

export const PLATFORMS: Platform[] = ["xiaohongshu", "douyin", "other"];

export function platformName(p: Platform): string {
  return p === "xiaohongshu" ? t("小红书") : p === "douyin" ? t("抖音") : t("其他平台");
}

// 各平台的字数上限，只用来在编辑时提醒，超了也能存。
export const LIMITS: Record<Platform, { title?: number; body?: number }> = {
  xiaohongshu: { title: 20, body: 1000 },
  douyin: { title: 55 },
  other: {},
};

function platformOf(v: string): Platform {
  const s = v.trim().toLowerCase();
  if (/小红书|xiaohongshu|rednote|xhs/.test(s)) return "xiaohongshu";
  if (/抖音|douyin|tiktok/.test(s)) return "douyin";
  return "other";
}

const keys: Record<string, keyof DraftContent> = {
  平台: "platform",
  platform: "platform",
  标题: "title",
  title: "title",
  标签: "tags",
  话题: "tags",
  tags: "tags",
  图片: "images",
  配图: "images",
  images: "images",
  image: "images",
};

export function splitTags(s: string): string[] {
  return s
    .split(/[\s,，、]+/)
    .map((x) => x.replace(/^[#＃]+/, "").trim())
    .filter(Boolean);
}

function isURL(s: string): boolean {
  try {
    const u = new URL(s);
    return u.protocol === "https:" || u.protocol === "http:";
  } catch {
    return false;
  }
}

// parseDraft 读一个 draft 代码块。看不出是草稿（标题和正文都空）时返回 null。
export function parseDraft(text: string): DraftContent | null {
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  const d: DraftContent = { platform: "other", title: "", body: "", tags: [], images: [] };
  const sep = lines.findIndex((l) => /^\s*-{3,}\s*$/.test(l));
  const head = sep >= 0 ? lines.slice(0, sep) : [];
  for (const line of head) {
    const m = /^\s*([^:：]+?)\s*[:：]\s*(.*)$/.exec(line);
    const key = m && keys[m[1].trim().toLowerCase()];
    if (!m || !key) {
      // 图片地址可以接着上一行写
      if (isURL(line.trim())) d.images.push(line.trim());
      continue;
    }
    const v = m[2].trim();
    if (key === "platform") d.platform = platformOf(v);
    else if (key === "title") d.title = v;
    else if (key === "tags") d.tags.push(...splitTags(v));
    else if (key === "images") d.images.push(...v.split(/\s+/).filter(isURL));
  }
  d.body = (sep >= 0 ? lines.slice(sep + 1) : lines).join("\n").trim();
  if (!d.title && !d.body) return null;
  return d;
}

// plainText 是复制到平台上用的纯文字：标题、正文、话题标签。
export function plainText(d: DraftContent): string {
  return [d.title, d.body, d.tags.map((x) => `#${x}`).join(" ")].filter(Boolean).join("\n\n");
}
