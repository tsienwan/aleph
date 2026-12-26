import assert from "node:assert/strict";
import { showLastLine, watchKeyboard } from "../src/pages/agent/keyboard.ts";

// 模拟首次弹键盘、视口平移、手动上翻、失焦和重进。不依赖操作系统输入法。
const vv = Object.assign(new EventTarget(), { height: 844, offsetTop: 0, scale: 1 });
const bar = { getBoundingClientRect: () => ({ bottom: 830 }) };
const values = new Map<string, string>();
const attrs = new Set<string>();
let shift = 0;
const main = {
  hasAttribute: (k: string) => attrs.has(k),
  querySelector: () => ({ getBoundingClientRect: () => ({ top: attrs.has("data-chat-compact") ? 52 : 136 }) }),
  toggleAttribute: (k: string, enabled: boolean) => enabled ? attrs.add(k) : attrs.delete(k),
  removeAttribute: (k: string) => attrs.delete(k),
  parentElement: { querySelector: () => bar },
  style: { setProperty: values.set.bind(values), removeProperty: values.delete.bind(values) },
};
const box = Object.assign(new EventTarget(), { closest: () => main, value: "多行", selectionStart: 1, scrollTop: 0, scrollHeight: 200, clientHeight: 80 }) as unknown as HTMLTextAreaElement;
let follows = 0;
const view = Object.assign(new EventTarget(), {
  scrollBy: (_x: number, y: number) => { shift += y; },
  visualViewport: vv, innerWidth: 390, innerHeight: 797, scrollY: 156, scrollTo: () => follows++,
});
const doc = { activeElement: null as typeof box | null, documentElement: { scrollHeight: 1000, clientHeight: 844 } };
const frames = new Map<number, () => void>();
let id = 0;
Object.assign(globalThis, {
  window: view, document: doc, getComputedStyle: () => ({ bottom: "14px" }),
  requestAnimationFrame(fn: () => void) { frames.set(++id, fn); return id; },
  cancelAnimationFrame(n: number) { frames.delete(n); },
});
function check(px?: number) {
  assert.ok(frames.size <= 1);
  for (const [n, fn] of frames) {
    frames.delete(n);
    fn();
  }
  assert.equal(values.get("--chat-keyboard"), px !== undefined ? `${px}px` : undefined);
}
const stop = watchKeyboard(box)!;
vv.height = 495;
vv.dispatchEvent(new Event("resize"));
check();
doc.activeElement = box;
box.dispatchEvent(new Event("focus"));
vv.dispatchEvent(new Event("resize"));
check(349);
assert.equal(follows, 1);
assert.equal(box.scrollTop, 0);
box.selectionStart = box.value.length;
showLastLine(box);
assert.equal(box.scrollTop, 200);
view.scrollY = 0;
vv.offsetTop = 116;
vv.dispatchEvent(new Event("scroll"));
check(233);
assert.equal(follows, 1);
vv.offsetTop = 253;
vv.height = 358;
vv.dispatchEvent(new Event("resize"));
check(233);
assert.equal(attrs.has("data-chat-compact"), true);
assert.equal(values.get("--chat-limit"), "82px");
assert.equal(shift, -84);
// iOS 先平移一部分，随后推到键盘上方。避让距离可以为零，限高和紧凑标题仍需保留。
vv.offsetTop = 396;
vv.dispatchEvent(new Event("scroll"));
check(90);
vv.offsetTop = 486;
vv.dispatchEvent(new Event("scroll"));
check(0);
assert.equal(attrs.has("data-chat-compact"), true);
assert.equal(values.get("--chat-limit"), "82px");
vv.scale = 1.5;
vv.dispatchEvent(new Event("resize"));
check();
assert.equal(shift, 0);
vv.scale = 1;
vv.height = 790;
vv.offsetTop = 0;
vv.dispatchEvent(new Event("resize"));
check();
vv.height = 495;
vv.dispatchEvent(new Event("resize"));
check(349);
view.scrollY = 156;
doc.activeElement = null;
box.dispatchEvent(new Event("blur"));
check();
assert.equal(follows, 2);
doc.activeElement = box;
box.dispatchEvent(new Event("focus"));
check(349);
view.innerWidth = 1280;
view.dispatchEvent(new Event("resize"));
check();
view.innerWidth = 390;
view.dispatchEvent(new Event("resize"));
check(349);
vv.dispatchEvent(new Event("scroll"));
stop();
box.dispatchEvent(new Event("focus"));
vv.dispatchEvent(new Event("resize"));
assert.equal(frames.size, 0);
check();
assert.equal(values.size, 0);
assert.equal(attrs.size, 0);
