import assert from "node:assert/strict";
import { comicNameParts, comicTitle } from "../src/comicTitle.ts";
import { comicRenameFields, groupEditions, importComicVolume, validBookBase, type Found } from "../src/pages/settings/bookEditions.ts";

function check(raw: string, title: string, volume = "") {
  const display = volume ? title + " · " + volume : title;
  for (const value of [raw, display]) {
    assert.deepEqual(comicNameParts(value), { title, volume }, value);
    assert.equal(comicTitle(value), display, value);
  }
}

// 截断的宣传语没有右括号，最后还有一组来源域名。
const long = "云海航记Cloud Voyage浮云航记（第6部：卷41~卷48） " +
  "(经典珍藏版，一群少年沿着星图前进，在黎明之前抵达天空尽头！全球发行量超过五百万... " +
  "(books.example.com, 1.example.com, book-list.example.com).azw3";
check(long, "云海航记", "第6部 卷41–48");
check("《" + long + "》", "云海航记", "第6部 卷41–48");
check("云海记Sky River云舟记（第6部：卷41~卷48） (…om, dl.example.com).azw3", "云海记", "第6部 卷41–48");
check("云海航记（又名：浮云航记）[第１卷～第３卷] [example.com].CBZ", "云海航记", "第1–3卷");
check("《云海航记 第一部》第 2 卷 - 第 4.5 话", "云海航记", "第一部 第2卷 第4.5话");
check("云海航记（第 2 部：巻３〜巻５）【PDF】", "云海航记", "第2部 巻3–5");
check("云海航记：北风篇 第41至48卷（全球畅销五百万册）", "云海航记：北风篇", "第41–48卷");
check("云海航记（珍藏版）[第2冊]第7話", "云海航记（珍藏版）", "第2冊 第7話");
check("Cloud Voyage (2024) Vol.01-03 Ch.007.5.cbz", "Cloud Voyage (2024)", "Vol.01–03 Ch.007.5");
check("Cloud Voyage: Gathering Storm Volume 4 · EPUB", "Cloud Voyage: Gathering Storm", "Volume 4");
check("云海航记 卷3 (https://books.example.com/list).pdf", "云海航记", "卷3");
check("光的AI旅伴 第1话", "光的AI旅伴", "第1话");
check("我们在New York过春节 第2卷", "我们在New York过春节", "第2卷");
check("云海航记卷3 (珍藏版，独家推出... [example.com].zip", "云海航记", "卷3");
check("卷41~卷48.zip", "卷41~卷48");
check("007.cbz", "007");
for (const name of ["", "昼夜 2024", "云上对话 2024", "星港画册 2", "云海长卷 2025", "101 号月台", "云海 1-3", "第六部的故事",
  "云海航记 （副标题：小镇来信）", "一片云（遗失的第3卷）", "云海航记 第2卷：北风篇", "《云海》与《航记》",
  "云海 Cloud Voyage 新篇", "Cloud Voyage 2 (Special Edition)", "The Chapter House", "1984", "Volume 2"]) {
  check(name, name);
}

// 建议的文件名可能连卷号都被截掉。完整书目清理后的名字仍需通过原有文件名校验。
const truncated = long.slice(0, 30) + "…" + long.slice(-25, -5);
assert.notEqual(comicTitle(truncated), comicTitle(long));
assert.equal(validBookBase(comicTitle(long)), true);
assert.equal(validBookBase("云".repeat(73) + "1"), true);
for (const invalid of ["", ".隐藏", "云海.", "云".repeat(74), "潮汐:夏日", "潮汐/夏日", "潮汐\\夏日", "云海\n航记"]) {
  assert.equal(validBookBase(invalid), false, invalid);
}

const label = comicNameParts(long).volume;
assert.equal(importComicVolume(label, "Vol.41-48"), "第6部 卷41–48");
assert.equal(importComicVolume(label, "Vol.41-47"), "第6部 Vol.41-47");
assert.equal(importComicVolume("第2卷 第7.5话", "Vol.02 Ch.007.5"), "第2卷 第7.5话");
assert.equal(importComicVolume("第2卷", ""), "第2卷");
assert.equal(importComicVolume("", "Vol.02"), "Vol.02");
assert.deepEqual(comicRenameFields("星港 (林溪)", "林溪", ""), { title: "星港", author: "林溪" });
assert.deepEqual(comicRenameFields("自定名", "林溪", ""), { title: "自定名", author: "林溪" });
assert.deepEqual(comicRenameFields("星港 (珍藏版)", "珍藏版", "林溪"), { title: "星港 (珍藏版)", author: "林溪" });
assert.deepEqual(comicRenameFields("星港 · 第2卷", "第2卷", ""), { title: "星港 · 第2卷", author: "" });
assert.deepEqual(comicRenameFields("星港", "books.example.com", ""), { title: "星港", author: "" });

// 自定义书名不一定包含卷号。已确认的导入标签和明确的标题卷号仍优先于原文件名。
function owned(title: string, id: string, book_volumes?: string[]) {
  const row = { book: { title, shelf: { id, title, custom_title: true, book_volumes } }, source: { id: "shelf" } } as Found;
  return groupEditions([row], "", null)[0].owned;
}
assert.deepEqual(owned("新书名", "旧书名 第41至48卷.cbz"), [{ start: 41, end: 48 }]);
assert.deepEqual(owned("新书名 第3卷", "旧书名 第2卷.cbz"), [{ start: 3, end: 3 }]);
assert.deepEqual(owned("新书名", "旧书名 第2卷.cbz", ["Vol.04"]), [{ start: 4, end: 4 }]);
assert.deepEqual(owned("新书名", "旧书名 2025.cbz"), []);
console.log("漫画书名和卷次检查通过");
