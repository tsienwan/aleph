import { clock } from "./gestures";
import { t } from "./i18n";
import type { Conversion } from "./playSource";

// 服务器已写完的分片不一定到了浏览器。播放中的缓冲范围由进度条读取 video.buffered。
export function convertedUntil(job: Conversion): number {
  if (!job.ready) return 0;
  return Math.min(job.duration || Infinity, (job.start ?? 0) + job.ready);
}

export function conversionStatus(job: Conversion): string | null {
  if (job.state === "failed") return t("转换失败：{error}", { error: job.error ?? "" });
  if (job.state === "waiting") return job.id ? t("排队中") : t("正在准备播放…");
  if (job.state !== "running") return null;
  if (job.opening === "gesture") return t("浏览器需要手动播放");
  if (job.opening === "finishing") return t("此设备需要等转换完成");
  if (job.opening === "buffering") return t("正在缓冲…");
  if (!job.mode) return t("正在读取视频信息…");
  const mode = job.mode === "copy" ? t("保留原画") : t("重新编码");
  const end = convertedUntil(job);
  const progress = end ? t("已处理至 {time}", { time: clock(Math.floor(end)) }) : t("正在准备播放…");
  return `${mode} · ${progress}`;
}
