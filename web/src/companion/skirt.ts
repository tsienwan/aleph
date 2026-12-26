import * as THREE from "three";
import type { Costume } from "./characters";
import { Tailor, type Weights } from "./tailor";

const { sin, cos, PI, abs, max, min } = Math;
const { smoothstep, lerp } = THREE.MathUtils;
const turn = 2 * PI;
const directions = ["F", "FL", "L", "BL", "B", "BR", "R", "FR"];
const pearl = 0xeeeefb, gold = 0xffd28a, navy = 0x253156, violet = 0x302950;
type Point = { x: number; y: number; z: number; shade: number };

// 裙片在原 8 对裙骨间连续插值。上腰与上衣共用脊椎到髋部的权重，长后摆跟下节。
function drape(a: number, y: number): Weights {
  if (y >= 365) {
    const t = min(1, (y - 365) / 31);
    return [["hips", 1 - t], ["spine", t]];
  }
  const f = ((a / turn + 2) % 1) * 8;
  const i = Math.floor(f), u = f - i;
  const l = "skirt" + directions[i], r = "skirt" + directions[(i + 1) % 8];
  if (y > 305) {
    const t = smoothstep(y, 305, 365);
    return [["hips", t], [l + "_1", (1 - t) * (1 - u)], [r + "_1", (1 - t) * u]];
  }
  const t = smoothstep(y, 195, 305);
  return [[l + "_1", t * (1 - u)], [r + "_1", t * u], [l + "_2", (1 - t) * (1 - u)], [r + "_2", (1 - t) * u]];
}

export function buildSkirt(rig: THREE.Object3D, id: Costume) {
  const base = rig.getObjectByName("sunny") as THREE.SkinnedMesh;
  const cloth = new Tailor(rig);
  const seated: number[] = [];
  const maid = id === "tide", dragon = id === "frost";
  const tone = maid ? navy : dragon ? pearl : violet;
  const hem = maid ? 211 : dragon ? 248 : 235;

  // 坐下时提起前片，膝前留余量。裙边、花纹和下衬接受同一组相对位移。
  function put({ x, y, z, shade }: Point, color: number, light = 1) {
    const a = Math.atan2(x, z - 35);
    const k = (1 - smoothstep(abs(a), .63, 1.35)) * (1 - smoothstep(y, 219, 348));
    seated.push(-.021 * sin(2 * a) * k, .046 * k, -.037 * cos(a) * k);
    return cloth.vertex(x / 1000, y / 1000, z / 1000, color, light * shade, drape(a, y));
  }

  function patch(cols: number, rows: number, v: (u: number, t: number) => number, loop = true) {
    let prev: number[] = [];
    for (let j = 0; j <= rows; j++) {
      const row: number[] = [];
      for (let i = 0; i < cols + (loop ? 0 : 1); i++) row.push(v(i / cols, j / rows));
      if (prev.length) cloth.join(prev, row, loop);
      prev = row;
    }
  }

  // 以千分之一模型单位量裁。鲸尾裙沿腰口抽褶，星裙为外张的箱褶，白龙内裙较窄。
  function skirt(a: number, y: number, offset = 0, smooth = false): Point {
    const t = max(0, (372 - y) / (372 - hem));
    const f = t ** (maid ? .86 : 1.05);
    const h = min(1, max(0, (396 - y) / 24));
    const x = lerp(80, 95, h) + (maid ? 123 : dragon ? 46 : 106) * f;
    const z = lerp(68, 80, h) + (maid ? 92 : dragon ? 71 : 86) * f;
    const waves = (maid ? 15 : dragon ? 12 : 10) * a;
    const fold = .60 * cos(waves) - .30 * cos(2 * waves) + .1 * cos(3 * waves);
    const amount = smooth ? .13 : 1;
    const r = offset + amount * (maid ? 8 : dragon ? 6 : 16) * fold * min(1, f);
    const shade = (.87 + .09 * cos(a) + amount * (.2 * fold + .135 * sin(waves))) * (1 - .16 * (1 - smoothstep(t, 0, .34)));
    return { x: (x + r) * sin(a), y, z: 43 + (z + r) * cos(a), shade };
  }
  const rise = (a: number) => (maid ? 19 : dragon ? 4 : 19) * sin(a) ** 2 + (dragon ? 1.5 : maid ? 3 : -5) * cos((maid ? 15 : 10) * a);
  const line = (a: number) => hem + rise(a);
  const n = maid ? 120 : dragon ? 96 : 120;
  // 面料沿经向染色。星裙由深靛过渡至灰紫，侧面和褶底另算暗部，不让星纹也变成灰色。
  const dye = (colors: number[], count: number) => {
    const stops = colors.map(c => new THREE.Color(c));
    return Array.from({ length: count + 1 }, (_, i) => {
      const at = i / count * (stops.length - 1);
      const j = min(stops.length - 2, Math.floor(at));
      return stops[j].clone().lerp(stops[j + 1], at - j).getHex();
    });
  };
  const dyeSteps = 16;
  const dyes = dye(maid ? [0x151d3a, 0x293761, 0x343f60, 0x273151] :
    dragon ? [0xbcb8d4, 0xfffdff, 0xf6f6ff, 0xfffdfd] : [0x13142d, 0x202042, 0x34315c, 0x47416a, 0x5c4c73], dyeSteps);
  patch(n, dyeSteps, (u, t) => {
    const a = u * turn;
    const p = skirt(a, lerp(396, line(a), t));
    const crease = cos((maid ? 15 : dragon ? 12 : 10) * a);
    const light = 1 + .15 * sin(t * PI) - (dragon ? .16 : .42) * max(0, -crease) ** 3;
    return put(p, dyes[Math.round(t * dyeSteps)], light);
  });
  // 内衬底边折回，露出起伏的荷叶边，内侧封口随髋部和大腿一起摆动。
  patch(n, 3, (u, t) => {
    const a = u * turn;
    const p = skirt(a, line(a));
    p.x *= 1 - t;
    p.z = lerp(p.z, 35, t);
    p.y = lerp(p.y, 295, t);
    return put(p, dragon ? 0xbfbcd8 : tone, .49);
  });
  patch(n * 2, 4, (u, t) => {
    const a = u * turn, ripple = cos(a * (maid ? 36 : 32));
    const p = skirt(a, line(a) + 6, -6 + t * 10 + ripple * 4);
    p.y -= (maid ? 29 : dragon ? 26 : 39) * t + t * ripple * 2;
    return put(p, t === 1 ? 0xb7b0ce : pearl, .49 + .55 * t + .26 * ripple);
  });

  // 沿布面加滚边和细链，窄带两边各取样一次，随裙面旋转。
  function band(path: (t: number) => Point, width: number, color: number, steps: number) {
    patch(steps, 1, (u, v) => {
      const p = path(u);
      p.y += (v - .5) * width;
      return put(p, color);
    }, false);
  }
  function jewel(p: Point, w: number, h: number, color: number, tips = 0) {
    const ring: number[] = [];
    const center = put({ ...p, z: p.z + 1.8 }, color, 1.26);
    const sides = tips ? tips * 2 : 6;
    for (let i = 0; i < sides; i++) {
      const a = i * turn / sides, scale = tips > 2 && i % 2 ? .32 : 1;
      ring.push(put({ ...p, x: p.x + sin(a) * w * scale, y: p.y + cos(a) * h * scale }, color, .91 + .18 * cos(a)));
    }
    ring.forEach((v, i) => cloth.tri(v, ring[(i + 1) % sides], center));
  }

  if (maid) {
    // 白围裙单独悬在前裙上，底边弧形收窄，两侧有一道立体褶边。
    const apron = (u: number, t: number, lift = 0) => {
      const a = u * (.89 - .24 * t);
      const y = 378 - 128 * t + 54 * abs(u) ** 2.7 * t;
      return skirt(a, y, 10 + lift + (1 - t) ** 3 * 3 * cos(12 * u), true);
    };
    patch(44, 10, (u, v) => put(apron(2 * u - 1, v), 0xfffefe, .96 + .07 * sin(v * PI) - .34 * (1 - v) ** 6 * max(0, cos(u * 9 * PI)) ** 6));
    for (const side of [-1, 1]) {
      patch(80, 3, (u, v) => {
        const ripple = sin(u * turn * 13);
        const p = apron(side * min(1, u / .625), min(1, (1 - u) / .375), 1 + ripple * v * 2);
        p.x += side * v * (17 + 2.5 * ripple) * smoothstep(u, .27, .62);
        p.y -= v * (21 + 3.2 * ripple) * (1 - smoothstep(u, .26, .61));
        return put(p, v === 0 ? 0xaaaecb : pearl, .92 + v * .18 + .21 * ripple);
      }, false);
    }
    // 鲸鱼刺绣逐条贴合围裙的弧度。底边是浅蓝腹部，上扬的尾鳍从窄尾柄分叉。
    function whale(x: number, y: number, offset = 0) {
      const r = 105 + 123 * ((372 - y) / 161) ** .86;
      const p = skirt(Math.asin(x / r), y, 13 + offset, true);
      p.x = x;
      return p;
    }
    patch(28, 6, (u, t) => {
      const x = 29 + 58 * u;
      const curve = Math.sqrt(1 - (2 * u - 1) ** 2);
      const y = 291 + u ** 4 * 12 + (t - .43) * curve * (37 - 12 * u);
      return put(whale(x, y, 2), t === 0 || t === 1 ? 0x384e84 : t < .30 ? 0xb2d8f7 : 0x5a84c4);
    }, false);
    for (const sign of [-1, 1]) {
      patch(10, 4, (u, t) => {
        const x = 83 + sign * u * 9 + sign * 4 * sin(u * PI) * t;
        const y = 299 + 15 * u + t * (5 + 6 * sin(PI * u) - 5 * u);
        return put(whale(x, y, 3), t === 1 || t === 0 ? 0x374d79 : 0x5780c0);
      }, false);
    }
    jewel(whale(45, 292, 5), 1.9, 2.4, navy);
    jewel(whale(65, 285, 5), 9, 4.2, 0x4772ae);
    for (const [x, y, r] of [[70, 315, 2.5], [62, 320, 3.5]]) {
      jewel(whale(x, y, 2), r, r, 0x739ccd);
      jewel(whale(x, y, 4), r - 1.3, r - 1.3, pearl);
    }
  }

  if (dragon) {
    // 长裙前缘是一条连续的回折曲线，转角处露出浅紫色里衬。
    // 每个点依次为向外的距离、高度、向前的距离、明暗。
    const edge = [
      [60, 375, 109, .93], [71, 352, 130, 1], [80, 315, 157, 1],
      [95, 302, 161, .96], [127, 294, 144, .97], [136, 284, 137, .81],
      [111, 275, 131, .56], [132, 255, 146, .85], [169, 232, 142, .98],
      [175, 220, 136, .87], [144, 207, 115, .56], [158, 187, 122, .84],
      [205, 167, 125, 1], [211, 154, 114, .81], [180, 145, 98, .56],
      [202, 123, 113, .88], [251, 108, 96, 1], [264, 95, 88, .86],
    ];
    const lip = new THREE.CatmullRomCurve3(edge.map(([x,y,z]) => new THREE.Vector3(x,y,z)));
    const rows = (edge.length - 1) * 4;
    const cuts = Array.from({ length: rows + 1 }, (_, j) => {
      const i = min(Math.floor(j / 4), edge.length - 2);
      return { p: lip.getPoint(j / rows), light: lerp(edge[i][3], edge[i + 1][3], j / 4 - i) };
    });
    const train = (u: number, t: number, inner: boolean) => {
      const side = u < .5 ? 1 : -1;
      const a = .90 + (turn - 1.80) * u;
      const k = 1 - smoothstep(min(u, 1 - u), 0, .135);
      const { p, light } = cuts[Math.round(rows * t)];
      const f = lerp(t, (375 - p.y) / 280, .45);
      const fold = 12 * cos(14 * a + t) + 3 * cos(28 * a);
      const x = (90 + f * (182 + fold)) * sin(a);
      const z = 43 + (76 + f * (127 + fold)) * cos(a);
      const y = 375 - f * (280 - .6 * fold);
      const shade = lerp(.74 + .17 * cos(14 * a + t), light, k) - .19 * sin(k * PI);
      const margin = inner ? 10 * (1 - k) : 0;
      return { x: lerp(x, side * p.x, k) - margin * sin(a), z: lerp(z, p.z, k) - margin * cos(a),
        y: lerp(y, p.y, k) + margin * .5, shade: inner ? .67 * shade : shade };
    };
    for (const inner of [false,true]) {
      patch(56, rows, (u, t) => put(train(u, t, inner), inner ? 0xe0d9f6 : 0xfaf8ff), false);
    }
    patch(144, 3, (u, v) => {
      const p = train(u, 1, false), flounce = cos(36 * turn * u);
      p.y -= v * (9 + 3 * flounce);
      return put(p, v === 1 ? 0xafa6c7 : pearl, 1.05 + .22 * flounce);
    }, false);

    const ink = 0x716781, satin = 0xfffdff;
    // 每层从外侧折回前方，露出紫灰色背面。滚边、镂花和珠点沿同一条弧线采样。
    function lace(path: (t: number) => Point, scallops: number, depth: number) {
      const count = scallops * 8;
      patch(count, 3, (u, v) => {
        const p = path(u);
        const wave = .5 - .5 * cos(u * turn * scallops);
        p.y -= (depth * (.67 + .33 * wave)) * v;
        p.z += 1 + v * (2 + wave);
        return put(p, v === 1 ? 0xaaa1c0 : pearl, .82 + .17 * wave + .09 * v);
      }, false);
      band(path, 2, 0x9389a7, count);
      for (let i = 0; i < scallops; i++) {
        const p = path((i + .5) / scallops);
        jewel({ ...p, y: p.y - .47 * depth, z: p.z + 4 }, 1.7, 1.6, 0xada5c0);
      }
    }
    for (const side of [-1, 1]) {
      // 每道弧形褶边从同一条曲线抽出，曲面在转身和坐下时不露接缝。
      for (const start of [5, 9, 13, 17]) {
        const path = (u: number) => {
          const q = (start - 2 + 2 * u) / (edge.length - 1);
          const p = lip.getPoint(q);
          return { x: side * p.x, y: p.y, z: p.z + 4, shade: .94 };
        };
        lace(path, 5, 9);
      }
      // 上衣下摆向外散成一片短罩裙，盖住长裙的裁口。
      const peplum = (u: number, t: number) => {
        const a = side * (.59 + 1.13 * u);
        const y = lerp(384 - 10 * u, 376 - 54 * sin(u * PI * .6), t);
        const p = skirt(a, y, 8 + 36 * t * u);
        p.z += 13 * t * sin(u * PI);
        p.shade = .93 + .10 * cos(PI * u * 4) - .18 * t * t;
        return p;
      };
      patch(28, 6, (u, v) => put(peplum(u, v), satin), false);
      lace(u => peplum(u, 1), 7, 12);

      // 在腰侧把结瓣向外摊开，露出深色的反折内衬。两根飘带向不同方向分叉。
      const knot = { x: side * 62, y: 375, z: 124, shade: 1 };
      for (const d of [-1, 1]) {
        patch(10, 8, (u, t) => {
          const w = (u - .5) * (7 + 13 * t);
          const x = side * (62 + (16 + d * 18) * t + w);
          const y = 375 - (40 - d * 9) * t + t * (d * 6 * u + 4 * sin(u * PI));
          const z = 135 + t * (8 - 8 * d) + 3 * sin(u * turn);
          return put({ x, y, z, shade: .93 + .11 * cos(u * turn) },
            u === 0 || u === 1 || t === 1 ? ink : u === .4 ? 0xb4a9c9 : satin);
        }, false);
      }
      // 珍珠左右各一个收尖的结瓣，银色边沿从中心绕到外侧再折回。
      for (const d of [-1, 1]) {
        patch(12, 13, (u, t) => {
          const across = u * 2 - 1;
          const spread = (3 + 10 * sin(.72 * PI * t)) * across;
          const reach = 20 * t + 5 * (1 - across ** 2) * t ** 3;
          const x = side * (62 + d * (.54 * reach + spread * .84));
          const y = 375 + .84 * reach - spread * .54;
          const z = 132 + 4 * sin(PI * t) + 4 * sin(u * PI * 3) - d * reach * .34;
          const edge = u === 0 || u === 1 || t === 1 || t === 0;
          const fold = abs(across) < .17 && t < .83;
          return put({ x, y, z, shade: .82 + .24 * sin(u * PI * 3) },
            edge ? 0x625777 : fold ? 0xafa6c2 : satin);
        }, false);
      }

      jewel({ ...knot, z: 142 }, 9, 9, ink);
      jewel({ ...knot, z: 144 }, 6.9, 6.9, 0xfffcf6);
      const chain = (u: number) => {
        const p = skirt(side * .66 * u, 348 + 23 * u - 15 * sin(PI * u), 13);
        p.shade = 1;
        return p;
      };
      band(chain, 1.2, ink, 18);
      for (let i = 1; i < 11; i++) {
        const p = chain(i / 11);
        jewel({ ...p, z: p.z + 1 }, 2.7, 2.7, 0x8d829e);
        jewel({ ...p, z: p.z + 2 }, 1.8, 1.8, satin);
      }
    }
    // 两层银边围出腰中的双菱坠。
    for (const [y, size] of [[343, 7], [321, 10]]) {
      const p = skirt(0, y, 15);
      jewel(p, size, size * 1.54, ink, 2);
      jewel({ ...p, z: p.z + 2 }, size - 2.5, (size - 3) * 1.54, satin, 2);
      jewel({ ...p, z: p.z + 4 }, size - 5, (size - 5) * 1.54, 0xaaa1bb, 2);
    }
    for (const d of [6, 10]) band(u => skirt(u * turn, line(u * turn) + d + cos(u * turn * 38) * 2, 3), 1.7, 0xaba3c3, n * 2);
  }

  if (id === "star") {
    // 每片箱褶在折返处露出暗色内面，金线在褶口随面料转向。
    for (let i = 0; i < 10; i++) {
      patch(4, 9, (u, t) => {
        const a = (i + .5) * turn / 10 + (u - .5) * (.06 + .026 * t);
        const p = skirt(a, lerp(367, line(a) + 2, t), 2);
        return put(p, 0x32244f, .38 + .6 * u + .28 * t);
      }, false);
    }
    for (const d of [3, 16]) {
      const path = (u: number) => skirt(u * turn, line(u * turn) + d, 4);
      band(path, d === 3 ? 4.7 : 3.1, d === 3 ? 0x1c1733 : 0xfbc48e, n);
    }
    band(u => skirt(u * turn, line(u * turn) + 18, 4.5), 1, 0xffdfad, n);

    // 中央两座疏密不同的星座，左右裙片各有一组。小光点有固定位置，动作间不闪烁。
    const signs = [
      [[-1.24, 302], [-.96, 296], [-.78, 311], [-.64, 288], [-.53, 282]],
      [[-.45, 298], [-.27, 283], [-.15, 270], [.02, 277], [.18, 294], [.31, 284]],
      [[.02, 277], [.015, 264]],
      [[.53, 302], [.78, 317], [.93, 310], [.83, 295]],
      [[-2.35, 317], [-2.48, 309], [-2.74, 284], [-3, 296], [-3.11, 288]],
      [[1.84, 319], [2, 298], [2.21, 308], [2.43, 280]],
    ];
    const sparkle = (a: number, y: number, w: number, rays = 4) => {
      const p = skirt(a, y, 5);
      p.shade = 1.15 + .14 * cos(3 * a);
      jewel(p, w, w * 1.34, gold, rays);
      if (w > 4) jewel({ ...p, z: p.z + 2 }, w * .36, w * .56, 0xfff5e2, 4);
    };
    for (const stars of signs) {
      for (let i = 0; i < stars.length; i++) {
        const [a, y] = stars[i];
        if (i) {
          const [b, h] = stars[i - 1];
          band(u => skirt(lerp(a, b, u), lerp(y, h, u), 4), 1.35, 0xe5b48e, 8);
        }
        sparkle(a, y, 3.3);
      }
    }
    for (const [a, y, w] of [[-.24, 314, 7], [.39, 303, 5], [.61, 282, 4], [-1.09, 315, 7], [1.12, 302, 6], [-.13, 297, 3], [.07, 322, 3], [-.63, 318, 3], [-2.87, 318, 6], [2.52, 303, 6]]) {
      sparkle(a, y, w);
    }
    for (let i = 0; i < 35; i++) {
      const a = i * 2.39996;
      sparkle(a, line(a) + 25 + ((i * 31) % 58), 1.07 + i % 3 * .32, 0);
    }
    for (const side of [-1, 1]) {
      const arc = (k: number) => skirt(side * (.56 + k * 1.06), 365 - 23 * sin(k * PI), 6);
      band(arc, 1.9, 0x211430, 22);
      for (let i = 0; i <= 20; i++) {
        const p = arc(i / 20);
        jewel(p, 3, 3, 0xb47a5b);
        jewel({ ...p, z: p.z + 1, y: p.y + .6 }, 2.25, 2.25, gold);
      }
    }
  }

  const mesh = cloth.mesh();
  mesh.geometry.morphTargetsRelative = true;
  mesh.geometry.morphAttributes.position = [new THREE.Float32BufferAttribute(seated,3)];
  mesh.updateMorphTargets();
  const group = new THREE.Group();
  group.name = "skirt-" + id;
  group.add(mesh);
  base.parent!.add(group);
  const sit = base.morphTargetDictionary!.SitSkirt;
  function step() {
    mesh.morphTargetInfluences![0] = base.morphTargetInfluences![sit];
  }
  step();
  return { group, step };
}
