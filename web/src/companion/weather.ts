import { t } from "../i18n";
import type { Pool } from "./lines";

// 外面的天气：后端按你在设置里选的地方去查（internal/server/weather.go），这里只管怎么说。

export interface Sky {
  kind: "clear" | "cloudy" | "fog" | "rain" | "snow" | "thunder";
  day: boolean;
  temp: number;
  low: number;
  high: number;
  wind: number;
  rain: number; // 今天下雨的可能，百分比
}

export interface WeatherData {
  state: "off" | "unknown" | "ok";
  place?: string;
  sky?: Sky;
}

/** 设置里换了地方时发这个事件，她马上就知道。 */
export const weatherChanged = "aleph:weather";

/** skyLine 是给人看的一行：晴 · 23° · 今天 18°–26° */
export function skyLine(s: Sky): string {
  const word = { clear: t("晴"), cloudy: t("多云"), fog: t("有雾"), rain: t("下雨"), snow: t("下雪"), thunder: t("雷雨") }[s.kind];
  return `${word} · ${Math.round(s.temp)}° · ${t("今天 {low}° 到 {high}°", { low: Math.round(s.low), high: Math.round(s.high) })}`;
}

/** skyPool 是她提起天气时从哪一组里挑：最特别的那件事先说。 */
export function skyPool(s: Sky): Pool {
  if (s.kind === "thunder") return "skyThunder";
  if (s.kind === "snow") return "skySnow";
  if (s.kind === "rain") return "skyRain";
  if (s.temp >= 33) return "skyHot";
  if (s.temp <= 2) return "skyCold";
  if (s.kind === "fog") return "skyFog";
  if (s.day && s.rain >= 70) return "skySoon";
  if (s.kind === "cloudy") return "skyCloudy";
  return s.day ? "skyClear" : "skyNight";
}
