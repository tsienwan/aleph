import { AnimationClip, NumberKeyframeTrack, QuaternionKeyframeTrack, VectorKeyframeTrack } from "three";
import type { KeyframeTrack } from "three";
import type { GLTFParser } from "three/examples/jsm/loaders/GLTFLoader.js";

// 小葵的模型和动作压得很小：量化成整数、和前一个比只存差、低字节和高字节分开放，再由 Brotli 压。这里还原成 three.js 认的数据。
// 全是普通的 JS，不用 wasm（内容安全策略不放开）。

const unzig = (z: number) => (z >>> 1) ^ -(z & 1);

interface Packed {
  t: "idx" | "f32" | "u16" | "w16" | "u8";
  n: number; // 多少个
  c: number; // 每个几个分量
  min?: number[];
  step?: number[];
  full?: number; // w16：四个权重加起来是多少份
}

function decode(p: Packed, b: Uint8Array): ArrayBuffer {
  const { n, c } = p;
  if (p.t === "idx") {
    // 顶点按第一次用到的先后编号：存的是离“下一个新编号”有多远，0 就是新的
    const out = new Uint16Array(n);
    let next = 0;
    for (let i = 0; i < n; i++) {
      const d = b[i] | (b[n + i] << 8);
      out[i] = next - d;
      if (d === 0) next++;
    }
    return out.buffer;
  }
  if (p.t === "u8") {
    const out = new Uint8Array(n * c);
    for (let k = 0; k < c; k++) for (let i = 0; i < n; i++) out[i * c + k] = b[k * n + i];
    return out.buffer;
  }
  const stored = p.t === "w16" ? 3 : c;
  const out = p.t === "f32" ? new Float32Array(n * c) : new Uint16Array(n * c);
  const full = p.full ?? 1;
  for (let k = 0; k < stored; k++) {
    const lo = k * 2 * n;
    const hi = lo + n;
    const min = p.min?.[k] ?? 0;
    const step = p.step?.[k] ?? 1;
    let v = 0;
    for (let i = 0; i < n; i++) {
      v = (v + unzig(b[lo + i] | (b[hi + i] << 8))) & 0xffff;
      out[i * c + k] = p.t === "f32" ? min + v * step : p.t === "u16" ? Math.min(65535, Math.round(min + v * step)) : v;
    }
  }
  // 权重只存前三个，第四个是剩下的；换成 16 位时四个加起来要正好是 65535
  if (p.t === "w16")
    for (let i = 0; i < n; i++) {
      const o = i * 4;
      const last = full - out[o] - out[o + 1] - out[o + 2];
      let sum = 0;
      for (let k = 1; k < 4; k++) sum += out[o + k] = Math.round(((k === 3 ? last : out[o + k]) / full) * 65535);
      out[o] = 65535 - sum;
    }
  return out.buffer;
}

/** packed 是 GLTFLoader 的插件：带 ALEPH_packed 的那几段数据在这里还原。 */
export function packed(parser: GLTFParser) {
  return {
    name: "ALEPH_packed",
    loadBufferView(index: number): Promise<ArrayBuffer> | null {
      const v = parser.json.bufferViews[index] as { buffer: number; byteOffset: number; byteLength: number; extensions?: { ALEPH_packed?: Packed } };
      const p = v.extensions?.ALEPH_packed;
      if (!p) return null;
      return parser.getDependency("buffer", v.buffer).then((buf: ArrayBuffer) => decode(p, new Uint8Array(buf, v.byteOffset, v.byteLength)));
    },
  };
}

interface Head {
  qs: number; // 四元数乘了多少变成整数
  tracks: [string, number][]; // 轨名、几个分量；每个动作都是同样这些轨
  clips: [string, number, number[]][]; // 动作名、多少帧（30fps）、哪几条轨在动
  values: number; // 下面几段各有多少个数
  ranges: number;
  still: number;
  nums: number;
  quats: number;
}

/** clips 把 moves-*.bin 还原成动画。不动的轨只给首尾两帧。 */
export function clips(file: ArrayBuffer): AnimationClip[] {
  const hl = new DataView(file).getUint32(0, true);
  const h = JSON.parse(new TextDecoder().decode(new Uint8Array(file, 4, hl))) as Head;
  let at = 4 + hl;
  const floats = (n: number) => new Float32Array(file, (at += n * 4) - n * 4, n);
  const bytes = (n: number) => new Uint8Array(file, (at += n) - n, n);
  const values = floats(h.values);
  const ranges = floats(h.ranges);
  const still = bytes(h.still);
  const nums = bytes(h.nums);
  const quats = bytes(h.quats);
  let s = 0;
  let r = 0;
  // 时间上按前两帧往后推，存的是和推出来的差多少
  const reader = (b: Uint8Array) => {
    const half = b.length / 2;
    let i = 0;
    return (frames: number, c: number) => {
      const out = new Int32Array(frames * c);
      for (let k = 0; k < c; k++) {
        let p1 = 0;
        let p2 = 0;
        for (let f = 0; f < frames; f++, i++) {
          const v = ((f > 1 ? 2 * p1 - p2 : p1) + unzig(b[i] | (b[half + i] << 8))) & 0xffff;
          p2 = p1;
          p1 = v;
          out[f * c + k] = v;
        }
      }
      return out;
    };
  };
  const readNums = reader(nums);
  const readQuats = reader(quats);
  return h.clips.map(([name, frames, moving]) => {
    const every = Float32Array.from({ length: frames }, (_, i) => i / 30);
    const ends = Float32Array.of(0, (frames - 1) / 30);
    const move = new Set(moving);
    const list: KeyframeTrack[] = h.tracks.map(([track, c], i) => {
      const quat = track.endsWith(".quaternion");
      let times = ends;
      let v: Float32Array;
      if (!move.has(i)) {
        const from = still[s] | (still[h.still / 2 + s] << 8);
        s++;
        v = new Float32Array(c * 2);
        v.set(values.subarray(from, from + c));
        v.set(values.subarray(from, from + c), c);
      } else if (quat) {
        times = every;
        v = Float32Array.from(readQuats(frames, c), (x) => ((x << 16) >> 16) / h.qs);
      } else {
        times = every;
        const min = ranges[r++];
        const step = ranges[r++];
        v = Float32Array.from(readNums(frames, c), (x) => min + x * step);
      }
      return quat ? new QuaternionKeyframeTrack(track, times, v) : track.endsWith(".morphTargetInfluences") ? new NumberKeyframeTrack(track, times, v) : new VectorKeyframeTrack(track, times, v);
    });
    return new AnimationClip(name, (frames - 1) / 30, list);
  });
}
