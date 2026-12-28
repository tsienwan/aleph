// 用离线保存的旧详情检查升级后的读取结果。只处理 JSON，不需要网络或浏览器缓存。
import assert from "node:assert/strict";
import { itemData } from "../src/itemData.ts";

const saved = {
  title: "雾港来信",
  parts: [{ id: "1", title: "第一集" }],
  progress: { part: "1", pos: 12, total: 90 },
  info: {
    source: "tmdb", title: "雾港来信", year: "2021", tagline: "", rating: 8, genres: ["剧情"],
    people: [{ name: "林帆", job: "actor", role: "船长", photo: "" }],
  },
};
const read = (value: unknown) => itemData(JSON.parse(JSON.stringify(value)));
const old = read(saved);
assert.deepEqual(old.progress, saved.progress);
assert.deepEqual(old.parts, saved.parts);
assert.deepEqual(old.info?.countries.slice(0, 3), []);
assert.equal(old.info?.episodes[old.parts[0].id], undefined);
assert.deepEqual(old.info?.people[0], { ...saved.info.people[0], ref: "", about: "", works: [] });
assert.deepEqual(read(old), old);
assert.equal(read({ ...saved, info: null }).info, null);

const fresh = { ...saved, info: {
  ...saved.info, original: "Letter", author: "", minutes: 43, countries: ["CN"], overview_lang: "zh",
  episodes: { "1": { title: "初航", date: "2021-01-01", minutes: 43 } },
  people: [{ ...saved.info.people[0], ref: "1", about: "演员", works: [{ title: "归航" }] }],
} };
assert.deepEqual(read(fresh), fresh);
const comic = {
  kind: "comic", dir: "/漫画", name: "星海", finished: true,
  parts: [{ id: "1.azw3" }, { id: "1.cbz", same: true }, { id: "2.mobi" }],
  progress: { part: "1.azw3", pos: 1552, total: 1600 },
};
let queued = "{}";
Object.assign(globalThis, { localStorage: { getItem: (key: string) => key === "aleph.progress.late" ? queued : null } });
const local = (part: string, pos: number) => {
  queued = JSON.stringify({ ["comic\x00/漫画\x00星海"]: { part, pos, total: 1600 } });
  return itemData(JSON.parse(JSON.stringify(comic)), true);
};
assert.equal(local("1.azw3", 1599).finished, false);
assert.equal(local("1.azw3", 1599).progress?.pos, 1599);
assert.equal(local("别的卷", 42).progress?.pos, 1552);
assert.deepEqual(local("1.azw3", 1600).progress, { part: "2.mobi", pos: 0, total: 0 });
assert.equal(local("2.mobi", 1599).finished, false);
assert.equal(local("2.mobi", 1600).finished, true);
assert.deepEqual(read(comic), comic); // 联网时不叠加本机进度
console.log("ok   离线旧详情补齐分集、国家和人物作品，保留原有内容");
