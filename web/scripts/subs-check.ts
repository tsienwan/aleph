// 字幕解析的检查：构建时用 Node 直接跑（Node 自己去掉类型标注），不需要测试框架。
import { parseSubtitle, pickSubtitle, subLang } from "../src/subs.ts";
import { readSubtitles } from "../src/subtitleReader.ts";
import type { Cue } from "../src/subs.ts";

let fail = 0;
const eq = (name: string, got: unknown, want: unknown) => {
  const g = JSON.stringify(got), w = JSON.stringify(want);
  if (g !== w) { fail++; console.log("FAIL", name, "\n  got ", g, "\n  want", w); } else console.log("ok  ", name);
};

const srt = "\uFEFF1\r\n00:00:01,500 --> 00:00:03,000\r\n<i>你好</i>，{\\an8}世界\r\n第二行 &amp; 1 < 2\r\n\r\n2\r\n00:01:02,000 --> 00:01:04,250\r\nSecond\r\n\r\n3\r\n00:00:05,000 --> 00:00:04,000\r\n倒着的不要\r\n";
eq("srt", parseSubtitle("srt", srt), [
  { start: 1.5, end: 3, text: "你好，世界\n第二行 & 1 < 2" },
  { start: 62, end: 64.25, text: "Second" },
]);

const vtt = "WEBVTT\n\nNOTE 注释\n\n00:01.000 --> 00:02.500 align:start position:10%\nHello <b>there</b>\n\nid-2\n01:00:00.000 --> 01:00:01.000\nLate\n";
eq("vtt", parseSubtitle("vtt", vtt), [
  { start: 1, end: 2.5, text: "Hello there" },
  { start: 3600, end: 3601, text: "Late" },
]);

const ass = `[Script Info]
Title: x

[V4+ Styles]
Format: Name, Fontname
Style: Default,Arial

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:10.00,0:00:12.50,Default,,0,0,0,,{\\fad(200,200)}第一句，带逗号\\N第二行
Dialogue: 1,0:00:10.00,0:00:12.50,Default,,0,0,0,,第一句，带逗号\\N第二行
Dialogue: 0,0:00:05.00,0:00:06.00,Default,,0,0,0,,早一点\\hle
Dialogue: 0,0:00:07.00,0:00:08.00,Default,,0,0,0,,{\\p1}m 0 0 l 100 0 100 100{\\p0}
Comment: 0,0:00:09.00,0:00:09.50,Default,,0,0,0,,注释不要
`;
eq("ass", parseSubtitle("ass", ass), [
  { start: 5, end: 6, text: "早一点 le" },
  { start: 10, end: 12.5, text: "第一句，带逗号\n第二行" },
]);

const subs = [
  { id: "a.srt", label: "", format: "srt" },
  { id: "a.en.srt", label: "en", format: "srt" },
  { id: "a.zh-tw.srt", label: "zh-tw", format: "srt" },
  { id: "a.chs.ass", label: "chs", format: "ass" },
];
for (const [label, want] of [
  ["zh", "中文"], ["chs", "简体中文"], ["zh_TW", "繁体中文"], ["sc", "简体中文"], ["eng", "英语"], ["jp", "日语"], ["chs&eng", "简体中文 + 英语"], ["zh-en", "中文 + 英语"],
  ["pt-BR", "巴西葡萄牙语"], ["en.sdh", "英语 · sdh"], ["", ""], ["特效", ""], ["default", ""], ["v2", ""],
]) eq(`name ${label}`, subLang(label, "zh-CN"), want);
eq("name in de", subLang("zh", "de"), "Chinesisch");

eq("pick zh", pickSubtitle(subs, "zh-CN")?.id, "a.chs.ass");
eq("pick zh hant", pickSubtitle([subs[0], subs[2]], "zh-CN")?.id, "a.zh-tw.srt");
eq("pick en", pickSubtitle(subs, "en")?.id, "a.en.srt");
eq("pick none", pickSubtitle([subs[3]], "en")?.id, "a.chs.ass");
eq("pick empty", pickSubtitle([], "en"), undefined);
eq("pick zh-TW", pickSubtitle(subs, "zh-TW")?.id, "a.zh-tw.srt");
const more = [...subs, { id: "a.default.srt", label: "default", format: "srt" }, { id: "a.ja.srt", label: "ja", format: "srt" }];
eq("pick ja", pickSubtitle(more, "ja")?.id, "a.ja.srt");
eq("pick de falls back to en", pickSubtitle(more, "de")?.id, "a.en.srt"); // default 不能被当成德语

// 每条请求单独放行，模拟换轨、拖动时旧请求晚到。测试不访问真实视频和网盘。
function reader(embedded = true) {
  const ctl = new AbortController();
  const calls: { at: number | null; signal: AbortSignal; quick: boolean; reply: (res: Response) => void }[] = [];
  const shown: Cue[][] = [];
  const states: [boolean, boolean, number | null][] = [];
  const update = readSubtitles({
    embedded, signal: ctl.signal,
    load: (at, signal, quick) => new Promise((reply) => calls.push({ at, signal, quick, reply })),
    parse: (data) => parseSubtitle("vtt", new TextDecoder().decode(data)),
    show: (list) => shown.push(list),
    status: (...values) => states.push(values),
  });
  return {
    calls, states, shown, ctl, update,
    tick: (time: number, shift = 0, playing = true, duration = 600) => update({ time, shift, duration, playing, rate: 1 }),
    reply: async (n: number, response: Response) => {
      calls[n].reply(response);
      await new Promise<void>((resolve) => setImmediate(resolve));
    },
  };
}
const segment = (from: number, until: number, text = "WEBVTT\n\n") => new Response(text, {
  headers: { "X-Aleph-Sub-From": String(from), "X-Aleph-Sub-Until": String(until) },
});
const r = reader();
r.tick(73.2 + 6.2, 1.5);
r.tick(80, 1.5);
eq("resume + conversion start - shift", r.calls.map(c => c.at), [77]);
const overlap = "WEBVTT\n\n02:43.000 --> 02:48.000\n边界\n";
await r.reply(0, segment(67, 167, overlap));
r.tick(155, 0, false);
eq("paused, no prefetch", r.calls.length, 1);
r.tick(155);
r.tick(167);
eq("prefetch once before boundary", r.calls.map(c => c.at), [77, 167]);
await r.reply(1, segment(157, 257, overlap + "\n03:11.000 --> 03:14.000\n下一句\n"));
eq("merge without duplicate", r.shown.at(-1)?.map(c => c.start), [163, 191]);
r.tick(251, 0, true, 257);
eq("no prefetch past end", r.calls.length, 2);
r.tick(410, -3);
r.update(null);
r.tick(0, 2);
eq("seek abort and clamp", [r.calls[2].at, r.calls[2].signal.aborted, r.calls[3].at], [413, true, 0]);
await r.reply(3, segment(0, 90));
await r.reply(2, new Response(vtt));
r.tick(51);
eq("empty segment cached, late reply ignored", [r.calls.length, r.shown.length, r.states.at(-1)], [4, 3, [false, false, null]]);
r.tick(248); // 之前的三段连起来覆盖到 257
await r.reply(4, new Response(null, { status: 503 }));
r.tick(250);
eq("no prefetch error or retry loop", [r.calls.length, r.states.at(-1)], [5, [false, false, null]]);
r.tick(260);
r.ctl.abort();
await r.reply(5, new Response(vtt));
eq("switch track abort", [r.calls[5].signal.aborted, r.shown.length], [true, 3]);

const cached = reader();
cached.tick(51);
await cached.reply(0, new Response(vtt));
cached.tick(421);
eq("full cache ignores seeks", [cached.calls.length, cached.shown[0].length], [1, 2]);
const outside = reader(false);
outside.tick(300);
eq("external unchanged", outside.calls.map(c => c.at), [null]);
await outside.reply(0, new Response(srt));
eq("external cues", outside.shown[0].length, 2);

const short = reader();
short.tick(45);
await short.reply(0, segment(35, 65));
short.tick(51);
eq("high bitrate prefetch uses actual end", short.calls[1]?.at, 65);
eq("short initial load, normal prefetch", short.calls.map(c => c.quick), [true, false]);
short.update(null);
short.tick(420);
await short.reply(2, new Response(null, { status: 504 }));
short.tick(421);
eq("timeout does not start full extraction", [short.calls.length, short.states.at(-1)], [3, [false, true, null]]);
short.tick(48);
eq("seek back into cache clears failure", short.states.at(-1), [false, false, null]);
const rapid = reader();
rapid.tick(73);
rapid.tick(78);
rapid.tick(83);
rapid.tick(99);
eq("reuse nearby load but cancel after large seek", rapid.calls.map(c => [c.at, c.signal.aborted]), [[73, true], [99, false]]);
rapid.ctl.abort();
const invalid = reader();
invalid.tick(120);
await invalid.reply(0, segment(0, 90, vtt));
eq("unrelated segment rejected", [invalid.shown.length, invalid.states.at(-1)], [0, [false, true, null]]);

const fallback = reader();
fallback.tick(9);
await fallback.reply(0, new Response(null, { status: 422 }));
await fallback.reply(1, Response.json({ progress: 0.4 }, { status: 202 }));
fallback.tick(150);
eq("whole track fallback", [fallback.calls.map(c => c.at), fallback.states.at(-1)], [[9, null], [true, false, 0.4]]);
const stopped = reader();
stopped.tick(18);
await stopped.reply(0, Response.json({ progress: 0.1 }, { status: 202 }));
stopped.ctl.abort();
await new Promise((resolve) => setTimeout(resolve, 2050));
eq("only active fallback polls", [fallback.calls[2]?.at, stopped.calls.length], [null, 1]);
await fallback.reply(2, new Response(vtt));
eq("clear extraction progress", fallback.states.at(-1), [false, false, null]);
process.exit(fail ? 1 : 0);
