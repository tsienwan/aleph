// 修改智能体那些纯函数的检查：构建时用 Node 直接跑。
import { blocked, changesOf, clashes, draftOf, everything, keepDraft, mainOf, moved, mustDrop, nowOf, openEdits, ownList, sameModel } from "../src/pages/agent/botedit.ts";

let fail = 0;
const eq = (name: string, got: unknown, want: unknown) => {
  const g = JSON.stringify(got), w = JSON.stringify(want);
  if (g !== w) { fail++; console.log("FAIL", name, "\n  got ", g, "\n  want", w); } else console.log("ok  ", name);
};

const m = (provider: string, model: string) => ({ provider, model });
const bot = { name: "编辑", face: "drop.teal", state: "ready", edit: { duty: "写笔记", persona: "活泼\n细心", provider: "", model: "", effort: "", fallback: { mode: "follow", list: [] }, hermes: { ...m("a", "m1"), fallback: [m("b", "m2")] }, maxFallback: 3 } } as never;
const was = nowOf(bot)!;
eq("旧一点的 Hostower 没有能改的内容", nowOf({ name: "x", face: "", state: "ready" } as never), null);
eq("什么都没动", changesOf(was, { ...was }), {});
eq("只多了空格、换行写法不同的不算改过", changesOf(was, { ...was, name: " 编辑 ", duty: "写笔记  ", persona: "活泼\r\n细心\n\n" }), {});
eq("只交改过的，清空也算改", changesOf(was, { ...was, name: "新名字", duty: "", face: "ball.red" }), { name: "新名字", face: "ball.red", duty: "" });
eq("模型三样一起交", changesOf(was, { ...was, tune: { provider: "", model: "", effort: "high" } }), { tune: { provider: "", model: "", effort: "high" } });
eq("跟着 Hermes 时不带供应商", changesOf(was, { ...was, tune: { provider: "a", model: "", effort: "" } }), {});
eq("自己选过又改回跟着 Hermes，不算改过", changesOf(was, { ...was, fallback: { mode: "follow", list: [m("b", "m2")] } }), {});
const own = { ...was, fallback: { mode: "own" as const, list: [m("b", "m2"), m("c", "m3")] } };
eq("备用换了顺序算改过", changesOf(own, { ...own, fallback: { mode: "own", list: [m("c", "m3"), m("b", "m2")] } }), { fallback: { mode: "own", list: [m("c", "m3"), m("b", "m2")] } });
eq("上次没做成的，内容和读到的一样也再交一次", changesOf(own, own, ["name"]), { name: "编辑" });
eq("整份再交一次", Object.keys(changesOf(was, was, everything)), ["name", "face", "duty", "persona", "tune", "fallback"]);

eq("是不是同一个模型", [sameModel(m("a", "M1"), m("A", "m1")), sameModel(m("custom:mine", "x"), m("mine", "x")), sameModel(m("", "x"), m("a", "x")), sameModel(m("a", "x"), m("b", "x")), sameModel(m("a", "x"), m("a", "y"))], [true, true, true, false, false]);
eq("默认模型实际上是哪个", [mainOf(was.tune, m("a", "m1"))?.model, mainOf({ ...m("c", "m3"), effort: "" }, m("a", "m1"))?.model, mainOf(was.tune, null), mainOf(was.tune, m("", ""))], ["m1", "m3", null, null]);
eq("备用里有默认模型", [clashes(own.fallback, m("b", "m2")), clashes({ mode: "off", list: [m("b", "m2")] }, m("b", "m2")), clashes(own.fallback, null)], [[m("b", "m2")], [], []]);
eq("第一次自己选，从 Hermes 的那几个改起", ownList([m("a", "m1"), m("b", "m2"), m("c", "m3"), m("d", "m4"), m("e", "m5")], m("a", "m1"), 3), [m("b", "m2"), m("c", "m3"), m("d", "m4")]);
const l = [m("a", "1"), m("a", "2"), m("a", "3")];
eq("上移下移，到头了不动", [moved(l, 2, -1), moved(l, 0, 1), moved(l, 0, -1), moved(l, 2, 1)].map((x) => x.map((y) => y.model).join("")), ["132", "213", "123", "123"]);
eq("原来的那份没被改", l.map((x) => x.model).join(""), "123");

const may = (form: typeof was, base = was) => !blocked(form, changesOf(base, form)) && !mustDrop(form, mainOf(form.tune, m("a", "m1")), changesOf(base, form)).length;
eq("名字空着不能存", may({ ...was, name: "  " }), false);
eq("自己选却一个没选不能存", may({ ...was, fallback: { mode: "own", list: [] } }), false);
eq("默认模型不能当备用", [may({ ...was, fallback: { mode: "own", list: [m("a", "m1")] } }), may({ ...own, tune: { ...m("c", "m3"), effort: "" } }, own), may({ ...own, tune: { ...m("a", "m9"), effort: "" } }, own)], [false, false, true]);
const odd = { ...was, fallback: { mode: "own" as const, list: [m("a", "m1")] } };
eq("原来就和默认模型一样的，不妨碍改别的", may({ ...odd, name: "新名字" }, odd), true);

const box = new Map<string, string>();
(globalThis as { localStorage?: unknown }).localStorage = { getItem: (k: string) => box.get(k) ?? null, setItem: (k: string, v: string) => box.set(k, v), removeItem: (k: string) => box.delete(k) };
keepDraft("h/a", { change: { name: "甲" } });
keepDraft("h/b", { change: { duty: "" }, sent: true });
eq("改了一半的和交出去的分得清", [draftOf("h/a"), draftOf("h/b"), draftOf("h/c") ?? null, openEdits()], [{ change: { name: "甲" } }, { change: { duty: "" }, sent: true }, null, ["h/b"]]);
keepDraft("h/a", { change: {} });
keepDraft("h/b", null);
eq("没有改过的就不留", [...box.keys()], []);
box.set("aleph.bot.edit", "坏的");
eq("存坏了就当没有", [draftOf("h/a") ?? null, openEdits()], [null, []]);

if (fail) process.exit(1);
