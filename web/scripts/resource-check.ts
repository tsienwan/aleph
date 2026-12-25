// 只读授权不能夹带目录。确认操作要针对用户刚看到的内容，过期、被处理或提交不明时都不能再确认。
import assert from "node:assert/strict";
import { grantInput, reviewState } from "../src/resourceAccess.ts";

const draft = { name: "  星河 ", mode: "confirm", dirs: ["/视频"], limit: 3 };
assert.deepEqual(grantInput({ ...draft, mode: "search" }), { name: "星河", mode: "search", dirs: [], limit: 10 });
assert.deepEqual(grantInput({ ...draft, dirs: ["/视频", "/视频", "/图书"] }), { ...draft, name: "星河", dirs: ["/视频", "/图书"] });
for (const name of [" ", "啊".repeat(41)]) assert.equal(grantInput({ ...draft, name }), null);
assert.equal(grantInput({ ...draft, mode: "unknown" }), null);
for (const mode of ["confirm", "auto"]) {
  for (const limit of [0, 2.5, 11]) assert.equal(grantInput({ ...draft, mode, limit }), null);
  for (const dirs of [[], Array.from({ length: 11 }, (_, i) => "/" + i)]) assert.equal(grantInput({ ...draft, mode, dirs }), null);
}

const req = { id: "1", state: "pending", grant_id: "2", source: "测试索引", folder: "/电影", filename: "星河.mkv", title: "星河", name: "小禾", expires: 99, similar: false, size: 1024 };
assert.equal(reviewState(req, { ...req }, 98), "pending");
assert.equal(reviewState(req, req, 99), "stale");
assert.equal(reviewState(req, undefined, 90), "stale");
for (const key of Object.keys(req)) assert.equal(reviewState(req, { ...req, [key]: null }, 90), "stale");
for (const state of ["uncertain", "submitting"]) {
  const sent = { ...req, state };
  assert.equal(reviewState(sent, sent, 100), state);
}
assert.equal(reviewState({ ...req, state: "unknown" }, { ...req, state: "unknown" }, 95), "stale");
console.log("✓ 助手授权、请求变更、过期与重复确认检查通过");
