import assert from "node:assert/strict";
import { jumpToSection, watchTopbar } from "../src/components/topbarScroll.ts";

// 在切页、浏览器恢复历史位置和滚动之间逐帧推进，不依赖真实时间。
const root = { dataset: { topbar: "hidden" }, clientHeight: 800, scrollHeight: 1200 };
const view = Object.assign(new EventTarget(), { scrollY: 0 });
const frames = new Map<number, () => void>();
let id = 0;
Object.assign(globalThis, {
  window: view, document: { documentElement: root, getElementById: () => ({ scrollIntoView: () => scroll(240) }) },
  requestAnimationFrame(fn: () => void) { frames.set(++id, fn); return id; },
  cancelAnimationFrame(n: number) { frames.delete(n); },
});
function paint() {
  for (const [n, fn] of [...frames]) {
    frames.delete(n);
    fn();
  }
}
function scroll(y: number) {
  view.scrollY = y;
  view.dispatchEvent(new Event("scroll"));
}
const shown = () => assert.notEqual(root.dataset.topbar, "hidden");
let stop = watchTopbar();
shown();
paint();
scroll(180); paint();
assert.equal(root.dataset.topbar, "hidden");
scroll(195);
stop();
assert.equal(frames.size, 0);

// 短页面没有滚动事件，旧页留下的隐藏状态必须立即消失。
root.scrollHeight = root.clientHeight;
view.scrollY = 0;
stop = watchTopbar();
shown();
paint();
scroll(90); paint(); shown();
stop();

// 从短页面返回，浏览器在首帧恢复原位置，后一帧才派发滚动事件。
root.scrollHeight = 1200;
stop = watchTopbar();
view.scrollY = 298;
paint();
scroll(298); paint(); shown();
scroll(380); paint();
assert.equal(root.dataset.topbar, "hidden");
scroll(377); paint();
scroll(372); paint(); shown();
scroll(450); paint();
scroll(400); paint();
assert.equal(root.dataset.topbar, "hidden");
view.dispatchEvent(new Event("pageshow"));
shown();
paint();
scroll(-80); paint();
scroll(0); paint(); shown();
// 设备列表读取较慢，自动跳至该小节仍要保留返回按钮。之后由用户滚动时照常收起。
jumpToSection("devices");
paint(); scroll(240); paint(); shown();
scroll(278); paint();
assert.equal(root.dataset.topbar, "hidden");
stop();
scroll(200);
assert.equal(frames.size, 0);
console.log("✓ 顶栏切页、历史恢复、滚动回弹与旧帧清理检查通过");
