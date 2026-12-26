import * as THREE from "three";
import type { Costume } from "./characters";
import { Tailor, type Weights } from "./tailor";

type Point = [number, number, number];
type Path = (u: number) => Point;
const tau = Math.PI * 2;
const { sin, cos, abs } = Math;
const white = 0xfffdfb, pearl = 0xf5f2ff, silver = 0xb2a9cc;
const blue = 0x394771, navy = 0x20294d, violet = 0x393460, plum = 0x252146;
const gold = 0xffcc84, skin = 0xffe2d4;
const unit = (n: number) => Math.min(1, Math.max(0, n));
const mix = (a: number, b: number, t: number) => a + (b - a) * t;
const blend = (a: string, b: string, k: number): Weights =>
  k <= 0 ? [[a, 1]] : k >= 1 ? [[b, 1]] : [[a, 1 - k], [b, k]];

// 裁片在绑定姿势下以千分之一身高为单位。腰线与裙身的权重相同。
function trunk(y: number): Weights {
  if (y < 396) return blend("spine", "hips", (396 - y) / 31);
  if (y > 540) return blend("neck", "head", (y - 540) / 45);
  if (y > 506) return blend("chest", "neck", (y - 506) / 32);
  return blend("spine", "chest", (y - 396) / 52);
}

const profile = [
  // 高度、横半径、前后半径、中心深度
  [350, 110, 94, 43], [365, 100, 85, 43], [372, 95, 80, 43],
  [396, 80, 68, 44], [418, 78, 65, 44], [452, 88, 68, 44],
  [482, 89, 62, 41], [501, 83, 54, 38], [515, 66, 43, 35],
  [524, 34, 31, 34], [555, 31, 30, 34], [590, 33, 33, 34],
];
function body(a: number, y: number, r = 0): Point {
  const j = profile.findIndex(p => p[0] >= y);
  const b = profile[j], p = profile[Math.max(0, j - 1)];
  const u = unit((y - p[0]) / (b[0] - p[0] || 1));
  return [sin(a) * (mix(p[1], b[1], u) + r), y, mix(p[3], b[3], u) + cos(a) * (mix(p[2], b[2], u) + r)];
}

// 贴合前片的饰物按实际宽度量裁，经过肩颈时不随半径收缩。
function facing(x: number, y: number, lift: number): Point {
  const width = body(Math.PI / 2, y)[0];
  const [,, z] = body(Math.asin(x / width), y);
  return [x, y, z + lift];
}

export function buildBodice(rig: THREE.Object3D, id: Costume): THREE.Group {
  const cloth = new Tailor(rig);
  const sailor = id === "tide", frost = id === "frost";
  const base = sailor ? blue : frost ? pearl : violet;
  const shade = (a: number) => .79 + .18 * cos(a + .45) + .045 * cos(3 * a + 1);
  function vertex([x, y, z]: Point, c: number, l = 1, weights?: Weights) {
    return cloth.vertex(x / 1000, y / 1000, z / 1000, c, l, weights ?? trunk(y));
  }
  function grid(cols: number, rows: number, point: (u: number, v: number) => number, loop = true) {
    let last: number[] = [];
    for (let j = 0; j <= rows; j++) {
      const line = Array.from({ length: cols + (loop ? 0 : 1) }, (_, i) => point(i / cols, j / rows));
      if (j) cloth.join(last, line, loop);
      last = line;
    }
  }
  // 包边和锁链沿切线扫掠，转弯后保留前一段的朝向，侧面亦可见。
  function piping(path: Path, n: number, radius: number, color: number, weights?: Weights) {
    let normal = new THREE.Vector3(0, 0, 1);
    for (let j = 0, prev: number[] = []; j <= n; j++) {
      const t = j / n, [x, y, z] = path(t);
      const axis = new THREE.Vector3(...path(unit(t + .001))).sub(new THREE.Vector3(...path(unit(t - .001)))).normalize();
      if (abs(axis.dot(normal)) > .999) normal.set(0, 1, 0);
      const side = new THREE.Vector3().crossVectors(normal, axis).normalize();
      normal = new THREE.Vector3().crossVectors(axis, side);
      const row = Array.from({ length: 6 }, (_, i) => {
        const a = tau * i / 6, offset = side.clone().multiplyScalar(sin(a)).addScaledVector(normal, cos(a));
        return vertex([x + radius * offset.x, y + radius * offset.y, z + radius * offset.z], color,
          .78 + .26 * offset.z + .35 * offset.y, weights);
      });
      if (j) cloth.join(prev, row);
      prev = row;
    }
  }
  function bead([x, y, z]: Point, rx: number, ry: number, rz: number, c: number, w?: Weights) {
    grid(rx < 5 ? 7 : 12, rx < 5 ? 4 : 7, (u, v) => {
      const a = tau * u, b = (v - .5) * 3.13;
      return vertex([x + rx * sin(a) * cos(b), y + ry * sin(b), z + rz * cos(a) * cos(b)], c,
        .76 + .31 * cos(a + .4) * cos(b - .5) + .3 * sin(b), w);
    });
  }
  function facet(outline: Point[], middle: Point, c: number, w?: Weights) {
    outline.forEach((p, i) => {
      const q = outline[(i + 1) % outline.length], light = i % 2 ? .74 : 1.06;
      cloth.tri(vertex(p, c, .77 * light, w), vertex(q, c, .78 * light, w), vertex(middle, c, 1.35 * light, w));
    });
  }
  function star([x, y, z]: Point, r: number, points = 4, w?: Weights) {
    const tips = Array.from({ length: 2 * points }, (_, i): Point => {
      const a = i * Math.PI / points;
      const size = i % 2 ? (points === 5 ? .5 : .37) * r : r;
      return [x + size * sin(a), y + size * cos(a) * (points === 5 ? 1 : 1.17), z];
    });
    if (r < 5) {
      facet(tips, [x, y, z + r * .44], gold, w);
      return;
    }
    const outer = tips.map(p => vertex(p, 0xad6b46, .8, w));
    const inset = tips.map(([tx, ty]): Point => [mix(tx, x, .14), mix(ty, y, .14), z + r * .10]);
    cloth.join(outer, inset.map(p => vertex(p, gold, 1.2, w)));
    facet(inset, [x, y, z + r * .47], 0xffda8a, w);
    facet(tips, [x, y, z - r * .37], 0xc58a57, w);
  }

  const neckline = (a: number) => sailor ? 525 : frost
    ? 483 - 13 * cos(a) ** 16 - 29 * sin(a) ** 4
    : 466 - 17 * cos(a) ** 16 - 12 * sin(a) ** 4;
  const bottom = (a: number) => {
    if (sailor) return 365;
    if (frost) return 354 + 22 * abs(sin(a));
    return 378 - 23 * unit(1 - abs(abs(sin(a)) - .42) / .42) - 7 * cos(a) ** 16;
  };
  // 白龙礼服的上片搭在腰封外，沿接缝压一条银灰色滚边。
  const seam = (a: number) => 408 + 9 * cos(a) ** 18 + 6 * sin(a) ** 6;
  if (frost) {
    grid(48, 8, (u, v) => {
      const a = tau * u, pleat = .6 * cos(9 * a) + .4 * sin(18 * a);
      const light = .94 + .046 * cos(2 * a) + .05 * pleat - .24 * v ** 4;
      return vertex(body(a, mix(bottom(a), seam(a) + 6, v), 4 + pleat), 0xfffdff, light);
    });
    grid(64, 10, (u, v) => {
      const a = tau * u, y = mix(seam(a), neckline(a), v);
      const fold = sin(v * Math.PI), stripe = cos(8 * a + v * .4);
      const light = .69 + .30 * unit((v - .17) * 3 - .12 * cos(3 * a)) + .027 * stripe + .042 * cos(a + 1);
      return vertex(body(a, y, 6 + 4 * fold), v < .3 ? 0xe8e6f7 : v < .5 ? pearl : 0xfffdff, light);
    });
    piping(t => body(tau * t, seam(tau * t), 6), 64, 1.5, 0x9b95ad);
  } else {
    grid(40, 11, (u, v) => {
      const a = tau * u;
      const y = mix(bottom(a), neckline(a), v);
      const pleat = .65 * cos(8 * a + .35 * v) + .35 * sin(16 * a);
      const light = sailor ? .86 + .14 * v : .67 + .38 * unit((y - 412) / 25) + .085 * pleat;
      return vertex(body(a, y, 1.4), base, shade(a) * light);
    });
  }
  // 肩、后颈和锁骨上方为一整片封合的曲面，衔接袖山和发际。
  const shoulder = sailor ? [524, 540, 555, 590] : [439, 456, 482, 501, 515, 524, 540, 555, 590];
  grid(36, shoulder.length - 1, (u, v) => {
    const a = tau * u, y = shoulder[Math.round(v * (shoulder.length - 1))];
    return vertex(body(a, y, y < 482 ? -4 : 0), skin, .79 + .23 * cos(a) - .09 * unit((y - 498) / 26));
  });

  if (sailor) {
    // 白围身从腰延伸至海军领，飞袖为起褶的独立翻边。
    grid(26, 10, (u, v) => {
      const a = (u - .5) * (2.7 - .32 * v);
      const fold = .89 + .11 * sin(v * Math.PI) - .055 * unit((v - .77) * 6);
      return vertex(body(a, 378 + 136 * v, 4), white, shade(a) * fold);
    }, false);
    grid(48, 4, (u, v) => {
      const a = u * tau;
      return vertex(body(a, 373 + 25 * v, 5.5 + 2 * sin(v * Math.PI)), white, shade(a));
    });
    for (const y of [373, 398]) piping(u => body(u * tau, y, 6.8), 48, 1.45, 0x858ab1);
    for (const s of [-1, 1]) {
      const edge: Path = t => body(s * (1.1 - .09 * t), 412 + 102 * t, 6);
      grid(36, 4, (u, v) => {
        const [x, y, z] = edge(u), fold = cos(5.5 * tau * u);
        const d = 7 + (29 + 4 * fold) * Math.pow(sin(Math.PI * u), .42);
        return vertex([x + s * (d * v - 2), y + 9 * v, z + 16 * v + 9 * sin(Math.PI * v) + 6 * v * fold],
          pearl, .83 + .23 * fold * sin(Math.PI * v) + .08 * v);
      }, false);
      piping(t => body(s * (1.03 - .12 * t), 398 + 115 * t, 5), 12, 1.1, 0x9297b6);
      const collar = (u: number, v: number, pad = 0) => body(s * (.055 + 1.03 * u + .26 * v),
        479 + u * 32 + v * (50 - 29 * u), 12 + pad + 4 * sin(v * Math.PI));
      grid(16, 7, (u, v) => vertex(collar(u, v), blue, .78 + .18 * u + .17 * sin(v * Math.PI)), false);
      piping(t => collar(t, 0, .5), 16, 1.4, navy);
      piping(t => collar(t, .18, 1.8), 18, 2.1, white);
      // 深蓝立体领结，领带两端向外翻折。
      const bow = (u: number, v: number): Point => {
        const f = sin(u * Math.PI), trim = Math.sqrt(1 - .38 * (2 * v - 1) ** 6);
        return [s * (7 + 50 * u + 3 * sin(v * Math.PI) + 10 * u ** 3 * (trim - 1)),
          468 + (v - .5) * (13 + 28 * u + 19 * f - 4 * u ** 10),
          128 - 25 * u + 13 * f + 5 * cos(v * tau)];
      };
      grid(10, 8, (u, v) => {
        const pleat = cos(v * tau) * (1 - u);
        return vertex(bow(u, v), blue, .58 + .41 * pleat + .28 * sin(u * Math.PI) + .22 * v);
      }, false);
      for (const edge of [0, 1]) piping(t => bow(t, edge), 8, 1.15, navy);
      piping(t => bow(1, t), 8, 1.1, navy);
      const tail = (u: number, v: number): Point => [s * (6 + 14 * v + u * (10 + 26 * v)),
        463 - 55 * v + 17 * u * v, 124 - 11 * v + 4 * sin(u * Math.PI) - 11 * u * v];
      grid(7, 9, (u, v) => vertex(tail(u, v), blue, .6 + .36 * sin(Math.PI * u) - .22 * (1 - v)), false);
      for (const edge of [0, 1]) piping(t => tail(edge, t), 6, 1.1, navy);
      piping(u => tail(u, 1), 7, 1.2, navy);
      piping(t => [s * 16 * t, 452 + 11 * t * t, 144 - t * 2], 8, 2.6, gold);
      facet([[s * 12, 465, 143], [s * 19, 470, 142], [s * 18, 459, 142]], [s * 16, 464, 146], gold);
    }
    grid(32, 3, (u, v) => vertex(body(tau * u, 522 + 11 * v, 3), blue, shade(tau * u)));
    piping(u => body(.66 * (u - .5), 506 + 5 * sin(Math.PI * u), 6), 14, 2.2, navy);
    bead([0, 467, 121], 16, 18, 19, navy);
    bead([0, 467, 140], 4, 6, 5, gold);
    piping(t => [0, 451 + t * 33, 144 - 5 * t], 5, 2.7, gold);
    piping(t => [19 * (t - .5), 475, 141], 2, 2.2, gold);
    piping(t => [5 * sin(t * tau), 487 + 5 * cos(t * tau), 139], 14, 2, gold);
  } else {
    // 弧形荷叶领、腰封和侧缝按裙子前后曲度收拢。
    if (frost) {
      // 衣领上的扇贝边从缝口向外舒展，每瓣边缘在两侧折回，形成连续的白色花边。
      grid(192, 5, (u, v) => {
        const a = tau * u, wave = Math.sqrt(.5 - .5 * cos(32 * a));
        const y = neckline(a) - 3 + (7 + 8 * wave) * v;
        const fold = (3 + 4 * wave) * sin(v * Math.PI * .68);
        const light = .71 + .31 * wave + .08 * v;
        return vertex(body(a, y, 6 + fold), v === 1 ? 0x9990ad : v < .3 ? pearl : white, light);
      });
    } else grid(112, 3, (u, v) => {
      const a = tau * u, wave = sin(28 * a);
      const y = neckline(a) - 4 + (17 + 2 * wave) * v;
      return vertex(body(a, y, 3 + 6 * v + 3 * wave * v), pearl, shade(a) + .27 * wave);
    });
    piping(u => body(tau * u, neckline(tau * u), 8), 80, frost ? 1.35 : 2.8, frost ? 0xa19db4 : gold);
    if (!frost) grid(56, 7, (u, v) => {
      const a = tau * u;
      return vertex(body(a, mix(bottom(a), 414, v), 4), base, (.96 - .31 * v ** 4 + .105 * cos(a * 12)) * shade(a));
    });
    if (frost) {
      // 腰封折边的两道平行压线，侧面随腰线一起收至裙面蝴蝶结。
      piping(u => body(tau * u, bottom(tau * u), 4.4), 88, 1.45, 0x837f99);
      piping(u => body(tau * u, bottom(tau * u) + 5.7, 5), 88, 1.1, 0xb4b0c5);
    } else piping(u => body(tau * u, bottom(tau * u), 4), 88, 3, gold);
    for (const s of [-1, 1]) {
      if (frost) {
        for (const edge of [-1, 1]) piping(t => {
          const a = s * (.694 - .092 * t - .032 * sin(t * Math.PI) + .068 * edge * t);
          return body(a, mix(375, seam(a), t), 5.5);
        }, 11, 1.2, 0x9e99b3);
        piping(t => {
          const a = s * (.627 + .07 * sin(Math.PI * t));
          return body(a, mix(seam(a), neckline(a), t), 6.8 + 4 * sin(Math.PI * t));
        }, 11, 1.1, silver);
      } else piping(t => {
        const a = s * (.7 - .075 * sin(t * Math.PI));
        return body(a, mix(bottom(a) + 1, 415, t), 5);
      }, 11, 1.15, gold);
      grid(6, 10, (u, v) => {
        const a = s * mix(frost ? .71 + u * .31 : .52 + u * .49, frost ? .78 + u * .38 : .23 + u * .61, v);
        return vertex(body(a, mix(458, 523, v), 2), frost ? pearl : 0x655d80, .8 + .19 * sin(u * Math.PI));
      }, false);
      if (frost) piping(t => body(s * mix(1.02, 1.16, t), mix(466, 519, t), 3), 12, 1.4, silver);
    }
    if (frost) {
      // 银色包边的立领，两侧是折成扇形的翻边。
      grid(96, 4, (u, v) => {
        const a = tau * u, f = sin(16 * a);
        return vertex(body(a, 517 + v * (24 + f * 2.5), 3 + 6 * v + 3 * f), pearl, .87 + .21 * f);
      });
      piping(t => body(tau * t, 531, 10), 48, 1.2, silver);
      for (const s of [-1, 1]) {
        grid(20, 6, (u, v) => {
          const pleat = cos(tau * 3 * u);
          const a = s * (.12 + .25 * u + v * (.38 + .9 * u));
          const y = mix(509, 536 - 6 * u + 2 * pleat, v);
          return vertex(body(a, y, 8 + 5 * v + 2 * pleat), pearl, .78 + .15 * pleat + .1 * v);
        }, false);
        // 两层嫩绿绸缎在花底折返，上层略向外翻。
        const ribbon = (u: number, t: number, lower: boolean): Point => {
          const x = lower ? mix(.45 + u * 10, .45 + u * 14, t) + u * sin(t * Math.PI)
            : mix(6 + 8 * u, 2 + 32 * u, t) + (7 + 6 * u) * sin(Math.PI * t);
          const y = lower ? mix(461 + u * 8, 424 + u * 10, t) : mix(488, 449 + 10 * u, t);
          const fold = sin(Math.PI * u) * 2 + sin(Math.PI * t) * 1.5;
          return facing(s * x, y, lower ? 11 + fold : 15.5 + fold);
        };
        for (const lower of [true, false]) {
          grid(6, 7, (u, t) => vertex(ribbon(u, t, lower), 0x7ecda9,
            .57 + .48 * sin(u * Math.PI) + .16 * sin(t * Math.PI) - (lower ? .27 * (1 - t) : 0)), false);
          for (const edge of [0, 1]) piping(t => ribbon(edge, t, lower), 7, .95, 0x356457);
          piping(u => ribbon(u, 1, lower), 6, 1.15, 0x356457);
        }
      }
      // 花瓣从宝石底托向外舒展，向下的几瓣伸长，遮住缎带带根。
      for (let i = 0; i < 12; i++) {
        const a = (i + .5) * tau / 12;
        const down = unit(-cos(a));
        const petal = (u: number, t: number): Point => {
          const b = a + (u - .5) * (.57 + .18 * sin(t * Math.PI));
          const r = mix(11, 22 + 15 * down + 4 * sin(u * Math.PI), t);
          const lift = 16 + (4 + 4 * down) * t + 4 * sin(u * Math.PI) * sin(2.2 * t) - 3 * u;
          return facing((r - 2) * sin(b), 514 + r * cos(b), lift);
        };
        grid(6, 5, (u, t) => vertex(petal(u, t), pearl,
          .7 + .28 * sin(u * Math.PI) + .11 * t), false);
        piping(u => petal(u, 1), 6, 1.05, 0xa49ab9);
      }
      facet([facing(-6, 480, 20), facing(0, 460, 19), facing(6, 480, 20)], facing(0, 474, 23), white);
      // 低矮镶座顺着领口曲面，底托跟随衣料的蒙皮。
      const setting = [
        [17, 21, 1, 0x796f90], [18, 21, 14, 0x736883], [16.8, 20, 18, silver],
        [15, 18, 21, white], [12.7, 15.5, 22, 0x394f55], [11.5, 14, 23, 0x1d7e65],
        [8, 10, 26, 0x51b98c], [.1, .1, 28, 0x8ae3b2],
      ];
      grid(28, setting.length - 1, (u, v) => {
        const [w, h, d, c] = setting[Math.round(v * (setting.length - 1))];
        return vertex(facing(w * sin(u * tau), 514 + h * .93 * cos(u * tau), d), c, .92 + .24 * cos(u * tau + .7));
      });
      bead(facing(-3.5, 519, 27), 2.6, 3.4, 1.7, 0xf5fffa);
      bead(facing(5, 509, 26), 1.3, 1.6, 1.6, 0xe1fffa);
      const charm: Point[] = [[0, 415, 119], [8, 404, 119], [0, 395, 119], [-8, 404, 119]];
      facet(charm, [0, 404, 124], pearl);
      for (const [i, p] of charm.entries()) {
        const q = charm[(i + 1) % charm.length];
        piping(t => [mix(p[0], q[0], t), mix(p[1], q[1], t), 119], 1, 1.3, 0x9b93b8);
      }
      bead([0, 393, 120], 3.5, 3.8, 3.5, silver);
    } else {
      grid(36, 7, (u, v) => {
        const a = tau * u, y = mix(512 - 16 * cos(a) ** 10, 539, v);
        return vertex(body(a, y, 4), plum, shade(a));
      });
      piping(u => body(tau * u, 539, 4), 36, 1.3, gold);
      for (const s of [-1, 1]) {
        const lapel: Point[] = [[0, 500, 113], [s * 26, 520, 88], [s * 52, 505, 86], [s * 32, 484, 111]];
        facet(lapel, [s * 27, 502, 110], violet);
        for (const k of [0, 2]) piping(t => lapel[k].map((x, i) => mix(x, lapel[3][i], t)) as Point, 4, 1.8, gold);
        for (let j = 1; j < 4; j++) star(facing(s * j * 13, 429 + j * 6, 3), 2.7);
      }
      bead([0, 498, 108], 8, 9, 12, gold);
      star([0, 500, 118], 20);
      star([0, 427, 113], 6, 5);
      for (const y of [389, 408]) {
        const path: Path = t => body((t - .5) * .57, y - 4 * sin(t * Math.PI), 7);
        piping(path, 12, 1.55, gold);
        for (const t of [0, 1]) bead(path(t), 4.2, 4.2, 6, gold);
      }
    }
  }

  // 袖山、肘和袖口沿骨轴取截面。腕部只覆盖手掌根部，手指沿用原模型。
  for (const sign of [-1, 1]) {
    const side = sign > 0 ? "left" : "right";
    const upper = side + "UpperArm", lower = side + "LowerArm";
    function arm(t: number): Weights {
      if (t < .36) return blend(side + "Shoulder", upper, (t + .16) / .52);
      if (t > 1.74) return blend(lower, side + "Hand", (t - 1.74) / .44);
      return blend(upper, lower, (t - .78) / .44);
    }
    function sleeve(t: number, a: number, r: number): Point {
      const u = t > 1 ? t - 1 : 0, v = Math.min(t, 1), d = sin(a) * r;
      // 手腕骨轴比原手掌中心偏外，袖底收向真正的腕围。
      return [sign * (75 + 80 * v + 41 * u + .756 * d), 490 - 85 * v - 70 * u + .655 * d,
        27 - 12 * v + 2 * u + r * cos(a)];
    }
    type Ring = [number, number, number?, number?]; // 轴向坐标、半径、褶深、明暗
    function rings(c: number, rows: Ring[], hem?: (a: number, v: number) => number) {
      grid(32, rows.length - 1, (u, v) => {
        const a = u * tau, i = Math.round((rows.length - 1) * v);
        const [t, r, fold = 0, l = 1] = rows[i], wave = cos(8 * a + v * .4);
        const s = t + (hem?.(a, v) ?? 0);
        const dark = c === blue || c === violet;
        const light = dark ? .74 + .39 * sin(a + .88) + .075 * fold * wave
          : .82 + .22 * sin(a + .64) + wave * .063 * fold;
        return vertex(sleeve(s, a, r + wave * fold), c, light * l, arm(s));
      });
    }
    rings(skin, [[1.67, 16], [1.9, 23], [2.03, 22], [2.16, 13]]);
    if (sailor) {
      rings(blue, [[-.28, 3], [-.20, 28], [-.08, 37], [.04, 38], [.22, 37], [.58, 31],
        [.69, 34, 1], [.77, 30, 1, .62], [.87, 35], [1, 35], [1.26, 45, 1.5],
        [1.44, 46, 2], [1.58, 43, 2], [1.69, 38, 3, .82], [1.79, 27, 4, .59], [1.83, 21, 1, .52]]);
      rings(white, [[1.7, 29], [1.655, 45, 3], [1.69, 44, 3], [1.74, 38, 1, .89], [1.76, 32, 0, .76]]);
      rings(white, [[1.72, 30], [1.75, 34], [1.79, 34], [1.98, 30], [2.01, 29], [2.01, 20, 0, .67]]);
      rings(navy, [[1.746, 37.5], [1.775, 35.4]]);
      rings(navy, [[1.965, 30.6], [1.996, 30.5]]);
      continue;
    }
    rings(skin, [[-.23, 1], [-.17, 19], [-.08, 27], [.06, 32], [.27, 30], [.56, 27], [.73, 22]]);
    const scallop = (a: number, v: number) => -.042 * cos(a * 8) * v;
    rings(pearl, [[.42, 28], [.34, 35, 4], [.39, 36, 4], [.48, 31, 1, .8]], scallop);
    if (frost) {
      rings(pearl, [[.52, 27], [.82, 30], [1, 33, 1], [1.26, 44, 1.5],
        [1.5, 47, 2], [1.72, 43, 3], [1.85, 28, 4, .75], [1.9, 20, 2, .64]]);
      rings(white, [[.435, 32], [.5, 36, 1], [.67, 45, 2], [.8, 51, 4], [.835, 50, 4], [.84, 42, 4, .72]], scallop);
      rings(silver, [[.822, 51.1, 4], [.842, 50, 4]], a => -.035 * cos(a * 8));
      rings(silver, [[.425, 33], [.45, 34]]);
      rings(pearl, [[1.76, 34], [1.86, 32], [1.99, 42, 5], [2.045, 41, 5], [2.02, 28, 4, .63], [1.955, 18]], scallop);
      for (let i = 0; i < 16; i++) {
        const a = i * tau / 16, t = .74 - .045 * cos(8 * a);
        bead(sleeve(t, a, 49.5 + cos(8 * a)), 1.65, 1.65, 1.65, silver, arm(t));
      }
    } else {
      rings(pearl, [[1.31, 29], [1.73, 43, 3], [1.95, 46, 5], [2, 42, 5], [1.96, 18, 0, .68]], scallop);
      rings(white, [[.43, 32], [.53, 41, 1], [.65, 42, 1], [.76, 34, 2, .7]]);
      rings(gold, [[.69, 41], [.735, 40], [.77, 36]]);
      rings(gold, [[.424, 35], [.446, 35.8]]);
      const notch = (a: number) => -.15 * Math.max(0, 1 - 1.42 * abs(Math.atan2(sin(a - .4), cos(a - .4))));
      rings(violet, [[.70, 32], [.74, 36], [.83, 32], [1, 35], [1.31, 45, 1], [1.53, 51, 1],
        [1.77, 58, 1.6], [1.8, 57, 1, .65], [1.78, 36, 0, .55]], (a, v) => v > .6 ? notch(a) : 0);
      rings(gold, [[1.71, 58, 1], [1.76, 60, 1], [1.80, 59, 1]], notch);
      for (const [t, a, r, size] of [[.73, .98, 44, 13], [1.44, .73, 54, 11], [1.42, .35, 55, 5], [1.58, .08, 58, 3]]) {
        star(sleeve(t, a, r), size, 5, arm(t));
      }
    }
  }

  const group = new THREE.Group();
  group.add(cloth.mesh());
  rig.getObjectByName("sunny")!.parent!.add(group);
  return group;
}
