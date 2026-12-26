import * as THREE from "three";

type Shape = "tide" | "frost" | "star";
type Ring = [number, number, number, number, number?];
type Point = [number, number, number];
const { sin, cos, PI } = Math;
const { smoothstep } = THREE.MathUtils;

// 以髋骨为原点，正 X 是角色的左侧。尾根从裙后探出，再绕过奔跑时后踢的鞋跟。
// 尾、鳍、翼膜和细棱共用一份带顶点色的几何体，打光沿弧线分布。
function shape(id: Shape) {
  const xyz: number[] = [], colors: number[] = [], indices: number[] = [];
  const vertex = (p: THREE.Vector3, c: THREE.Color) => {
    colors.push(c.r, c.g, c.b);
    return xyz.push(p.x, p.y, p.z) / 3 - 1;
  };
  const quad = (a: number, b: number, c: number, d: number) => indices.push(a, b, d, b, c, d);
  const color = (hex: number) => new THREE.Color(hex);
  const path = (p: Point[]) => new THREE.CatmullRomCurve3(p.map(([x, y, z]) => new THREE.Vector3(x, y, z)));

  // 横截面随曲线的切线转向，背侧亮、下缘暗。鳍和翼骨沿纵深方向单独收薄。
  function sweep(rings: Ring[], from: number, to: number, sides = 10, detail = 3, belly?: number, surface?: "fork" | "rim") {
    const curve = path(rings.map(([x, y, z]) => [x, y, z]));
    const start = color(from), end = color(to), underside = belly && color(belly);
    const steps = (rings.length - 1) * detail, origin = xyz.length / 3;
    const fur = id === "star" && color(0x6666af), fork = surface === "fork";
    for (let i = 0; i <= steps; i++) {
      const t = i / steps, center = curve.getPoint(t), tangent = curve.getTangent(t);
      const width = new THREE.Vector3(-tangent.y, tangent.x, 0).normalize();
      const depth = new THREE.Vector3().crossVectors(tangent, width);
      const k = Math.min(rings.length - 2, Math.floor(i / detail));
      const a = rings[k], b = rings[k + 1], f = i / detail - k;
      const rx = a[3] * (1 - f) + b[3] * f, rz = (a[4] ?? a[3]) * (1 - f) + (b[4] ?? b[3]) * f;
      const tint = start.clone().lerp(end, smoothstep(t, .23, .98));
      const row = xyz.length / 3;
      for (let j = 0; j < sides; j++) {
        const angle = 2 * PI * j / sides, u = cos(angle), v = sin(angle);
        const p = center.clone().addScaledVector(width, u * rx).addScaledVector(depth, v * rz);
        let c = tint.clone();
        const up = width.y * u + depth.y * v;
        if (underside) c.lerp(underside, smoothstep(-up, .12, .7) * (fork ? 1 - smoothstep(t, .72, 1) : 1));
        let light = .68 + .24 * up + .15 * v + .18 * Math.max(0, 1 - 8 * (v - .78) ** 2);
        if (fur) {
          // 直接沿着尾身的截面拉出细绒。轮廓的短梢与绒毛高光共用顶点，侧视没有交叉斑。
          const tuft = sin(7 * angle + 5 * t) * cos(2 * angle - 4 * t);
          const nap = smoothstep(t, .28, .44) * (1 - smoothstep(t, .7, .85));
          const lift = Math.max(0, tuft) ** 2 * nap * (i % 3 === 0 ? 1 : .18);
          p.addScaledVector(tangent, .008 * lift).addScaledVector(width, .005 * u * lift).addScaledVector(depth, .005 * v * lift);
          c = start.clone().lerp(fur, smoothstep(t, .27, .59)).lerp(end, smoothstep(t + tuft * .055, .55, .8));
          light += .14 * nap * tuft + .1 * smoothstep(t, .62, .8);
        }
        c.multiplyScalar(light);
        // 上翼缘的暗线沿翼骨外侧直接上色，斜看也不会露出叠放的描边。
        if (surface === "rim" && tangent.x * u > 0 && Math.abs(u) >= .8) c.setHex(0x453b61);
        vertex(p, c);
        const next = (j + 1) % sides;
        if (i) quad(row - sides + j, row - sides + next, row + next, row + j);
        else if (j > 1) indices.push(row, row + j, row + j - 1);
        if (!fork && i === steps && j > 1) indices.push(row, row + j - 1, row + j);
      }
    }
    return origin + steps * sides;
  }

  const base: Ring[] = [
    [0, -.025, -.082, .026], [.003, -.029, -.155, .032],
    [.024, -.063, -.228, .034], [.079, -.117, -.25, .033],
  ];
  if (id === "tide") {
    // 尾柄末环一分为二。两瓣的内缘共用同一条分叉，向前缘和薄尖平滑收窄。
    const root = sweep([...base, [.121, -.155, -.233, .03], [.16, -.171, -.209, .022, .017]],
      0x264576, 0x466da4, 16, 4, 0xa1d1f4, "fork");
    const notch: Point = [.204, -.183, -.186];
    const bridge = [
      vertex(new THREE.Vector3(.176, -.176, -.184), color(0x41669a)),
      vertex(new THREE.Vector3(...notch), color(0x6c94bf)),
      vertex(new THREE.Vector3(.19, -.182, -.211), color(0x365481)),
    ];
    function fluke(upper: boolean, outside: Point[], inside: Point[], tip: Point) {
      const ring = Array.from({ length: 9 }, (_, j) => root + (j + (upper ? 12 : 4)) % 16);
      const start = new THREE.Vector3().fromArray(xyz, ring[4] * 3);
      const a = path([[start.x, start.y, start.z], ...outside, tip]), b = path([notch, ...inside, tip]);
      let last = ring.concat(upper ? bridge : bridge.slice().reverse());
      for (let i = 1; i < 10; i++) {
        const t = i / 10, outer = a.getPoint(t), inner = b.getPoint(t), next: number[] = [];
        for (let j = 0; j < 12; j++) {
          const angle = (j - 4) * PI / 6, v = sin(angle) * (upper ? 1 : -1), u = (1 - cos(angle)) / 2;
          const p = outer.clone().lerp(inner, u);
          p.z += .015 * (1 - smoothstep(t, .24, 1)) * v;
          const c = color(upper ? 0x456da7 : 0x365888).lerp(color(0x729fd3), t);
          c.lerp(color(0xace0ff), smoothstep(u, .56, .87) * smoothstep(t, .04, .56));
          next.push(vertex(p, c.multiplyScalar(.65 + .32 * v + .13 * sin(PI * u))));
        }
        last.forEach((at, j) => quad(at, last[(j + 1) % 12], next[(j + 1) % 12], next[j]));
        last = next;
      }
      const point = vertex(new THREE.Vector3(...tip), color(0x6c9cc8));
      last.forEach((at, j) => indices.push(at, last[(j + 1) % 12], point));
    }
    fluke(true, [[.19, -.135, -.192], [.239, -.111, -.162], [.282, -.11, -.137]],
      [[.236, -.18, -.167], [.262, -.161, -.148], [.283, -.136, -.131]], [.309, -.122, -.124]);
    fluke(false, [[.163, -.221, -.181], [.181, -.243, -.16], [.206, -.256, -.14]],
      [[.222, -.202, -.168], [.224, -.224, -.147], [.219, -.245, -.132]], [.226, -.259, -.124]);
  } else if (id === "star") {
    sweep([...base, [.122, -.163, -.226, .035], [.171, -.195, -.194, .037],
      [.223, -.205, -.168, .035], [.264, -.196, -.145, .032], [.285, -.181, -.135, .027],
      [.299, -.166, -.129, .018], [.305, -.158, -.125, .009], [.307, -.155, -.124, .001]],
    0x23274f, 0xc6a9e1, 20, 3);
  } else {
    const tail: Ring[] = [...base, [.14, -.159, -.233, .031], [.214, -.188, -.205, .028],
      [.279, -.184, -.169, .023], [.334, -.158, -.132, .016], [.357, -.121, -.112, .009]];
    const sides = 16, origin = xyz.length / 3;
    sweep(tail, 0xcdc9e3, 0xfffcff, sides, 4, 0xbdb6d8);
    const point = (row: number, j: number) => new THREE.Vector3().fromArray(xyz, 3 * (origin + row * sides + j));
    // 珠光鳞沿曲面逐排缩小。每枚鳞的亮边和背侧阴影都用所在环的底色调制。
    for (let i = 14; i < 31; i++) {
      for (const j of [2, 3, 4, 11, 12, 13]) {
        const a = point(i, j), b = point(i, j + 1), c = point(i + 1, j), d = point(i + 1, j + 1);
        const tint = color(0).fromArray(colors, 3 * (origin + i * sides + j));
        const surface = (u: number, v: number, light: number) => {
          const p = a.clone().lerp(b, u).lerp(c.clone().lerp(d, u), v);
          p.z += (j < 8 ? 1 : -1) * .0005;
          return vertex(p, tint.clone().multiplyScalar(light));
        };
        const corner = surface(.5, .1, 1.02), left = surface(.04, .52, .79), right = surface(.96, .52, .79);
        const ridge = surface(.5, .82, 1.1), tip = surface(.5, .96, .72);
        quad(corner, left, ridge, right);
        indices.push(left, tip, ridge, ridge, tip, right);
      }
    }
    // 每枚背棘都从弯曲后的背脊长出，根部压进鳞面，尖端朝尾梢倾斜。
    for (let i = 12; i <= 27; i += 2) {
      const p = point(i, 0), next = point(i + 1, 0);
      const s = .017 - (i - 12) * .00055;
      sweep([[p.x, p.y - .009, p.z, s, s * .48], [p.x + .004, p.y, p.z, s * .86, s * .4],
        [next.x, p.y + s * .84, next.z, .001]], 0x8783ab, 0xfefaff, 7, 2);
    }
    // 末端的叶状尖鳞向上反卷，两侧保留短小分叉。
    sweep([[.35, -.137, -.122, .007], [.362, -.118, -.12, .013, .01],
      [.363, -.096, -.122, .015, .009], [.355, -.073, -.123, .011, .007],
      [.343, -.06, -.126, .006, .004], [.33, -.051, -.128, .0005]], 0xa9a2c6, 0xfffdff, 10);
    sweep([[.357, -.137, -.123, .004], [.341, -.121, -.119, .01, .006],
      [.335, -.106, -.121, .006, .004], [.33, -.092, -.123, .0004]], 0xaca4c6, 0xf4f1ff, 8);
    sweep([[.358, -.136, -.124, .004], [.376, -.121, -.118, .009, .006],
      [.384, -.103, -.12, .006, .004], [.385, -.087, -.124, .0004]], 0x9f99bc, 0xfffcff, 8);
  }
  const wingStart = xyz.length;
  if (id === "frost") for (const side of [-1, 1]) {
    // 翼膜沿弯折线压暗，薄边单独留出两环，勾出深紫色弧线。
    const crest: Point = [.172 * side, .193, -.153];
    const rim: Point[] = [crest, [.238 * side, .174, -.145], [.304 * side, .13, -.129], [.357 * side, .063, -.113]];
    const middle: Point[] = [crest, [.203 * side, .147, -.125], [.238 * side, .063, -.116]];
    const inside: Point[] = [crest, [.164 * side, .151, -.133], [.118 * side, .073, -.128]];
    const rows = [.14, .28, .42, .56, .7, .84, .95, .98, 1];
    const cols = [0, .055, .15, .32, .54, .76, .91, .97, 1];
    for (const [left, right] of [[inside, middle], [middle, rim]]) {
      const a = path(left), b = path(right);
      const top = vertex(new THREE.Vector3(...crest), color(0x615b83));
      for (const [row, t] of rows.entries()) {
        const start = a.getPoint(t), finish = b.getPoint(t);
        for (const [col, u] of cols.entries()) {
          const arch = 4 * u * (1 - u);
          const p = start.clone().lerp(finish, u);
          p.y += .029 * arch * t * t;
          p.z -= .019 * arch * t;
          const c = color(0x484264).lerp(color(0xcfc9ed), (.08 + .89 * t) * (.42 + .58 * arch));
          c.lerp(color(0x393452), .86 * (1 - smoothstep(arch, 0, .36)));
          if (t > .95) c.setHex(0x3c3556);
          const at = vertex(p, c);
          if (col && row === 0) indices.push(top, at - 1, at);
          if (col && row > 0) quad(at - cols.length - 1, at - cols.length, at, at - 1);
        }
      }
    }
    for (const edge of [rim, middle, inside]) {
      const outer = edge === rim;
      sweep(edge.map(([x, y, z], k): Ring => [x, y, z, k === edge.length - 1 ? .001 : outer ? .0085 : .004]),
        0xeae4ff, 0x928eb6, outer ? 12 : 7, 4, undefined, outer ? "rim" : undefined);
    }
    sweep([[side * .053, .139, -.047, .015], [side * .106, .126, -.117, .014],
      [side * .15, .151, -.138, .012], [...crest, .007]], 0x686288, 0xc4c0e2, 7);
  }
  const geo = new THREE.BufferGeometry();
  const position = new THREE.Float32BufferAttribute(xyz, 3).setUsage(THREE.DynamicDrawUsage);
  geo.setAttribute("position", position);
  geo.setAttribute("color", new THREE.Float32BufferAttribute(colors, 3));
  geo.setIndex(indices);
  return { geo, position, rest: position.array.slice(), wingStart };
}

export function buildTrails(rig: THREE.Object3D, id: Shape) {
  const bone = (name: string) => {
    const joint = rig.getObjectByName(name);
    if (!joint) throw new Error("模型缺少尾巴或龙翼的挂点");
    return joint;
  };
  const hips = bone("hips"), spine = bone("spine"), chest = bone("chest");
  const foot = bone("leftFoot"), left = bone("leftHand"), right = bone("rightHand");
  const group = new THREE.Group();
  group.name = "trail-" + id;
  const { geo, position, rest, wingStart } = shape(id);
  const mesh = new THREE.Mesh(geo, new THREE.MeshBasicMaterial({ vertexColors: true, side: THREE.DoubleSide }));
  mesh.frustumCulled = false;
  group.add(mesh);
  hips.add(group);

  const v = new THREE.Vector3(), q = new THREE.Quaternion();
  const calf = foot.parent!, thigh = calf.parent!;
  // 取手腕在胸骨坐标中的位置。抬手和向后甩臂时先把相应一侧的膜翼收向后背。
  function open(hand: THREE.Object3D) {
    v.copy(hand.position);
    for (let bone = hand.parent; bone && bone !== chest; bone = bone.parent) {
      v.applyQuaternion(bone.quaternion).add(bone.position);
    }
    return 1 - .5 * Math.max(smoothstep(v.y, -.078, -.061), smoothstep(-v.z, .02, .04));
  }
  let last = -1, motion = 0;
  function step(seconds: number, action: string) {
    const dt = seconds - last;
    const target = action === "run" ? 1 : action === "walk" ? .4 : 0;
    motion += (target - motion) * (last < 0 || dt < 0 || dt > .5 ? 1 : 1 - Math.exp(-dt * 11));
    last = seconds;

    // 跟随髋高自动收尾，坐下、起立和落地的混合期间也连续。转身时越靠近尾梢越滞后。
    const sit = 1 - smoothstep(hips.position.y, .13, .282);
    // 直接量左脚相对髋骨的后摆。动作交接时，即使奔跑的权重已经减弱也能让开。
    const heel = v.copy(foot.position).applyQuaternion(calf.quaternion).add(calf.position)
      .applyQuaternion(thigh.quaternion).add(thigh.position);
    const kick = smoothstep(-heel.z, .07, .15);
    const { x, y, z, w } = hips.quaternion;
    const fx = 2 * (x * y + z * w), fy = 1 - 2 * (x * x + z * z), fz = 2 * (y * z - x * w);
    const a = position.array;
    for (let i = 0; i < wingStart; i += 3) {
      const px = rest[i], py = rest[i + 1], pz = rest[i + 2];
      const k = smoothstep(px - pz * .75, .115, .405);
      const sway = .103 * sin(seconds * 2.42 - k * 1.45) + .042 * sin(seconds * 4.2 - k * 2.25);
      const yaw = k * (sway + motion * .44), c = cos(yaw), s = sin(yaw);
      const u = px * c + (pz + .19) * s;
      const d = -.19 + (pz + .19) * c - px * s - .06 * kick * smoothstep(-pz, .14, .222);
      let h = py + k * (.012 * sin(seconds * 2.9 - k * 1.3) + motion * (.039 + .017 * sin(seconds * 11.78 - k)));
      h += sit * (id === "tide" ? .167 : .119) * smoothstep(px - pz * .75, .10, .285);
      const clearance = hips.position.y + fx * u + fy * h + fz * d;
      if (clearance < .023 && fy > .3) h += (.023 - clearance) / fy;
      a[i] = u;
      a[i + 1] = h;
      a[i + 2] = d;
    }
    if (id === "frost") {
      const l = open(left), r = open(right);
      q.multiplyQuaternions(spine.quaternion, chest.quaternion);
      const flap = .016 * sin(3.35 * seconds) + motion * .031 * sin(11.78 * seconds - .7);
      for (let i = wingStart; i < rest.length; i += 3) {
        const k = smoothstep(Math.abs(rest[i]), .1, .355);
        const edge = smoothstep(Math.abs(rest[i]), .135, .21);
        v.set(rest[i], rest[i + 1] - .12 + flap * k + edge * .02,
          rest[i + 2] - k * .036 * motion + edge * .18 * (rest[i] > 0 ? l : r) * (1 - motion)).applyQuaternion(q);
        a[i] = v.x;
        a[i + 1] = v.y + .12;
        a[i + 2] = v.z;
      }
    }
    position.needsUpdate = true;
  }
  step(0, "idle");
  last = -1;
  return { group, step };
}
