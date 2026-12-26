import { Group, MathUtils, type Object3D } from "three";
import type { Costume } from "./characters";
import { Tailor, type Weights } from "./tailor";

const { sin, cos, PI } = Math;
const { smoothstep } = MathUtils;
const tau = 2 * PI;
const white = 0xfbfaff, pearl = 0xe1dfed, gold = 0xffd58a;

// 在绑定空间量裁，单位为身高的千分之一。两只鞋底和原鞋同高，靴筒随小腿，
// 鞋掌随脚，膝盖和脚踝只在关节附近混合。每套双腿与鞋袜合为一张蒙皮。
export function buildFootwear(rig: Object3D, id: Costume): Group {
  const cloth = new Tailor(rig);
  const tide = id === "tide", frost = id === "frost";
  for (const side of [1, -1]) {
    const leg = side > 0 ? "left" : "right";
    const foot = leg + "Foot", shin = leg + "LowerLeg", thigh = leg + "UpperLeg";
    function weights(y: number, z: number): Weights {
      // 原动作着地按鞋跟到脚尖的一段滚动混合设计，后跟比前掌更多地受脚踝牵引。
      if (y < 82) {
        const heel = Math.max(0, 1 - z / 130);
        const ankle = .04 + .36 * heel ** 1.22;
        const t = ankle + (1 - ankle) * smoothstep(y, 40, 82);
        return [[foot, 1 - t], [shin, t]];
      }
      const [a, b, t] = y < 240 ? [shin, thigh, smoothstep(y, 130, 206)] : [thigh, "hips", smoothstep(y, 248, 309)];
      return [[a, 1 - t], [b, t]];
    }
    const point = (x: number, y: number, z: number, color: number, light = 1) =>
      cloth.vertex(side * x * .001, y * .001, z * .001, color, light, weights(y, z));
    const cx = (y: number) => y > 168 ? 55 - .04 * (y - 168) : 62 - .065 * (y - 60);
    const light = (a: number) => .72 + .24 * cos(a) - .09 * side * sin(a);
    const row = (n: number, at: (angle: number) => number) =>
      Array.from({ length: n }, (_, i) => at(tau * i / n));
    const join = (...rings: number[][]) => {
      for (let i = 1; i < rings.length; i++) cloth.join(rings[i - 1], rings[i]);
    };
    // 用斜切的椭圆环描出鞋跟、圆头、足背和腿。鞋楦前宽后窄，鞋尖略向外。
    function ring(y: number, rx: number, z: number, rz: number, color: number, shade = 1, slope = 0) {
      return row(20, a => {
        const front = cos(a), depth = z + rz * front;
        const x = y < 60 ? 62 + .054 * (depth - 33) : cx(y);
        const width = rx * (1 + (y < 52 ? .11 * front : 0));
        return point(x + width * sin(a), y - front * slope, depth, color, shade * light(a));
      });
    }
    const sole = frost ? 0x678887 : tide ? 0x191d33 : 0x251e3b;
    const upper = frost ? white : tide ? 0x2b365c : 0x473c68;
    const sock = ring(101, 32.5, 32, 32.5, frost || tide ? pearl : upper);
    const bottom = row(20, a => {
      const z = 64 + 63 * cos(a);
      return point(62 + .054 * (z - 33) + 33 * sin(a) * (1 + .11 * cos(a)),
        3.6 + .8 * smoothstep(z, 42, 96) + 1.5 * (1 - smoothstep(z, 0, 40)), z, sole, .65);
    });
    for (let j = 2; j < bottom.length; j++) cloth.tri(bottom[0], bottom[j - 1], bottom[j]);
    join(bottom, ring(6, 34, 64, 63, sole), ring(12, 35, 64, 63, sole, 1.22),
      ring(13, 35, 64, 63, frost ? 0xc2d9da : sole, 1.15), ring(15, 34, 64, 62, upper, .64),
      ring(23, 34, 64, 61, upper), ring(31, 33, 62, 58, upper, 1.22, 4),
      ring(38, 31, 53, 50, upper, 1.32, 5), ring(41, 30, 43, 38, upper, 1, 4),
      ring(42, 29, 42, 37, frost ? pearl : sole, .95, 4),
      ring(43, 28, 41, 36, tide ? pearl : upper, .89, 4),
      ring(54, 28, 36, 31, tide ? white : upper, 1, 3),
      ring(66, 29, 33, 30, tide ? white : upper),
      ring(80, 30, 32, 31, tide ? white : upper, .88),
      ring(82, 31, 32, 31, tide ? white : upper, .7),
      ring(97, 32, 32, 32, frost || tide ? white : upper, .94), sock);
    // 弧形漆皮上的两小片反光，沿鞋尖与鞋面共用同一组权重。
    if (!frost) for (const dir of [-1, 1]) {
      const angle = dir * .68;
      const gleam = row(10, a => {
        const at = angle + .145 * sin(a);
        const z = 63 + 59 * cos(at) + 1.6 * cos(a);
        return point(62 + .054 * (z - 33) + 33.5 * sin(at) * (1 + .11 * cos(at)),
          32 - 4 * cos(at) - 1.35 * cos(a), z, tide ? 0x606a89 : 0x74678b);
      });
      for (let j = 2; j < gleam.length; j++) cloth.tri(gleam[0], gleam[j - 1], gleam[j]);
    }

    // 膝头朝前泛红，腿弯略收。大腿朝裙口渐宽，裙底有一层暖色的投影。
    const hem = tide ? 165 : frost ? 212 : 198;
    const skin = (y: number, r: number, z: number, color: number, slope = 0) => row(20, a => {
      const shadow = smoothstep(y, hem - 29, hem + 3);
      const pink = Math.exp(-(((y - 162) / 13) ** 2)) * Math.max(0, cos(a)) ** 4;
      const tint = color - (Math.round(28 * pink + 25 * shadow) << 8) - Math.round(20 * pink + 22 * shadow);
      return point(cx(y) + r * sin(a), y - slope * cos(a), z + (r + 1) * cos(a),
        tint, (1.07 - .23 * shadow) * light(a));
    });
    join(sock,
      ring(102, 33, 32, 33, tide ? 0xe6bfaf : frost ? pearl : 0x514169),
      tide ? skin(109, 33.3, 32, 0xffe6d4) : ring(112, 34, 32, 34, frost ? white : 0x514468),
      id === "star" ? ring(130, 36.5, 32, 36.5, 0x5e4a74, .99, 3) : skin(122, 35, 32, 0xffecdb),
      id === "star" ? ring(132, 36.5, 32, 36.5, 0x2a2447, .9, 3) : skin(132, 35.5, 32, 0xffefdc),
      skin(134, 35.5, 32, id === "star" ? 0xefd1be : 0xffefdc, id === "star" ? 3 : 0),
      skin(146, 33.6, 33, 0xffedda), skin(155, 33.4, 34, 0xffedda), skin(162, 34, 35, 0xffedda),
      skin(170, 35, 35, 0xffefdd), skin(180, 36.5, 33, 0xffecdb), skin(198, 40, 32, 0xfff0df), skin(221, 42, 30, 0xffe9d4),
      skin(256, 44, 28, 0xffe5d0), skin(287, 44, 26, 0xffe1ce), skin(312, 39, 24, 0xffe1ce));

    // 扣饰朝外倾，让正面和斜侧面都能看到厚度。四角、五角星和圆扣共用一个镶边。
    function charm(x: number, y: number, z: number, angle: number, radius: number, tips: number, fill: number, rim: number) {
      const n = tips > 0 ? tips * 2 : tips < 0 ? 4 : 12;
      const dot = (u: number, h: number, d: number, color: number, value: number) =>
        point(x + u * cos(angle) + d * sin(angle), y + h, z - u * sin(angle) + d * cos(angle), color, value);
      const edge = (scale: number, d: number, color: number) => row(n, a => {
        const r = radius * scale * (tips > 0 && cos(a * tips) < 0 ? .45 : 1);
        if (tips < 0) a += .27;
        return dot(r * sin(a), r * cos(a), d, color, .89 + .24 * cos(a));
      });
      const inner = edge(.73, 1.6, fill);
      join(edge(1, -1.6, rim), edge(1, .8, rim), inner);
      const top = dot(0, 0, 2.6, fill, 1.25);
      inner.forEach((v, i) => cloth.tri(v, inner[(i + 1) % n], top));
    }
    // 沿脚背贴弧形压条。鞋带与扣带在脚踝处采用与鞋面一致的权重。
    function strap(y: number, color: number) {
      const edge = (offset: number, value: number, depth = 0) => Array.from({ length: 17 }, (_, i) => {
        const a = (i - 8) * .21, height = y + 12 * cos(a) + offset;
        const arch = 32 + Math.max(0, 55 - height) * .72 + depth;
        return point(63 + (30 + depth) * sin(a), height, 36 + arch * cos(a), color, value);
      });
      const rows = [edge(-5, .45, -5), edge(-5, .68, 1), edge(4, 1.32, 1), edge(5, .8, -4)];
      for (let i = 1; i < rows.length; i++) cloth.join(rows[i - 1], rows[i], false);
    }
    if (tide) {
      // 十道卷起的白色荷叶，褶缝处带蓝灰色内衬。
      const frill = (r: number, y: number, flare: number, color: number) => row(40, a => {
        const wave = cos(10 * a), radius = r + flare * wave;
        return point(cx(y) + radius * sin(a), y - flare * wave, 32 + radius * cos(a), color, light(a) + .12 * wave);
      });
      join(frill(32, 89, .2, 0xa4aec9), frill(40, 88, 2.3, 0xacb3cd),
        frill(40.5, 90, 2.3, white), frill(35, 100, .75, white), frill(32, 101, 0, pearl));
      strap(44, 0x283054);
      charm(92, 47, 55, 1.02, 7, 0, 0x21213d, gold);
    } else {
      // 靴筒外翻，两片前襟在正面分开。白龙靴银边，星铃靴金边。
      const cuff = (y: number, r: number, opening: number, color: number, shade: number) =>
        Array.from({ length: 33 }, (_, i) => {
          const a = opening + (tau - 2 * opening) * i / 32;
          return point(cx(y) + r * sin(a), y - 6 * cos(a), 32 + r * cos(a), color, shade * light(a));
        });
      const top = frost ? 114 : 85, edge = frost ? 0xa39ab9 : gold;
      const rows = [cuff(top - 24, 29, .35, sole, .7), cuff(top - 24, 40, .35, edge, 1),
        cuff(top - 21, 40, .35, edge, 1.1), cuff(top - 20, 40, .35, upper, .88),
        cuff(top - 1, 38, .10, upper, 1.13), cuff(top, 37, .1, edge, 1), cuff(top - 3, 30, .1, edge, .7)];
      for (let i = 1; i < rows.length; i++) cloth.join(rows[i - 1], rows[i], false);
      for (const end of [0, 32]) {
        const [lo, hi] = [rows[0][end], rows[6][end]];
        cloth.tri(lo, rows[1][end], rows[4][end]);
        cloth.tri(lo, rows[4][end], hi);
        const dir = end ? -1 : 1;
        const line = (u: number) => [point(cx(top - 27) + dir * (13 + u), top - 27, 70.8, edge),
          point(cx(top - 7) + dir * (3.7 + u), top - 7, 70.4, edge)];
        cloth.join(line(0), line(2.4), false);
      }
      if (frost) {
        // 三道青绿色交叉鞋带，沿圆柱靴筒上行，贴在两列银色鞋眼之间。
        for (let i = 0; i < 4; i++) for (const dir of [-1, 1]) {
          const y = 46 + i * 15;
          charm(cx(y) + dir * 11, y, 62 + (i ? 0 : 7), dir * .32, 3.5, 0, 0x375d54, 0xa2a2be);
          if (i === 3) continue;
          const lace = (h: number, color: number) => Array.from({ length: 7 }, (_, j) => {
            const t = j / 6, x = dir * (11 - 22 * t), height = y + 15 * t;
            return point(cx(height) + x, height + h, 64.9 - .018 * x * x + .72 * dir + Math.max(0, 57 - height - h) * .68, color);
          });
          const ribbon = lace(0, 0x76c7b1);
          cloth.join(lace(-2.9, 0x194f4e), ribbon, false);
          cloth.join(ribbon, lace(2.9, 0x204943), false);
        }
      } else {
        strap(39, 0x302748);
        charm(86, 46, 69, .73, 9, -1, 0x413865, gold);
        charm(97, 51, 48, .57, 11, 5, 0xffdf8d, 0xb0764d);
        charm(63, 58, 68, 0, 4.8, 4, gold, 0xe6ac70);
        charm(80, 116, 60, .62, 8, 4, gold, 0xe7b781);
        charm(71, 105, 65, .36, 3.5, 4, gold, 0xe7b781);
        charm(78, 100, 62, .57, 2.2, 4, gold, 0xe7b781);
      }
    }
  }
  const group = new Group();
  group.name = "footwear-" + id;
  group.add(cloth.mesh());
  rig.getObjectByName("sunny")!.parent!.add(group);
  return group;
}
