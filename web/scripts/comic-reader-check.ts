import assert from "node:assert/strict";
import { pageAt, pageOffsets, pageWindow } from "../src/pages/play/comicWindow.ts";

const count = 1639;
const page = 226;
const offsets = pageOffsets(count, { 225: 2, 226: 0.5 }, 0.7);
assert.equal(pageAt(offsets, -1), 0);
assert.equal(pageAt(offsets, offsets[page] - 0.1), page - 1);
assert.equal(pageAt(offsets, offsets[page]), page);
assert.equal(pageAt(offsets, offsets[page] + 1.9), page);
assert.equal(pageAt(offsets, offsets[page] + 2), page + 1);
assert.equal(pageAt(offsets, offsets[count] + 1), count - 1);
for (let n = 0; n < count; n++) assert.equal(pageAt(offsets, offsets[n] + 0.2), n);

// 目标页未加载时不预读。每次完成最多再发一个请求，失败页不会拖住其余页。
const wanted = (n: number, ready: number[], failed: Record<number, boolean> = {}) =>
  [...pageWindow(n, count, ready, failed)].filter(i => !ready.includes(i) && !failed[i]);
assert.deepEqual(wanted(page, [0, 1, 2]), [page]);
assert.deepEqual(wanted(page, [page]), [page + 1]);
assert.deepEqual(wanted(page, [page], { [page + 1]: true }), [page - 1]);
assert.deepEqual(wanted(page, [page, page + 1, page - 1]), [page + 2]);
assert.deepEqual(wanted(page, [page, page - 1, page + 1, page + 2, page + 3]), []);
assert.deepEqual(wanted(1200, [page, page + 1, page + 2]), [1200]);
assert.deepEqual(wanted(count - 1, [count - 1]), [count - 2]);
assert.deepEqual(wanted(0, [0, 1]), [2]);
console.log("✓ 漫画跳页、混合页高和顺序预读");
