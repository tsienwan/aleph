import * as THREE from "three";
import type { Character } from "./characters";

// peek 一圈 90 帧。按蒙皮指尖落点记录帧号和横向键位，负数在角色的右手侧。
const taps = [
  [2, 3], [5, -1], [9, 1], [12, -2], [15, 2], [18, -2], [22, 3],
  [25, -1], [28, 1], [31, -3], [35, 2], [38, -2], [41, 2], [44, -1],
  [47, 1], [50, -3], [58, -2], [62, 2], [66, -1], [84, -3], [87, 1],
];
const accents = { sunny: 0xffb557, tide: 0x59dbea, frost: 0x8de2bc, star: 0xd99cff };

// 键盘固定在身体坐标系下。键帽、底壳和包边合成一个网格，明暗直接画在各层顶点上。
export function buildKeyboard(body: THREE.Group) {
  const xyz: number[] = [], rgb: number[] = [], indices: number[] = [];
  const color = new THREE.Color();
  const accentFaces: number[] = [];
  const keys = new Map<number, number>();
  // 两层圆角轮廓，尺寸用角色身高的千分之一表示。
  const corners = 12;
  function block(x: number, z: number, w: number, d: number, bottom: number, top: number, r: number, hex: number) {
    const start = xyz.length / 3;
    for (let layer = 0; layer < 2; layer++) {
      for (let i = 0; i < corners; i++) {
        const corner = Math.floor(i / 3);
        const a = (corner + (i % 3) / 2) * Math.PI / 2;
        const radius = r - layer;
        xyz.push(x + (corner === 0 || corner === 3 ? 1 : -1) * (w / 2 - r) + radius * Math.cos(a),
          layer ? top : bottom, z + (corner < 2 ? 1 : -1) * (d / 2 - r) + radius * Math.sin(a));
        color.setHex(hex).multiplyScalar(layer ? 1 : .24);
        rgb.push(color.r, color.g, color.b);
        const j = start + i, k = start + (i + 1) % corners;
        if (!layer) indices.push(j, j + corners, k, k, j + corners, k + corners);
        if (i > 0 && i < corners - 1) {
          const base = start + layer * corners;
          if (layer) indices.push(base, base + i + 1, base + i);
          else indices.push(base, base + i, base + i + 1);
        }
      }
    }
    return start + corners;
  }
  block(0, 13, 302, 103, -28, -15, 13, 0x62627c);
  block(0, 13, 300, 101, -17, -11, 12, 0x9594af);
  block(0, 13, 288, 91, -12, -10, 8, 0x494962);
  for (let row = 0; row < 4; row++) {
    for (let col = -5; col <= 5; col++) {
      const space = row === 0 && Math.abs(col) <= 2;
      if (space && col !== 0) continue;
      const accent = space || (row === 3 && col === 5) || (row === 1 && col === -5);
      const top = block(col * 26 + (row === 2 ? 3 : 0), row * 22 - 20, space ? 126 : 22, 18, -10, 0, 4,
        Math.abs(col) === 5 ? 0xc3c4e4 : 0xfff9ef);
      if (accent) accentFaces.push(top);
      if (row === 1 && Math.abs(col) <= 3 && col !== 0) keys.set(col, top);
    }
  }
  const geometry = new THREE.BufferGeometry();
  const position = new THREE.Float32BufferAttribute(xyz, 3);
  const tint = new THREE.Float32BufferAttribute(rgb, 3);
  geometry.setAttribute("position", position);
  geometry.setAttribute("color", tint);
  geometry.setIndex(indices);
  const mesh = new THREE.Mesh(geometry, new THREE.MeshBasicMaterial({ vertexColors: true }));
  mesh.name = "sunny_keyboard";
  mesh.scale.setScalar(.001);
  mesh.rotation.x = .22;
  mesh.position.set(0, .361, .204);
  body.add(mesh);

  let last: Character | undefined;
  let previous = -1;
  function step(time: number, id: Character, elapsed: number) {
    if (last !== id) {
      color.setHex(accents[id]);
      for (const top of accentFaces) {
        for (let i = top; i < top + corners; i++) tint.setXYZ(i, color.r, color.g, color.b);
      }
      tint.needsUpdate = true;
      last = id;
    }
    // 只在交叉淡入末尾从下方轻轻托起，用动作开始后的总时间，避免每圈都弹一下。
    const { smoothstep } = THREE.MathUtils;
    mesh.position.y = .361 - .006 * (1 - smoothstep(elapsed, .28, .36));
    const frame = time * 30;
    if (frame === previous) return;
    previous = frame;
    // 右手重按时三个指尖同时下沉，留出一段键程。抬头看结果时所有键都回弹。
    const heavy = smoothstep(frame, 50, 53) * (1 - smoothstep(frame, 58, 61));
    for (const [col, top] of keys) {
      let press = col === -3 || col === -2 ? heavy * 9.5 : 0;
      for (const [at, key] of taps) {
        if (key !== col) continue;
        const delta = (frame - at + 135) % 90 - 45;
        press = Math.max(press, 3 * smoothstep(delta, -2, 0) * (1 - smoothstep(delta, 0, 4)));
      }
      // 两只食指的落点比中指高约 5，靠中央的一对键帽略高。
      const y = (Math.abs(col) === 1 ? 5 : 0) - press;
      for (let i = top; i < top + corners; i++) position.setY(i, y);
    }
    position.needsUpdate = true;
  }
  return { mesh, step };
}
