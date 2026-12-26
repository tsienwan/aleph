import { BotFace, faceColors, faceShapes } from "../../components/BotFace";
import { HermesLogo } from "../../components/Logos";

// 旧面板、未互绑或独立部署时也给智能体一个固定形象，刷新、搜索不会换脸。
function localFace(profile: string) {
  let seed = 0;
  for (const c of profile) seed = (Math.imul(seed, 31) + c.charCodeAt(0)) >>> 0;
  return faceShapes[seed % faceShapes.length] + "." + faceColors[Math.floor(seed / faceShapes.length) % faceColors.length];
}

export function AssistantFace({ profile, face, size = 34 }: { profile: string; face?: string; size?: number }) {
  if (!profile) return <HermesLogo size={size - 2} />;
  const [shape, color, extra] = (face ?? "").split(".");
  const valid = extra === undefined && faceShapes.includes(shape) && faceColors.includes(color);
  return <BotFace size={size} face={valid ? face : localFace(profile)} />;
}
