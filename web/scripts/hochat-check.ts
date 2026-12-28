// 会话页里那些纯函数的检查：构建时用 Node 直接跑。
import { anyOnline, askOf, botState, bubbles, choicesOf, draftIn, editEfforts, firstSeen, fixPick, groupKey, hermesDeleteOption, hoID, hoKey, hostName, houses, isBusy, keyOf, lastPick, leadKey, length, linkKey, mentioned, moving, outcome, parsePeer, peerKey, peerQuery, pickNow, plainLine, pollDelay, proactivePath, samePeer, seeTopics, stateKind, swapKey, timed } from "../src/pages/agent/hochat.ts";

import { blocks } from "../src/md.ts";
import { resourceIntro, resourceRows } from "../src/resourceRows.ts";

let fail = 0;
const eq = (name: string, got: unknown, want: unknown) => {
  const g = JSON.stringify(got), w = JSON.stringify(want);
  if (g !== w) { fail++; console.log("FAIL", name, "\n  got ", g, "\n  want", w); } else console.log("ok  ", name);
};

// 从对话分气泡开始核对。保留序号和备注，内部编号只在回复原文里。
const headings = { rank: "序号", name: "名称", seeds: "做种", size: "大小", source: "来源", id: "候选编号", note: "备注" };
const results = (text: string) => bubbles(text).flatMap(blocks).map((b) => resourceRows(b, headings)).filter(Boolean);
const legacy = "3. 19,780 人｜系统镜像.iso｜6.2 GB｜示例一｜0123456789abcdef\n4. 0 人｜系统镜像｜1 GB｜示例二｜abcdef0123456789（格式未核实）";
eq("资源列表保留原序号、来源和编号后面的备注", results("桌面版候选如下。\n\n" + legacy + "\n\n未保存。"), [[
  { rank: "3", name: "系统镜像.iso", seeds: "19,780", size: "6.2 GB", source: "示例一" },
  { rank: "4", name: "系统镜像", seeds: "0", size: "1 GB", source: "示例二", note: "（格式未核实）" },
]]);
const nine = Array.from({ length: 9 }, (_, i) => `${i + 1}. 8 人｜镜像${i}.iso｜1 GB｜示例｜${String(i).padStart(16, "0")}`).join("\n");
eq("九条旧候选一次展示完整，内部编号不进入表格", results(nine), [
  Array.from({ length: 9 }, (_, i) => ({ rank: String(i + 1), name: `镜像${i}.iso`, seeds: "8", size: "1 GB", source: "示例" })),
]);
eq("带编号的表格保留备注和序号，省略内部编号", results("|序号|名称|做种|大小|来源|候选编号|备注|\n|---|---|---|---|---|---|---|\n|4|镜像|8|1 GB|示例|0123456789abcdef|待核实|"), [[
  { rank: "4", name: "镜像", seeds: "8", size: "1 GB", source: "示例", note: "待核实" },
]]);
const oldIntro = "按做种人数从高到低排序如下（依次为：做种数、名称、大小、来源、候选编号）：";
eq("仅收起旧表格的列顺序说明", resourceIntro(oldIntro, blocks(legacy)[0]), "按做种人数从高到低排序如下：");
eq("未识别出表格时不改正文", resourceIntro(oldIntro, blocks(legacy + "\n5. 另见说明")[0]), null);
const header = "|序号|名称|做种|大小|来源|\n|---:|---|---:|---:|---|\n";
const linkedHeader = "|序号|名称|做种|大小|来源|行标|\n|---|---|---|---|---|---|\n";
const linkedRow = { rank: "1", name: "镜像", seeds: "8", size: "1 GB", source: "示例", note: "" };
eq("行标只用于定位，不进入资源名称、序号和备注", results(linkedHeader + "|1|镜像|8|1 GB|示例|R1234567890abcdef|"),
  [[{ ...linkedRow, ref: "R1234567890abcdef" }]]);
eq("抄错的行标不能被当作没有回执的旧表格", results(linkedHeader + "|1|镜像|8|1 GB|示例|1234567890abcdef|"),
  [[{ ...linkedRow, ref: "" }]]);
eq("资源表格按字段读取，名称中的转义竖线不串列", results(header + "|1|镜像\\|桌面版|32|5 GB|示例一|"), [[
  { rank: "1", name: "镜像|桌面版", seeds: "32", size: "5 GB", source: "示例一", note: "" },
]]);
eq("更换列顺序仍可比对", results("|Name|Size|Source|Seeders|\n|---|---|---|---|\n|test.iso|2 GB|demo|3|"), [[
  { rank: "1", name: "test.iso", seeds: "3", size: "2 GB", source: "demo", note: "" },
]]);
// 搜索引导里有些列使用全称，而界面只放简称。改动表头不能改到大小写敏感的文件名。
for (const [ui, prompt] of [
  ["Nr.|Name|Seeder|Größe|Quelle", "Nummer|Name|Anzahl der Seeder|Größe|Quelle"],
  ["N°|Nom|Seeders|Taille|Source", "Numéro|Nom|Nombre de seeders|Taille|Source"],
  ["序號|名稱|做種|大小|來源", "序號|名稱|做種數|大小|來源"],
]) {
  const [rank, name, seeds, size, source] = ui.split("|");
  const read = (line: string) => resourceRows(blocks("|" + line + "|\n|---|---|---|---|---|\n|2|Test.iso|125|1 GB|Demo|")[0], { rank, name, seeds, size, source });
  const expected = [{ rank: "2", name: "Test.iso", seeds: "125", size: "1 GB", source: "Demo", note: "" }];
  eq("搜索引导中的完整列名 " + name, read(prompt), expected);
  eq("大小写、重音组合及空格 " + name, read(prompt.toUpperCase().normalize("NFD").replaceAll(" ", "\u00a0")), expected);
  eq("未知列仍用普通表格 " + name, read(prompt + " (other)"), null);
  eq("全称和简称不能重复 " + name, read(prompt.replace(name, rank)), null);
}
eq("不接管有附加字段、残缺行或尚未生成完的内容", [
  header + "|1|标题|1|2 GB|", header.replace("做种", "颜色") + "|1|标题|红|2 GB|示例|",
  legacy.slice(0, -10), legacy + "\n5. 一条说明", legacy + "\n   还有下一行", "```\n" + legacy + "\n```",
  legacy.replace("1 GB", "未知字段"), legacy.replace("0123456789abcdef", "无编号"), legacy.replace("0 人", "两人"),
].map(results), Array(9).fill([]));

eq("会话编号", [hoID("h.ch-1"), hoID("ch-1"), hoID("new"), hoID(null), hoID(hoKey("a.b"))], ["ch-1", null, null, null, "a.b"]);
eq("删除直连助手会话要交回原目标", [hermesDeleteOption({ agent: "hermes", hermes_target: "unverified:a" }), hermesDeleteOption({ agent: "hermes" })], ["?hermes=unverified%3Aa", "?hermes="]);
eq("其他会话不向 Hermes 发删除请求", [hermesDeleteOption({ agent: "hermes" }, true), hermesDeleteOption({ agent: "codex" }), hermesDeleteOption({ agent: "openclaw" })], [null, null, null]);
const bot = { profile: "read", name: "阅读" };
const direct = { agent: "hermes" as const, peers: [], gone: false };
const peer = { ...bot, host: "a/b", kind: "hermes", alias: "家" };
const other = { ...peer, host: "a/c" };
const via = { peers: [peer], gone: false };
eq("主动沟通按直连实例或已有会话核对", [
  proactivePath(direct, "new"), proactivePath({ ...direct, bot }, "ch-1"),
  proactivePath({ ...direct, bot }, "new"), proactivePath({ ...direct, bot, peers: [peer] }, "h.ch-2"),
], ["/proactive?bot=", "/proactive?chat=ch-1", "/proactive?bot=read", undefined]);
eq("同主机的合并联系人仅从已存在的直连话题授权", [
  proactivePath({ ...direct, bot, peers: [peer] }, "new"), proactivePath({ ...direct, bot, peers: [peer] }, "ch-3"),
], [undefined, "/proactive?chat=ch-3"]);
eq("主动沟通不混淆同名主机和同编号智能体", [
  proactivePath(via, "h.ch-1"), proactivePath({ ...via, peers: [other] }, "new"), proactivePath({ ...via, peers: [{ host: "a/b", kind: "hermes" }] }, "new"),
], ["/proactive?host=a%2Fb&kind=hermes&profile=read", "/proactive?host=a%2Fc&kind=hermes&profile=read", "/proactive?host=a%2Fb&kind=hermes"]);
eq("主动沟通不向群、已删除对象和其他助手开放", [
  proactivePath({ ...via, peers: [peer, other] }, "new"), proactivePath({ ...via, gone: true }, "h.ch-1"),
  proactivePath({ ...direct, agent: "codex" }, "ch-1"), proactivePath({ ...via, peers: [{ ...peer, kind: "openclaw" }] }, "new"),
].every((x) => x === undefined), true);
eq("主机名里有斜杠", parsePeer(peerKey({ host: "a/b", kind: "claude" })), { host: "a/b", kind: "claude" });
eq("智能体带着编号", parsePeer(peerKey({ host: "a/b", kind: "hermes", profile: "xhs-1", name: "不记" })), { host: "a/b", kind: "hermes", profile: "xhs-1" });
eq("同一个 Hermes 里的两个智能体不是同一个", [samePeer({ host: "a", kind: "hermes", profile: "x" }, { host: "a", kind: "hermes" }), samePeer({ host: "a", kind: "hermes", profile: "x" }, { host: "a", kind: "hermes", profile: "x", name: "改了名" })], [false, true]);
eq("问的时候只在有编号时带上", [peerQuery({ host: "a", kind: "hermes" }), peerQuery({ host: "a", kind: "hermes", profile: "x", name: "n" })], [{ host: "a", kind: "hermes" }, { host: "a", kind: "hermes", profile: "x" }]);
eq("记坏了的助手", ["", "web-1", "/claude", "web-1/", null].map(parsePeer), [null, null, null, null, null]);
eq("一个表情算一个字", length("好👍"), 2);
eq("不认识的状态算没做成", ["pending", "running", "ok", "denied", "lost", "新的", "constructor"].map(stateKind), ["wait", "run", "ok", "calm", "bad", "bad", "bad"]);

const chat = (...turns: { s: string[]; model?: string; summary?: boolean; proactive?: boolean }[]) =>
  ({ id: "c", turns: turns.map((x) => ({ text: "", provider: "", model: x.model ?? "", effort: "", summary: !!x.summary, proactive: x.proactive, replies: x.s.map((state) => ({ state })) })), waiting: [] }) as never;
eq("还有一个没答完", [isBusy(chat({ s: ["ok"] }, { s: ["ok", "running"] })), isBusy(chat({ s: ["ok", "failed"] })), isBusy(null)], [true, false, false]);
eq("最后一条的结果", [["ok", "ok"], ["ok", "failed"], ["ok", "denied"], []].map((s) => outcome(chat({ s: ["failed"] }, { s }))), ["done", "failed", "stopped", "stopped"]);
eq("沿用上一条的模型，汇总不算", lastPick(chat({ s: ["ok"], model: "a" }, { s: ["ok"], model: "b", summary: true })).model, "a");
eq("主动消息不会改掉用户选的模型", lastPick(chat({ s: ["ok"], model: "a" }, { s: ["ok"], model: "b", proactive: true })).model, "a");
const far = (elapsed: number, since?: number) => ({ id: "c", turns: [{ replies: [{ host: "a", kind: "x", request: "r", state: "running", elapsed, since }] }] }) as never;
const sinceOf = (c: ReturnType<typeof timed>) => c.turns[0].replies[0].since;
eq("从收到时往回推，只往早改", [sinceOf(timed(far(3000), null, 10_000)), sinceOf(timed(far(3000), far(0, 6000), 10_000)), sinceOf(timed(far(3000), far(0, 8000), 10_000))], [7000, 6000, 7000]);
eq("还没开始、已经答完的不算", [timed(far(0), null, 1).turns[0].replies[0].since ?? null, timed(chat({ s: ["ok"] }), null, 1).turns[0].replies[0].since ?? null], [null, null]);
const swap = (why: string | undefined, answered: boolean) => swapKey({ from: "a", model: "b", why }, answered);
eq("换了备用模型：答成了才说是它答的", [swap("limit", true), swap("新的", true), swap("limit", false), swap(undefined, false)], ["{from} 限流或额度用完了，这条由备用模型 {model} 回答。", "{from} 没用上，这条由备用模型 {model} 回答。", "{from} 没用上，换成备用模型 {model} 也没答成。", "{from} 没用上，换成备用模型 {model} 也没答成。"]);
eq("后面还有会自己接着发的", [{ queue: [1] }, { queue: [1], held: "failed" }, { queue: [] }, {}].map((x) => moving(x as never)), [true, false, false, false]);
eq("一分钟以后放慢", [0, 59_999, 60_000].map(pollDelay), [2500, 2500, 5000]);

const names = [{ host: "a", kind: "hermes", own: true }, { host: "a", kind: "hermes", profile: "x", own: true }, { host: "b", kind: "hermes" }, { host: "b", kind: "codex" }] as never;
const at = (host: string, kind: string, profile?: string) => ({ host, kind, ...(profile && { profile }) });
eq("合并了的和它里面的智能体，两边算同一个人", [keyOf([at("a", "hermes")], names, ["hermes"]), keyOf([at("a", "hermes", "x")], names, ["hermes"]), keyOf([at("a", "hermes", "删掉了")], names, ["hermes"])], ["hermes", "hermes#x", "hermes#删掉了"]);
eq("别的主机上的、没直接连着的还是经 Hostower", [keyOf([at("b", "hermes")], names, ["hermes"]), keyOf([at("a", "hermes")], names, []), keyOf([at("a", "hermes")], null, ["hermes"])], ["b/hermes", "a/hermes", "a/hermes"]);
const lead = (...x: Parameters<typeof at>) => (names as { host: string; kind: string; profile?: string }[]).map((a) => ({ ...a, lead: a.host === x[0] && a.kind === x[1] && a.profile === x[2] })) as never;
eq("主 Agent 是 Hostower 指定的那个", [leadKey(lead("a", "hermes", "x"), ["hermes"]), leadKey(lead("a", "hermes", "x"), []), leadKey(lead("a", "hermes"), ["hermes"]), leadKey(lead("b", "codex"), ["hermes"])], ["hermes#x", "a/hermes#x", "hermes", "b/codex"]);
eq("指定的那个不在名单里", [leadKey(names, ["hermes"], true), leadKey(names, ["hermes"], false)], ["", "hermes"]);
eq("没指定、名单没读到时是直接连着的 Hermes", [leadKey(names, ["hermes"]), leadKey(null, ["hermes"]), leadKey(names, ["codex"]), leadKey(null, [])], ["hermes", "hermes", "", ""]);
eq("建过智能体的 Hermes 自己", [at("a", "hermes"), at("a", "hermes", "x"), at("b", "hermes"), at("b", "codex")].map((x) => houses(x, names)), [true, false, false, false]);
eq("群和先后无关", groupKey([at("b", "codex"), at("a", "hermes", "x")]), keyOf([at("a", "hermes", "x"), at("b", "codex")], names, ["hermes"]));
const aka = [{ host: "a", kind: "hermes", alias: "官网" }, { host: "b", kind: "codex" }];
eq("主机给人看的名字：有别名写别名，没有就写真名", [at("a", "hermes"), at("a", "claude"), at("b", "codex"), { ...at("c", "codex"), alias: "备份机" }, at("c", "codex")].map((p) => hostName(p, aka)), ["官网", "官网", "b", "备份机", "c"]);
eq("别名去掉了，列表里还是旧的也以名单为准；名单没读到时用自己带着的", [hostName({ ...at("b", "codex"), alias: "旧的" }, aka), hostName({ ...at("b", "codex"), alias: "旧的" }, null)], ["b", "旧的"]);
eq("别名不影响认助手和发请求", [samePeer(aka[0], at("a", "hermes")), peerKey(aka[0]), peerQuery(aka[0]), linkKey(aka[0]), groupKey(aka)], [true, "a/hermes", { host: "a", kind: "hermes" }, "a/hermes", "g:a/hermes+b/codex"]);
eq("Hostower 的写法", [linkKey(at("a", "hermes", "x")), linkKey(at("a", "codex"))], ["a/hermes/x", "a/codex"]);

const lit = [{ ...at("a", "codex"), online: true }, { ...at("b", "codex"), online: false }, { ...at("c", "codex"), online: false }] as never;
eq("群里还有一个在线就能发，都不在线才不行", [["a", "b"], ["b", "c"], ["b"], ["b", "没登记"]].map((hosts) => anyOnline(hosts.map((h) => at(h, "codex")), lit)), [true, false, false, true]);
eq("名单没读到时当它在线", anyOnline([at("b", "codex")], null), true);
eq("智能体：能聊、合并关掉了、删掉了", [botState("x", names), botState("x", [at("a", "hermes"), at("a", "hermes", "x")] as never), botState("y", names), botState("x", null)], ["own", "apart", "gone", "own"]);

const tp = (...l: [string, string][]) => l.map(([id, mark]) => ({ id, mark }));
const own = seeTopics(null, tp(["c1", "5"]), false, null);
eq("第一次用：已有的都算看过", own, { c1: "5" });
const both = seeTopics(own, tp(["c1", "6"], ["h.a", "9"], ["h.b", "3"]), true, null);
eq("后接上 Hostower：那边已有的算看过，这边的照旧", both, { "h.": "1", c1: "5", "h.a": "9", "h.b": "3" });
eq("还没记下之前也不标成没看过", [firstSeen(null, "c1"), firstSeen(own, "c1"), firstSeen(own, "h.a"), firstSeen(both, "h.新的")], [true, false, true, false]);
eq("接上以后才有的算没看过，删掉的丢掉", seeTopics(both, tp(["c1", "6"], ["h.a", "9"], ["h.c", "1"]), true, null), { "h.": "1", c1: "5", "h.a": "9" });
const off = seeTopics(both, tp(["c1", "6"]), false, "c1");
eq("“主机”关着时那边的留着", off, { "h.": "1", "h.a": "9", "h.b": "3", c1: "6" });
eq("再打开：没变的还是看过，变了的才有新回复", seeTopics(off, tp(["c1", "6"], ["h.a", "9"], ["h.b", "4"]), true, null), { "h.": "1", c1: "6", "h.a": "9", "h.b": "3" });

eq("一段一个气泡，列表跟着前一段", bubbles("好的。\n\n先看三个：\n\n1. 甲\n2. 乙\n\n---\n\n要不要写？"), ["好的。", "先看三个：\n\n1. 甲\n2. 乙", "要不要写？"]);
eq("代码里的空行不拆", bubbles("运行：\n\n```sh\na\n\nb\n```\n\n好了"), ["运行：\n\n```sh\na\n\nb\n```", "好了"]);
eq("带标题的、段落多的不拆", [bubbles("# 标题\n\n一\n\n二").length, bubbles("一\n\n二\n\n三\n\n四\n\n五\n\n六\n\n七").length], [1, 1]);
eq("草稿自己一个", bubbles("写好了：\n\n```draft\n标题\n\n正文\n```\n\n要改告诉我"), ["写好了：", "```draft\n标题\n\n正文\n```", "要改告诉我"]);
const said = "我确认发布这份草稿（编号 d_1）。\n\n";
eq("确认发布的草稿：围栏多长都认得，里面有别的围栏也不提前结束", ["```", "````", "~~~"].map((f) => draftIn(`${said}${f}draft\n标题: 甲\n---\n正文\n${f}`)), Array(3).fill("标题: 甲\n---\n正文"));
eq("草稿里有代码", [draftIn(said + "````draft\n---\n```\nls\n```\n~~~\n完\n````"), draftIn(said + "```draft\n没写完"), draftIn("随便说说")], ["---\n```\nls\n```\n~~~\n完", null, null]);
eq("还没写完的代码", bubbles("看：\n\n```sh\na\n\nb"), ["看：\n\n```sh\na\n\nb"]);
eq("压成一行", plainLine("## 好\n\n- **甲**：`x`\n- [链接](https://example.com)\n\n| a | b |\n| --- | --- |"), "好 甲：x 链接 a b");

const m3 = [{ key: "1", label: "小红" }, { key: "2", label: "小红书编辑" }, { key: "3", label: "行情" }];
eq("点名认最长的", [mentioned("@小红书编辑 写一条", m3)?.map((x) => x.key), mentioned("大家好", m3), mentioned("@小红 @小红书编辑 @行情", m3)], [["2"], null, null]);
const m4 = [{ key: "1", label: "Kate" }, { key: "2", label: "Bob" }, { key: "3", label: "bob" }, { key: "4", label: "C++·a.b" }] as never[];
eq("点名不用打对大小写，两个只差大小写的才分", ["@kate 在吗", "@bob", "@Bob", "@BOB", "@c++·A.B 看看"].map((x) => mentioned(x, m4 as { key: string; label: string }[] as never[])?.map((y: { key: string }) => y.key) ?? null), [["1"], ["3"], ["2"], null, ["4"]]);
eq("去问队友", askOf("hermes -p stock-9f8e7d chat --in ~ -c aleph-c1-xhs-1 --create-if-missing -Q --query-file - <<'EOF'\n来自队友「甲」：看看\n今天的公告\nEOF"), { profile: "stock-9f8e7d", text: "来自队友「甲」：看看\n今天的公告" });
eq("别的命令不是去问", [askOf("hermes status"), askOf("ls hermes -p"), askOf(undefined)], [null, null, null]);

const models = (caps: unknown, efforts = ["low", "high"]) => ({ caps, efforts }) as never;
const prov = (id: string, ms: [string, string[] | null][], more = {}) => ({ id, name: id.toUpperCase(), expired: false, auth: "key", models: ms.map(([id, efforts]) => ({ id, name: "", efforts })), ...more });
const a = models({ model: "m1", follow: ["low", "medium"], providers: [prov("p", [["m1", null], ["m2", []], ["m3", ["medium", "max"]]]), prov("q", [["x", ["low"]]], { expired: true }), prov("空", [])] });
const ca = choicesOf([a]);
eq("过期的和没有模型的不列", [ca.providers.map((p) => p.id), ca.expired], [["p"], [{ id: "q", name: "Q" }]]);
eq("不知道能调哪几档就用外层的，空的是调不了", ca.providers[0].models.map((m) => m.efforts), [["low", "high"], [], ["medium", "max"]]);
eq("还没读过", choicesOf([models(null)]), { known: false, now: "", providers: [], expired: [], follow: ["low", "high"] });
const b = models({ model: "m3", follow: ["medium"], providers: [prov("p", [["m3", ["medium"]], ["m9", null]])] });
const home = choicesOf([b]);
eq("智能体和默认 Hermes 的档位各自独立", [editEfforts(ca, home, ""), editEfforts(ca, home, "m3", ["medium", "max"])], [["medium"], ["medium", "max"]]);
eq("清单未知的指定模型可用接口给出的通用档位", editEfforts(choicesOf([models(null)]), home, "m4"), ["low", "high"]);
eq("不能调、找不到和未读到须区分", [editEfforts(ca, home, "m2", []), editEfforts(ca, home, "m4"), editEfforts(null, home, "m4")], [[], undefined, undefined]);
const ab = choicesOf([a, b]);
eq("几个一起问只留都有的", [ab.providers[0].models.map((m) => [m.id, m.efforts]), ab.follow, ab.now], [[["m3", ["medium"]]], ["medium"], ""]);
eq("有一个没读过就不能指定", [choicesOf([a, models(null)]).known, choicesOf([a, models(null)]).providers], [false, []]);

const pick = (p: object) => { const x = fixPick(ca, p); return [x.provider, x.model, x.effort]; };
eq("能用的照旧", pick({ provider: "p", model: "m3", effort: "max" }), ["p", "m3", "max"]);
eq("没写供应商也认得", pick({ model: "m1", effort: "high" }), ["p", "m1", "high"]);
eq("模型没了用默认，强度也按默认的来", pick({ provider: "q", model: "x", effort: "high" }), ["", "", ""]);
eq("这一档没了用默认", pick({ provider: "p", model: "m2", effort: "low" }), ["p", "m2", ""]);
eq("不指定模型", pick({ effort: "medium" }), ["", "", "medium"]);

const now = (c: Parameters<typeof pickNow>[0], p: object, sure: boolean) => { const x = pickNow(c, p, sure); return [x.provider, x.model, x.effort]; };
const added = { provider: "p", model: "新加的", effort: "high" };
eq("还没读到清单、手上是上次的清单：照原来选的发，不悄悄换成默认", [now(null, added, false), now(ca, added, false)], [["p", "新加的", "high"], ["p", "新加的", "high"]]);
eq("这次读到了，里面没有的才换成默认", now(ca, added, true), ["", "", ""]);

if (fail) { console.log(fail + " 项不对"); process.exit(1); }
