import * as THREE from "three";

type Point = [number, number];
type Plane = (x: number, y: number, z: number) => THREE.Vector3;
type Rim = [scale: number, depth: number, color: number];

const { sin, cos, PI } = Math;
const tau = 2 * PI;
const V = THREE.Vector3;
const sides = [-1, 1];

// 头骨绑定空间，沿角色本人的左右布置。数值以模型单位的千分之一表示。
// 在曲面上画局部截面，正面朝外，侧视时能看到饰品的厚度。
function plane(x: number, y: number, z: number, yaw = 0, tilt = 0): Plane {
  const o = new V(x, y, z);
  const q = new THREE.Quaternion().setFromEuler(new THREE.Euler(-tilt, yaw, 0, "YXZ"));
  return (u, v, d) => new V(u, v, d).applyQuaternion(q).add(o);
}

// 共用顶点和单个材质。把颜色、褶皱和明暗烘在配件本身，不额外引入灯光与贴图。
class Ornament {
  private xyz: number[] = [];
  private rgb: number[] = [];
  private indices: number[] = [];
  private tint = new THREE.Color();
  readonly locks: number[] = [];

  vertex(p: THREE.Vector3, hex: number, light = 1) {
    this.xyz.push(p.x / 1000, p.y / 1000, p.z / 1000);
    const c = this.tint.setHex(hex);
    this.rgb.push(c.r * light, c.g * light, c.b * light);
    return this.xyz.length / 3 - 1;
  }

  join(a: number[], b: number[], loop = true) {
    for (let i = 0; i < a.length - (loop ? 0 : 1); i++) {
      const j = (i + 1) % a.length;
      this.indices.push(a[i], b[i], b[j], a[i], b[j], a[j]);
    }
  }

  cap(row: number[], tip: number) {
    const count = row.length === 2 ? 1 : row.length;
    for (let i = 0; i < count; i++) this.indices.push(tip, row[i], row[(i + 1) % row.length]);
  }

  // 按轮廓描边并向中心分层收拢，也用于凹面耳廓。
  badge(at: Plane, shape: Point[], rims: Rim[], depth: number, fill: number) {
    let prev: number[] = [];
    for (const [scale, z, color] of rims) {
      const row = shape.map(([x, y]) => this.vertex(at(x * scale, y * scale, z), color, 0.91 + 0.09 * Math.tanh(y / 12)));
      if (prev.length) this.join(prev, row);
      else this.cap(row, this.vertex(at(0, 0, z - 12), color));
      prev = row;
    }
    this.cap(prev, this.vertex(at(0, 0, depth), fill));
  }

  pearl(at: Plane, w: number, h: number, d: number, color: number) {
    const shape: Point[] = Array.from({ length: 10 }, (_, i) => [w * cos(i * tau / 10), h * sin(i * tau / 10)]);
    this.badge(at, shape, [[0.68, -d * 0.74, color], [1, 0, color], [0.75, d * 0.66, color]], d, 0xffffff);
  }

  mesh() {
    const g = new THREE.BufferGeometry();
    g.setAttribute("position", new THREE.Float32BufferAttribute(this.xyz, 3));
    g.setAttribute("color", new THREE.Float32BufferAttribute(this.rgb, 3));
    g.setIndex(this.indices);
    return new THREE.Mesh(g, new THREE.MeshBasicMaterial({ vertexColors: true, side: THREE.DoubleSide }));
  }
}

// 顺着脸颊布置扁椭圆截面。短卷收在肩上方，长发仍由原有发骨驱动。
// 控制点最后两列是发片半宽和基色。截面顺弧线渐转，背面保留暗部。
type LockPoint = [x: number, y: number, z: number, width: number, color: number];
function lock(o: Ornament, s: number, path: LockPoint[]) {
  function strand(p: THREE.Vector3, color: number, light = 1) {
    const index = o.vertex(p, color, light);
    if (p.y < 111) o.locks.push(index);
    return index;
  }
  const curve = new THREE.CatmullRomCurve3(path.map(([x, y, z]) => new V(s * x, y, z)));
  let prev: number[] = [];
  for (let i = 0; i < (path.length - 1) * 3; i++) {
    const t = i / 3, j = Math.floor(t), k = t - j;
    const d = t / (path.length - 1);
    const p = curve.getPoint(d);
    const tangent = curve.getTangent(d);
    const across = new V(-tangent.y, tangent.x, 0).normalize();
    const normal = new V().crossVectors(tangent, across);
    const r = THREE.MathUtils.lerp(path[j][3], path[j + 1][3], k);
    const color = new THREE.Color(path[j][4]).lerp(new THREE.Color(path[j + 1][4]), k).getHex();
    const row = [0.44, 0.83, 1.13, 0.97, 0.83, 0.44, 0.61, 0.8, 0.72, 0.6].map((light, q) => {
      const a = q * tau / 10;
      const v = p.clone().addScaledVector(across, s * r * cos(a)).addScaledVector(normal, r * 0.56 * sin(a));
      return strand(v, color, light);
    });
    if (i) o.join(prev, row);
    else o.cap(row, strand(p, color));
    prev = row;
  }
  o.cap(prev, strand(curve.getPoint(1), path[path.length - 1][4], 0.58));
}

// 蓝色鲸鳍从深蓝脊线过渡到波浪状白边，前后两片在鳍尖汇合。
function fin(o: Ornament, s: number) {
  let prev: number[] = [];
  for (let i = 0; i < 14; i++) {
    const t = i / 14;
    const x = s * (160 + 144 * t);
    const z = 4 + 30 * t - 21 * t * t;
    const ridge = 164 + 20 * (1 - t) ** 2;
    const up = 110 * (1 - t) ** 2;
    const down = (37 + 3 * cos(t * tau * 3)) * (1 - t ** 5);
    const r = 53 * (1 - t ** 1.5);
    const row = [
      o.vertex(new V(x, ridge + up, z), 0x17244b),
      o.vertex(new V(x, ridge + up * 0.65, z + r * 0.56), 0x557db8),
      o.vertex(new V(x, ridge + 1, z + r), 0x294677),
      o.vertex(new V(x, ridge - 1, z + r), 0x1c315f),
      o.vertex(new V(x, ridge - 4, z + r * .98), 0xc2cae4),
      o.vertex(new V(x, ridge - down * 0.8, z + r * 0.61), 0xf9faff),
      o.vertex(new V(x, ridge - down * .95, z + r * .18), 0xe4e5f4),
      o.vertex(new V(x, ridge - down, z), 0x4b5b89),
      o.vertex(new V(x, ridge - 1, z - r), 0xf1f5ff),
      o.vertex(new V(x, ridge + 1, z - r), 0x284772),
      o.vertex(new V(x, ridge + up * 0.59, z - r * 0.62), 0x45669e),
    ];
    if (i) o.join(prev, row);
    prev = row;
  }
  o.cap(prev, o.vertex(new V(304 * s, 164, 12), 0x284775));
}

function tide(o: Ornament) {
  // 连续的弧形发箍。每片褶边有折入的凹槽和向外翻起的白边。
  const count = 13;
  let prev: number[] = [];
  for (let i = 0; i <= count * 6; i++) {
    const t = i / 6;
    const a = (t / count - 0.5) * 2.94;
    const r = 1 - cos(t * tau);
    const shade = [0.56, 0.74, 1, 0.98, 0.94, 0.81][i % 6];
    const at = (k: number, d: number) => new V((189 + 0.87 * k) * sin(a), 217 + (220 + k) * cos(a), d - 15 * cos(a) ** 2 + 33 * sin(a) ** 2);
    const top = 44 + 8 * sin((t % 1) * PI) + 4 * cos(a);
    const row = [
      o.vertex(at(-13, -21), 0x354069),
      o.vertex(at(-10, 21), 0x263961),
      o.vertex(at(4, 20), 0x516ba1),
      o.vertex(at(6, 18), 0xb3c2df, shade),
      o.vertex(at(23, 17 + 5 * r), 0xedeffc, shade),
      o.vertex(at(top - 4, 14 + 6 * r), 0xfffefa, 0.84 + 0.16 * shade),
      o.vertex(at(top, 12 + 6 * r), 0x8c92ae),
      o.vertex(at(top + 1, 5 * r), 0x4a5274),
      o.vertex(at(top - 2, -10 - 5 * r), 0xf3f4fc, shade),
      o.vertex(at(6, -20), 0xdde4fc, shade),
      o.vertex(at(4, -21), 0x394d7c),
    ];
    if (i) o.join(prev, row);
    prev = row;
  }
  for (const s of sides) {
    fin(o, s);
    lock(o, s, [
      [142, 91, 76, 14, 0x253960], [151, 62, 96, 28, 0x335389],
      [132, 26, 108, 26, 0x4988bb], [118, -8, 114, 24, 0x69b9df],
      [122, -27, 114, 20, 0x75d3ef], [142, -43, 106, 9, 0x70c9eb],
      [160, -42, 100, 0, 0x46a9ca],
    ]);
    lock(o, s, [
      [138, 326, 74, 9, 0x36598c], [164, 245, 103, 26, 0x3f6298],
      [177, 172, 90, 28, 0x48699c], [176, 112, 87, 25, 0x586f9c],
      [153, 79, 105, 22, 0x61779d], [102, 69, 137, 0, 0x405384],
    ]);
    const bow = plane(215 * s, 262, 55, s * 0.49, 0.1);
    o.pearl(plane(209 * s, 254, 40, s * 0.2), 12, 11, 23, 0x23699e);
    for (const side of sides) {
      const wing: Point[] = [[-12,0],[-2,13],[8,21],[13,20],[15,11],[13,2],[16,-14],[12,-20],[1,-14]];
      const at: Plane = (x, y, z) => bow(side * (13 + x) * 1.06, y * 1.25, z);
      o.badge(at, wing, [[1,-2,0x142644],[.98,2,0x24335c],[.82,4,0x399bbf],[.73,7,0x74d6ed]], 9, 0x3172a8);
    }
    o.pearl((x,y,z)=>bow(x,y,z+8), 6, 10, 6, 0x5bcde1);
  }
}

// 弯角的每一圈都垂直于中心曲线，向顶端变细。节间留一条阴影线。
function horn(o: Ornament, s: number) {
  const center = (t: number) => new V(s * (136 + 185 * t * (1 - t) + 13 * sin(PI * t) - 22 * t ** 4), 337 + 171 * t, -38 - 32 * sin(t * PI) + 39 * t);
  let prev: number[] = [];
  for (let i = 0; i < 8; i++) {
    for (const [f, swell, shade] of [[0,0.94,0.28],[0.085,0.96,0.62],[0.21,1,0.96],[0.89,1,1]]) {
      const t = (i + f) / 8;
      const p = center(t);
      const dy = center(t + 0.001).sub(center(t - 0.001)).normalize();
      const dx = new V(dy.y, -dy.x, 0).normalize();
      const dz = dx.clone().cross(dy);
      const r = 47 * (1 - t) ** 0.86 * swell;
      const row = Array.from({ length: 12 }, (_, j) => {
        const a = j * tau / 12;
        const v = p.clone().addScaledVector(dx, r*cos(a)).addScaledVector(dz, r*sin(a));
        const glint = j === (s > 0 ? 2 : 4);
        return o.vertex(v, glint ? 0xffffff : sin(a) > 0.45 ? 0xe4dff3 : 0xaca7c7, (glint ? 1.06 : 0.8 + 0.2*t) * shade);
      });
      if (prev.length) o.join(prev, row);
      prev = row;
    }
  }
  o.cap(prev, o.vertex(center(1), 0xfffdff));
}

// 小白龙的银白六瓣结。每股从中心六边形的一边向外翻卷，
// 接到下一股的内侧。用截面厚度和前后落差表现压叠，不用一张平贴花。
function silverKnot(o: Ornament) {
  const at = plane(153, 265, 139, .48, .17);
  for (const s of sides) {
    const ribbon: Plane = (x,y,z) => at(s*(x-y*.32+10), y-49+(s>0?4:0), z - 3 + y*.12);
    o.badge(ribbon, [[-8,21],[7,22],[9,-23],[0,-18],[-8,-25]],
      [[1,-2,0x40566b],[.82,-.7,0x47958b]], 2,0x95eed1);
  }
  const r = 13, radius = 22, h = Math.sqrt(3) * (radius - r);
  const section = [
    [-5.8,-3,0x393453],[-6,0,0x4b456c],[-4.25,1.3,0x8b84a7],[-2,2.4,0xd9d6eb],
    [2.6,2.5,0xffffff],[4.3,1.3,0xf9f7ff],[6,0,0x464262],[5.8,-3,0x383458],
  ];
  for (let i=0; i<6; i++) {
    const a = PI / 3 * i + .13;
    let prev: number[] = [];
    function strand(x: number, y: number, theta: number, z: number, light: number) {
      const ring = section.map(([w,d,color]) => {
        const u = x + w*cos(theta);
        const v = y + w*sin(theta);
        return o.vertex(at(u*cos(a)-v*sin(a), u*sin(a)+v*cos(a), z+d+8), color, light);
      });
      if (prev.length) o.join(prev,ring);
      prev = ring;
    }
    strand(r, -r/Math.sqrt(3), 0, 1, .78);
    strand(r, 6, 0, 5, 1.05);
    for (let j=0; j<=18; j++) {
      const t = j / 18, angle = 4 * PI / 3 * t;
      strand(r-radius+radius*cos(angle), h+radius*sin(angle), angle, 4*cos(t*PI), .94+.13*sin(a+angle));
    }
    strand(-r, -r/Math.sqrt(3), 4*PI/3, 1, .78);
  }
}

function earring(o: Ornament, s: number, star: boolean) {
  const hanging = plane(s * (star ? 179 : 186), 101, star ? 81 : 79, s * 0.36);
  o.pearl((x, y, z) => hanging(x, y + 26, z - 6), 3.4, 4, 8, star ? 0xf0bd69 : 0xc9c4e2);
  o.pearl((x,y,z)=>hanging(x,y+11,z-0.25*y),2.3,15,2.3,star ? 0xf0bd69 : 0xdfd8f5);
  o.pearl(hanging,4,4,4,star ? 0xf2b167 : 0xb2afd1);
  o.pearl((x,y,z)=>hanging(x,y-10,z),1.8,10,1.8,star ? 0xe1a261 : 0x8581a9);
  const end: Plane = (x,y,z)=>hanging(x,y-22,z);
  if (star) jewel(o,end,13,5);
  else o.badge(end, [[0,11],[5,0],[0,-15],[-5,0]], [[1,0,0x423c64],[0.62,1.5,0xe1dfff]], 3, 0xffffff);
}

function frost(o: Ornament) {
  for (const s of sides) {
    horn(o,s);
    const ear: Plane = (x,y,z) => new V(s * (193+x),151+y,53+z-x*0.47);
    o.badge(ear,[[-42,15],[-6,18],[12,17],[54,10],[23,-13],[4,-25],[-16,-21],[-40,-10]],
      [[0.78,-11,0xe7ad93],[1,-2,0xa35e68],[0.93,2,0xffeadb],[0.78,7,0xffdec7],[0.62,6,0xe39a8d]], 1, 0xb67379);
    earring(o,s,false);
    lock(o, s, [
      [146, 179, 94, 9, 0xdbd8ed], [148, 95, 117, 23, 0xe3e1ef],
      [120, 52, 117, 21, 0xebebf3], [111, 18, 111, 17, 0xeae9f5],
      [134, -5, 109, 12, 0xb7afce], [139, -28, 109, 9, 0xe2e0f1],
      [128, -37, 110, 6, 0xf4f1fe], [113, -36, 105, 0, 0xe0dbed],
    ]);
  }
  silverKnot(o);
}

// 星形采用离散切面，保持手机尺寸下的双色反光。长四角主星置于角色左侧。
function jewel(o: Ornament, at: Plane, r: number, points: number) {
  const large = r > 25;
  const colors = [0x86bcff,0x7160ca,0xc869d8,0xf2b5ee,0xffd5d8,0xfff1c5,0x71a9e8,0x77e1ff];
  const outline: number[] = [], bevel: number[] = [], edge: number[] = [];
  const shape = (i: number, scale: number, depth: number) => {
    const a = (i / points - 0.5) * PI + (large ? 0.13 : 0);
    const k = scale * r * (i%2 ? points===4 ? 0.41 : 0.53 : 1);
    return at(k*cos(a), k*sin(a)*(large ? i % (points*2) === 0 ? 1.49 : 1.15 : 1.05), depth);
  };
  for (let i=0;i<points*2;i++) {
    outline.push(o.vertex(shape(i,1,0),0x5d354d));
    edge.push(o.vertex(shape(i,.955,.65),0x70445d));
    bevel.push(o.vertex(shape(i,.895,1.7),0xffeba9));
  }
  o.cap(outline,o.vertex(at(0,0,-r*0.3),0xd69052));
  o.join(outline,edge);
  o.join(edge,bevel);
  for (let i=0;i<points*2;i++) {
    const tint = large ? colors[i] : i%2 ? 0xffbf62 : 0xffed98;
    const a = shape(i,.895,1.7), b = shape(i+1,.895,1.7);
    const top = at(0,0,r*0.35);
    if (large) {
      const p = a.clone().lerp(b,.029), q = b.clone().lerp(a,.029);
      o.cap([o.vertex(a,0xfff3e1),o.vertex(p,0xfff2da)],o.vertex(top,0xffffff));
      o.cap([o.vertex(b,0xfff3e1),o.vertex(q,0xfff2da)],o.vertex(top,0xffffff));
      a.copy(p); b.copy(q);
    }
    o.cap([o.vertex(a,tint),o.vertex(b,tint)],o.vertex(top,i%2 ? 0xfff9e9 : tint));
  }
}

// 双髻随经线内旋，在浅色束和暗缝间留出起伏，背面同样有发束结构。
function bun(o: Ornament, s: number) {
  const at = plane(s * 222, 266, -41, s * 0.33);
  let prev: number[] = [];
  for (let i=1;i<12;i++) {
    const t=i/12;
    const row = Array.from({length:36},(_,j)=>{
      const a=(j/36)*tau + s*(t-0.5)*2.2;
      const r=sin(t*PI) * (j%4===0 ? 0.95 : 1);
      const x=64*r*cos(a),y=65*r*sin(a),z=-61*cos(t*PI);
      return o.vertex(at(x,y,z),[0x37336c,0x555b9e,0x6369ac,0x525998][j%4],0.79 + y/220 + z/460);
    });
    if (prev.length) o.join(prev,row);
    else o.cap(row,o.vertex(at(0,0,-61),0x403e7e));
    prev=row;
  }
  o.cap(prev,o.vertex(at(0,0,61),0x434579));
  o.pearl((x,y,z)=>at(x+s*26,y+16,z+53), 3, 4, 2, 0xabb7f7);
  o.pearl((x,y,z)=>at(x+s*20,y+23,z+54), 1.6, 2, 1.6, 0xf5f0ff);
}

function star(o: Ornament) {
  for (const s of sides) {
    bun(o,s);
    lock(o, s, [
      [180, 287, 3, 7, 0x303066], [203, 316, 7, 11, 0x454588],
      [235, 329, 2, 7, 0x6268ae], [263, 325, 5, 4, 0x5b60ad],
      [274, 315, 4, 0, 0x343466],
    ]);
    const ear: Plane = (x,y,z) => new V(s*(146+x),391+y,-14+z-x*0.36);
    const outline: Point[] = [[-107,-31],[-87,4],[-53,41],[-11,73],[36,106],[47,111],[51,102],
      [58,72],[64,34],[65,-6],[62,-42],[55,-69],[49,-86],[0,-57]];
    // 深紫耳轮，向前翻起的亮边和内凹粉色耳面。
    o.badge(ear,outline,[[0.45,-39,0x6665ad],[0.92,-25,0x43447e],[1,-13,0x302756],[0.96,0,0x555398],[0.88,10,0x7776bd],
      [0.78,16,0x45427d],[0.735,15,0xec9eb4],[0.59,11,0xffc1ce]],2,0xb96e9c);
    const tuft: Plane = (x,y,z)=>ear(x*1.13+5,y+2,z+23);
    o.badge(tuft,[[-28,5],[-20,16],[-23,25],[-4,20],[3,29],[11,19],[25,21],[16,11],[34,0],
      [21,-4],[28,-15],[13,-13],[12,-31],[-9,-15],[-28,-22]],
      [[1,-4,0xcd9cae],[0.9,1,0xfff3e8]],10,0xfffcf8);
    const strand: Plane = (x,y,z)=>new V(s * (232+x-0.4*y),196+y,7+z);
    o.badge(strand,[[-12,45],[6,31],[10,8],[29,-14],[43,-17],[34,-26],[14,-25],
      [19,-45],[12,-53],[6,-34],[-8,-22],[-17,1]],[[1,0,0x373769],[0.82,5,0x555491]],12,0x6c76bc);
    earring(o,s,true);
    lock(o, s, [
      [157, 109, 90, 13, 0x414582], [144, 62, 104, 24, 0x505695],
      [127, 22, 115, 22, 0x6265a9], [104, -10, 112, 15, 0x8580c7],
      [98, -38, 116, 10, 0xb380c6], [111, -51, 114, 0, 0xdd9ee0],
    ]);
  }
  const pin = plane(158, 300, 132, 0.63, 0.21);
  o.pearl((x, y, z) => pin(x, y, z - 16), 15, 16, 15, 0xe3a752);
  jewel(o, pin, 61, 4);
  jewel(o,plane(130,247,157,0.52),19,4);
  jewel(o,plane(190,235,93,0.79),14,5);
  jewel(o,plane(-200,284,59,-0.75),14,5);
}

// 抬手到脸旁时仅让同侧短卷向后让开。权重直接取当前姿态，跳帧和切换动作可逆。
// 位移从颊边渐弱到发根，不给每个角色新增骨骼或常驻的变形贴图。
const deflections = new WeakMap<THREE.Group, () => void>();

function watchHands(rig: THREE.Object3D, head: THREE.Object3D, mesh: THREE.Mesh, indices: number[]) {
  const pos = mesh.geometry.getAttribute("position") as THREE.BufferAttribute;
  const inverse = new THREE.Matrix4();
  const p = new V();
  const hands = sides.map((s) => {
    const hand = rig.getObjectByName(s > 0 ? "leftHand" : "rightHand");
    const anchor = new V(s * 0.128, 0, 0.108);
    const points: number[] = [];
    for (const i of indices) {
      if (pos.getX(i) * s > 0) points.push(i, pos.getZ(i), 1 - THREE.MathUtils.smoothstep(pos.getY(i), 0.037, 0.111));
    }
    return { hand, anchor, points, last: 0 };
  });
  return () => {
    head.updateWorldMatrix(true, false);
    inverse.copy(head.matrixWorld).invert();
    let dirty = false;
    for (const lock of hands) {
      if (!lock.hand) continue;
      lock.hand.getWorldPosition(p).applyMatrix4(inverse);
      const near = 1 - THREE.MathUtils.smoothstep(p.distanceTo(lock.anchor), 0.095, 0.164);
      if (near === lock.last || (near > 0 && Math.abs(near - lock.last) < 0.002)) continue;
      lock.last = near;
      dirty = true;
      const a = lock.points;
      for (let i = 0; i < a.length; i += 3) pos.setZ(a[i], a[i + 1] - a[i + 2] * near * 0.067);
    }
    if (dirty) pos.needsUpdate = true;
  };
}

export function deflectLocks(hat: THREE.Group) {
  deflections.get(hat)?.();
}

export function buildHeadwear(rig: THREE.Object3D, id: "tide" | "frost" | "star"): THREE.Group {
  const head = rig.getObjectByName("head");
  if (!head) throw new Error("模型缺少头部骨骼");
  const ornament = new Ornament();
  ({ tide, frost, star })[id](ornament);
  const group = new THREE.Group();
  group.name = id + "_headwear";
  const mesh = ornament.mesh();
  group.add(mesh);
  deflections.set(group, watchHands(rig, head, mesh, ornament.locks));
  head.add(group);
  return group;
}
