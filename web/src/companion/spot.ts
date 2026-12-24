// 小葵在别的页面待在哪：每一类页面各记一个位置，只存在这台设备上。

export type Mode = "stand" | "edge" | "tucked"; // 站着 | 从屏幕边探出半个头 | 收起来只剩小把手
export type Side = "left" | "right";
export type Cat = "video" | "comic" | "novel" | "page";
type Where = Cat | "chat"; // chat 是和 Agent 对话的页面：没存过位置就是站在输入框上

/** x、y 是脚底在屏幕里的位置（比例）；探头和收起时只看 side 和 y（露出来那部分中间的高度）。 */
export interface Spot {
  mode: Mode;
  side: Side;
  x: number;
  y: number;
}

const KEY = "aleph.sunny.spot";
type Saved = { v: 1; at: Record<string, Spot> };

function load(): Saved {
  try {
    const m = JSON.parse(localStorage.getItem(KEY) ?? "null") as Saved | null;
    if (m && m.v === 1 && m.at) return m;
  } catch {
    // 读不出来就当没存过
  }
  return { v: 1, at: {} };
}

// 手机横过来时高度很小，单独记（默认收起），不影响竖着时的位置
const slot = (cat: Where) => (window.innerHeight < 500 ? `${cat}-low` : cat);
const wide = () => window.innerWidth >= 900;

export function defaultSpot(cat: Cat): Spot {
  if (window.innerHeight < 500) return { mode: "tucked", side: "right", x: 1, y: 0.5 };
  // 系统开了省流量：先收着，不下载她的模型，点小把手才出来
  if ((navigator as Navigator & { connection?: { saveData?: boolean } }).connection?.saveData) return { mode: "tucked", side: "right", x: 1, y: 0.62 };
  if (cat === "video") return { mode: "stand", side: "right", x: 1, y: 1 };
  if (wide()) return cat === "page" ? { mode: "stand", side: "right", x: 1, y: 1 } : { mode: "edge", side: "right", x: 1, y: 0.6 };
  // 手机上看漫画、小说时屏幕几乎被占满：默认收起来
  return cat === "page" ? { mode: "edge", side: "right", x: 1, y: 0.62 } : { mode: "tucked", side: "right", x: 1, y: 0.45 };
}

interface Box {
  left: number;
  right: number;
  bottom: number;
}
/** aside：站在 x、y（脚底）会压住 form 这一栏时让到哪里：站到左边 look 那一栏下面的空地；那里也放不下就从屏幕边探头（null）。压不着就还在 x。 */
export function aside(x: number, y: number, half: number, tall: number, form: Box, look: Box): number | null {
  const head = y - tall;
  if (x + half <= form.left || x - half >= form.right || head >= form.bottom) return x;
  return look.bottom + 8 <= head ? (look.left + look.right) / 2 : null;
}

export const savedSpot = (cat: Where): Spot | null => load().at[slot(cat)] ?? null;
export const spotOf = (cat: Cat): Spot => savedSpot(cat) ?? defaultSpot(cat);

export function saveSpot(cat: Where, s: Spot | null) {
  const m = load();
  if (s) m.at[slot(cat)] = s;
  else delete m.at[slot(cat)];
  try {
    localStorage.setItem(KEY, JSON.stringify(m));
  } catch {
    // 存不下就只在这一次有效
  }
}
