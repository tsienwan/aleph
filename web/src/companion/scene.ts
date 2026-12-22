import type { Cue } from "../subs";

// 小葵这会儿和你一起看着什么。播放页、阅读页把“怎么取当前内容”登记在这里，只有你和她聊、并且同意让她看的时候才去取。
// 只取已经放过、读过的部分，后面的情节不会给她。

export interface Scene {
  kind: "video" | "novel" | "comic" | "page";
  title: string;
  part: string;
  pos: number; // 视频是秒，小说是位置
  clock: string; // 写给人看的进度：12:34
  excerpt: string;
  // 哪部作品的哪一集：只用来对上记忆，后端不会发给模型
  dir?: string;
  name?: string;
  file?: string;
}

export type SceneSource = (withText: boolean) => Scene | null;

let source: SceneSource | null = null;
let cues: Cue[] = [];

/** 登记当前页面的内容来源；返回的函数用来撤掉。 */
export function provideScene(f: SceneSource) {
  source = f;
  return () => {
    if (source === f) source = null;
  };
}

export const sceneNow = (withText: boolean): Scene => source?.(withText) ?? { kind: "page", title: "", part: "", pos: 0, clock: "", excerpt: "" };

/** 漫画的这一页能不能给她看：PDF 是在浏览器里画的，后端拿不到单独的一页。 */
export const drawn = (s: Scene): boolean => s.kind === "comic" && !!s.name && !/\.pdf$/i.test(s.file || s.name);

/** 播放器换字幕时把解析好的字幕放在这里（关掉字幕就是空的）。 */
export function setCues(list: Cue[]) {
  cues = list;
}

/** 刚放过的字幕：只要已经说完的（结束时间在现在之前），最近 span 秒，最多 max 个字，留最近的。 */
export function subtitlesBefore(now: number, span = 120, max = 1200): string {
  const lines = cues.filter((c) => c.end <= now - 0.25 && c.end >= now - span).map((c) => c.text.replace(/\n/g, " "));
  // 同一句分成两条、双语字幕重复的去掉
  const out = lines.filter((l, i) => l !== lines[i - 1]).join("\n");
  return out.slice(-max);
}

/** 现在是不是台词的空档：没有字幕正显示着，下一句还要至少 gap 秒。只看时间，不看后面的台词写了什么。 */
export function quietAt(now: number, gap = 2.8): boolean {
  if (!cues.length) return false;
  return !cues.some((c) => (c.start <= now && c.end >= now) || (c.start > now && c.start < now + gap));
}
