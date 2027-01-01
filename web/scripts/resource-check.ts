// 只读授权不能夹带目录。确认操作要针对用户刚看到的内容，过期、被处理或提交不明时都不能再确认。
import assert from "node:assert/strict";
import { bookSourceOrigin, bookWebsiteLink, canRenewBookCookie, settingsLink, websiteOrigin } from "../src/bookAddress.ts";
import { externalPage, groupEditions, missing, volumes, type Found } from "../src/pages/settings/bookEditions.ts";

assert.equal(settingsLink(" HTTPS://Books.Example.com:443/opds/ "), "https://books.example.com");
assert.equal(settingsLink("https://[2001:db8::1]:9443/opds"), "https://[2001:db8::1]:9443");
assert.equal(websiteOrigin(" HTTPS://Z-Library.Example:443/ "), "https://z-library.example");
assert.equal(websiteOrigin("https://books.example.com/opds"), "");
assert.equal(settingsLink("https://z-library.example/"), "");
assert.equal(settingsLink("https://www.z-lib.example:8443/opds"), "");
assert.equal(settingsLink("https://zlib.example.com"), "https://zlib.example.com");
assert.equal(bookSourceOrigin("https://www.z-lib.example:8443/opds"), "https://www.z-lib.example:8443");
assert.equal(bookSourceOrigin("https://books.example.com"), "");
assert.equal(bookSourceOrigin("invalid"), "");
assert.equal(settingsLink("https://books.example.com/shelf/atom.xml"), "https://books.example.com/shelf/atom.xml");
assert.equal(websiteOrigin("https://books.example.com/shelf/atom.xml"), "");
assert.equal(bookWebsiteLink("https://books.example.com/login"), "https://books.example.com/login");
assert.equal(bookWebsiteLink("https://books.example.com"), "https://books.example.com/");
for (const code of ["login", "required", "signin", "cookie"]) {
  assert.equal(canRenewBookCookie("book_form_" + code), true);
}
for (const code of ["challenge", "identity", "redirect", "forbidden", "connect", "missing", "response", "download"]) {
  assert.equal(canRenewBookCookie("book_form_" + code), false);
}
assert.equal(canRenewBookCookie(), false);
assert.equal(externalPage("javascript:alert(0)"), "");
assert.equal(externalPage("https://name@books.example.com/"), "");
for (const bad of ["0xc0000201", "192.0.2.01", "192.0.513", "example.com:", "example.com:0", "example.com/a/../feed", "example.com//abc", "example.com/%2e",
  "example.com?", "example.com/#", "example.com/opds?test", "a..example.com", "user@example.com",
  "[::]", "[::ffff:192.0.2.1]", "[ff02::1]", "[fe80::1]"]) {
  assert.equal(settingsLink("https://" + bad), "");
  assert.equal(bookWebsiteLink("https://" + bad), "");
  assert.equal(websiteOrigin("https://" + bad), "");
}
// 同名不同作者不混在一起。文件卷次来自明确的卷号，不把书名里的年份当作卷。
assert.deepEqual(volumes("云海航记（第6部：卷41~卷48）", true), { start: 41, end: 48 });
assert.deepEqual(volumes("云海航记第41卷至第48卷", true), { start: 41, end: 48 });
assert.equal(volumes("1984", true), null);
assert.equal(volumes("48–41"), null);
const found = (title: string, source: string, author = "") => ({
  book: { title, author, language: "zho", shelf: source === "shelf" ? { dir: "/Comics", id: title } : undefined },
  source: { id: source }, results: {},
} as Found);
const shelf = found("云海航记 第33–40卷", "shelf");
const nextVolume = found("云海航记（第6部：卷41~卷48）", "catalog", "林溪");
const grouped = groupEditions([shelf, nextVolume, nextVolume, found("云海航记 Vol. 41-48", "other", "林溪")], "zh", volumes("41–48"));
assert.equal(grouped.length, 1);
assert.equal(grouped[0].rows.length, 3);
assert.deepEqual(missing({ start: 32, end: 44 }, grouped[0].owned), [{ start: 32, end: 32 }, { start: 41, end: 44 }]);
assert.equal(groupEditions([nextVolume, found("云海航记 卷41", "other", "洛宁")], "", null).length, 2);
assert.equal(groupEditions([nextVolume], "en", null).length, 0);
import { folderChoices, folderGroups, grantInput, reviewState, toggleFolder } from "../src/resourceAccess.ts";
import { initialResourceQuery, linkedResource, matchResource, resourceChoices, resourceQuery } from "../src/pages/agent/resourceMatch.ts";
import { followNaming, followSeed, reviewFollowSeed, reviewGrantMatches } from "../src/pages/downloads/followNaming.ts";
import { videoTitle } from "../src/videoTitle.ts";

assert.deepEqual(videoTitle("星河 (2025)", 2025), { title: "星河", year: 2025, conflict: false });
assert.deepEqual(videoTitle("星河（2025） (2025)", 0), { title: "星河", year: 2025, conflict: false });
assert.deepEqual(videoTitle("1984", 1984), { title: "1984", year: 1984, conflict: false });
assert.equal(videoTitle("星河 (2023)", 2025).conflict, true);
assert.equal(videoTitle("星河（序）", 2025).title, "星河（序）");

// 搜索条件和保存时的标题分别传递，不能把资料年份变成资源必须匹配的年份。
const autoName = { save_title: "", save_year: 0, folder_style: "" };
const guess = { titles: ["星河原名"], kind: "series", season: 1 };
const preview = { state: "own", save: { kind: "series", title: "星河", year: 2025, folder_style: "title", scope: "ignored", id: "ignored" } };
assert.deepEqual(followSeed(guess, "资源", preview, true), { title: "星河原名", kind: "series", season: 1, year: undefined, save_title: "星河", save_year: 2025, folder_style: "title" });
for (const match of [{ remembered: true }, { existing: true }]) {
  const seed = followSeed({ ...guess, year: 2019 }, "资源", { ...match, save: { ...preview.save, year: 0, folder_style: "" } }, false);
  assert.equal(seed.year, 2019);
  assert.deepEqual(followNaming(seed), { ...autoName, save_title: "星河" });
}
assert.deepEqual(followNaming(followSeed(guess, "资源", { state: "rules", save: { ...preview.save, folder_style: "" } }, false)), autoName);
assert.deepEqual(followNaming(followSeed(guess, "资源", { ...preview, save: { ...preview.save, kind: "comic" } }, true)), autoName);
assert.deepEqual(followNaming({ save_year: 2020, folder_style: "year" }), autoName);

const draft = { name: "  星河 ", mode: "confirm", dirs: ["/视频"], limit: 3 };
assert.deepEqual(grantInput({ ...draft, mode: "search" }), { name: "星河", mode: "search", dirs: [], limit: 10 });
assert.deepEqual(grantInput({ ...draft, dirs: ["/视频", "/视频", "/图书"] }), { ...draft, name: "星河", dirs: ["/视频", "/图书"] });
for (const name of [" ", "啊".repeat(41)]) assert.equal(grantInput({ ...draft, name }), null);
assert.equal(grantInput({ ...draft, mode: "unknown" }), null);
for (const mode of ["confirm", "auto"]) {
  for (const limit of [0, 2.5, 21]) assert.equal(grantInput({ ...draft, mode, limit }), null);
  for (const dirs of [[], Array.from({ length: 21 }, (_, i) => "/" + i)]) assert.equal(grantInput({ ...draft, mode, dirs }), null);
}

// 只允许配置确实已勾选的完整路径。重名、无推荐或外部建议都不能扩大范围。
const dirs = ["/甲/电影", "/乙/电影", "/书/漫画"];
const preferred = { movie: dirs[1], series: "/未选", comic: dirs[2], novel: "" };
assert.deepEqual(grantInput({ ...draft, dirs, preferred }).preferred, { movie: dirs[1], comic: dirs[2] });
assert.deepEqual(grantInput({ ...draft, dirs, preferred, mode: "search" }), { name: "星河", mode: "search", dirs: [], limit: 10 });
assert.deepEqual(grantInput({ ...draft, preferred }).preferred, {});
assert.deepEqual(folderGroups({ video: dirs.slice(0, 2), comic: [dirs[2], dirs[1]] }, [...dirs, "/手选"]), {
  video: [dirs[0], dirs[1]], comic: [dirs[2]], novel: [], other: ["/手选"],
});
assert.deepEqual(folderChoices(dirs, dirs[1]), { top: dirs[1], paths: [dirs[1], dirs[0], dirs[2]] });
assert.deepEqual(folderChoices(dirs, "/未选"), { top: "", paths: dirs });
assert.deepEqual(folderChoices(dirs), { top: "", paths: dirs });
assert.deepEqual(toggleFolder(dirs, dirs[1]), [dirs[0], dirs[2]]);
const full = Array.from({ length: 20 }, (_, i) => "/" + i);
assert.equal(grantInput({ ...draft, dirs: full, limit: 20 }).dirs.length, 20);
assert.deepEqual(toggleFolder(full, "/手选"), full);
assert.deepEqual(toggleFolder([], "/手选"), ["/手选"]);

const req = { id: "1", state: "pending", grant_id: "2", source: "测试索引", folder: "/电影", filename: "星河.mkv", title: "星河", name: "小禾", expires: 99, similar: false, size: 1024 };
assert.equal(reviewState(req, { ...req }, 98), "pending");
const pending = { ...req, dst: dirs[0], dirs, recommended: dirs[2] };
assert.equal(reviewState(pending, structuredClone(pending), 98), "pending");
const named = { ...pending, naming: { save: { kind: "series", title: "星河", season: 1, episode: 2, id: "tv:1" }, poster: "/cover", child: "剧集", edited: true } };
// 审批快捷订阅用原资源搜索条件，授权根目录不能替换为手写子目录，也不夹带自动下载开关。
const original = { title: "星河原名", season: 3, scope: "original" };
const reviewCard = { ...named, naming: { ...named.naming, search: original, save: { ...preview.save, folder: "剧集" } } };
const seed = reviewFollowSeed(reviewCard);
assert.deepEqual(seed, { title: "星河原名", kind: "series", season: 3, year: undefined, dst: dirs[0],
  save_title: "星河", save_year: 2025, folder_style: "title", review: { grant: "2", scope: "original", dirs } });
const selected = { id: "2", scope: "original", dirs };
assert(reviewGrantMatches(seed.review, [{ ...selected, dirs: [...dirs].reverse() }]));
for (const change of [{ id: "3" }, { scope: "other" }, { dirs: dirs.slice(1) }]) {
  assert(!reviewGrantMatches(seed.review, [{ ...selected, ...change }]));
}
assert(!reviewGrantMatches({ ...seed.review, scope: "" }, [selected]));
assert.equal(reviewFollowSeed(named), null);
for (const change of [{ state: "uncertain" }, { dst: "/未授权" }, { naming: { ...reviewCard.naming, taken: true } },
  { naming: { ...reviewCard.naming, save: { ...reviewCard.naming.save, kind: "comic" } } }]) {
  assert.equal(reviewFollowSeed({ ...reviewCard, ...change }), null);
}
assert.equal(reviewState(named, structuredClone(named), 98), "pending");
assert.equal(reviewState(pending, named, 98), "stale");
assert.equal(reviewState(named, pending, 98), "stale");
for (const change of [{ search: original }, { taken: true }, { child: "其他" }, { poster: "/other" }, { edited: false }, { save: { ...named.naming.save, episode: 3 } }, { save: { ...named.naming.save, folder_style: "title" } }]) {
  assert.equal(reviewState(named, { ...named, naming: { ...named.naming, ...change } }, 98), "stale");
}
for (const change of [{ dst: dirs[1] }, { dirs: [...dirs, "/未选"] }, { dirs: [...dirs].reverse() }, { recommended: dirs[1] }, { id: "3" }]) {
  assert.equal(reviewState(pending, { ...pending, ...change }, 98), "stale");
}
assert.equal(reviewState(req, pending, 98), "stale");
assert.equal(reviewState(req, req, 99), "stale");
assert.equal(reviewState(req, undefined, 90), "stale");
for (const key of Object.keys(req)) assert.equal(reviewState(req, { ...req, [key]: null }, 90), "stale");
for (const state of ["uncertain", "submitting"]) {
  const sent = { ...req, state };
  assert.equal(reviewState(sent, sent, 100), state);
}
assert.equal(reviewState({ ...req, state: "unknown" }, { ...req, state: "unknown" }, 95), "stale");
console.log("✓ 助手授权、请求变更、过期与重复确认检查通过");

// 新窗口只有通过来源、窗口引用、协议版本和本轮目标的全部检查，才能触发一次签发。
const { assistantFaces, grantLabel, pairOrigin, pairResource, sameTarget, skillActions, skillRequest } = await import("../src/resourcePair.ts");
const { randomBytes } = await import("node:crypto");
const panel = "https://panel.example.com";
const target = { url: panel, host: "web-1", instance: "hermes-a", profile: "" };
for (const bad of ["http://panel.example.com", panel + "/wrong", panel + "?x=1", "https://u@panel.example.com"]) assert.equal(pairOrigin(bad), "");
for (const change of [{ url: "https://test.example.com" }, { host: "web-2" }, { instance: "hermes-b" }, { profile: "writer" }]) {
  assert.equal(sameTarget(target, { ...target, ...change }), false);
}
const direct = { ...target, kind: "plugin", endpoint: "https://media.example.com/agent-resources", identity: "writer" };
// 同一助手编号可重复出现在不同主机和实例。头像只用于展示，不改变授权目标。
const writer = { ...direct, host: "direct", instance: "verified", profile: "writer" };
const existing = [{ name: "Mira", target: writer }, { name: "mira 2", target: { ...writer, identity: "other" } }];
assert.equal(grantLabel(" mira ", existing), "mira 3");
assert.equal(grantLabel("小禾", existing), "小禾");
assert.equal(grantLabel("禾".repeat(41), existing), "禾".repeat(40));
assert.deepEqual(existing.filter((g) => sameTarget(g.target, writer)), [existing[0]]);
for (const patch of [{ instance: "other" }, { identity: "new" }, { endpoint: "https://other.example.com/agent-resources" }]) {
  assert.equal(existing.some((g) => sameTarget(g.target, { ...writer, ...patch })), false);
}
// 技能只对直连插件的确切目标开放。默认 Hermes 使用空编号，不能拿已授权或同名的其他实例代替。
const skillBot = { target: writer, online: true, name: "写作", skill: "available" };
const skillGroup = { id: writer.host, url: writer.url, kind: writer.kind, bots: [skillBot] };
assert.deepEqual(skillActions(skillGroup, skillBot), ["install"]);
assert.deepEqual(skillActions(skillGroup, { ...skillBot, target: { ...writer, profile: "" } }), ["install"]);
assert.deepEqual(skillActions(skillGroup, { ...skillBot, skill: "installed" }), ["remove"]);
assert.deepEqual(skillActions(skillGroup, { ...skillBot, skill: "disabled" }), ["install"]);
assert.deepEqual(skillActions(skillGroup, { ...skillBot, skill: "update" }), ["install", "remove"]);
const managedConflict = { ...skillBot, skill: "conflict", skill_latest: "1.10.0", skill_version: "1.10.0" };
for (const skill_version of ["1.10.0", "1.10.1", "1.11.0", "2.0.0", "999999999.0.0"]) {
  const bot = { ...managedConflict, skill_version };
  assert.deepEqual(skillActions(skillGroup, bot), ["remove"]);
  assert.deepEqual(skillRequest(bot, "remove"), {
    target: writer, action: "remove", expected_version: "1.10.0", installed_version: skill_version,
  });
}
for (const patch of [
  { skill_version: undefined }, { skill_latest: "" }, { skill_version: "1.9.0" }, { skill_latest: "1.10.1" },
  { skill_version: "v2.0.0" }, { skill_version: "1.10.0-rc.1" }, { skill_version: "1000000000.0.0" }, { skill_latest: "1.09.0" },
  { conflict: true }, { online: false }, { target: { ...writer, identity: "" } },
]) assert.deepEqual(skillActions(skillGroup, { ...managedConflict, ...patch }), []);
for (const patch of [{ skill: undefined }, { skill: "unknown" }, { skill: "conflict" }, { conflict: true }, { online: false }]) {
  assert.deepEqual(skillActions(skillGroup, { ...skillBot, ...patch }), []);
}
for (const patch of [{ id: "other" }, { url: "https://other.example.com" }, { kind: "dashboard" }, { problem: "endpoint" }]) {
  assert.deepEqual(skillActions({ ...skillGroup, ...patch }, skillBot), []);
}
for (const patch of [{ instance: "" }, { identity: "" }, { endpoint: "" }]) {
  assert.deepEqual(skillActions(skillGroup, { ...skillBot, target: { ...writer, ...patch } }), []);
}
// 未报告版本时不补猜版本。已安装的旧版本必须和目标版本一起带回。
assert.deepEqual(skillRequest(skillBot, "install"), { target: writer, action: "install" });
const offered = { ...skillBot, skill_latest: "1.0.0" };
assert.deepEqual(skillRequest(offered, "install"), {
  target: writer, action: "install", expected_version: "1.0.0", installed_version: "",
});
const upgrade = { ...offered, skill: "update", skill_version: "0.9.0" };
for (const action of ["install", "remove"]) {
  assert.deepEqual(skillRequest(upgrade, action), {
    target: writer, action, expected_version: "1.0.0", installed_version: "0.9.0",
  });
}
const { filterSkills, skillUsage } = await import("../src/skillCatalog.ts");
const installedSkill = { ...offered, skill: "installed", target: { ...writer, instance: "second" } };
const skillGroups = [
  { ...skillGroup, bots: [upgrade, { ...skillBot, skill: "conflict" }] },
  { ...skillGroup, bots: [{ ...upgrade }, installedSkill] },
  { ...skillGroup, problem: "unavailable", bots: [{ ...upgrade, target: { ...writer, instance: "third" } }] },
];
const counts = skillUsage(skillGroups, (b) => b.skill);
assert.equal(counts.installed, 2);
assert.equal(counts.update, true);
assert.deepEqual(counts.examples, [upgrade, installedSkill]);
assert.equal(skillUsage([{ ...skillGroup, bots: [{ ...upgrade, online: false }] }], (b) => b.skill).update, false);
const catalog = [
  { id: "find-files", title: "搜索", summary: "查资源", installed: 2, update: true },
  { id: "files", title: "文件", summary: "单独搜索", installed: 5, update: false },
  { id: "notes", title: "笔记", summary: "记录", installed: 0, update: false },
];
assert.deepEqual(filterSkills(catalog, "all", "  搜索  FIND "), [catalog[0]]);
assert.deepEqual(filterSkills(catalog, "installed", ""), catalog.slice(0, 2));
assert.deepEqual(filterSkills(catalog, "update", "FILES"), [catalog[0]]);
assert.deepEqual(filterSkills(catalog, "update", "记录"), []);
const card = { ...target, profile: writer.profile, name: "作者", online: true, face: "burst.amber" };
const directory = { url: panel, direct: { host: target.host, instance: target.instance, bridge: writer.instance },
  targets: [card, { ...card, host: "web-2", face: "ball.ink" }, { ...card, instance: "hermes-b", face: "drop.teal" }] };
const faceOf = assistantFaces(directory);
assert.equal(faceOf(writer), card.face);
assert.equal(faceOf(card), card.face);
assert.equal(faceOf(directory.targets[1]), "ball.ink");
assert.equal(faceOf(directory.targets[2]), "drop.teal");
assert.equal(faceOf({ ...card, url: "https://other.example.com" }), undefined);
assert.equal(assistantFaces({ ...directory, direct: undefined })(writer), undefined);
assert.equal(assistantFaces(null)(writer), undefined);
for (const change of [{ host: "other" }, { kind: "dashboard" }, { instance: "another" }, { profile: "" }]) {
  assert.equal(faceOf({ ...writer, ...change }), undefined);
}
assert.equal(sameTarget(writer, card), false);
assert.equal(sameTarget(direct, { ...direct }), true);
for (const field of ["url", "host", "instance", "profile", "kind", "identity", "endpoint"]) {
  assert.equal(sameTarget(direct, { ...direct, [field]: "elsewhere" }), false);
}
for (const stop of ["success", "cancel", "timeout", "closed", "abort"]) {
  let receive, tick, proof, complete, signal, sent = 0, issued = 0;
  const key = "aleph_res_" + randomBytes(32).toString("base64url");
  const popup = { closed: false, postMessage(m, origin) {
    assert.equal(origin, panel);
    assert.equal(m.key, key);
    sent++;
  } };
  globalThis.location = { origin: "https://library.example.com" };
  globalThis.window = {
    open(url) {
      assert(!url.includes(key));
      proof = new URL(url).hash.slice(1);
      return popup;
    },
    setInterval(h) { tick = h; return 1; },
    clearInterval() { tick = null; },
    addEventListener(type, h) { if (type === "message") receive = h; },
    removeEventListener(type, h) { if (type === "message" && h === receive) receive = null; },
  };
  const ctl = new AbortController();
  const result = pairResource(target, "search", (s) => {
    signal = s;
    issued++;
    return new Promise((resolve) => { complete = resolve; });
  }, ctl.signal);
  const msg = (type, extra = {}, event = {}) => receive?.({ origin: panel, source: popup, data: { v: 1, proof, type: "hostower.resources." + type, ...extra }, ...event });
  await msg("ready", {}, { source: {} });
  await msg("ready", {}, { origin: location.origin });
  await msg("ready", { proof: proof + "x" });
  await msg("ready", { v: 2 });
  assert.equal(issued, 0);
  if (stop === "cancel") await msg("result", { ok: false });
  else {
    const pending = msg("ready");
    await msg("ready");
    assert.equal(issued, 1);
    if (stop === "closed") { popup.closed = true; tick(); }
    if (stop === "timeout") await msg("result", { ok: false });
    if (stop === "abort") ctl.abort();
    complete(key);
    await pending;
    await msg("result", { ok: true });
    assert(signal.aborted);
  }
  assert.equal(await result, stop === "success");
  assert.equal(sent, stop === "success" ? 1 : 0);
  assert(!receive && !tick);
}
console.log("✓ 助手目标、来源、单次配对和迟到密钥检查通过");

// 会话里的助手回复不能当下载凭证。重新搜索时只用安全的标题，并且只接受唯一可核对的新结果。
{
  const name = "ubuntu-24.04.1-desktop-amd64.iso";
  const row = { rank: "1", name, size: "5.8 GB", source: "示例索引", seeds: "61", note: "未核实" };
  const item = { title: name, source: row.source, size: Math.round(5.81 * 1024 ** 3), seeders: 2, id: "fresh" };
  // 摘要没有作品名，不应一点击就把字幕组和集数交给索引。用户手动输入仍允许搜索。
  for (const summary of [
    "第 5 季 01–12 集 · SubsPlease 1080p", "第六季 01-26集 · Group 720p", "第４季 第01至12集", "第 2 季",
    "第 5 季 01–12 集 · SubsPlease · 1080p", "第 5 季 01–12 集 · [SubsPlease] (1080p)",
    "第 01–12 集 · 1080p", "01-12話", "Season 5 Episodes 1–12 · Group 1080p", "S05E01-E12", "EP12 · 720p",
  ]) {
    assert.deepEqual(initialResourceQuery(summary), { q: "", needsTitle: true });
    assert.equal(resourceQuery(summary), summary);
  }
  for (const title of [name, "星海 01–12 集", "S05E01-E12 Star Sea", "Season 5 of Star Sea", "S5 Pro", "", "星海 第 5 季 01–12 集 · Group 1080p", "第 5 季 星海", "第5季 01-12集 · 星海 1080p", "[Group] Star Ocean S5 (01 12) (1080p) [Batch]", "[Group] Star Ocean - Season 1 [1080p.HEVC.AAC] (Batch)"]) {
    assert.deepEqual(initialResourceQuery(title), { q: title, needsTitle: false });
  }
  assert.equal(resourceQuery("  " + name), name);
  assert.equal(resourceQuery("星海 第三季 (2026)"), "星海 第三季 (2026)");
  assert.equal(resourceQuery("星".repeat(100)), "星".repeat(100));
  for (const q of ["", "星".repeat(101), "A\nB", "a\u202eb", "foo\u200bbar", "https://example.com", "magnet:?xt=urn",
    "index.example", "example。com", "test@example.com", "user＠example", "192.0.2.4", "secret key", "API-key",
    "api%2Fkey", "files.internal", "123.4567.8901", "123_4567_8901", "凭据 token", "密钥", "0000 0000 0000", "a".repeat(16), "/目录/文件", "x\\y"]) {
    assert.equal(resourceQuery(q), "");
    assert.deepEqual(initialResourceQuery(q), { q: "", needsTitle: false });
  }
  assert.equal(matchResource(row, [item]), item);
  // 搜索框按短词重搜，原始标题仍要完整对上。竖线是助手写 Markdown 表格时替换的。
  const long = "[Group] Star Ocean (2022-2023) (Season 1 + 2 + Movie) [BDRip] [1080p Dual Audio HEVC 10 bits DDP] (Batch)";
  const dual = "[Group] STAR×OCEAN S03 v2 (Batch) [WEBRip 1080p AV1 Opus] (Dual Audio, Multi Subs, VF, VOSTFR) ｜ Star Ocean Season S3";
  const bare = "[Group] Star Ocean S01 Complete 2160p BluRay Remux HEVC TrueHD Atmos DTS-HD MA 5.1 Dual Audio English Japanese Multi Subs HDR10";
  const bilingual = "[Group][Eiga Star Ocean Super! Adventures of the Little Divers/星海2025剧场版：深海！追寻星光的少年们][1080P][BDRip][HEVC-10bit][简繁外挂][FLAC][MKV](映画 星の海)";
  const first = { ...item, ref: "R1234567890abcdef", aliases: ["R234567890abcdef0"] };
  const second = { ...item, ref: "R34567890abcdef01" };
  assert.equal(linkedResource(first.ref, [second, first]), first);
  assert.equal(linkedResource(first.aliases[0], [second, first]), first);
  assert.equal(linkedResource(first.ref, [second]), null);
  assert.equal(linkedResource(first.ref, [first, { ...second, ref: first.ref }]), null);
  assert.equal(linkedResource("", [first, second]), null);
  const tagged = { ...row, ref: first.ref };
  assert.deepEqual(resourceChoices(tagged, [second]), []);
  assert.deepEqual(resourceChoices(tagged, [first, second]), [first]);
  assert.deepEqual(resourceChoices({ ...tagged, ref: "" }, [first, second]), []);
  assert.deepEqual(resourceChoices(tagged, [first, { ...second, ref: first.ref }]), []);
  for (const bad of ["文件/目录", "Star Ocean/星海/文件", "Star Ocean/星海 密钥", "Star Ocean/星海 https://example.com", "Star Ocean/星海?x=1"]) {
    assert.equal(initialResourceQuery("[Group][" + bad + "][1080P][BDRip]").q, "");
  }
  assert.equal(initialResourceQuery(bilingual + " https://example.com").q, "");
  assert.equal(initialResourceQuery("[Group][星海][1080P]").q, "星海");
  assert.equal(initialResourceQuery("[Group][1080p][HEVC] Star Ocean").q, "[Group][1080p][HEVC] Star Ocean");
  for (const [name, q] of [
    [bilingual, "Eiga Star Ocean Super! Adventures of the Little Divers"],
    ["[Group][Star Ocean/星海剧场版：深海][1080P]", "Star Ocean"],
    ["［Group］［星海剧场版：深海／Star Ocean］［1080p］", "星海剧场版"],
    [long, "Star Ocean"], [dual, "STAR×OCEAN S03 v2"], ["Star Ocean ｜ 星海", "Star Ocean"],
    [long.replace("[Group]", "【字幕组】"), "Star Ocean"], [bare, "Star Ocean S01 Complete"],
    [bare.replace("[Group]", "［发布组］"), "Star Ocean S01 Complete"],
    ["[Group] Star Ocean (Xing Hai) v2 ｜ Seasons 01-05 + Specials ｜ 1080p & 2160p", "Star Ocean"],
    ["[Group][1080p] Star Ocean Movie - The Two Moons / 星海剧场版 双月之夜 / Xing Hai Movie: Shuang Yue Zhi Ye", "Star Ocean Movie - The Two Moons"],
    ["星海 ＆ 远航 ／ Star Ocean", "星海 远航"], ["Star Ocean: New Worlds", "Star Ocean"],
  ]) {
    const raw = { ...item, title: name.replaceAll("｜", "|") };
    const original = { ...row, name };
    assert.equal(resourceQuery(name), "");
    assert.deepEqual(initialResourceQuery(name), { q, needsTitle: false });
    assert.equal(matchResource(original, [raw]), raw);
    assert.equal(matchResource(original, [{ ...raw, title: q }]), null);
    assert.equal(matchResource(original, [raw, { ...raw, id: "other", title: name }]), null);
    assert.equal(matchResource(original, [{ ...raw, source: "另一来源" }]), null);
  }
  for (const suffix of [
    " https://example.com", " ｜ 密钥", " ｜ 192.0.2.1", " a@b", " ｜ 0123456789abcdef", "星".repeat(300), "｜".repeat(300),
    " / magnet: urn", " / https: //example.com", " / ＨＴＴＰＳ： ／／example.com", " / C: / folder", " / 文件/目录",
    " & token: value", " / API-key: private", " / user@example.com", " & q=private", " / 文字\u202e", " / file: local",
  ]) {
    assert.equal(initialResourceQuery(long + suffix).q, "");
    assert.equal(matchResource({ ...row, name: long + suffix }, [{ ...item, title: long + suffix }]), null);
  }
  assert.equal(matchResource({ ...row, size: "5,8 GiB" }, [item]), item);
  const small = { ...item, size: 1.5 * 1024 ** 2 };
  for (const size of ["1,500 MB", "1.500 MB"]) {
    assert.equal(matchResource({ ...row, size }, [small, { ...item, size: 1500 * 1024 ** 2 }]), null);
  }
  assert.equal(matchResource(row, []), null);
  assert.equal(matchResource(row, [item, { ...item, id: "different", size: item.size + 1, seeders: 61 }]), null);
  for (const changed of [{ title: name.toUpperCase() }, { title: "ubuntu.iso" }, { source: "另一来源" }, { source: "" },
    { size: 0 }, { size: 5_800_000_000 }, { size: -1 }, { size: 6 * 1024 ** 3 }]) {
    assert.equal(matchResource(row, [{ ...item, ...changed }]), null);
  }
  for (const size of ["", "—", "5.8", "6 GB", "5.8 MB", "约 5.8 GB"]) assert.equal(matchResource({ ...row, size }, [item]), null);
  for (const source of ["", "—", "来源不明", "unknown", "示例…"]) {
    assert.equal(matchResource({ ...row, source }, [{ ...item, source }]), null);
  }
  for (const title of ["https://example.com", "foo…", "a".repeat(16)]) {
    assert.equal(matchResource({ ...row, name: title }, [{ ...item, title }]), null);
  }
}
// 推荐表第 2 行在这轮的原始结果中排第 1，连续空格在网页上看不出区别。
{
  const row = { rank: "2", name: "Ocean Voyage 2026 1080p BD", seeds: "144", size: "1.5 GB", source: "示例站" };
  const hit = { title: "Ocean  Voyage 2026 1080p BD", size: 1.5 * 1024 ** 3, source: row.source, card: "first" };
  const other = { ...hit, title: "Ocean Voyage 2026 720p", card: "second" };
  const peer = { ...hit, card: "third", title: row.name };
  assert.equal(matchResource(row, [hit, other]), hit);
  assert.equal(matchResource(row, [hit, other, peer]), null);
  assert.deepEqual(resourceChoices(row, [hit, other, peer]), [hit, peer]);
  const incomplete = { ...row, name: "Ocean Voyage" };
  const raw = [{ ...other, source: "另一来源" }, hit];
  assert.equal(matchResource(incomplete, raw), null);
  assert.deepEqual(resourceChoices(incomplete, raw), [hit, raw[0]]);
  assert.equal(raw[0].card, "second");
  assert.deepEqual(resourceChoices(row, []), []);
}
console.log("✓ 会话资源行匹配、歧义核对和手动下载隐私筛选检查通过");

// 技能只接受一份完整、独立的草稿。多余字段和不可见的依赖都应保留原文，不能静默删掉。
{
  const { credentialIds, skillCommand, visibleServices } = await import("../src/skillCredentials.ts");
  const { parseSkillProposal } = await import("../src/skillProposal.ts");
  assert.equal(skillCommand("/skill"), "");
  assert.equal(skillCommand(" /skill 整理笔记\n保留出处 "), "整理笔记\n保留出处");
  for (const text of ["/skills", "/skill/draft", "说明 /skill", "`/skill`"]) assert.equal(skillCommand(text), null);
  const skill = { name: "图书整理", description: "按主题列出书目", instructions: '保留“标题”。\n\t列出 "作者" 和年份。', requires: ["books", "lumibox"] };
  const fenced = (text: string) => "```aleph-skill\n" + text + "\n```";
  const block = (patch = {}) => fenced(JSON.stringify({ ...skill, ...patch }));
  const parse = (text: string) => parseSkillProposal(text, credentialIds);
  assert.deepEqual(parse(" \n" + block().replaceAll("\n", "\r\n") + "\n "), skill);
  assert.deepEqual(parse(block({ requires: [] })), { ...skill, requires: [] });
  assert.deepEqual(parse(block({ requires: credentialIds }))?.requires, credentialIds);
  assert.equal(parseSkillProposal(block({ requires: ["books", "hostower"] }), visibleServices(false)), undefined);
  const limits = { name: "📚".repeat(48), description: "介".repeat(180), instructions: "文".repeat(8000) };
  assert.deepEqual(parse(block(limits)), { ...skill, ...limits });
  for (const [key, value] of Object.entries(limits)) {
    for (const invalid of [value + "字", "", "  ", null, true, 8, "甲\u0000乙", "甲\u202e乙", "甲\ud800乙"]) {
      assert.equal(parse(block({ [key]: invalid })), undefined);
    }
  }
  for (const requires of [undefined, null, {}, "books", ["books", "books"], ["unknown"], ["BOOKS"], ["toString"], [null], [{}]]) {
    assert.equal(parse(block({ requires })), undefined);
  }
  for (const text of ["甲\u2028乙", "甲\u2029乙"]) {
    assert.equal(parse(block({ name: text })), undefined);
    assert.equal(parse(block({ description: text })), undefined);
    assert.equal(parse(block({ instructions: text }))?.instructions, text);
  }
  for (const invalid of [
    fenced("null"), fenced("{}"), fenced("[]"), fenced("{"), fenced(JSON.stringify(skill) + "{}"),
    block({ name: "两\n行" }), block({ description: "带\t制表" }), block({ id: "other" }), block({ revision: "" }),
    block({ auto: true }), block({ requires: [], commands: [] }), block({ instructions: undefined }),
    block().replace("{", '{"requires":[],'),
    block().replace("{", '{"\\u006eame":false,'),
    block().slice(0, -1), "说明\n" + block(), block() + "\n说明", block() + "\n" + block(),
    block().replace("aleph-skill", "json"), block().replace("aleph-skill\n", "aleph-skill "),
    block().replaceAll("```", "~~~"), block().replaceAll("```", "````"),
  ]) assert.equal(parse(invalid), undefined);
}
console.log("✓ 会话技能草稿的格式、长度和所需服务检查通过");

{
  const { platformOf, videoPlatform, platformClass, isCustomPlatform, plainText } = await import("../src/draftPlatforms.ts");
  const { creatorPlatforms, creatorSites, hasCreatorPage } = await import("../src/creatorSites.ts");
  assert.equal(hasCreatorPage("other"), false);
  assert.equal(hasCreatorPage("post:周刊"), false);
  assert.equal(hasCreatorPage("video:示例"), false);
  for (const platform of creatorPlatforms) {
    const { home, compose } = creatorSites[platform];
    for (const page of [new URL(home), new URL(compose)]) {
      assert.equal(page.protocol, "https:");
      assert.equal(page.origin, new URL(home).origin);
      assert.equal(page.username + page.password + page.search + page.hash, "");
    }
    const d = { platform, title: "沿河漫步", body: "从花市出发", tags: ["周末", "散步"], images: ["https://example.com/picture.jpg"] };
    assert.equal(plainText(d), "沿河漫步\n\n从花市出发\n\n#周末 #散步");
    assert.equal(plainText(d, "caption"), platform === "xiaohongshu" ? plainText(d) : "沿河漫步\n\n#周末 #散步");
    if (videoPlatform(platform)) assert.equal(plainText({ ...d, title: "", tags: [] }, "caption"), "");
  }
  const { inputProblem, finalBlock, stageReply } = await import("../src/pages/drafts/stages.ts");
  assert.equal(platformOf("TikTok"), "tiktok");
  assert.equal(platformOf("抖音"), "douyin");
  assert.equal(platformOf("抖音 / TikTok"), "other");
  for (const value of ["哔哩哔哩", "B站", "bilibili"]) assert.equal(platformOf(value), "bilibili");
  for (const value of ["post:周刊", "video:City Walk"]) {
    assert.ok(isCustomPlatform(value));
    assert.equal(platformOf(value), value);
    assert.equal(videoPlatform(value), value.startsWith("video:"));
    assert.equal(platformClass(value), "other");
  }
  for (const value of ["video:", "post: 周刊", "post:周刊 ", "video:示例\u202e", "video:https://example.com", "video:" + "字".repeat(33)]) {
    assert.equal(isCustomPlatform(value), false);
  }
  assert.equal(inputProblem("  "), "empty");
  assert.equal(inputProblem("🌻".repeat(6000)), null);
  assert.equal(inputProblem("🌻".repeat(6001)), "long");
  const body = "平台: TikTok\n---\n开场";
  const block = "```draft\n" + body + "\n```";
  assert.equal(finalBlock(block), body);
  for (const invalid of [body, "```draft\n开场\n```", block + "\n" + block, block + "\n解释"]) assert.equal(finalBlock(invalid), null);
  const sent = { chat: "chat", id: "request", run: "run" };
  const question = { role: "user", id: sent.id };
  const answer = { role: "assistant", state: "completed", text: "回答", run: sent.run };
  const view = { chat: { id: sent.chat, messages: [question, answer] } };
  assert.deepEqual(stageReply(view, sent), { text: "回答" });
  assert.equal(stageReply({ ...view, run: "run" }, sent), "waiting");
  assert.equal(stageReply({ ...view, run: "other" }, sent), "changed");
  for (const edit of [{ id: "other" }, { run: "" }, { chat: "other" }]) assert.equal(stageReply(view, { ...sent, ...edit }), "changed");
  for (const messages of [[question, answer, question], [question, { ...answer, run: "" }], [question, { ...answer, proactive: true }]]) {
    assert.equal(stageReply({ chat: { ...view.chat, messages } }, sent), "changed");
  }
  assert.equal(stageReply({ chat: { ...view.chat, messages: [question, { ...answer, state: "cancelled" }] } }, sent), "failed");
}
console.log("✓ 分工制作平台、成稿与交接身份检查通过");

{
  const { selectChatSkill } = await import("../src/taskSkills.ts");
  const { proposedTeam, fromRequest } = await import("../src/pages/drafts/stages.ts");
  const id = (text: string) => selectChatSkill(text, { name: "小海" })?.id;
  for (const [text, expected] of [
    ["小海，写一篇小红书笔记，介绍露营，别发布", "create-xiaohongshu"],
    ["可以帮我写篇小红书图文吗？", "create-xiaohongshu"],
    ["帮我做个抖音，30 秒说清楚这个功能", "create-douyin"],
    ["把它改成B站视频脚本", "create-bilibili"],
    ["Write a TikTok video script for a weekend walk", "create-tiktok"],
    ["请分工制作露营图文", "aleph-production"],
    ["把这份内容发布到多个平台", "aleph-production"],
    ["请分别为小红书和抖音制作创意文案", "aleph-production"],
    ["按上述素材出三版", "aleph-production"],
    ["基于上文分别做小红书和抖音的文案", "aleph-production"],
    ["写抖音、TikTok 的脚本", "aleph-production"],
    ["把周末城市漫步做成小红书、抖音和B站三个版本", "aleph-production"],
    ["参考抖音和B站，帮我写一篇小红书笔记", "create-xiaohongshu"],
    ["请把这篇小红书笔记改成抖音视频脚本", "create-douyin"],
    ["分工做一份哔哩哔哩视频脚本", "aleph-production"],
    ["帮我从书架找漫画《星空》", "ebook-library"],
    ["给我做一个技能：从会议记录整理待办", "aleph-skill-creator"],
    ["帮我做一个能写小红书文案的技能", "aleph-skill-creator"],
    ["/skill 今日阅读笔记", "aleph-skill-creator"],
    ["使用「读书周报」技能，整理下面的内容", "custom"],
    ["使用技能“文案”写小红书笔记", "custom"],
  ]) {
    assert.equal(id(text), expected, text);
    assert.equal(selectChatSkill(text, { group: true }), undefined);
  }
  for (const text of [
    "不需要写小红书笔记", "分工制作一个应用程序", "分析抖音脚本怎么写", "昨天我写了一篇小红书", "这本小说怎么样？",
    "写抖音还是TikTok 的脚本", "请把“写一篇小红书笔记”翻译成英语", "怎样用「周报」技能？",
    "使用「读书周报」技能会不会扣费？", "昨天有人在抖音写了什么", "整理一下这段材料\n写篇小红书图文",
    "「分工制作小红书图文」", "总结下面的文案，帮我写一篇小红书", "继续", "只讨论怎么写小红书", "不要发布到多个平台", "别把这份内容做成抖音和小红书文案", "上述素材出三版合适吗？", "参考这些方案给个建议",
    "Please explain how to make a TikTok video", "我刚刚做了个抖音视频", "如何制作技能？",
  ]) assert.equal(id(text), undefined, text);
  assert.equal(selectChatSkill("分工制作一份抖音脚本", { files: true }), undefined);
  assert.equal(selectChatSkill("请搜索漫画《星空》", { files: true }), undefined);
  const direct = selectChatSkill("小海，帮我从 Z-Library 搜索漫画《云海航记》卷41~卷48，优先 AZW3", { name: "小海" });
  assert.ok(direct?.id === "ebook-library");
  assert.deepEqual([direct.lookup.book.volume, direct.lookup.book.format, direct.lookup.sourceName], ["41-48", "AZW3", "Z-Library"]);
  const one = { id: "one", instance: "Hermes", profile: "sea", name: "小海" };
  const second = { ...one, id: "two", profile: "sky" };
  const lead = { kind: "hermes", profile: "sea" };
  assert.deepEqual(proposedTeam([one], lead), { ids: Array(5).fill("one"), same: true });
  assert.equal(proposedTeam([one]).same, false);
  assert.equal(proposedTeam([second], lead).same, false);
  assert.deepEqual(proposedTeam([second, one], lead), { ids: ["one","one","two","two","one"], same: false });
  assert.equal(fromRequest({ brief: "分工制作一个视频脚本" }).platforms.length, 0);
  const prompt = "请分工制作周末城市漫步的小红书图文和抖音视频脚本。";
  assert.deepEqual(selectChatSkill(prompt, { files: true, images: true }), { id: "aleph-production", platforms: ["xiaohongshu", "douyin"] });
  assert.equal(selectChatSkill(prompt, { files: true }), undefined);
}
console.log("✓ 单聊技能匹配、普通对话和分工目标检查通过");

{
  const { activePlatform, assignStep, finishedSteps, fromRequest, nextPlatform, recordResult, redoFrom, resultsOf, retryStep, teamFor, totalSteps, turnBody } =
    await import("../src/pages/drafts/stages.ts");
  let p = fromRequest({ brief: "周末漫步", platforms: ["xiaohongshu", "douyin"], images: [{id: "art"}] });
  p.notes = { xiaohongshu: "四张图", douyin: "十秒" };
  p.assigned = ["plan", "design", "adapt", "review", "final"];
  p = assignStep(p, 3, "photo-reviewer");
  p = assignStep({ ...p, selected: "douyin" }, 2, "video-designer");
  p = assignStep(p, 0, "planner");
  p.selected = "xiaohongshu";
  assert.deepEqual(teamFor(p), ["planner", "design", "adapt", "photo-reviewer", "final"]);
  assert.deepEqual(teamFor(p,"douyin"), ["planner", "design", "video-designer", "review", "final"]);
  for (let i = 0; i < 8; i++) {
    const body = turnBody(p, "request_" + i);
    assert.equal(body.agent, ["planner","design","adapt","photo-reviewer","final","video-designer","review","final"][i]);
    assert.deepEqual(body.images, i === 0 ? ["art"] : undefined);
    assert.equal(body.notes, i < 2 ? undefined : i < 5 ? "四张图" : "十秒");
    assert.equal(body.stage, ["concept", "design", "adapt", "review", "final", "adapt", "review", "final"][i]);
    const sources = i < 5 ? [0,1,2,3].slice(0, i) : [0,1,5,6].slice(0, i-3);
    assert.deepEqual(body.inputs, sources.map(j => "text_" + j));
    assert.deepEqual(body.sources, sources.map(j => "chat_" + j));
    p = recordResult(p, { chat: "chat_" + i, text: "text_" + i, agent: body.agent });
    if (i === 4) {
      assert.equal(nextPlatform({...p, skipped:["douyin"]}), undefined);
      p.selected = nextPlatform(p);
      assert.equal(activePlatform(p), "douyin");
    }
  }
  assert.equal(nextPlatform(p), undefined);
  assert.equal(finishedSteps(p), totalSteps(p));
  const redo = redoFrom(p, 2);
  assert.equal(finishedSteps(redo), 5);
  assert.equal(turnBody(redo, "retry").replaces, "chat_5");
  const retry = retryStep(redo, "chat_failure");
  assert.equal(turnBody(retry, "retry").replaces, "chat_failure");
  const revised = recordResult(retry, {chat:"chat_new", agent:"one", text:"updated"});
  assert.equal(turnBody(revised, "review").replaces, undefined);
  assert.equal(turnBody(redoFrom(p, 1), "design").replaces, "chat_1");
  assert.equal(turnBody(redoFrom(p, 0), "concept").replaces, undefined);
  assert.deepEqual(resultsOf(redo, "xiaohongshu"), resultsOf(p, "xiaohongshu"));
  assert.deepEqual(resultsOf(redo), p.shared);
  assert.equal(finishedSteps(redoFrom(redo, 1)), 1);
  assert.equal(totalSteps(fromRequest({brief:"", platforms:["post:周刊"]})), 5);
}
console.log("✓ 多平台只共用选题和设计，独立交接与重做检查通过");

// 素材的项目名、平台目录和文件名必须是单独的路径段。
{
  const { safePart, existingName, nextName, accountFolder, resourceKind } = await import("../src/pages/drafts/archiveNames.ts");
  assert.equal(safePart(" ../../ "), "");
  assert.equal(safePart(". 旅/行\\计划:\n. "), "旅 行 计划");
  assert.equal(safePart("con.txt"), "_con.txt");
  assert.equal(safePart("故事🌅", 8), "故事");
  assert.equal(safePart("e\u0301"), "é");
  assert.equal(safePart("图\u202e片"), "图 片");
  const names = new Set(["sea.jpg"]);
  assert.equal(existingName("Café", ["Cafe\u0301", "另一份"]), "Cafe\u0301");
  assert.equal(existingName("Sea", ["sea", "SEA"]), null);
  assert.equal(existingName("Sea", ["Seas"]), undefined);
  assert.equal(nextName("Sea.JPG", names), "Sea (2).JPG");
  assert.equal(nextName("sea.jpg", names), "sea (3).jpg");
  assert.equal(nextName(".../../.jpg", names), "file.jpg");
  assert.equal(accountFolder("旅行号", "acct_a"), "旅行号");
  assert.notEqual(accountFolder("甲/乙", "acct_a"), accountFolder("甲 乙", "acct_b"));
  assert.equal(resourceKind("", "风景.WEBP"), "image");
  assert.equal(resourceKind("video/quicktime", "剪辑"), "video");
  assert.equal(resourceKind("", "旁白.m4a"), "audio");
  assert.equal(resourceKind("", "配文.srt"), "document");
  assert.equal(resourceKind("", "源文件.psd"), "other");
  console.log("✓ 归档目录、文件重名、账号区分与素材分类");
}

// 账号连接和后台请求共用一次身份验证，不能让切换前的操作继续或关闭新弹窗。
{
  const { verificationQueue } = await import("../src/verification.ts");
  const views = [];
  const queue = verificationQueue((v) => views.push(v));
  const first = new AbortController(), second = new AbortController();
  const disconnected = queue.ask(true, first.signal);
  const connected = queue.ask(true, second.signal);
  first.abort();
  assert.equal(await disconnected, false);
  assert.equal(views.length, 1);
  const prompt = views[0];
  assert.equal(prompt.passkey, true);
  prompt.finish(true);
  assert.equal(await connected, true);
  assert.equal(views.at(-1), null);

  const pending = queue.ask(false, second.signal);
  prompt.finish(true);
  assert.equal(views.at(-1).passkey, false);
  second.abort();
  assert.equal(await pending, false);
  assert.equal(views.at(-1), null);
  assert.equal(await queue.ask(true, second.signal), false);
  assert.equal(views.length, 4);
  const saving = queue.ask(true), binding = queue.ask(true);
  queue.cancel();
  assert.deepEqual(await Promise.all([saving, binding]), [false, false]);
  assert.equal(views.length, 6);
}

// 登录画面和定时查看共用一个页面。故意让上一次查看比点击回得还慢。
{
  const { creatorMonitor, creatorTouch, loginPanel, loginField, dialHit, dialToggle, dialWheel, inMenu, verificationCenter, panVerification } = await import("../src/pages/drafts/creatorMonitor.ts");
  let scheduled: (() => void) | undefined;
  globalThis.window = {
    setTimeout(fn) { scheduled = fn; return 1; },
    clearTimeout() { scheduled = undefined; },
  };
  const actions = [], states = [];
  const requests = [];
  const monitor = creatorMonitor((step, signal) => {
    actions.push(typeof step === "object" ? "touch" : step);
    return new Promise((resolve, reject) => requests.push({ signal, resolve, reject }));
  }, (r) => states.push(r));
  const tick = () => {
    assert.ok(scheduled);
    scheduled();
    return requests.at(-1);
  };
  const point = { x: 0.5, y: 0.4, to_x: 0.5, to_y: 0.4 };
  const panel = { x: 754 / 1120, y: 223 / 800, w: 320 / 1120, h: 374 / 800 };
  const focus = loginPanel(panel);
  assert.ok(Math.abs(Number(focus.box.aspectRatio) - 320 / 374) < 1e-6);
  assert.equal(focus.image.width, "350%");
  for (const invalid of [{ x: -0.01 }, { w: 0 }, { y: NaN }, { h: 1 }, { h: 0.23 }, { x: 0.9 }]) {
    assert.equal(loginPanel({ ...panel, ...invalid }), undefined);
  }
  const size = { width: 350, height: 250 };
  const drift = { x: 0.51, y: 0.41 };
  assert.deepEqual(creatorTouch(point, drift, size, "touch"), point);
  assert.deepEqual(creatorTouch(point, { x: 0.503, y: 0.404 }, size, "mouse"), point);
  assert.equal(creatorTouch(point, drift, size, "mouse").to_y, drift.y);
  assert.equal(creatorTouch(point, { x: 0.7, y: 0.4 }, size, "touch").to_x, 0.7);
  monitor.start("open");
  await requests[0].resolve({ state: "login", screen: "phone" });
  const old = tick();
  monitor.touch(point);
  monitor.touch(point);
  assert.ok(old.signal.aborted);
  await requests.at(-1).resolve({ state: "loading" });
  await tick().resolve({ state: "identity" });
  assert.deepEqual(states.at(-1), { state: "refreshing" });
  await tick().resolve({ state: "login", screen: "qr" });
  await old.resolve({ state: "login", screen: "phone" });
  assert.equal(states.at(-1).screen, "qr");
  assert.deepEqual(actions, ["open", "probe", "touch", "probe", "probe"]);

  // 点击后断网不能重放点击，只能重读画面。登录成功后旧图不再可操作。
  monitor.touch(point);
  await requests.at(-1).reject(Object.assign(new Error(), { code: "network" }));
  assert.deepEqual(states.at(-1), { state: "refreshing" });
  // 未知页面不能显示或操作，到限后保留位置，手动刷新也只读当前页。
  for (let i = 0; i < 16; i++) await tick().resolve({ state: "identity" });
  assert.deepEqual(states.at(-1), { state: "unrecognized" });
  assert.equal(scheduled, undefined);
  monitor.touch(point);
  monitor.start("probe");
  assert.equal(actions.at(-1), "probe");
  await requests.at(-1).resolve({ state: "loading" });
  assert.deepEqual(states.at(-1), { state: "refreshing" });
  await tick().resolve({ state: "verify", screen: "challenge" });
  await tick().resolve({ state: "account", account: "青山" });
  monitor.touch(point);
  assert.equal(scheduled, undefined);
  assert.deepEqual(actions.filter((a) => a !== "probe"), ["open", "touch", "touch"]);
  // 点击时授权过期，验证后只能刷新，不能再向新画面发送旧坐标。
  monitor.start("probe");
  await requests.at(-1).resolve({ state: "login", screen: "phone" });
  monitor.touch(point);
  await requests.at(-1).reject(Object.assign(new Error(), { code: "need_verify" }));
  assert.deepEqual(actions.slice(-2), ["touch", "probe"]);
  await requests.at(-1).resolve({ state: "account", account: "青山" });
  // 本地扩展在核验阶段不提供画面，也不能把弹窗里的账号交给关联流程。
  monitor.start("probe");
  await requests.at(-1).resolve({ state: "verify", account: "待核验的昵称" });
  assert.deepEqual(states.at(-1), { state: "verify" });
  await tick().resolve({ state: "account", account: "青山" });
  assert.equal(monitor.signal.aborted, false);
  monitor.start("probe");
  monitor.stop();
  assert.equal(monitor.signal.aborted, true);
  await requests.at(-1).resolve({ state: "login", screen: "other" });
  assert.deepEqual(states.at(-1), { state: "account", account: "青山" });
  assert.equal(scheduled, undefined);
  // 真实错误页要立刻停轮询，旧图和取景信息都不能留，只有本人明确选择才可重新导航。
  const remote = creatorMonitor((step) => {
    actions.push(typeof step === "object" ? "touch" : step);
    return new Promise((resolve, reject) => requests.push({ resolve, reject }));
  }, (r) => states.push(r), true);
  remote.start("open");
  await requests.at(-1).resolve({ state: "login", panel, screen: "phone" });
  remote.touch(point);
  assert.deepEqual(states.at(-1), { state: "refreshing", panel });
  await requests.at(-1).resolve({ state: "loading" });
  await tick().resolve({ state: "login_error" });
  assert.equal(states.at(-1).state, "login_error");
  assert.equal(states.at(-1).screen, undefined);
  assert.equal(states.at(-1).panel, undefined);
  remote.touch(point);
  assert.equal(scheduled, undefined);
  assert.deepEqual(actions.slice(-3), ["open", "touch", "probe"]);
  remote.start("open");
  await requests.at(-1).resolve({ state: "outside" });
  await tick().resolve({ state: "login", panel, screen: "qr" });
  assert.equal(states.at(-1).screen, "qr");
  await tick().resolve({ state: "verify", panel, screen: "verification" });
  assert.equal(states.at(-1).panel, undefined);
  // 扫码后的身份核验覆盖登录两栏。只保留核验自己的取景和高清画面，绝不沿用输入热区。
  const challenge = { x: 380 / 1120, y: 160 / 800, w: 360 / 1120, h: 480 / 800 };
  await tick().resolve({ state: "verify", panel, challenge, qr: panel, qr_detail: "old", screen: "check", detail: "methods",
    keyboard: true, phone: { ...panel, id: "a".repeat(32) }, account: "待核验的昵称" });
  assert.deepEqual(states.at(-1), { state: "verify", screen: "check", panel: challenge, detail: "methods" });
  await tick().resolve({ state: "verify", challenge: { ...challenge, x: 1 }, screen: "all", detail: "old" });
  assert.deepEqual(states.at(-1), { state: "verify", screen: "all", panel: undefined });
  // 宽核验窗口允许独立的验证码框；登录页的号码、验证码和二维码不能透过弹层。
  const wide = { x: 208 / 1120, y: 160 / 800, w: 724 / 1120, h: 480 / 800 };
  assert.equal(loginPanel(wide), undefined);
  assert.ok(loginPanel(wide, true));
  for (const region of [wide, undefined]) {
    const zoom = verificationCenter(region);
    assert.ok(loginPanel(zoom, true));
    assert.ok(Math.abs(zoom.x + zoom.w / 2 - (region ? region.x + region.w / 2 : 0.5)) < 1e-6);
    assert.ok(Math.abs(zoom.y + zoom.h / 2 - 0.5) < 1e-6);
    const first = panVerification(zoom, region, -4, -4);
    assert.equal(first.x, region?.x ?? 0);
    assert.equal(first.y, region?.y ?? 0);
    const last = panVerification(first, region, 4, 4);
    assert.ok(loginPanel(last, true));
    assert.ok(Math.abs(last.x + last.w - (region ? region.x + region.w : 1)) < 1e-6);
    assert.ok(Math.abs(last.y + last.h - (region ? region.y + region.h : 1)) < 1e-6);
    assert.equal(panVerification(zoom, region, 0, -0.1).y, zoom.y - 0.1);
  }
  const remoteCode = { x: 0.37, y: 0.39, w: 0.18, h: 0.055, id: "e".repeat(32) };
  const challengeView = { state: "verify", challenge: wide, screen: "current", challenge_sms: remoteCode,
    phone: remoteCode, sms: { ...remoteCode, id: "d".repeat(32) }, panel, qr: panel };
  await tick().resolve(challengeView);
  assert.deepEqual(states.at(-1), { state: "verify", screen: "current", panel: wide, sms: remoteCode });
  assert.equal(await remote.fill({ kind: "sms", id: challengeView.sms.id, digits: "001234" }), false);
  await tick().resolve({ ...challengeView, challenge_sms: { ...remoteCode, x: 0.9 } });
  assert.equal(states.at(-1).sms, undefined);
  assert.equal(await remote.fill({ kind: "sms", id: remoteCode.id, digits: "001234" }), false);
  await tick().resolve({ ...challengeView, challenge: undefined, center_detail: "center" });
  assert.deepEqual(states.at(-1), { state: "verify", screen: "current", panel: undefined, center_detail: "center", sms: remoteCode });
  await tick().resolve({ ...challengeView, challenge: { x: 0, y: 0.3, w: 1, h: 0.25 } });
  assert.equal(states.at(-1).panel, undefined);
  assert.deepEqual(states.at(-1).sms, remoteCode);
  await tick().resolve({ ...challengeView, challenge: { ...wide, x: -0.1 } });
  assert.equal(states.at(-1).sms, undefined);
  await tick().resolve({ ...challengeView, challenge: undefined, challenge_sms: { ...remoteCode, y: 1 } });
  assert.equal(states.at(-1).sms, undefined);
  // 旧版本的全屏嵌入页没有返回输入框。点击期间锁定旧画面，只读取一张新图，不重发操作。
  await tick().resolve({ state: "verify", screen: "dialog", center_detail: "center", input_tap: true, focus_sms: true });
  assert.equal(states.at(-1).input_tap, true);
  assert.equal(states.at(-1).focus_sms, undefined);
  // 失败原因只接受固定类别，轮询清掉点击标记时不会立刻切回相反的提示。
  const blocked = remote.touch(point);
  await requests.at(-1).resolve({ state: "loading" });
  await requests.at(-1).resolve({ state: "verify", screen: "dialog", input_unavailable: true, input_issue: "recipient" });
  assert.equal(await blocked, true);
  assert.equal(states.at(-1).input_issue, "recipient");
  for (let i = 0; i < 2; i++) {
    await tick().resolve({ state: "verify", screen: "dialog", input_tap: true });
    assert.equal(states.at(-1).input_issue, "recipient");
    assert.equal(states.at(-1).input_tap, undefined);
    assert.equal(states.at(-1).sms, undefined);
  }
  await tick().resolve({ state: "verify", screen: "dialog", input_tap: true });
  assert.equal(states.at(-1).input_tap, true);
  assert.equal(states.at(-1).input_issue, undefined);
  await tick().resolve({ state: "verify", screen: "dialog", input_unavailable: true, input_issue: "other" });
  assert.equal(states.at(-1).input_issue, undefined);
  // 部分浏览器只返回不可输入。即使原因未知，也不能在下一帧提示反复点击。
  for (const issue of ["context", "field", "hint", "covered", "frame", undefined]) {
    // 点击失败可能临时退回全景，下次轮询才重新获得核验弹窗。过扁的范围一直按全景处理。
    const challenge = issue === "frame" ? { x: 0, y: 0.3, w: 1, h: 0.25 } : wide;
    await tick().resolve({ state: "verify", screen: "dialog", challenge, input_tap: true });
    const tapping = remote.touch(point);
    await requests.at(-1).resolve({ state: "loading" });
    await requests.at(-1).resolve({ state: "verify", screen: "dialog", input_unavailable: true, input_issue: issue });
    assert.equal(await tapping, true);
    if (issue === "covered") {
      // 取景可能比错误提示晚两帧恢复，期间不能提示重按或恢复旧的可点区域。
      await tick().resolve({ state: "verify", screen: "dialog", input_tap: true });
      assert.equal(states.at(-1).panel, undefined);
      assert.equal(states.at(-1).input_issue, issue);
      assert.equal(states.at(-1).input_tap, undefined);
      assert.equal(states.at(-1).sms, undefined);
    }
    await tick().resolve({ state: "verify", screen: "dialog", challenge, input_tap: true });
    assert.equal(states.at(-1).input_unavailable, true);
    assert.equal(states.at(-1).input_issue, issue);
    assert.equal(states.at(-1).input_tap, undefined);
    await tick().resolve(challengeView);
    assert.equal(states.at(-1).input_unavailable, undefined);
    assert.equal(states.at(-1).input_issue, undefined);
    assert.equal(states.at(-1).sms.id, remoteCode.id);
  }
  const otherPanel = remote.touch(point);
  await requests.at(-1).resolve({ state: "loading" });
  await requests.at(-1).resolve({ state: "verify", screen: "dialog", challenge: wide, input_unavailable: true, input_issue: "card" });
  assert.equal(await otherPanel, true);
  await tick().resolve({ state: "verify", screen: "other", challenge: panel, input_tap: true });
  assert.equal(states.at(-1).input_tap, true);
  assert.equal(states.at(-1).input_issue, undefined);
  await tick().resolve({ state: "verify", screen: "dialog", input_tap: true });
  const focused = remote.touch(point);
  assert.equal(states.at(-1).screen, "dialog");
  assert.equal(remote.touch(point), undefined);
  await requests.at(-1).resolve({ state: "loading" });
  assert.deepEqual(actions.slice(-2), ["touch", "probe"]);
  assert.equal(states.at(-1).screen, "dialog");
  await requests.at(-1).resolve({ ...challengeView, challenge: undefined });
  assert.equal(await focused, true);
  assert.equal(states.at(-1).sms.id, remoteCode.id);
  assert.equal(states.at(-1).focus_sms, true);
  assert.equal(states.at(-1).input_tap, undefined);
  await tick().resolve({ ...challengeView, focus_sms: true });
  assert.equal(states.at(-1).focus_sms, undefined);
  // 截图更新不重发点击，只有紧接着的一轮核验可在命中同一位置时聚焦。
  for (const retries of [1, 2]) {
    await tick().resolve({ state: "verify", screen: "dialog", input_tap: true });
    const pending = remote.touch(point);
    await requests.at(-1).resolve({ state: "loading" });
    await requests.at(-1).resolve({ state: "loading" });
    assert.equal(await pending, true);
    if (retries === 2) await tick().resolve({ state: "loading" });
    await tick().resolve({ ...challengeView, challenge: undefined });
    assert.deepEqual(actions.slice(-(retries + 2)), ["touch", ...Array(retries + 1).fill("probe")]);
    assert.equal(states.at(-1).focus_sms, retries === 1 ? true : undefined);
  }
  for (const [tap, refresh] of [
    [{ ...point, to_x: 0.54 }, false],
    [{ ...point, y: 0.6, to_y: 0.6 }, false],
    [point, true],
  ] as const) {
    await tick().resolve({ state: "verify", screen: "dialog", input_tap: true });
    const checking = remote.touch(tap);
    if (refresh) remote.start("probe");
    await requests.at(-1).resolve({ state: "loading" });
    await requests.at(-1).resolve(challengeView);
    assert.equal(await checking, true);
    assert.equal(states.at(-1).focus_sms, undefined);
  }
  const beforeError = actions.length;
  const expired = remote.touch(point);
  await requests.at(-1).reject(Object.assign(new Error(), { code: "need_verify" }));
  assert.equal(states.at(-1).state, "refreshing");
  await requests.at(-1).resolve({ state: "verify", input_unavailable: true, screen: "other" });
  assert.equal(await expired, false);
  assert.equal(states.at(-1).input_unavailable, true);
  assert.equal(states.at(-1).sms, undefined);
  assert.deepEqual(actions.slice(beforeError), ["touch", "probe"]);
  const delayed = remote.touch(point);
  const pending = requests.at(-1);
  tick();
  assert.equal(states.at(-1).state, "refreshing");
  assert.equal(pending, requests.at(-1));
  await pending.resolve({ state: "loading" });
  await requests.at(-1).resolve(challengeView);
  assert.equal(await delayed, true);
  assert.equal(states.at(-1).input_unavailable, undefined);
  await tick().resolve(challengeView);
  const entering = remote.fill({ kind: "sms", id: remoteCode.id, digits: "001234" });
  await requests.at(-1).resolve({ state: "filled" });
  assert.equal(actions.at(-1), "probe");
  await requests.at(-1).resolve(challengeView);
  assert.equal(await entering, true);
  const verifying = remote.touch(point);
  assert.equal(states.at(-1).screen, "current");
  assert.ok(loginPanel(states.at(-1).panel, true));
  await requests.at(-1).resolve({ state: "loading" });
  await requests.at(-1).resolve({ state: "identity" });
  assert.equal(await verifying, true);
  assert.deepEqual(states.at(-1), { state: "refreshing", panel: wide });
  for (let i = 0; i < 15; i++) await tick().resolve({ state: "identity" });
  assert.deepEqual(states.at(-1), { state: "identity" });
  assert.equal(scheduled, undefined);
  remote.start("open");
  await requests.at(-1).resolve({ state: "loading" });
  await tick().resolve({ state: "account", account: "云海游记" });
  assert.deepEqual(states.at(-1), { state: "account", account: "云海游记" });
  assert.equal(scheduled, undefined);
  remote.start("probe");
  await requests.at(-1).resolve({ state: "verify", screen: "verification" });
  for (let i = 0; i < 4; i++) await tick().resolve({ state: "outside" });
  assert.deepEqual(states.at(-1), { state: "outside" });
  assert.equal(scheduled, undefined);
  remote.start("open");
  await requests.at(-1).resolve({ state: "page_unavailable" });
  assert.equal(states.at(-1).state, "page_unavailable");
  assert.equal(scheduled, undefined);
  remote.start("open");
  await requests.at(-1).resolve({ state: "loading" });
  for (let i = 0; i < 15; i++) await tick().resolve({ state: "login" });
  assert.deepEqual(states.at(-1), { state: "unrecognized" });
  assert.equal(scheduled, undefined);
  remote.stop();
  // 只有已核验的登录框允许输入。输入期间不显示刷新占位，不把数字放进画面状态或重放。
  const phone = { id: "a".repeat(32), x: 0.74, y: 0.36, w: 0.1, h: 0.05 };
  const sms = { ...phone, y: 0.49, id: "b".repeat(32) };
  assert.deepEqual(loginField(panel, phone), phone);
  for (const change of [{ id: "" }, { x: 0.5 }, { h: 0 }, { w: Infinity }, { y: NaN }, { w: 0.6 }]) {
    assert.equal(loginField(panel, { ...phone, ...change }), undefined);
  }
  const inputs = [], frames = [];
  const keyboard = creatorMonitor((step, signal) => {
    inputs.push(typeof step === "object" ? step.kind || "touch" : step);
    return new Promise((resolve, reject) => requests.push({ signal, resolve, reject }));
  }, (r) => frames.push(r), true);
  const login = { state: "login", screen: "desktop", detail: "hd", panel, phone, sms };
  const number = { id: phone.id, kind: "phone", digits: "01234567890" };
  keyboard.start("probe");
  await requests.at(-1).resolve(login);
  assert.deepEqual(frames.at(-1), login);
  assert.equal(await keyboard.fill({ ...number, id: sms.id }), false);
  const late = tick();
  const filling = keyboard.fill(number);
  assert.ok(late.signal.aborted);
  keyboard.touch(point);
  keyboard.start("open");
  assert.equal(await keyboard.fill(number), false);
  assert.deepEqual(inputs, ["probe", "probe", "phone"]);
  assert.deepEqual(frames, [login]);
  await requests.at(-1).resolve({ state: "filled" });
  await late.resolve({ state: "login", screen: "old" });
  await requests.at(-1).resolve({ ...login, phone: undefined });
  assert.equal(await filling, true);
  assert.equal(frames.at(-1).phone, undefined);
  assert.equal(frames.at(-1).sms.id, sms.id);
  const code = { id: sms.id, kind: "sms", digits: "001234" };
  const unknown = keyboard.fill(code);
  await requests.at(-1).reject(Object.assign(new Error(), { code: "network" }));
  await requests.at(-1).resolve({ ...login, state: "verify" });
  assert.equal(await unknown, false);
  assert.equal(await keyboard.fill(code), false);
  assert.equal(frames.at(-1).detail, undefined);
  assert.equal(frames.at(-1).sms, undefined);
  assert.equal(frames.some((r) => r.state === "refreshing"), false);
  assert.deepEqual(inputs.slice(3), ["probe", "sms", "probe"]);
  assert.ok(!JSON.stringify(frames).includes(code.digits));
  await tick().resolve(login);
  const closed = keyboard.fill(number);
  keyboard.stop();
  await requests.at(-1).resolve({ state: "filled" });
  assert.equal(await closed, false);
  assert.equal(inputs.at(-1), "phone");
  assert.equal(scheduled, undefined);
  // 并排登录页保留两个取景区。展开菜单后输入热区必须让位，点击列表外只能收起它。
  const qr = { ...panel, x: 0.2 };
  const trigger = { id: "c".repeat(32), x: 0.69, y: 0.36, w: 0.05, h: 0.05 };
  const menu = { x: 0.69, y: 0.41, w: 0.08, h: 0.29 };
  assert.ok(inMenu(menu, { x: 0.72, y: 0.56 }));
  assert.ok(!inMenu(menu, { x: 0.72, y: 0.75 }));
  const opened = { ...trigger, id: "d".repeat(32), menu, search: true };
  const top = { x: 0.72, y: menu.y + 0.00001 };
  assert.equal(dialHit(opened, top), "option");
  assert.equal(dialHit({ ...opened, menu: undefined }, top), "outside");
  assert.equal(dialHit({ ...trigger, id: opened.id }, top), "closed");
  for (const pixels of [0, -2, 1, Number.NaN, Infinity]) assert.equal(dialWheel(opened, top, pixels, 800), undefined);
  assert.equal(dialWheel(opened, point, 80, 800), undefined);
  assert.equal(dialWheel(trigger, top, 80, 800), undefined);
  for (const pixels of [60, -60, 2200, -2200]) {
    const move = dialWheel(opened, top, pixels, 800);
    assert.ok(move && inMenu(menu, move) && inMenu(menu, { x: move.to_x, y: move.to_y }));
    assert.equal(move.dial, opened.id);
    assert.equal(Math.sign(move.y - move.to_y), Math.sign(pixels));
  }
  const sideBySide = { ...login, dial: trigger, qr, qr_detail: "qr" };
  const steps = [];
  const controls = creatorMonitor((step) => {
    steps.push(step);
    return new Promise((resolve, reject) => requests.push({ resolve, reject }));
  }, (r) => frames.push(r), true);
  controls.start("open");
  await requests.at(-1).resolve(sideBySide);
  assert.deepEqual(frames.at(-1), sideBySide);
  assert.equal(await controls.fill({ kind: "dial", id: trigger.id, digits: "65" }), false);
  const previous = tick();
  const opening = controls.touch(dialToggle(trigger));
  assert.equal(await controls.touch(dialToggle(trigger)), false);
  assert.equal(steps.filter((s) => s.dial).length, 1);
  await requests.at(-1).resolve({ state: "loading" });
  await requests.at(-1).resolve({ ...sideBySide, dial: opened });
  await previous.resolve(sideBySide);
  assert.equal(await opening, true);
  assert.equal(frames.at(-1).dial.id, opened.id);
  assert.equal(frames.at(-1).phone, undefined);
  assert.equal(frames.at(-1).sms, undefined);
  assert.equal(await controls.fill(number), false);
  assert.equal(await controls.touch(dialToggle(trigger)), false);
  const closing = controls.touch(point);
  assert.deepEqual(steps.at(-1), dialToggle(opened));
  await requests.at(-1).reject(new Error("中断"));
  await requests.at(-1).resolve(sideBySide);
  assert.equal(await closing, false);
  assert.deepEqual(steps, ["open", "probe", dialToggle(trigger), "probe", dialToggle(opened), "probe"]);
  assert.equal(frames.at(-1).phone.id, phone.id);
  await tick().resolve({ ...sideBySide, qr: { ...qr, h: 0 }, dial: { ...opened, menu: { ...menu, h: 1 } } });
  assert.equal(frames.at(-1).dial, undefined);
  assert.equal(frames.at(-1).qr, undefined);
  assert.equal(frames.at(-1).qr_detail, undefined);
  // 密码页的手机入口必须和短信登录的字段标记隔离。切换期间不重发，不接受旧表单。
  const smsPhone = { ...phone, id: "e".repeat(32) };
  const switchPhone = { kind: "sms_phone", id: smsPhone.id, digits: number.digits };
  const passwordPage = { state: "login", screen: "desktop", panel, keyboard: true, qr, sms_phone: smsPhone };
  for (const patch of [{ keyboard: false }, { qr: undefined }, { dial: opened }, { phone }, { sms },
    { sms_phone: { ...smsPhone, x: 0 } }, { state: "verify" }]) {
    await tick().resolve({ ...passwordPage, ...patch });
    assert.equal(frames.at(-1).sms_phone, undefined);
    assert.equal(frames.at(-1).dial, undefined);
    assert.equal(frames.at(-1).phone, undefined);
    assert.equal(frames.at(-1).sms, undefined);
    assert.equal(await controls.fill(switchPhone), false);
  }
  await tick().resolve(passwordPage);
  assert.deepEqual(frames.at(-1), passwordPage);
  assert.equal(await controls.fill({ ...number, id: smsPhone.id }), false);
  const changeMode = controls.fill(switchPhone);
  assert.equal(await controls.fill(switchPhone), false);
  await requests.at(-1).resolve({ state: "filled" });
  await requests.at(-1).resolve(sideBySide);
  assert.ok(await changeMode);
  assert.equal(await controls.fill(switchPhone), false);
  assert.equal(steps.filter((s) => s.kind === "sms_phone").length, 1);
  assert.equal(frames.at(-1).phone.id, phone.id);
  assert.ok(!JSON.stringify(frames).includes(number.digits));
  // 远程密码框须单独授权，原版浏览器和普通数字输入都不能借用它。
  const { sealLoginPassword } = await import("../src/pages/drafts/creatorPassword.ts");
  const pair = await crypto.subtle.generateKey({
    name: "RSA-OAEP", modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256",
  }, false, ["encrypt", "decrypt"]);
  const public_key = Buffer.from(await crypto.subtle.exportKey("spki", pair.publicKey)).toString("base64");
  const password_phone = { ...phone, id: "1".repeat(32) };
  const password = { ...sms, id: "2".repeat(32), public_key };
  const securePage = { ...passwordPage, password_phone, password };
  await tick().resolve(securePage);
  assert.deepEqual(frames.at(-1), passwordPage);
  controls.stop();
  const secure = creatorMonitor((step) => {
    steps.push(step);
    return new Promise((resolve, reject) => requests.push({ resolve, reject }));
  }, (r) => frames.push(r), true, true);
  secure.start("open");
  await requests.at(-1).resolve(passwordPage);
  assert.deepEqual(frames.at(-1), passwordPage);
  const secret = " +字母/🍋" + randomBytes(12).toString("base64") + " ";
  const payload = await sealLoginPassword(password, secret);
  assert.deepEqual(Object.keys(payload).sort(), ["id", "kind", "sealed"]);
  assert.equal(payload.kind, "password");
  assert.equal(payload.id, password.id);
  const label = new TextEncoder().encode("aleph/douyin/password/" + password.id);
  const clear = await crypto.subtle.decrypt({ name: "RSA-OAEP", label }, pair.privateKey, Buffer.from(payload.sealed, "base64"));
  assert.ok(new TextDecoder().decode(clear) === secret);
  for (const invalid of ["", "\u0000", secret + "\n", "字".repeat(64)]) await assert.rejects(sealLoginPassword(password, invalid));
  await assert.rejects(sealLoginPassword({ ...password, public_key: "" }, secret));
  for (const patch of [{ keyboard: false }, { qr: undefined }, { dial: opened }, { state: "verify" }, { phone }, { sms },
    { password: { ...password, y: phone.y } }, { password: { ...password, public_key: "?" } },
    { password: { ...password, id: password_phone.id } }, { password_phone: { ...password_phone, x: 0.77 } },
    { sms_phone: undefined }, { password_phone: undefined }]) {
    await tick().resolve({ ...securePage, ...patch });
    assert.equal(frames.at(-1).password, undefined);
    assert.equal(frames.at(-1).password_phone, undefined);
    assert.equal(await secure.fill(payload), false);
  }
  await tick().resolve(securePage);
  assert.deepEqual(frames.at(-1), securePage);
  assert.equal(await secure.fill({ ...payload, id: smsPhone.id }), false);
  const writingPassword = secure.fill(payload);
  assert.equal(await secure.fill(payload), false);
  await requests.at(-1).reject(new Error());
  await requests.at(-1).resolve(sideBySide);
  assert.equal(await writingPassword, false);
  assert.equal(await secure.fill(payload), false);
  assert.equal(steps.filter((s) => s.kind === "password").length, 1);
  assert.ok(!JSON.stringify([steps, frames]).includes(secret));
  assert.ok(!JSON.stringify(frames).includes(payload.sealed));
  secure.stop();
  console.log("✓ 抖音密码与手机号隔离、一次性加密、表单变化和不重试检查通过");
  console.log("✓ 登录填入、扫码切换、迟到画面、操作不重放和登录结束检查通过");
}
