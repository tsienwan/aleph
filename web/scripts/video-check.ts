// 兼容性判断只模拟设备能力，不依赖本机安装的编码器或公网文件。
import assert from "node:assert/strict";
import { filePosition, saveFilePosition } from "../src/filePosition.ts";
import { containsTime, isTransportStream, liveSource, playableMP4, playbackMode, unsupportedContainer } from "../src/compatibility.ts";

const can = (mime: string) => /avc1\.|mp4a\.|vp09\.|opus/.test(mime) ? "probably" : "";
const clip = { video: "h264", profile: "High", pixel: "yuv420p", width: 1920, height: 1080, audio: "aac", channels: 2, duration: 120 };
assert.deepEqual(playableMP4(can), ["h264", "vp9"]);
assert.deepEqual(playableMP4(() => ""), []);
assert.equal(unsupportedContainer("sample.MKV", can), true);
assert.equal(unsupportedContainer("sample.MKV", () => "maybe"), false);
assert.equal(unsupportedContainer("sample.mp4", can), false);
assert.equal(await playbackMode(clip, "sample.mp4", can), "direct");
assert.equal(await playbackMode({ ...clip, video: "mpeg4" }, "sample.mp4", can), "encode");
assert.equal(await playbackMode({ ...clip, video: "vp8", audio: "vorbis" }, "sample.webm", () => "probably"), "direct");
assert.equal(await playbackMode({ ...clip, pixel: "yuv422p" }, "sample.mp4", can), "encode");
assert.equal(await playbackMode({ ...clip, video: "vp9", audio: "opus" }, "a.webm", can), "direct");
assert.equal(await playbackMode({ ...clip, audio: "" }, "a.mp4", can), "direct");
assert.equal(await playbackMode({ ...clip, audio: "ac3" }, "a.mkv", can), "remux");
assert.equal(await playbackMode({ ...clip, channels: 6 }, "a.mp4", can, { decodingInfo: async (data) => ({ supported: !data.audio }) }), "remux");
assert.equal(await playbackMode({ ...clip, audio: "dts" }, "a.mkv", can), "remux");
assert.equal(await playbackMode({ ...clip, video: "hevc" }, "a.mp4", can), "encode");
assert.equal(await playbackMode({ ...clip, pixel: "yuv420p10le" }, "a.mkv", can), "encode");
assert.equal(await playbackMode(clip, "a.mp4", can, { decodingInfo: async () => ({ supported: false }) }), "encode");
assert.equal(await playbackMode(clip, "a.mp4", can, { decodingInfo: async () => { throw new TypeError(); } }), "direct");

assert.equal(liveSource("a", 0, 0, true), "");
assert.equal(liveSource("a", 2, 0, false), "/api/v1/remux/a/live.mp4");
assert.equal(liveSource("a", 4, 5, false), "");
assert.equal(liveSource("a", 8, 5, false), "/api/v1/remux/a/live.mp4");
assert.equal(liveSource("a", 80, 60, false), "");
assert.equal(liveSource("a", 59, 60, true), "");
assert.equal(liveSource("a", 65, 60, true), "/api/v1/remux/a/live.m3u8");
const ranges = { length: 2, start: (i: number) => [0, 4][i], end: (i: number) => [1, 10][i] };
assert.equal(containsTime(ranges, 0.5), true);
assert.equal(containsTime(ranges, 3), false);
assert.equal(containsTime(ranges, 5), true);
for (const size of [188, 192, 204]) {
  const bytes = new Uint8Array(1024);
  for (let i = size === 192 ? 4 : 0; i < bytes.length; i += size) bytes[i] = 0x47;
  assert.equal(isTransportStream(bytes), true);
}
assert.equal(isTransportStream(new TextEncoder().encode("GetData();\n".repeat(150))), false);
assert.equal(isTransportStream(new Uint8Array([0x47])), false);

const local = new Map<string, string>();
Object.defineProperty(globalThis, "localStorage", { configurable: true, value: { getItem: (k: string) => local.get(k), setItem: (k: string, v: string) => local.set(k, v) } });
const file = "a".repeat(32);
saveFilePosition(file, 27.5, 200);
assert.equal(filePosition(file), 27.5);
assert.equal(filePosition("b".repeat(32)), 0);
assert.equal(filePosition(), 0);
saveFilePosition(file, 198, 200);
assert.equal(filePosition(file), 0);
saveFilePosition("not-a-key", 40, 200);
assert.equal(filePosition("not-a-key"), 0);
console.log("✓ 视频编码、音轨、流式续播、.ts 文件识别与独立文件断点");
