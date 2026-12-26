import { useSyncExternalStore } from "react";
import { t } from "../i18n";

export const characters = ["sunny", "tide", "frost", "star"] as const;
export type Character = (typeof characters)[number];
export type Costume = Exclude<Character, "sunny">;
export function nameOf(id: Character) {
  return { sunny: t("小葵"), tide: t("澜澜"), frost: t("霜翎"), star: t("星铃") }[id];
}

// 只换这台设备上的外观。与对话、模型和记忆的配置独立。
const preferenceName = "aleph.sunny.character.v1";
const listeners = new Set<() => void>();
export function character(): Character {
  const saved = localStorage.getItem(preferenceName);
  return characters.find((id) => id === saved) ?? "sunny";
}
function notify() {
  listeners.forEach((fn) => fn());
}
function sync(event: StorageEvent) {
  if (!event.key || event.key === preferenceName) notify();
}
export function onCharacter(fn: () => void) {
  if (!listeners.size) window.addEventListener("storage", sync);
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
    if (!listeners.size) window.removeEventListener("storage", sync);
  };
}
export function chooseCharacter(id: Character) {
  if (id === character()) return;
  if (id === "sunny") localStorage.removeItem(preferenceName);
  else localStorage.setItem(preferenceName, id);
  notify();
}
export function useCharacter() {
  return useSyncExternalStore(onCharacter, character);
}
