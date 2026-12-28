import { clock } from "./gestures";
import { t } from "./i18n";
import type { Conversion } from "./playSource";

// 进度百分比只针对本次转换，不能当作整部片子的进度。以已发布的分片计算可播位置。
export function playableUntil(job: Conversion): number {
  if (!job.ready) return 0;
  return Math.min(job.duration || Infinity, (job.start ?? 0) + job.ready);
}

export function conversionStatus(job: Conversion): string | null {
  if (job.state === "failed") return t("转换失败：{error}", { error: job.error ?? "" });
  if (job.state === "waiting") return job.id ? t("排队中") : t("正在准备播放…");
  if (job.state !== "running") return null;
  if (!job.mode) return t("正在读取视频信息…");
  const mode = job.mode === "copy" ? t("保留原画") : t("重新编码");
  const end = playableUntil(job);
  const progress = end ? t("可播放至 {time}", { time: clock(Math.floor(end)) }) : t("正在准备播放…");
  return `${mode} · ${progress}`;
}
