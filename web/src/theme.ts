// 外观：跟随系统、浅色或深色。选择存在本机，生效方式是给 <html> 设 data-theme。
export type ThemeChoice = "system" | "light" | "dark";

const key = "aleph.theme";
const media = window.matchMedia("(prefers-color-scheme: light)");

export function getTheme(): ThemeChoice {
  const v = localStorage.getItem(key);
  return v === "light" || v === "dark" ? v : "system";
}

function apply(choice: ThemeChoice) {
  const resolved = choice === "system" ? (media.matches ? "light" : "dark") : choice;
  document.documentElement.dataset.theme = resolved;
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", resolved === "light" ? "#f3f6fb" : "#050506");
}

export function setTheme(choice: ThemeChoice) {
  if (choice === "system") localStorage.removeItem(key);
  else localStorage.setItem(key, choice);
  apply(choice);
}

// 主题色：链接、进度、选中的样子用哪种颜色。选择存在本机，生效方式是给 <html> 设 data-accent；默认的不设。
export type Accent = "default" | "violet" | "pink" | "orange" | "teal";
export const accents: Accent[] = ["default", "violet", "pink", "orange", "teal"];

const accentKey = "aleph.accent";

export function getAccent(): Accent {
  const v = localStorage.getItem(accentKey) as Accent;
  return accents.includes(v) ? v : "default";
}

export function setAccent(a: Accent) {
  if (a === "default") localStorage.removeItem(accentKey);
  else localStorage.setItem(accentKey, a);
  // 颜色慢慢换过去（样式在 16-tools.css）；换完就去掉，切深浅色时不跟着过渡
  const root = document.documentElement;
  root.classList.add("accent-fade");
  window.clearTimeout(fading);
  fading = window.setTimeout(() => root.classList.remove("accent-fade"), 320);
  applyAccent();
}

let fading = 0;

function applyAccent() {
  const a = getAccent();
  if (a === "default") delete document.documentElement.dataset.accent;
  else document.documentElement.dataset.accent = a;
}

// initTheme 在渲染前调用一次；跟随系统时，系统切换深浅会立即生效。
export function initTheme() {
  apply(getTheme());
  applyAccent();
  media.addEventListener("change", () => apply(getTheme()));
}
