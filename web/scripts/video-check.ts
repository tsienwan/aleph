// 兼容性判断只模拟设备能力，不依赖本机安装的编码器或公网文件。
import assert from "node:assert/strict";
import { filePosition, saveFilePosition } from "../src/filePosition.ts";
import { canStart, conversionStart, initialPosition, isTransportStream, playableMP4, playbackMode, unsupportedContainer, wholeDuration } from "../src/compatibility.ts";
import { containsTime, openLive } from "../src/livePlayback.ts";
import { watchForeground } from "../src/playbackRecovery.ts";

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

const ten = { ...clip, video: "hevc", pixel: "yuv420p10le", profile: "Main 10", channels: 6, audio: "ac3" };
const main10 = (mime: string) => mime.includes("hvc1.2.") ? "probably" : can(mime);
assert.deepEqual(playableMP4(main10), ["h264", "hevc10", "vp9"]);
assert.equal(await playbackMode(ten, "sample.mkv", main10), "remux");
assert.equal(await playbackMode(ten, "sample.mkv", () => "probably", { decodingInfo: async () => ({ supported: false }) }), "encode");
assert.equal(await playbackMode({ ...ten, pixel: "yuv420p12le" }, "sample.mkv", main10), "encode");
assert.equal(conversionStart(73.3029), 73.3029);
assert.equal(conversionStart(3), 3);
assert.equal(conversionStart(-3), 0);
assert.equal(conversionStart(Infinity), 0);
assert.equal(canStart(0, 0), false);
assert.equal(canStart(2, 0), true);
assert.equal(canStart(4, 73.3029, 69), false);
assert.equal(canStart(8, 73.3029, 66), true);
assert.equal(canStart(124, 73.3029), true);
assert.equal(wholeDuration(6, { state: "running", start: 73 }), 0);
assert.equal(wholeDuration(6, { state: "running", start: 73, duration: 480 }), 480);
assert.equal(wholeDuration(407, { state: "done", start: 73 }), 480);
assert.equal(wholeDuration(Infinity, { state: "done", start: 73 }), 0);
assert.equal(wholeDuration(480), 480);
assert.deepEqual(initialPosition(0, 42, 480), { time: 42, skipped: true });
assert.deepEqual(initialPosition(73, 42, 480), { time: 73, skipped: false });
assert.deepEqual(initialPosition(477, 42, 480), { time: 42, skipped: true });
assert.deepEqual(initialPosition(477, 0, 480), { time: 0, skipped: false });
assert.deepEqual(initialPosition(0, 42, 50), { time: 0, skipped: false });
assert.deepEqual(initialPosition(73, 42, 0), { time: 73, skipped: false });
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

// 用可推进的计时器模拟手机挂起、恢复和清单延迟，不访问真实视频源。
const timers = new Map<number, { fn: () => void; ms: number; repeat: boolean }>();
let next = 0;
function schedule(fn: () => void, ms: number, repeat = false) {
  timers.set(++next, { fn, ms, repeat });
  return next;
}
function tick(ms: number) {
  const matches = [...timers].filter(([, t]) => t.ms === ms);
  assert.equal(matches.length, 1);
  const [id, t] = matches[0];
  if (!t.repeat) timers.delete(id);
  t.fn();
}
const view = Object.assign(new EventTarget(), {
  setTimeout: schedule, setInterval: (fn: () => void, ms: number) => schedule(fn, ms, true),
  clearTimeout: (id: number) => timers.delete(id), clearInterval: (id: number) => timers.delete(id),
});
const doc = Object.assign(new EventTarget(), { hidden: false });
Object.assign(globalThis, { window: view, document: doc });
const visible = (show: boolean) => {
  doc.hidden = !show;
  doc.dispatchEvent(new Event("visibilitychange"));
};
let loads = 0;
const video = Object.assign(new EventTarget(), {
  currentTime: 175, readyState: 2, paused: false, muted: false, playbackRate: 1.25, defaultPlaybackRate: 1.25,
  seeking: false, videoWidth: 1280,
  buffered: { length: 0, start: () => 0, end: () => 103 },
  seekable: { length: 0, start: () => 0, end: () => 930 },
  getAttribute: () => "live.m3u8", load() { loads++; },
  play() { video.paused = false; return Promise.resolve(); }, pause() { video.paused = true; },
});
const media = video as unknown as HTMLVideoElement;
const controller = new AbortController();
const resumed: number[] = [];
let ready = 174;
const watcher = watchForeground(media, controller.signal, time => {
  if (!canStart(ready, time)) return false;
  resumed.push(time);
  return true;
});
visible(false);
visible(true);
view.dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
tick(2500); // 两种返回通知只检查一次，尚未转到 2:55
assert.deepEqual(resumed, []);
ready = 930;
tick(2500);
assert.deepEqual(resumed, [175]);
assert.equal(timers.size, 0);
video.paused = true;
visible(false);
visible(true);
assert.equal(timers.size, 0);
video.paused = false;
video.dispatchEvent(new Event("play"));
video.currentTime++;
tick(2500); // 正常播放不换源
video.dispatchEvent(new Event("pause"));
assert.equal(timers.size, 0);
visible(false);
visible(true);
video.currentTime = 0;
video.readyState = 0;
video.dispatchEvent(new Event("emptied"));
assert.equal(watcher.position(), 176); // 返回后系统清零，切换到成片也能取到原断点
tick(2500);
assert.deepEqual(resumed, [175, 176]);
for (const event of ["seeking", "ended"]) {
  visible(false);
  visible(true);
  video.dispatchEvent(new Event(event));
  assert.equal(timers.size, 0);
}
view.dispatchEvent(Object.assign(new Event("pagehide"), { persisted: true }));
view.dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
assert.equal(timers.size, 1);
controller.abort();
assert.equal(timers.size, 0);

// 原生 HLS 的第一份元数据还没有可定位区间，不能因此重做转码。
let opened = 0, failed = 0, wantsPlay = true;
video.readyState = 2;
const locate = () => openLive(media, "live.m3u8", 175, () => wantsPlay, () => opened++, () => failed++);
locate();
video.dispatchEvent(new Event("loadedmetadata"));
tick(150);
assert.equal(video.currentTime, 0);
assert.equal(failed, 0);
video.seekable.length = 1;
tick(150);
assert.equal(video.currentTime, 175);
wantsPlay = false; // 预读期间睡眠定时到点
video.dispatchEvent(new Event("seeked"));
assert.equal(opened, 1);
assert.equal(loads, 1);
assert.equal(video.paused, true);
assert.equal(video.muted, false);
assert.equal(video.playbackRate, 1.25);
assert.equal(timers.size, 0);
video.currentTime = 0;
video.seekable.length = 0;
locate();
video.dispatchEvent(new Event("loadedmetadata"));
visible(false);
assert.equal(timers.size, 0); // 后台不轮询、不超时
visible(true);
tick(6500);
assert.equal(failed, 1);
assert.equal(timers.size, 0);
const release = locate();
video.dispatchEvent(new Event("loadedmetadata"));
release();
assert.equal(timers.size, 0);
assert.equal(video.muted, false);
assert.equal(failed, 1);

// 断点 6:39，服务端从 6:38 的关键帧开始，已发布至 8:21。
// 清单尚未报告可定位范围，但解码器已经读到了断点。不能继续等清单或重做转换。
video.currentTime = 0;
video.readyState = 1;
video.buffered.length = 1;
openLive(media, "live.m3u8?at=1", 1, () => true, () => opened++, () => failed++);
video.dispatchEvent(new Event("loadedmetadata"));
assert.equal(opened, 1); // 元数据和写入 currentTime 都不能代表画面已就绪
video.readyState = 2;
video.currentTime = 1.12;
video.dispatchEvent(new Event("loadeddata"));
assert.equal(opened, 2);
assert.equal(failed, 1);
assert.equal(video.muted, false);
assert.equal(timers.size, 0);

// 已缓存的长任务要用相对时间定位。即使漏发 seeked，也能凭实际帧恢复。
video.currentTime = 0;
video.buffered.length = 0;
video.seekable.length = 1;
openLive(media, "live.m3u8?at=399", 399, () => true, () => opened++, () => failed++);
video.dispatchEvent(new Event("loadedmetadata"));
assert.equal(video.currentTime, 399);
video.seeking = true;
tick(150);
assert.equal(opened, 2);
video.seeking = false;
tick(150);
assert.equal(opened, 3);
assert.equal(timers.size, 0);

// 只有已缓冲范围而不可跳转时，静音解出关键帧到断点之间的短片段。
video.currentTime = 0;
video.seekable.length = 0;
video.buffered.length = 1;
openLive(media, "live.m3u8?at=1", 1, () => true, () => opened++, () => failed++);
video.dispatchEvent(new Event("loadeddata"));
assert.equal(video.currentTime, 0);
assert.equal(video.muted, true);
visible(false);
assert.equal(timers.size, 0);
visible(true);
video.currentTime = 1;
tick(25);
assert.equal(opened, 4);
assert.equal(video.muted, false);
assert.equal(video.playbackRate, 1.25);
assert.equal(timers.size, 0);

// 拒绝自动播放时不消耗超时预算；用户点播放即可继续使用同一个流。
const play = video.play;
let tap: (() => void) | undefined;
video.play = () => Promise.reject(new DOMException("需要点击", "NotAllowedError"));
video.currentTime = 0;
video.readyState = 0;
video.paused = true;
const blocked = () => openLive(media, "live.m3u8", 1, () => true, () => opened++, () => failed++, retry => { tap = retry; });
blocked();
await Promise.resolve();
assert.ok(tap);
visible(false);
visible(true);
assert.equal(timers.size, 0);
video.play = play;
tap();
assert.equal(tap, undefined);
assert.equal(video.paused, false);
video.readyState = 2;
video.currentTime = 1;
video.dispatchEvent(new Event("canplay"));
assert.equal(opened, 5);
assert.equal(failed, 1);
assert.equal(timers.size, 0);

// 切换片源时，迟来的自动播放拒绝不能覆盖新片源的状态。
video.play = () => Promise.reject(new DOMException("需要点击", "NotAllowedError"));
const stop = blocked();
stop();
await Promise.resolve();
assert.equal(tap, undefined);
assert.equal(failed, 1);
assert.equal(timers.size, 0);
video.play = play;
console.log("✓ 视频编码、音轨、流式续播、切回前台、HLS 断点、.ts 文件识别与独立文件断点");
