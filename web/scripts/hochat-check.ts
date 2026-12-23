// Hostower 会话里那些纯函数的检查：构建时用 Node 直接跑。
import { choicesOf, fixPick, hoID, hoKey, isBusy, lastPick, length, mergeRows, outcome, parsePeer, peerKey, peerQuery, pollDelay, samePeer, stateKind } from "../src/pages/agent/hochat.ts";

let fail = 0;
const eq = (name: string, got: unknown, want: unknown) => {
  const g = JSON.stringify(got), w = JSON.stringify(want);
  if (g !== w) { fail++; console.log("FAIL", name, "\n  got ", g, "\n  want", w); } else console.log("ok  ", name);
};

eq("会话编号", [hoID("h.ch-1"), hoID("ch-1"), hoID("new"), hoID(null), hoID(hoKey("a.b"))], ["ch-1", null, null, null, "a.b"]);
eq("主机名里有斜杠", parsePeer(peerKey({ host: "a/b", kind: "claude" })), { host: "a/b", kind: "claude" });
eq("智能体带着编号", parsePeer(peerKey({ host: "a/b", kind: "hermes", profile: "xhs-1", name: "不记" })), { host: "a/b", kind: "hermes", profile: "xhs-1" });
eq("同一个 Hermes 里的两个智能体不是同一个", [samePeer({ host: "a", kind: "hermes", profile: "x" }, { host: "a", kind: "hermes" }), samePeer({ host: "a", kind: "hermes", profile: "x" }, { host: "a", kind: "hermes", profile: "x", name: "改了名" })], [false, true]);
eq("问的时候只在有编号时带上", [peerQuery({ host: "a", kind: "hermes" }), peerQuery({ host: "a", kind: "hermes", profile: "x", name: "n" })], [{ host: "a", kind: "hermes" }, { host: "a", kind: "hermes", profile: "x" }]);
eq("记坏了的助手", ["", "web-1", "/claude", "web-1/", null].map(parsePeer), [null, null, null, null, null]);
eq("一个表情算一个字", length("好👍"), 2);
eq("不认识的状态算没做成", ["pending", "running", "ok", "denied", "lost", "新的", "constructor"].map(stateKind), ["wait", "run", "ok", "calm", "bad", "bad", "bad"]);

const chat = (...turns: { s: string[]; model?: string; summary?: boolean }[]) =>
  ({ id: "c", turns: turns.map((x) => ({ text: "", provider: "", model: x.model ?? "", effort: "", summary: !!x.summary, replies: x.s.map((state) => ({ state })) })), waiting: [] }) as never;
eq("还有一个没答完", [isBusy(chat({ s: ["ok"] }, { s: ["ok", "running"] })), isBusy(chat({ s: ["ok", "failed"] })), isBusy(null)], [true, false, false]);
eq("最后一条的结果", [["ok", "ok"], ["ok", "failed"], ["ok", "denied"], []].map((s) => outcome(chat({ s: ["failed"] }, { s }))), ["done", "failed", "stopped", "stopped"]);
eq("沿用上一条的模型，汇总不算", lastPick(chat({ s: ["ok"], model: "a" }, { s: ["ok"], model: "b", summary: true })).model, "a");
eq("一分钟以后放慢", [0, 59_999, 60_000].map(pollDelay), [2500, 2500, 5000]);

const rows = mergeRows([{ id: "旧", updated: 100 }, { id: "新", updated: 300 }] as never, [{ id: "中", at: new Date(200_000).toISOString() }, { id: "没时间", at: "x" }] as never);
eq("两边按时间混排", rows.map((r) => (r.own ?? r.ho).id), ["新", "中", "旧", "没时间"]);

const models = (caps: unknown, efforts = ["low", "high"]) => ({ caps, efforts }) as never;
const prov = (id: string, ms: [string, string[] | null][], more = {}) => ({ id, name: id.toUpperCase(), expired: false, auth: "key", models: ms.map(([id, efforts]) => ({ id, name: "", efforts })), ...more });
const a = models({ model: "m1", follow: ["low", "medium"], providers: [prov("p", [["m1", null], ["m2", []], ["m3", ["medium", "max"]]]), prov("q", [["x", ["low"]]], { expired: true }), prov("空", [])] });
const ca = choicesOf([a]);
eq("过期的和没有模型的不列", [ca.providers.map((p) => p.id), ca.expired], [["p"], ["Q"]]);
eq("不知道能调哪几档就用外层的，空的是调不了", ca.providers[0].models.map((m) => m.efforts), [["low", "high"], [], ["medium", "max"]]);
eq("还没读过", choicesOf([models(null)]), { known: false, now: "", providers: [], expired: [], follow: ["low", "high"] });
const b = models({ model: "m3", follow: ["medium"], providers: [prov("p", [["m3", ["medium"]], ["m9", null]])] });
const ab = choicesOf([a, b]);
eq("几个一起问只留都有的", [ab.providers[0].models.map((m) => [m.id, m.efforts]), ab.follow, ab.now], [[["m3", ["medium"]]], ["medium"], ""]);
eq("有一个没读过就不能指定", [choicesOf([a, models(null)]).known, choicesOf([a, models(null)]).providers], [false, []]);

const pick = (p: object) => { const x = fixPick(ca, p); return [x.provider, x.model, x.effort]; };
eq("能用的照旧", pick({ provider: "p", model: "m3", effort: "max" }), ["p", "m3", "max"]);
eq("没写供应商也认得", pick({ model: "m1", effort: "high" }), ["p", "m1", "high"]);
eq("模型没了用默认，强度也按默认的来", pick({ provider: "q", model: "x", effort: "high" }), ["", "", ""]);
eq("这一档没了用默认", pick({ provider: "p", model: "m2", effort: "low" }), ["p", "m2", ""]);
eq("不指定模型", pick({ effort: "medium" }), ["", "", "medium"]);

if (fail) { console.log(fail + " 项不对"); process.exit(1); }
