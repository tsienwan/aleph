// 字幕解析的检查：构建时用 Node 直接跑（Node 自己去掉类型标注），不需要测试框架。
import { parseSubtitle, pickSubtitle, subLang } from "../src/subs.ts";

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
process.exit(fail ? 1 : 0);
