// 设备能力按当前浏览器询问，不用 UA 或扩展名猜测具体编码。
export interface Probe {
  video: string;
  audio: string;
  channels: number;
  pixel: string;
  profile: string;
  duration: number;
  width: number;
  height: number;
}

type CanPlay = (mime: string) => string;

const videoTags = {
  h264: "avc1.640028",
  hevc: "hvc1.1.6.L120.B0",
  vp9: "vp09.00.40.08",
  av1: "av01.0.08M.08",
};

const audioTags: Record<string, string> = {
  aac: "mp4a.40.2",
  mp3: "mp4a.6B",
  ac3: "ac-3",
  eac3: "ec-3",
  opus: "opus",
  flac: "flac",
};

const content = (type: string, tag: string) => `${type}; codecs="${tag}"`;

export function playableMP4(can: CanPlay) {
  return Object.entries(videoTags).filter(([, tag]) => can(content("video/mp4", tag))).map(([name]) => name);
}

// 是否支持对这份片源直接解码。音轨不支持时只需换封装并转声音。普通 MP4 探测失败也不拦截原片。
export async function playbackMode(probe: Probe, name: string, can: CanPlay, caps?: MediaCapabilities) {
  const { video, audio, width, height, profile, pixel } = probe;
  const webm = /\.webm$/i.test(name);
  let tag: string = webm && video === "vp8" ? "vp8" : videoTags[video as keyof typeof videoTags];
  // 检出了编码但没有匹配的解码能力，或色度采样与常见浏览器支持的 4:2:0 不同。
  if (!tag || /422|444|gbrp/.test(pixel)) return "encode";
  if (/10|12/.test(pixel)) {
    if (video === "h264") return "encode";
    if (video === "hevc") tag = "hvc1.2.4.L120.B0";
    if (video === "vp9") tag = "vp09.02.40.10";
    if (video === "av1") tag = "av01.0.08M.10";
  } else if (video === "h264" && /baseline|main/i.test(profile)) {
    tag = /baseline/i.test(profile) ? "avc1.42E01F" : "avc1.4D401F";
  }
  if (tag) {
    const contentType = content(webm ? "video/webm" : "video/mp4", tag);
    if (!can(contentType)) return "encode";
    if (caps?.decodingInfo && width && height) {
      // 只有明确不支持才强转。是否省电、估算码率下是否流畅，不能用来断定解不了。
      try {
        const result = await caps.decodingInfo({
          type: "file",
          video: { contentType, width, height, bitrate: Math.max(500000, width * height * 4), framerate: 30 },
        });
        if (!result.supported) return "encode";
      } catch { /* 有的设备不实现本地文件的检测，保留 canPlayType 的结果。 */ }
    }
  }
  if (audio && !(webm && audio === "vorbis")) {
    const codec = audioTags[audio];
    const contentType = content(webm ? "audio/webm" : "audio/mp4", codec);
    if (!codec || !can(contentType)) return "remux";
    if (probe.channels > 2 && caps?.decodingInfo) {
      try {
        const result = await caps.decodingInfo({ type: "file", audio: { contentType, channels: String(probe.channels) } });
        if (!result.supported) return "remux";
      } catch { /* 旧浏览器不支持多声道检测时，保留原来的判断。 */ }
    }
  }
  return "direct";
}

export function unsupportedContainer(name: string, can: CanPlay) {
  if (/\.mkv$/i.test(name)) return !can("video/x-matroska");
  if (/\.ts$/i.test(name)) return !can("video/mp2t");
  if (/\.webm$/i.test(name)) return !can("video/webm");
  return /\.(avi|flv|wmv)$/i.test(name);
}

// 传输流由等长的包组成，开头有同步字节 0x47，蓝光的 192 字节包前另有 4 字节时间戳。
export function isTransportStream(head: Uint8Array): boolean {
  return [188, 192, 204].some((size) => {
    const offset = size === 192 ? 4 : 0;
    return [0, 1, 2, 3].every((i) => head[offset + i * size] === 0x47);
  });
}

// 流式 MP4 不能任意跳转，只有很靠前的位置值得等开头缓冲后尝试续播。
// HLS 可以直接续播，但不能跳到尚未转换的位置。
export function liveSource(id: string, ready: number, resume: number, hls: boolean) {
  if (!(ready > 0) || (!hls && resume > 10) || (resume > 0 && ready < resume + 1)) return "";
  return `/api/v1/remux/${id}/live.${hls ? "m3u8" : "mp4"}`;
}

export function containsTime(ranges: TimeRanges, time: number) {
  for (let i = 0; i < ranges.length; i++) if (ranges.start(i) <= time && ranges.end(i) >= time) return true;
  return false;
}
