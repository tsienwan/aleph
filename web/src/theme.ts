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

// initTheme 在渲染前调用一次；跟随系统时，系统切换深浅会立即生效。
export function initTheme() {
  apply(getTheme());
  media.addEventListener("change", () => apply(getTheme()));
}
