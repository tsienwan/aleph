import assert from "node:assert/strict";
import { comicNameParts, comicTitle } from "../src/comicTitle.ts";
import { bookCards, bookFile, bookGroup, indexBooks } from "../src/bookSeries.ts";
import type { Item } from "../src/api.ts";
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

// 书架上的一张卡始终指向一个实际文件。卷次从原文件、导入确认和手动改名里提取。
const entry = (id: string, more: Partial<Item> = {}): Item => ({
  id, title: comicTitle(id), dir: "/漫画", kind: "comic", subtitle: "", cover: "", progress: 0, ...more,
});
const cards = (items: Item[], latest: Item[] = []) => bookCards(items, latest, f => f.from + "–" + f.to);
const earlier = entry("云海航记 第三十三至四十卷.cbz", { finished: true, added: 12 });
const selected = entry(long, { title: "云海航记", book_author: "林溪", added: 5, progress: 0.2 });
const later = entry("短名.azw3", { title: "短名", book_title: "云海航记", book_volumes: ["49–56"], added: 9, progress: 0.5 });
const file = bookFile(selected)!;
const rows = [later, earlier, selected];
assert.deepEqual([file.title, file.unit, file.from, file.to], ["云海航记", "volume", 41, 48]);
assert.equal(bookGroup(file, []).files.length, 1);
assert.equal(bookGroup(file, [selected]).gaps.length, 0);
assert.equal(bookGroup(file, [later]).files.length, 1);
assert.equal(bookGroup(file, [later, { ...selected, added: 9 }]).files.length, 1);
const sequence = bookGroup(file, rows);
assert.deepEqual(sequence.files.map(f => f.item.id), [earlier.id, selected.id, later.id]);
assert.equal(sequence.next?.item.id, later.id);
assert.deepEqual(sequence.gaps, []);
assert.equal(cards(rows)[0].id, selected.id);
assert.equal(cards(rows, [later, selected])[0].id, later.id);
assert.equal(cards(rows, [selected, later])[0].progress, 0.2);
assert.equal(cards(rows)[0].added, 12);
const inventory = indexBooks(rows);
assert.equal(bookCards([selected], [selected], f => f.title, inventory)[0].shelfCount, 3);
assert.equal(bookCards([earlier, later], [selected], f => f.title, inventory)[0].id, later.id);
assert.equal(bookGroup(bookFile({ ...selected, title: "归途", custom_title: true })!, rows).files.length, 1);
assert.equal(bookGroup(bookFile({ ...selected, book_volumes: ["第30卷"] })!, rows).files.length, 1);
assert.equal(bookCards([selected], [selected], f => f.title, null)[0].shelfCount, undefined);
assert.equal(selected.added, 5);
assert.equal(rows[0].id, later.id);
const holes = bookGroup(bookFile(earlier)!, [later, earlier]);
assert.deepEqual(holes.gaps, [{ from: 41, to: 48 }]);
assert.equal(holes.next, undefined);
const overlap = bookGroup(file, [...rows, entry("云海航记 Vol.45-52.epub")]);
assert.equal(overlap.overlap, true);
assert.equal(overlap.next, undefined);
assert.equal(overlap.files.length, 4);
assert.equal(cards([earlier, selected, entry("云海航记 第1卷.cbz", { book_author: "另一位" })]).length, 3);
assert.equal(cards([selected, { ...earlier, dir: "/漫画库" }, { ...earlier, kind: "novel" }, { ...later, folder: true },
  entry("云海航记（珍藏版） 第2卷.zip"), entry("云海航记 第10话.cbz"), entry("云海航记 2025.cbz")]).length, 7);
assert.equal(cards([entry("星港 第1章.txt", { kind: "novel" }), entry("星港 Chapter 2.epub", { kind: "novel" })]).length, 1);
assert.equal(cards([entry("星港 第1卷 第1话.cbz"), entry("星港 第2卷 第2话.cbz")]).length, 2);
assert.equal(cards([entry("星港 第1话.cbz"), entry("星港 Ch.2.cbz")]).length, 1);
assert.equal(cards([entry("星港 第1话.cbz"), entry("旧名 Ch.2.cbz", { title: "星港", custom_title: true })]).length, 1);
assert.equal(bookFile(entry("星港 第1话.cbz", { title: "云海 第7话", custom_title: true }))?.from, 7);
assert.equal(bookFile(entry("星港 第1话.cbz", { book_volumes: ["第20话"] }))?.from, 20);
assert.equal(bookFile(entry("星港 第1话.cbz", { kind: "video" })), null);
for (const id of ["星港 2025.azw3", "星港 1-3.azw3", "星港 第10至1卷.cbz", "第3卷.cbz", "星港 Vol.0.epub"]) {
  assert.equal(bookFile(entry(id)), null, id);
}
console.log("漫画书名、卷次和跨文件续读检查通过");
